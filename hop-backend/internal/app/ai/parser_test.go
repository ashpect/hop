package ai

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/types"
)

// fakeSampler returns each canned response in order, then errors out. If
// err is set, every Sample call returns that error. It records the requests
// it saw so tests can assert on prompt contents.
type fakeSampler struct {
	responses []string
	err       error
	calls     int
	seen      []SampleRequest
}

func (f *fakeSampler) Sample(ctx context.Context, req SampleRequest) (string, error) {
	f.seen = append(f.seen, req)
	if f.err != nil {
		return "", f.err
	}
	if f.calls >= len(f.responses) {
		return "", errors.New("fakeSampler: out of canned responses")
	}
	r := f.responses[f.calls]
	f.calls++
	return r, nil
}

// testCatalog mirrors a receiver's catalog: two read/write builtins, a
// read-only type, and a mixed-case single-verb type (the remoteQuery shape).
func testCatalog() types.Catalog {
	return types.Catalog{
		{TypeID: 1, Type: "calendar", Verbs: []types.CatalogVerb{{ID: 1, Name: "read"}, {ID: 2, Name: "write"}}},
		{TypeID: 2, Type: "documents", Verbs: []types.CatalogVerb{{ID: 3, Name: "read"}, {ID: 4, Name: "write"}}},
		{TypeID: 5, Type: "contacts", Verbs: []types.CatalogVerb{{ID: 9, Name: "read"}}},
		{TypeID: 6, Type: "remoteQuery", Verbs: []types.CatalogVerb{{ID: 10, Name: "query"}}},
	}
}

/* ---------- stage 1: ExtractRecipient ---------- */

func TestExtractRecipient_HappyPath(t *testing.T) {
	s := &fakeSampler{responses: []string{`{"to_user":"aditya"}`}}
	handle, err := New().ExtractRecipient(context.Background(), s, "On aditya's calendar, book a meeting at 5pm")
	if err != nil {
		t.Fatalf("ExtractRecipient: %v", err)
	}
	if handle != "aditya" {
		t.Errorf("handle = %q, want aditya", handle)
	}
}

func TestExtractRecipient_PreservesCasing(t *testing.T) {
	s := &fakeSampler{responses: []string{`{"to_user":"Ashish"}`}}
	handle, err := New().ExtractRecipient(context.Background(), s, "hop over to Ashish and check his calendar")
	if err != nil {
		t.Fatalf("ExtractRecipient: %v", err)
	}
	if handle != "Ashish" {
		t.Errorf("handle = %q, want Ashish (verbatim)", handle)
	}
}

func TestExtractRecipient_NoRecipient(t *testing.T) {
	s := &fakeSampler{responses: []string{`{"to_user":""}`}}
	_, err := New().ExtractRecipient(context.Background(), s, "what's on the calendar tomorrow?")
	if !errors.Is(err, ErrNoRecipient) {
		t.Fatalf("expected ErrNoRecipient, got %v", err)
	}
}

func TestExtractRecipient_RetriesOnBadJSON(t *testing.T) {
	s := &fakeSampler{responses: []string{
		"sure, let me think about who that is",
		`{"to_user":"dana"}`,
	}}
	handle, err := New().ExtractRecipient(context.Background(), s, "ask dana for bob's number")
	if err != nil {
		t.Fatalf("ExtractRecipient: %v", err)
	}
	if s.calls != 2 {
		t.Errorf("expected 2 sample calls (retry), got %d", s.calls)
	}
	if handle != "dana" {
		t.Errorf("handle = %q, want dana", handle)
	}
}

func TestExtractRecipient_NilSampler(t *testing.T) {
	_, err := New().ExtractRecipient(context.Background(), nil, "anything")
	if err == nil || !strings.Contains(err.Error(), "sampler is nil") {
		t.Fatalf("expected nil-sampler error, got %v", err)
	}
}

func TestExtractRecipient_EmptyMessage(t *testing.T) {
	s := &fakeSampler{}
	_, err := New().ExtractRecipient(context.Background(), s, "   ")
	if err == nil || !strings.Contains(err.Error(), "message is empty") {
		t.Fatalf("expected empty-message error, got %v", err)
	}
	if s.calls != 0 {
		t.Errorf("sampler should not have been called, got %d calls", s.calls)
	}
}

