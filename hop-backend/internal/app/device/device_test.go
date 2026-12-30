package device

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/conscience-ai/netlayer/internal/app/apikey"
	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/user"
)

// The session side is driven through the REAL user.UserService over an
// in-memory repo (embed the interface, override only what the path touches). That is
// deliberate — it is what proves a device login ends in a token that only adds
// a device, and never in the session token POST /login hands out.

const testJWTSecret = "test-jwt-secret"

// ---------------------------------------------------------------- fakes ----

// fakeDeviceRepo models the MySQL repo's contract in memory: every mutation is
// a conditional flip taken under one lock, exactly like the conditional UPDATE
// that is the real single-use guarantee, and every path re-checks the TTL the
// way the SQL WHERE clause does.
type fakeDeviceRepo struct {
	mu   sync.Mutex
	rows map[string]*repository.DeviceCode // key: user_code_hash
}

func newFakeDeviceRepo() *fakeDeviceRepo {
	return &fakeDeviceRepo{rows: map[string]*repository.DeviceCode{}}
}

func (f *fakeDeviceRepo) Create(id, userCodeHash, deviceSecretHash, hostname, startedFrom string, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[userCodeHash] = &repository.DeviceCode{
		ID:               id,
		UserCodeHash:     userCodeHash,
		DeviceSecretHash: deviceSecretHash,
		Status:           "pending",
		Hostname:         hostname,
		StartedFrom:      startedFrom,
		CreatedAt:        time.Now().UTC(),
		ExpiresAt:        time.Now().UTC().Add(ttl),
	}
	return nil
}

func (f *fakeDeviceRepo) GetByUserCodeHash(userCodeHash string) (*repository.DeviceCode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[userCodeHash]
	if !ok {
		return nil, repository.ErrNotFound
	}
	out := *row
	return &out, nil
}

func (f *fakeDeviceRepo) GetByHashes(userCodeHash, deviceSecretHash string) (*repository.DeviceCode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[userCodeHash]
	if !ok || row.DeviceSecretHash != deviceSecretHash {
		return nil, repository.ErrNotFound
	}
	out := *row
	return &out, nil
}

func (f *fakeDeviceRepo) Decide(userCodeHash, userID, status string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[userCodeHash]
	if !ok || row.Status != "pending" || !time.Now().UTC().Before(row.ExpiresAt) {
		return false, nil
	}
	now := time.Now().UTC()
	row.Status, row.UserID, row.ApprovedAt = status, &userID, &now
	return true, nil
}

func (f *fakeDeviceRepo) Claim(userCodeHash, deviceSecretHash string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	row, ok := f.rows[userCodeHash]
	if !ok || row.DeviceSecretHash != deviceSecretHash {
		return "", false, repository.ErrNotFound
	}
	userID := ""
	if row.UserID != nil {
		userID = *row.UserID
	}
	if row.Status != "approved" || !time.Now().UTC().Before(row.ExpiresAt) {
		return userID, false, nil
	}
	row.Status = "claimed"
	return userID, true, nil
}

// expire back-dates a row's TTL — the equivalent of inserting a row whose
// expires_at is already in the past.
func (f *fakeDeviceRepo) expire(userCodeHash string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, ok := f.rows[userCodeHash]; ok {
		row.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	}
}

func (f *fakeDeviceRepo) status(userCodeHash string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, ok := f.rows[userCodeHash]; ok {
		return row.Status
	}
	return "(no row)"
}

type fakeUserRepo struct {
	repository.UserRepository
	byID map[string]*db.User
}

func (f *fakeUserRepo) GetUserByID(id string) (*db.User, error) {
	if u, ok := f.byID[id]; ok {
		return u, nil
	}
	return nil, repository.ErrNotFound
}

// -------------------------------------------------------------- harness ----

type harness struct {
	repo    *fakeDeviceRepo
	users   *fakeUserRepo
	handler *Handler
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		repo: newFakeDeviceRepo(),
		users: &fakeUserRepo{byID: map[string]*db.User{
			"u-1": {ID: "u-1", Username: "dana", Name: "Dana", Email: "dana@example.com"},
			"u-2": {ID: "u-2", Username: "sam", Name: "Sam", Email: "sam@example.com"},
		}},
	}
	userSvc := user.NewUserService(h.users, testJWTSecret, time.Hour, 10)
	h.handler = NewHandler(NewService(h.repo, userSvc, "https://hop.example"))
	return h
}

