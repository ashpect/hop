package server

import (
	"net/http"
	"strings"
	"testing"
)

// The real server reads at most maxRequestBytes of a body, so a login with a
// longer one never becomes JSON. Without the cap it is read whole and answers
// 404, no such user. Gated on TEST_DSN like the gate tests.
func TestServerCutsABodyOverTheCap(t *testing.T) {
	e := newGateEnv(t, false)
	body := `{"username":"` + strings.Repeat("a", maxRequestBytes) + `","password":"x"}`
	resp, err := http.Post(e.url+"/api/v1/login", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a body over the cap: got status %d, want 400", resp.StatusCode)
	}
}