/* ---------- stage 2: Classify ---------- */

func TestClassify_HappyPath(t *testing.T) {
	s := &fakeSampler{responses: []string{
		`{"resource_type":"calendar","action":"write","message":"book a meeting at 5pm"}`,
	}}
	cls, err := New().Classify(context.Background(), s, "On aditya's calendar, book a meeting at 5pm", testCatalog())
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if cls.Entry.Type != "calendar" || cls.Entry.TypeID != 1 {
		t.Errorf("Entry = %+v, want calendar/1", cls.Entry)
	}
	if cls.Verb.Name != "write" || cls.Verb.ID != 2 {
		t.Errorf("Verb = %+v, want write/2", cls.Verb)
	}
	if cls.Message != "book a meeting at 5pm" {
		t.Errorf("Message = %q", cls.Message)
	}
}

func TestClassify_CanonicalizesCatalogCasing(t *testing.T) {
	// The model (or anyone) may lowercase remoteQuery; the catalog's
	// canonical casing must win in the result.
	s := &fakeSampler{responses: []string{
		`{"resource_type":"remotequery","action":"QUERY","message":"summarize ashish's week"}`,
	}}
	cls, err := New().Classify(context.Background(), s, "ask ashish's agent to summarize his week", testCatalog())
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if cls.Entry.Type != "remoteQuery" {
		t.Errorf("Entry.Type = %q, want canonical remoteQuery", cls.Entry.Type)
	}
	if cls.Verb.Name != "query" {
		t.Errorf("Verb.Name = %q, want canonical query", cls.Verb.Name)
	}
}

func TestClassify_NotInCatalog(t *testing.T) {
	s := &fakeSampler{responses: []string{
		`{"resource_type":null,"action":null,"message":"water the plants","reason":"plant care is not a resource"}`,
	}}
	_, err := New().Classify(context.Background(), s, "water ashish's plants", testCatalog())
	var nce *NotInCatalogError
	if !errors.As(err, &nce) {
		t.Fatalf("expected NotInCatalogError, got %v", err)
	}
	if nce.ResourceType != "" || nce.Reason != "plant care is not a resource" {
		t.Errorf("unexpected error fields: %+v", nce)
	}
}

func TestClassify_HallucinatedTypeRejected(t *testing.T) {
	s := &fakeSampler{responses: []string{
		`{"resource_type":"spreadsheet","action":"write","message":"add a row"}`,
	}}
	_, err := New().Classify(context.Background(), s, "add a row to ashish's spreadsheet", testCatalog())
	var nce *NotInCatalogError
	if !errors.As(err, &nce) {
		t.Fatalf("expected NotInCatalogError, got %v", err)
	}
	if nce.ResourceType != "spreadsheet" {
		t.Errorf("ResourceType = %q, want spreadsheet", nce.ResourceType)
	}
}

func TestClassify_VerbNotOffered(t *testing.T) {
	// contacts is read-only in the catalog; a write must be rejected with a
	// precise error naming both the type and the verb.
	s := &fakeSampler{responses: []string{
		`{"resource_type":"contacts","action":"write","message":"add bob to contacts"}`,
	}}
	_, err := New().Classify(context.Background(), s, "add bob to dana's contacts", testCatalog())
	var nce *NotInCatalogError
	if !errors.As(err, &nce) {
		t.Fatalf("expected NotInCatalogError, got %v", err)
	}
	if nce.ResourceType != "contacts" || nce.Action != "write" {
		t.Errorf("unexpected error fields: %+v", nce)
	}
	if !strings.Contains(nce.Error(), `does not offer action "write"`) {
		t.Errorf("error message not precise: %v", nce)
	}
}