func (h *harness) call(t *testing.T, handler http.HandlerFunc, method, target string, body any, id *auth.Identity) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	if id != nil {
		req = req.WithContext(auth.ContextWithIdentity(req.Context(), id))
	}
	rec := httptest.NewRecorder()
	handler(rec, req)

	out := map[string]any{}
	if rec.Body.Len() > 0 && strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("JSON response did not parse: %q", rec.Body.String())
		}
	} else if rec.Body.Len() > 0 {
		out["error"] = strings.TrimSpace(rec.Body.String()) // http.Error is plain text
	}
	return rec.Code, out
}

func (h *harness) start(t *testing.T, hostname string) (code, secret string, body map[string]any) {
	t.Helper()
	status, out := h.call(t, h.handler.Start, http.MethodPost, "/api/v1/device/start",
		map[string]string{"hostname": hostname}, nil)
	if status != http.StatusOK {
		t.Fatalf("start status %d: %v", status, out)
	}
	code, _ = out["user_code"].(string)
	secret, _ = out["device_secret"].(string)
	if code == "" || secret == "" {
		t.Fatalf("start returned no credentials: %v", out)
	}
	return code, secret, out
}

func (h *harness) approve(t *testing.T, code, userID, username string) (int, map[string]any) {
	t.Helper()
	return h.call(t, h.handler.Approve, http.MethodPost, "/api/v1/device/approve",
		map[string]string{"user_code": code}, &auth.Identity{UserID: userID, Username: username})
}

func (h *harness) deny(t *testing.T, code, userID, username string) (int, map[string]any) {
	t.Helper()
	return h.call(t, h.handler.Deny, http.MethodPost, "/api/v1/device/deny",
		map[string]string{"user_code": code}, &auth.Identity{UserID: userID, Username: username})
}

func (h *harness) poll(t *testing.T, code, secret string) (int, map[string]any) {
	t.Helper()
	return h.call(t, h.handler.Poll, http.MethodPost, "/api/v1/device/poll",
		map[string]string{"user_code": code, "device_secret": secret}, nil)
}

// assertSession checks the /login response shape, and that the token it carries
// adds a device for the approving user and is no web session.
func assertSession(t *testing.T, body map[string]any, wantUsername string) {
	t.Helper()
	for _, k := range []string{"id", "username", "name", "email", "token"} {
		if _, ok := body[k]; !ok {
			t.Fatalf("session response missing %q: %v", k, body)
		}
	}
	if body["username"] != wantUsername {
		t.Errorf("username: got %v want %q", body["username"], wantUsername)
	}
	token, _ := body["token"].(string)
	if id, err := auth.ParseToken(token, testJWTSecret); err == nil {
		t.Fatalf("the device-flow token opens a web session: %+v", id)
	}
	id, err := auth.ParseAddDeviceToken(token, testJWTSecret)
	if err != nil {
		t.Fatalf("the device-flow token must add a device: %v", err)
	}
	if id.Username != wantUsername || id.UserID != body["id"] || id.AddToken == "" {
		t.Errorf("token identity %+v does not match body %v", id, body)
	}
}

// ---------------------------------------------------------------- tests ----

