package oauth

import (
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// An agent connected straight to the server, with no device (a web agent):
// what it reads to connect (/connect.txt), the calls of the page /allow, and
// the list with Disconnect in Devices.

// connectTxt is what a person's agent reads to connect itself to hop, written
// for the live server.
//
//go:embed connect.txt
var connectTxt string

const connectBase = "https://hop.ashpect.me" // connectTxt's own server

// plainHTTP is what an agent reads on a server at a plain http address: OAuth
// clients (Claude Code, Codex) refuse to sign in to one that is not on their
// own computer.
const plainHTTP = `Connect to hop

This hop server is on plain http, and agents sign in only over https.
Do not add it. Tell your person: "This hop server needs an https address
before I can connect to it."
`

// connectText is connectTxt for the server at base. Claude on the web and
// ChatGPT call from the internet: a server they cannot reach says so in place
// of their lines.
func connectText(base string) string {
	if u, err := url.Parse(base); err == nil && u.Scheme == "http" && !isLoopback(strings.ToLower(u.Hostname())) {
		return plainHTTP
	}
	text := connectTxt
	if !public(base) {
		before, rest, _ := strings.Cut(text, "     Claude (web, desktop or phone):\n")
		_, after, _ := strings.Cut(rest, "     Any other app:\n")
		text = before + "     Claude (web, desktop or phone) and ChatGPT cannot reach this server.\n     Any other app:\n" + after
	}
	return strings.NewReplacer(connectBase, base, url.QueryEscape(connectBase), url.QueryEscape(base)).Replace(text)
}

// public reports whether base is https on an address of the internet: not
// this computer, a private address, or a name that only a home network knows.
func public(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().IsGlobalUnicast() && !ip.Unmap().IsPrivate()
	}
	for _, end := range []string{".localhost", ".local", ".internal", ".home.arpa"} {
		if strings.HasSuffix(host, end) {
			return false
		}
	}
	return strings.Contains(host, ".")
}

// ConnectText serves GET /connect.txt, open to anyone.
func (h *Handler) ConnectText(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(connectText(h.service.Issuer())))
}

// AgentName is an app's registered name as hop shows it, or "": anyone may
// register, so it loses control and unseen characters, its spaces are joined,
// it is cut at 60 characters, and "Claude Code (hop)" is Claude Code. One with no letter or digit left is none:
// some characters show as nothing and no list has them all.
func AgentName(registered string) string {
	seen := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r), unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector), r == '\u2800': // an empty Braille cell
			return -1
		}
		return r
	}, registered)
	runes := []rune(strings.Join(strings.Fields(seen), " "))
	name := strings.TrimSpace(string(runes[:min(len(runes), 60)]))
	name = strings.TrimSuffix(name, " (hop)") // Claude Code adds the name it gave the server
	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}
	return name
}

// agentView is who asks, on the page /allow and in Devices.
type agentView struct {
	Name  string `json:"name"`
	Host  string `json:"host"` // where it goes back to, such as claude.ai; "" when local
	Local bool   `json:"local"`
}

func viewOf(clientName, redirectURI string) agentView {
	v := agentView{Name: AgentName(clientName)}
	if v.Name == "" {
		v.Name = "An agent"
	}
	v.Host, v.Local = place(redirectURI)
	return v
}

// RequestInfo handles GET /api/v1/oauth/request?id=: who asks to connect.
func (h *Handler) RequestInfo(w http.ResponseWriter, r *http.Request) {
	q, err := h.service.Request(r.URL.Query().Get("id"))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, viewOf(q.ClientName, q.RedirectURI))
}

// Allow handles POST /api/v1/oauth/allow: the signed-in person lets the agent
// ask as them.
func (h *Handler) Allow(w http.ResponseWriter, r *http.Request) { h.answer(w, r, true) }

// Deny handles POST /api/v1/oauth/deny.
func (h *Handler) Deny(w http.ResponseWriter, r *http.Request) { h.answer(w, r, false) }

// answer takes a web session only, as adding a device does: a credential that
// a program holds must not make another one.
func (h *Handler) answer(w http.ResponseWriter, r *http.Request, allow bool) {
	me, _ := auth.IdentityFromContext(r.Context())
	if me.DeviceID != "" {
		http.Error(w, "sign in with a web session to answer an agent", http.StatusForbidden)
		return
	}
	id, ok := bodyID(w, r)
	if !ok {
		return
	}
	redirect, err := h.service.Answer(id, me.UserID, allow)
	if err != nil {
		answerError(w, err)
		return
	}
	slog.Info("oauth request answered", "user_id", me.UserID, "allow", allow)
	writeJSON(w, http.StatusOK, map[string]string{"redirect": redirect})
}

// WebAgents handles GET /api/v1/web-agents: the caller's, newest first.
func (h *Handler) WebAgents(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	list, err := h.service.agents.List(me.UserID)
	if err != nil {
		answerError(w, err)
		return
	}
	type item struct {
		ID string `json:"id"`
		agentView
		CreatedAt   time.Time  `json:"created_at"`
		LastAskedAt *time.Time `json:"last_asked_at"`
	}
	out := []item{}
	for _, a := range list {
		out = append(out, item{a.ID, viewOf(a.ClientName, a.RedirectURI), a.CreatedAt, a.LastAskedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": out})
}

// Disconnect handles POST /api/v1/web-agents/disconnect: the agent's next call
// is a 401.
func (h *Handler) Disconnect(w http.ResponseWriter, r *http.Request) {
	me, _ := auth.IdentityFromContext(r.Context())
	id, ok := bodyID(w, r)
	if !ok {
		return
	}
	err := h.service.agents.Disconnect(me.UserID, id)
	if errors.Is(err, repository.ErrNotFound) {
		http.Error(w, "agent not found", http.StatusNotFound)
		return
	}
	if err != nil {
		answerError(w, err)
		return
	}
	slog.Info("web agent disconnected", "user_id", me.UserID, "id", id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
}

// bodyID reads {"id"}, or answers 400.
func bodyID(w http.ResponseWriter, r *http.Request) (string, bool) {
	var b struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return "", false
	}
	return b.ID, true
}

// answerError answers an error of the owner's routes, in plain text as they do.
func answerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		http.Error(w, "sign in request not found", http.StatusNotFound)
	case errors.Is(err, errEnded):
		http.Error(w, errEnded.Error(), http.StatusGone)
	default:
		slog.Error("oauth", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}
