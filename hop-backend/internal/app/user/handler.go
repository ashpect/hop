package user

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-sql-driver/mysql"

	"github.com/conscience-ai/netlayer/internal/app/auth"
)

// UserHandler holds dependencies for HTTP handlers
type UserHandler struct {
	userService *UserService
}

// NewUserHandler creates a new user handler instance with the given dependencies
func NewUserHandler(userService *UserService) *UserHandler {
	return &UserHandler{
		userService: userService,
	}
}

// CreateUser handles user creation requests
func (h *UserHandler) CreateUser(w http.ResponseWriter, r *http.Request) {
	slog.Debug("create user request received")
	var userReq createUserRequest

	if err := json.NewDecoder(r.Body).Decode(&userReq); err != nil {
		slog.Warn("invalid JSON payload", "err", err)
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// Call service to create user
	serviceReq := createUserRequest{
		Username: userReq.Username,
		Name:     userReq.Name,
		Email:    userReq.Email,
		Password: userReq.Password,
	}

	createdUser, err := h.userService.CreateUser(serviceReq)
	if err != nil {
		// Username, name, password and email validation — bad input, not a
		// server fault. The message IS the rule, so the FE can show it verbatim.
		if errors.Is(err, ErrUsernameShape) || errors.Is(err, ErrUsernameReserved) || errors.Is(err, ErrNameShape) ||
			errors.Is(err, ErrPasswordTooShort) || errors.Is(err, ErrPasswordTooLong) || errors.Is(err, ErrPasswordEasy) ||
			errors.Is(err, ErrEmailTooLong) || errors.Is(err, ErrEmailShape) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// Duplicate key (MySQL 1062): name the colliding field — the FE shows
		// this text verbatim, and "duplicate key" reads as a server bug. The
		// 1062 message ends with the violated index name (users.username /
		// users.email), which is what we read: the duplicate value before it
		// is the caller's own text.
		if mysqlErr, ok := err.(*mysql.MySQLError); ok && mysqlErr.Number == 1062 {
			switch {
			case strings.HasSuffix(mysqlErr.Message, "email'"):
				http.Error(w, "This email is already registered", http.StatusConflict)
			case strings.HasSuffix(mysqlErr.Message, "username'"):
				http.Error(w, "This username is already taken", http.StatusConflict)
			default:
				http.Error(w, "An account with these details already exists", http.StatusConflict)
			}
			return
		}
		// Handle business logic errors (service pre-checks the username)
		if err.Error() == "user already exists" {
			http.Error(w, "This username is already taken", http.StatusConflict)
			return
		}
		slog.Error("create user failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Map service response to HTTP response
	createUserResponse := createUserResponse{
		ID:       createdUser.ID,
		Username: createdUser.Username,
		Name:     createdUser.Name,
		Email:    createdUser.Email,
	}
	slog.Info("user created", "username", createUserResponse.Username, "user_id", createUserResponse.ID)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(createUserResponse)
}

// LoginUser handles user login requests
func (h *UserHandler) LoginUser(w http.ResponseWriter, r *http.Request) {
	slog.Debug("login request received")

	var loginUserReq loginUserRequest

	if err := json.NewDecoder(r.Body).Decode(&loginUserReq); err != nil {
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	// Call service to login user
	serviceReq := loginUserRequest{
		Username: loginUserReq.Username,
		Password: loginUserReq.Password,
	}

	loginResp, err := h.userService.Login(serviceReq, auth.ClientAddr(r))
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrUnknownUser):
			http.Error(w, "User not found", http.StatusNotFound)
		case errors.Is(err, auth.ErrWrongPassword):
			http.Error(w, "Invalid password", http.StatusUnauthorized)
		case errors.Is(err, auth.ErrTooManyPasswords):
			http.Error(w, auth.TooManyPasswords, http.StatusTooManyRequests)
		case errors.Is(err, auth.ErrGoogleOnly):
			http.Error(w, auth.GoogleOnly, http.StatusForbidden)
		default:
			slog.Error("login failed", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}

	// Map service response to HTTP response
	loginUserResponse := loginUserResponse{
		ID:       loginResp.ID,
		Username: loginResp.Username,
		Name:     loginResp.Name,
		Email:    loginResp.Email,
		Token:    loginResp.Token,
	}

	slog.Info("user logged in", "username", loginUserResponse.Username, "user_id", loginUserResponse.ID)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(loginUserResponse)
}

// Me routes GET/PUT /api/v1/me — the authenticated user's own profile +
// settings. The actor comes from the JWT identity in the context, never the
// body; username/email are immutable in v1.
func (h *UserHandler) Me(w http.ResponseWriter, r *http.Request) {
	id, ok := auth.IdentityFromContext(r.Context())
	if !ok || id.UserID == "" {
		http.Error(w, "internal error: unauthenticated request reached a protected handler", http.StatusInternalServerError)
		return
	}

	var (
		me  *meResponse
		err error
	)
	switch r.Method {
	case http.MethodPut:
		var req updateMeRequest
		defer r.Body.Close()
		// An empty body is a valid no-op update (all fields omitted).
		if decodeErr := json.NewDecoder(r.Body).Decode(&req); decodeErr != nil && !errors.Is(decodeErr, io.EOF) {
			http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
			return
		}
		me, err = h.userService.UpdateMe(id.UserID, req)
	default: // GET
		me, err = h.userService.GetMe(id.UserID)
	}
	if err != nil {
		switch err.Error() {
		case "user not found":
			http.Error(w, "User not found", http.StatusNotFound)
		case "unknown timezone (want an IANA name like Asia/Kolkata)", NameRule, errMaxOpen.Error():
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			slog.Error("me request failed", "user_id", id.UserID, "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(me)
}