func TestDeviceFlowHappyPath(t *testing.T) {
	h := newHarness(t)
	code, secret, started := h.start(t, "dana-mbp.local")

	if !strings.HasPrefix(code, "HOP-") || len(code) != 4+codeLen {
		t.Errorf("user_code shape: %q", code)
	}
	if strings.ContainsAny(code[4:], "ILO01") {
		t.Errorf("code uses confusable characters: %q", code)
	}
	if got := started["verify_url"]; got != "https://hop.example/device?code="+code {
		t.Errorf("verify_url: %v", got)
	}
	if started["expires_in"] != float64(600) || started["interval"] != float64(5) {
		t.Errorf("expires_in/interval: %v / %v", started["expires_in"], started["interval"])
	}
	if len(secret) < 40 {
		t.Errorf("device secret looks too short: %q", secret)
	}
	// Nothing readable is stored: the row holds hashes only.
	row, err := h.repo.GetByUserCodeHash(apikey.HashKey(code))
	if err != nil {
		t.Fatal(err)
	}
	if row.UserCodeHash == code || row.DeviceSecretHash == secret {
		t.Fatal("a raw credential was stored")
	}
	if row.UserID != nil {
		t.Errorf("a fresh code must be bound to nobody, got %v", *row.UserID)
	}

	// The approval page's display lookup: the machine name, no identity.
	status, info := h.call(t, h.handler.Info, http.MethodGet, "/api/v1/device/info?code="+code, nil, dana)
	if status != http.StatusOK {
		t.Fatalf("info status %d: %v", status, info)
	}
	if info["hostname"] != "dana-mbp.local" {
		t.Errorf("hostname: %v", info["hostname"])
	}
	if _, leaked := info["user_id"]; leaked {
		t.Error("info leaked identity")
	}

	// Still waiting.
	if status, body := h.poll(t, code, secret); status != http.StatusAccepted || body["status"] != "pending" {
		t.Fatalf("poll before approval: %d %v", status, body)
	}

	if status, body := h.approve(t, code, "u-1", "dana"); status != http.StatusOK || body["status"] != "approved" {
		t.Fatalf("approve: %d %v", status, body)
	}

	status, body := h.poll(t, code, secret)
	if status != http.StatusOK {
		t.Fatalf("poll after approval: %d %v", status, body)
	}
	assertSession(t, body, "dana")
	if h.repo.status(apikey.HashKey(code)) != "claimed" {
		t.Error("a successful poll must burn the code")
	}
}

// Approve adds a device at the poll, so a device's credential cannot: a program
// that holds one would add another. It may still deny.
func TestADeviceCredentialDoesNotApprove(t *testing.T) {
	h := newHarness(t)
	device := &auth.Identity{UserID: "u-1", Username: "dana", DeviceID: "d-1"}
	code, secret, _ := h.start(t, "laptop")
	body := map[string]string{"user_code": code}
	if status, out := h.call(t, h.handler.Approve, http.MethodPost, "/api/v1/device/approve", body, device); status != http.StatusForbidden {
		t.Errorf("approve with a device's credential: %d %v, want 403", status, out)
	}
	if status, out := h.poll(t, code, secret); status != http.StatusAccepted {
		t.Errorf("the poll after it: %d %v, want it to wait", status, out)
	}
	if status, out := h.call(t, h.handler.Deny, http.MethodPost, "/api/v1/device/deny", body, device); status != http.StatusOK {
		t.Errorf("deny with a device's credential: %d %v", status, out)
	}
}

// The human types the code; typing it loosely must still work.
func TestUserCodeIsNormalized(t *testing.T) {
	h := newHarness(t)
	code, secret, _ := h.start(t, "laptop")
	loose := "  " + strings.ToLower(strings.TrimPrefix(code, "HOP-")) + " " // no prefix, lowercase, spaces

	if status, body := h.approve(t, loose, "u-1", "dana"); status != http.StatusOK {
		t.Fatalf("approve with a loosely typed code: %d %v", status, body)
	}
	if status, body := h.poll(t, code, secret); status != http.StatusOK {
		t.Fatalf("poll: %d %v", status, body)
	}
}

// The secret is what actually protects the session: knowing the short code
// (which is read out loud) must be worth nothing on its own.
func TestPollWithWrongSecretIsRejected(t *testing.T) {
	h := newHarness(t)
	code, secret, _ := h.start(t, "laptop")
	if status, body := h.approve(t, code, "u-1", "dana"); status != http.StatusOK {
		t.Fatalf("approve: %d %v", status, body)
	}

	status, body := h.poll(t, code, "not-the-secret")
	if status != http.StatusNotFound {
		t.Fatalf("wrong secret: %d %v", status, body)
	}
	if _, minted := body["token"]; minted {
		t.Fatal("a wrong secret minted a session")
	}
	// A wrong secret must read exactly like a wrong code (no probing oracle),
	// and must not have spent the code.
	_, unknown := h.poll(t, "HOP-ZZZZZZ", secret)
	if unknown["error"] != body["error"] {
		t.Errorf("wrong secret (%v) and unknown code (%v) answer differently", body["error"], unknown["error"])
	}
	if status, body := h.poll(t, code, secret); status != http.StatusOK {
		t.Fatalf("the rightful poller must still be able to claim: %d %v", status, body)
	}
}

