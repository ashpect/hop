package repository

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// oauthTest is a person, an OAuth client and the two repositories.
type oauthTest struct {
	t            *testing.T
	oauth        OAuthRepository
	agents       WebAgentRepository
	user, client string
}

func newOAuthTest(t *testing.T) *oauthTest {
	database := testDB(t)
	conn := database.Conn()
	o := &oauthTest{t: t, oauth: NewOAuthRepository(database), agents: NewWebAgentRepository(database), client: uuid.NewString()}
	if err := o.oauth.CreateClient(o.client, `["https://claude.ai/cb"]`, "Claude"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Exec(`DELETE FROM oauth_requests WHERE client_id = ?`, o.client)
		conn.Exec(`DELETE FROM oauth_clients WHERE client_id = ?`, o.client)
	})
	o.user = addUser(t, conn) // deleted first, with its codes, tokens and agents
	return o
}

// hash is a new id or token as it is stored.
func hash() string { return strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "") }

// request is a sign in that waits; code one that was allowed.
func (o *oauthTest) request() string {
	o.t.Helper()
	id := hash()
	if err := o.oauth.CreateRequest(id, &OAuthRequest{ClientID: o.client, RedirectURI: "https://claude.ai/cb", CodeChallenge: "c"}, time.Minute); err != nil {
		o.t.Fatal(err)
	}
	return id
}

func (o *oauthTest) code() string {
	o.t.Helper()
	code := hash()
	if q, err := o.oauth.AnswerRequest(o.request(), code, o.user, time.Minute); err != nil || !q.Live {
		o.t.Fatalf("allow: %+v, %v", q, err)
	}
	return code
}

func mine(*OAuthCode) bool { return true }