func TestClassify_PromptContainsCatalog(t *testing.T) {
	s := &fakeSampler{responses: []string{
		`{"resource_type":"calendar","action":"read","message":"check the calendar"}`,
	}}
	if _, err := New().Classify(context.Background(), s, "check ashish's calendar", testCatalog()); err != nil {
		t.Fatalf("Classify: %v", err)
	}
	sys := s.seen[0].SystemPrompt
	for _, want := range []string{`"calendar": read | write`, `"contacts": read`, `"remoteQuery": query`} {
		if !strings.Contains(sys, want) {
			t.Errorf("system prompt missing catalog line %q", want)
		}
	}
}

func TestClassify_StripsMarkdownFences(t *testing.T) {
	s := &fakeSampler{responses: []string{
		"```json\n{\"resource_type\":\"documents\",\"action\":\"read\",\"message\":\"get the pdf\"}\n```",
	}}
	cls, err := New().Classify(context.Background(), s, "get the pdf from rishabh", testCatalog())
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if cls.Entry.Type != "documents" || cls.Verb.Name != "read" {
		t.Fatalf("bad result: %+v", cls)
	}
}

func TestClassify_ExtractsJSONFromProse(t *testing.T) {
	s := &fakeSampler{responses: []string{
		`Sure! Here you go: {"resource_type":"calendar","action":"read","message":"check tomorrow"} Hope that helps.`,
	}}
	cls, err := New().Classify(context.Background(), s, "check aditya's calendar tomorrow", testCatalog())
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if s.calls != 1 {
		t.Errorf("expected 1 sample call (no retry), got %d", s.calls)
	}
	if cls.Entry.Type != "calendar" {
		t.Errorf("bad result: %+v", cls)
	}
}

func TestClassify_RetriesOnUnparseableFirst(t *testing.T) {
	s := &fakeSampler{responses: []string{
		"sure thing, working on it now",
		`{"resource_type":"calendar","action":"write","message":"book it"}`,
	}}
	cls, err := New().Classify(context.Background(), s, "book a slot on aditya's calendar", testCatalog())
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if s.calls != 2 {
		t.Errorf("expected 2 sample calls (retry), got %d", s.calls)
	}
	if cls.Verb.Name != "write" {
		t.Fatalf("bad result: %+v", cls)
	}
}

func TestClassify_GivesUpAfterRetryStillBad(t *testing.T) {
	s := &fakeSampler{responses: []string{"first nonsense", "second nonsense"}}
	_, err := New().Classify(context.Background(), s, "anything", testCatalog())
	if err == nil || !strings.Contains(err.Error(), "parse retry") {
		t.Fatalf("expected parse-retry error, got %v", err)
	}
}

func TestClassify_EmptyMessageFallsBackToRaw(t *testing.T) {
	// A missing cleaned message must not fail the hop — fall back to the
	// sender's raw message.
	s := &fakeSampler{responses: []string{
		`{"resource_type":"calendar","action":"read","message":""}`,
	}}
	cls, err := New().Classify(context.Background(), s, "check aditya's calendar", testCatalog())
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if cls.Message != "check aditya's calendar" {
		t.Errorf("Message = %q, want raw fallback", cls.Message)
	}
}

func TestClassify_EmptyCatalog(t *testing.T) {
	s := &fakeSampler{}
	_, err := New().Classify(context.Background(), s, "anything", nil)
	if err == nil || !strings.Contains(err.Error(), "catalog is empty") {
		t.Fatalf("expected empty-catalog error, got %v", err)
	}
	if s.calls != 0 {
		t.Errorf("sampler should not have been called, got %d calls", s.calls)
	}
}

func TestClassify_PropagatesSamplerError(t *testing.T) {
	s := &fakeSampler{err: errors.New("network: connection refused")}
	_, err := New().Classify(context.Background(), s, "anything", testCatalog())
	if err == nil || !strings.Contains(err.Error(), "sampler") {
		t.Fatalf("expected sampler error, got %v", err)
	}
}

func TestClassify_NilSampler(t *testing.T) {
	_, err := New().Classify(context.Background(), nil, "anything", testCatalog())
	if err == nil || !strings.Contains(err.Error(), "sampler is nil") {
		t.Fatalf("expected nil-sampler error, got %v", err)
	}
}