func TestPollWithUnknownCode(t *testing.T) {
	h := newHarness(t)
	status, body := h.poll(t, "HOP-ABCDEF", "whatever")
	if status != http.StatusNotFound {
		t.Fatalf("status %d: %v", status, body)
	}
}

func TestDenyStopsTheLogin(t *testing.T) {
	h := newHarness(t)
	code, secret, _ := h.start(t, "someone-elses-laptop")

	if status, body := h.deny(t, code, "u-1", "dana"); status != http.StatusOK || body["status"] != "denied" {
		t.Fatalf("deny: %d %v", status, body)
	}
	status, body := h.poll(t, code, secret)
	if status != http.StatusForbidden {
		t.Fatalf("poll after deny: %d %v", status, body)
	}
	if _, minted := body["token"]; minted {
		t.Fatal("a denied code minted a session")
	}
	// And it stays dead — no approving it afterwards.
	if status, body := h.approve(t, code, "u-1", "dana"); status != http.StatusConflict {
		t.Fatalf("approve after deny: %d %v", status, body)
	}
}

func TestExpiredCode(t *testing.T) {
	h := newHarness(t)
	code, secret, _ := h.start(t, "slow-human")
	h.repo.expire(apikey.HashKey(code))

	if status, body := h.call(t, h.handler.Info, http.MethodGet, "/api/v1/device/info?code="+code, nil, dana); status != http.StatusGone {
		t.Fatalf("info on an expired code: %d %v", status, body)
	}
	// The approver is told nothing beyond "no such code" (the pinned contract:
	// 404 covers unknown AND expired).
	if status, body := h.approve(t, code, "u-1", "dana"); status != http.StatusNotFound {
		t.Fatalf("approve an expired code: %d %v", status, body)
	}
	if status, body := h.poll(t, code, secret); status != http.StatusGone {
		t.Fatalf("poll an expired code: %d %v", status, body)
	}
	if h.repo.status(apikey.HashKey(code)) != "pending" {
		t.Error("expiry is a TTL fact, not a written state — nothing should have flipped")
	}
}

// An approved-then-expired code must not still be claimable: the TTL bounds
// the whole handshake, not just the approval step.
func TestApprovedCodeStillExpires(t *testing.T) {
	h := newHarness(t)
	code, secret, _ := h.start(t, "laptop")
	if status, _ := h.approve(t, code, "u-1", "dana"); status != http.StatusOK {
		t.Fatal("approve failed")
	}
	h.repo.expire(apikey.HashKey(code))

	if status, body := h.poll(t, code, secret); status != http.StatusGone {
		t.Fatalf("poll: %d %v", status, body)
	}
}

// Two polls racing after one approval: exactly one session, ever.
func TestDoubleClaimRaceMintsOneSession(t *testing.T) {
	h := newHarness(t)
	code, secret, _ := h.start(t, "laptop")
	if status, _ := h.approve(t, code, "u-1", "dana"); status != http.StatusOK {
		t.Fatal("approve failed")
	}

	const racers = 8
	type result struct {
		status int
		body   map[string]any
	}
	results := make([]result, racers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			s, b := h.poll(t, code, secret)
			results[i] = result{s, b}
		}(i)
	}
	close(start)
	wg.Wait()

	won, tokens := 0, map[string]bool{}
	for _, r := range results {
		switch r.status {
		case http.StatusOK:
			won++
			tokens[r.body["token"].(string)] = true
		case http.StatusGone:
			if _, minted := r.body["token"]; minted {
				t.Error("a losing poll still returned a token")
			}
		default:
			t.Errorf("unexpected racing status %d: %v", r.status, r.body)
		}
	}
	if won != 1 {
		t.Fatalf("%d of %d concurrent polls got a session — the claim is not single-use", won, racers)
	}
	if len(tokens) != 1 {
		t.Fatalf("%d distinct tokens minted", len(tokens))
	}
	// And a later, sequential poll is just as dead.
	if status, body := h.poll(t, code, secret); status != http.StatusGone {
		t.Fatalf("poll after claim: %d %v", status, body)
	}
}

