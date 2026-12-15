package clerkauth

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/conscience-ai/netlayer/internal/app/user"
)

// maxBody caps the two tiny request bodies (a JWT plus a username).
const maxBody = 16 * 1024

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

// exchangeRequest is POST /api/v1/auth/clerk.
type exchangeRequest struct {
	ClerkToken string `json:"clerk_token"`
}

// completeRequest is POST /api/v1/auth/clerk/complete. Name is optional —
// the signup ticket carries no display name. It is cleaned with the name rule
// (user.CleanName), and without a usable one the account has no display name
// and the screens show its username (settable later via PUT /api/v1/me).
type completeRequest struct {
	SignupToken string `json:"signup_token"`
	Username    string `json:"username"`
	Name        string `json:"name"`
}

// authResponse is one of exactly two shapes, thanks to omitempty:
//
//	signed in : {"id","username","name","email","token"}   (identical to /login)
//	new user  : {"needs_username":true,"signup_token":"…"}
type authResponse struct {
	ID       string  `json:"id,omitempty"`
	Username string  `json:"username,omitempty"`
	Name     *string `json:"name,omitempty"` // a pointer, so a session with no display name still carries "name": ""
	Email    string  `json:"email,omitempty"`
	Token    string  `json:"token,omitempty"`

	NeedsUsername bool   `json:"needs_username,omitempty"`
	SignupToken   string `json:"signup_token,omitempty"`
}

func sessionResponse(s *user.Session) authResponse {
	return authResponse{ID: s.ID, Username: s.Username, Name: &s.Name, Email: s.Email, Token: s.Token}
}

// Exchange handles POST /api/v1/auth/clerk (PUBLIC — the Clerk token IS the
// credential): verify it, then either sign the caller in or hand back the
// pick-a-username ticket.
func (h *Handler) Exchange(w http.ResponseWriter, r *http.Request) {
	var req exchangeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	defer r.Body.Close()

	result, err := h.service.Exchange(r.Context(), req.ClerkToken)
	if err != nil {
		writeAuthError(w, err, "clerk exchange")
		return
	}
	if result.Session != nil {
		slog.Info("clerk sign-in", "username", result.Session.Username, "user_id", result.Session.ID)
		writeJSON(w, http.StatusOK, sessionResponse(result.Session))
		return
	}
	slog.Info("clerk sign-in needs a username")
	writeJSON(w, http.StatusOK, authResponse{NeedsUsername: true, SignupToken: result.SignupToken})
}

// Complete handles POST /api/v1/auth/clerk/complete (PUBLIC — the signup
// ticket IS the credential): create the account under the chosen username and
// return a session, exactly as /login does.
func (h *Handler) Complete(w http.ResponseWriter, r *http.Request) {
	var req completeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	defer r.Body.Close()

	session, err := h.service.Complete(r.Context(), req.SignupToken, req.Username, req.Name)
	if err != nil {
		writeAuthError(w, err, "clerk signup completion")
		return
	}
	slog.Info("clerk account created", "username", session.Username, "user_id", session.ID)
	writeJSON(w, http.StatusOK, sessionResponse(session))
}

// writeAuthError maps the package sentinels onto status codes. Verification
// failures never say WHY (that would leak configuration); validation failures
// say exactly why (the caller has to fix their input).
func writeAuthError(w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, ErrNotConfigured):
		writeError(w, http.StatusNotImplemented, ErrNotConfigured.Error())
	case errors.Is(err, ErrInvalidToken):
		slog.Warn(what+" rejected", "err", err)
		writeError(w, http.StatusUnauthorized, ErrInvalidToken.Error())
	case errors.Is(err, ErrInvalidSignupToken):
		slog.Warn(what+" rejected", "err", err)
		writeError(w, http.StatusUnauthorized, ErrInvalidSignupToken.Error())
	case errors.Is(err, user.ErrUsernameShape), errors.Is(err, user.ErrUsernameReserved):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, user.ErrUsernameTaken), errors.Is(err, user.ErrClerkAccountExists), errors.Is(err, user.ErrEmailTaken):
		writeError(w, http.StatusConflict, err.Error())
	default:
		slog.Error(what+" failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("clerkauth: writing response", "err", err)
	}
}