// Many answers to one sign in at the same moment: one of them counts.
func TestOAuthRequestIsAnsweredOnce(t *testing.T) {
	o := newOAuthTest(t)
	id := o.request()
	var answered atomic.Int32
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code := ""
			if i%2 == 0 {
				code = hash()
			}
			q, err := o.oauth.AnswerRequest(id, code, o.user, time.Minute)
			if err != nil {
				t.Error(err)
			} else if q.Live {
				answered.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := answered.Load(); n != 1 {
		t.Errorf("%d answers of one sign in counted, want 1", n)
	}
	if _, err := o.oauth.AnswerRequest(hash(), "", o.user, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown sign in: %v, want ErrNotFound", err)
	}
}

// A code that is not the caller's is used up, and opens no agent.
func TestOAuthCodeOfAnotherCallerOpensNothing(t *testing.T) {
	o := newOAuthTest(t)
	code := o.code()
	if _, ok, err := o.oauth.ExchangeCode(code, hash(), time.Hour, func(*OAuthCode) bool { return false }); ok || err != nil {
		t.Errorf("a code that is not the caller's: %v, %v", ok, err)
	}
	if _, ok, err := o.oauth.ExchangeCode(code, hash(), time.Hour, mine); ok || err != nil {
		t.Errorf("the code after it was refused: %v, %v; want it used up", ok, err)
	}
	if _, _, err := o.agents.Open(o.user, o.client, time.Now()); !errors.Is(err, ErrNotFound) {
		t.Errorf("an agent was opened: %v", err)
	}
}

// A refresh needs an open agent, whatever its token says.
func TestOAuthRefreshNeedsAnOpenAgent(t *testing.T) {
	o := newOAuthTest(t)
	conn := testDB(t).Conn()
	first, second := hash(), hash()
	if _, ok, err := o.oauth.ExchangeCode(o.code(), first, time.Hour, mine); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, ok, err := o.oauth.RotateRefresh(first, o.client, second, time.Hour); !ok || err != nil {
		t.Fatalf("a refresh of an open agent: %v, %v", ok, err)
	}
	if _, err := conn.Exec(`UPDATE web_agents SET ended_at = NOW() WHERE user_id = ?`, o.user); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := o.oauth.RotateRefresh(second, o.client, hash(), time.Hour); ok || err != nil {
		t.Errorf("a refresh of an ended agent: %v, %v; want it refused", ok, err)
	}
}

// The list holds who can still get in: an agent stays in it through a refresh,
// and goes once its newest refresh token ran out.
func TestWebAgentsListLeavesOutOneThatRanOut(t *testing.T) {
	o := newOAuthTest(t)
	conn := testDB(t).Conn()
	listed := func(when string, want int) {
		t.Helper()
		if list, err := o.agents.List(o.user); err != nil || len(list) != want {
			t.Errorf("%s: %d agents, %v; want %d", when, len(list), err, want)
		}
	}
	first := hash()
	if _, ok, err := o.oauth.ExchangeCode(o.code(), first, time.Hour, mine); !ok || err != nil {
		t.Fatal(ok, err)
	}
	listed("connected", 1)
	if _, ok, err := o.oauth.RotateRefresh(first, o.client, hash(), 2*time.Hour); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := conn.Exec(`UPDATE oauth_refresh_tokens SET expires_at = expires_at - INTERVAL 90 MINUTE WHERE user_id = ?`, o.user); err != nil {
		t.Fatal(err)
	}
	listed("its first token ran out, and its next one did not", 1)
	if _, err := conn.Exec(`UPDATE oauth_refresh_tokens SET expires_at = NOW() - INTERVAL 1 SECOND WHERE user_id = ?`, o.user); err != nil {
		t.Fatal(err)
	}
	listed("its newest token ran out", 0)
	if _, ok, err := o.oauth.ExchangeCode(o.code(), hash(), time.Hour, mine); !ok || err != nil {
		t.Fatal(ok, err)
	}
	listed("connected again", 1)
}

// Disconnect at the same moment as a refresh and as the swap of a code: each
// answers with no error, and what is left fits together. An ended agent has no
// refresh token that still works, and no code.
func TestDisconnectAtOnceWithARefreshAndACode(t *testing.T) {
	o := newOAuthTest(t)
	conn := testDB(t).Conn()
	ended := 0
	for round := range 40 {
		refresh := hash()
		if _, ok, err := o.oauth.ExchangeCode(o.code(), refresh, time.Hour, mine); !ok || err != nil {
			t.Fatalf("round %d, connect: %v, %v", round, ok, err)
		}
		id, _, err := o.agents.Open(o.user, o.client, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		do := []func() error{
			func() error { return o.agents.Disconnect(o.user, id) },
			func() error {
				_, _, err := o.oauth.RotateRefresh(refresh, o.client, hash(), time.Hour)
				return err
			},
		}
		if round%2 == 1 {
			code := o.code()
			do = append(do, func() error {
				_, _, err := o.oauth.ExchangeCode(code, hash(), time.Hour, mine)
				return err
			})
		}
		var wg sync.WaitGroup
		for i, f := range do {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := f(); err != nil {
					t.Errorf("round %d, call %d: %v", round, i, err)
				}
			}()
		}
		wg.Wait()
		_, _, err = o.agents.Open(o.user, o.client, time.Now())
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
		var tokens, codes int
		if err := conn.QueryRow(`SELECT (SELECT COUNT(*) FROM oauth_refresh_tokens WHERE user_id = ? AND revoked = 0),
			(SELECT COUNT(*) FROM oauth_codes WHERE user_id = ? AND consumed = 0)`, o.user, o.user).Scan(&tokens, &codes); err != nil {
			t.Fatal(err)
		}
		if left := fmt.Sprint(tokens, codes); err != nil && left != "0 0" {
			t.Fatalf("round %d: the agent ended with live tokens and codes left: %s", round, left)
		}
		if err != nil {
			ended++
		} else if tokens == 0 {
			t.Fatalf("round %d: the agent is open with no live token", round)
		}
	}
	if ended == 0 {
		t.Error("no round ended the agent")
	}
}