// A code is spoken for by the first person who approves it — a second account
// must not be able to redirect the login to itself.
func TestSecondApproverIsRejected(t *testing.T) {
	h := newHarness(t)
	code, secret, _ := h.start(t, "laptop")

	if status, _ := h.approve(t, code, "u-1", "dana"); status != http.StatusOK {
		t.Fatal("first approve failed")
	}
	if status, body := h.approve(t, code, "u-2", "sam"); status != http.StatusConflict {
		t.Fatalf("second approve: %d %v", status, body)
	}
	if status, body := h.deny(t, code, "u-2", "sam"); status != http.StatusConflict {
		t.Fatalf("second-user deny: %d %v", status, body)
	}
	// The session still belongs to the FIRST approver.
	status, body := h.poll(t, code, secret)
	if status != http.StatusOK {
		t.Fatalf("poll: %d %v", status, body)
	}
	assertSession(t, body, "dana")
}

func TestBadRequests(t *testing.T) {
	h := newHarness(t)

	t.Run("malformed poll body", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/device/poll", strings.NewReader("{oops"))
		rec := httptest.NewRecorder()
		h.handler.Poll(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status %d", rec.Code)
		}
	})
	t.Run("poll without a secret", func(t *testing.T) {
		if status, body := h.poll(t, "HOP-ABCDEF", ""); status != http.StatusBadRequest {
			t.Errorf("status %d: %v", status, body)
		}
	})
	t.Run("approve without a code", func(t *testing.T) {
		if status, body := h.approve(t, "", "u-1", "dana"); status != http.StatusBadRequest {
			t.Errorf("status %d: %v", status, body)
		}
	})
	t.Run("info without a code", func(t *testing.T) {
		if status, body := h.call(t, h.handler.Info, http.MethodGet, "/api/v1/device/info", nil, dana); status != http.StatusBadRequest {
			t.Errorf("status %d: %v", status, body)
		}
	})
	t.Run("info for an unknown code", func(t *testing.T) {
		if status, body := h.call(t, h.handler.Info, http.MethodGet, "/api/v1/device/info?code=HOP-ZZZZZZ", nil, dana); status != http.StatusNotFound {
			t.Errorf("status %d: %v", status, body)
		}
	})
	t.Run("start with no body at all", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/device/start", nil)
		rec := httptest.NewRecorder()
		h.handler.Start(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("hostname is optional: status %d (%s)", rec.Code, rec.Body.String())
		}
	})
}

// Every code minted must be unique — a collision would hand one login to two
// terminals.
func TestCodesAreDistinct(t *testing.T) {
	h := newHarness(t)
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		code, secret, _ := h.start(t, "laptop")
		if seen[code] || seen[secret] {
			t.Fatalf("duplicate credential at iteration %d", i)
		}
		seen[code], seen[secret] = true, true
	}
}

// The signed-in accounts of the approval page in these tests.
var (
	dana = &auth.Identity{UserID: "u-1", Username: "dana"}
	sam  = &auth.Identity{UserID: "u-2", Username: "sam"}
)

// The code is short because a person types it, so the unknown codes one
// signed-in account sends to info, approve and deny are counted together:
// after 10 the account gets 429, even for a right code, and binds nothing. A
// known code between the wrong ones clears nothing, and another account is
// not touched.
func TestWrongCodesAreLimitedPerAccount(t *testing.T) {
	h := newHarness(t)
	victim, secret, _ := h.start(t, "victims-laptop")
	own, _, _ := h.start(t, "sams-laptop") // anyone can hold a known code

	info := func(id *auth.Identity, code string) (int, map[string]any) {
		return h.call(t, h.handler.Info, http.MethodGet, "/api/v1/device/info?code="+code, nil, id)
	}
	for i := 0; i < wrongCodeTries; i++ {
		if status, body := info(sam, own); status != http.StatusOK {
			t.Fatalf("info on a known code after %d wrong ones: %d %v", i, status, body)
		}
		wrong := fmt.Sprintf("HOP-ZZZZ%c%c", 'A'+i, 'A'+i)
		var status int
		switch i % 3 {
		case 0:
			status, _ = info(sam, wrong)
		case 1:
			status, _ = h.approve(t, wrong, sam.UserID, sam.Username)
		default:
			status, _ = h.deny(t, wrong, sam.UserID, sam.Username)
		}
		if status != http.StatusNotFound {
			t.Fatalf("wrong code %d: status %d, want 404", i+1, status)
		}
	}

	if status, body := h.approve(t, victim, sam.UserID, sam.Username); status != http.StatusTooManyRequests || body["error"] != ErrTooManyCodes.Error() {
		t.Fatalf("approve after %d wrong codes: %d %v, want 429 %q", wrongCodeTries, status, body, ErrTooManyCodes)
	}
	if status, _ := info(sam, victim); status != http.StatusTooManyRequests {
		t.Errorf("info after %d wrong codes: %d, want 429", wrongCodeTries, status)
	}
	if got := h.repo.status(apikey.HashKey(victim)); got != "pending" {
		t.Fatalf("the refused approve changed the code: %s", got)
	}

	// The owner of the waiting login is not touched by sam's count.
	if status, body := h.approve(t, victim, dana.UserID, dana.Username); status != http.StatusOK {
		t.Fatalf("dana approves her own login: %d %v", status, body)
	}
	status, body := h.poll(t, victim, secret)
	if status != http.StatusOK {
		t.Fatalf("poll: %d %v", status, body)
	}
	assertSession(t, body, "dana")
}

// Wrong codes sent at the same moment cannot pass the limit either: each is
// counted before the lookup runs.
func TestWrongCodesAtOnceStillStopAtTen(t *testing.T) {
	h := newHarness(t)
	var unknown, refused atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch _, err := h.handler.service.Info(sam.UserID, fmt.Sprintf("HOP-ZZ%04d", i), ""); {
			case errors.Is(err, ErrCodeInvalid):
				unknown.Add(1)
			case errors.Is(err, ErrTooManyCodes):
				refused.Add(1)
			}
		}()
	}
	wg.Wait()
	if unknown.Load() != wrongCodeTries || refused.Load() != 100-wrongCodeTries {
		t.Fatalf("100 wrong codes at once: %d looked up, %d refused; want %d and %d",
			unknown.Load(), refused.Load(), wrongCodeTries, 100-wrongCodeTries)
	}
}

// A long hostname is cut at a character, never inside one: the column counts
// characters, and half a character is text the database refuses.
func TestALongHostnameIsCutAtACharacter(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("a", maxHostname-1) + "é" + "more"
	code, _, _ := h.start(t, long)
	status, body := h.call(t, h.handler.Info, http.MethodGet, "/api/v1/device/info?code="+code, nil, dana)
	got, _ := body["hostname"].(string)
	if status != http.StatusOK || !utf8.ValidString(got) || utf8.RuneCountInString(got) != maxHostname || !strings.HasSuffix(got, "é") {
		t.Fatalf("hostname of %d characters: %d, stored %q (%d characters, valid UTF-8: %v)",
			utf8.RuneCountInString(long), status, got, utf8.RuneCountInString(got), utf8.ValidString(got))
	}
}

// Two computers at home reach a server at home from addresses of their own, and
// are on one network. A row from before the address was kept says nothing.
func TestElsewhereIsAnotherNetwork(t *testing.T) {
	for _, c := range []struct {
		startedFrom, addr string
		want              bool
	}{
		{"203.0.113.7", "198.51.100.4", true},
		{"203.0.113.7", "192.168.1.5", true},
		{"192.168.1.5", "203.0.113.7", true},
		{"203.0.113.7", "203.0.113.7", false},
		{"192.168.1.5", "192.168.1.7", false},
		{"127.0.0.1", "192.168.1.7", false},
		{"fe80::1%en0", "192.168.1.7", false},
		{"", "203.0.113.7", false},
	} {
		if got := elsewhere(c.startedFrom, c.addr); got != c.want {
			t.Errorf("started from %q, looked at from %q: %v, want %v", c.startedFrom, c.addr, got, c.want)
		}
	}
}
