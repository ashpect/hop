package user

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Federated-signup sentinels (the Clerk path maps them onto status codes).
var (
	ErrUsernameTaken      = errors.New("that username is already taken")
	ErrClerkAccountExists = errors.New("this account is already linked to a hop user")
	ErrNoClerkSubject     = errors.New("missing external identity")
	ErrEmailTaken         = errors.New("this email is already registered")
)

// Sign-up sentinels: 400s whose text the web app shows as it is.
var (
	ErrPasswordTooShort = errors.New("password must be at least 8 characters")
	// bcrypt reads at most 72 bytes of a password and refuses a longer one.
	ErrPasswordTooLong = errors.New("password must be at most 72 bytes (72 plain letters, fewer with accents or emoji)")
	ErrEmailTooLong    = errors.New("email must be at most 255 characters")
)

// UserService handles user-related business logic. jwtSecret/jwtTTL are used
// to mint a session token on successful login.
type UserService struct {
	userRepo     repository.UserRepository
	resourceRepo repository.ResourceRepository
	jwtSecret    string
	jwtTTL       time.Duration
	// passwordFails counts password tries per account and client address, and
	// accountFails per account alone, for /login and the OAuth consent page
	// alike; a right password clears both.
	passwordFails *auth.Attempts
	accountFails  *auth.Attempts
}

// NewUserService creates a new user service
func NewUserService(userRepo repository.UserRepository, resourceRepo repository.ResourceRepository, jwtSecret string, jwtTTL time.Duration) *UserService {
	return &UserService{
		userRepo:      userRepo,
		resourceRepo:  resourceRepo,
		jwtSecret:     jwtSecret,
		jwtTTL:        jwtTTL,
		passwordFails: auth.NewAttempts(auth.PasswordTries, auth.PasswordWindow),
		accountFails:  auth.NewAttempts(auth.AccountPasswordTries, auth.PasswordWindow),
	}
}

// provisionNewAccount runs everything a brand-new account needs beyond its
// users row. EVERY account-creation path must call it — password
// registration and the Clerk signup completion alike — so a federated user is
// never a second-class account missing its resources.
func (s *UserService) provisionNewAccount(userID string) {
	// Provision the builtin resources (calendar/file/reminder/notes/contacts)
	// so the new user immediately has instances others can be granted access
	// to. Failure doesn't fail registration — the boot-time backfill
	// (db.PopulateDefaultUserResources) self-heals on next restart.
	if err := s.resourceRepo.EnsureDefaultResources(userID); err != nil {
		slog.Error("provisioning default resources", "user_id", userID, "err", err)
	}
}

// CreateUser creates a new user with business logic
func (s *UserService) CreateUser(req createUserRequest) (*createUserResponse, error) {
	// Username validation at creation time (see username.go): shape + the
	// reserved names. Existing accounts are grandfathered.
	username, err := ValidateUsername(req.Username)
	if err != nil {
		return nil, err
	}
	name := CleanName(req.Name)
	if name == "" {
		return nil, ErrNameShape
	}
	if utf8.RuneCountInString(req.Password) < 8 {
		return nil, ErrPasswordTooShort
	}
	if len(req.Password) > 72 {
		return nil, ErrPasswordTooLong
	}
	if utf8.RuneCountInString(req.Email) > 255 { // the column's width
		return nil, ErrEmailTooLong
	}

	// Check if user already exists
	if _, err := s.userRepo.GetUserByUsername(username); err == nil {
		return nil, errors.New("user already exists")
	}

	// Generate a new user ID
	userID := uuid.New().String()

	// Hash the password
	hashedPassword, err := auth.HashPassword(req.Password)
	if err != nil {
		return nil, err
	}

	// Create user entity
	user := db.User{
		ID:        userID,
		Username:  username,
		Name:      name,
		Email:     req.Email,
		Password:  hashedPassword,
		CreatedAt: time.Now().UTC(),
	}

	// Save user to database
	createdUser, err := s.userRepo.AddUser(&user)
	if err != nil {
		return nil, err
	}

	s.provisionNewAccount(createdUser.ID)

	// Return response without password
	return &createUserResponse{
		ID:       createdUser.ID,
		Username: createdUser.Username,
		Name:     createdUser.Name,
		Email:    createdUser.Email,
	}, nil
}

// SessionForClerkID mints a hop web session for the account linked to a
// verified Clerk `sub`. ok=false means no account is linked yet — the caller
// runs the pick-a-username step; it is not an error.
func (s *UserService) SessionForClerkID(clerkUserID string) (session *Session, ok bool, err error) {
	u, err := s.userRepo.GetUserByClerkID(clerkUserID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("user.UserService.SessionForClerkID: %w", err)
	}
	sess, err := s.sessionFor(u)
	if err != nil {
		return nil, false, err
	}
	return sess, true, nil
}

// CreateClerkUser creates the hop account behind a verified Clerk identity and
// returns a logged-in session — the same shape POST /login returns.
//
// The account is PASSWORDLESS: users.password is stored empty, which no
// bcrypt comparison can ever match (see Login's guard), so this account can
// only ever be entered through Clerk. Provisioning goes through
// provisionNewAccount — the identical path classic registration takes.
func (s *UserService) CreateClerkUser(clerkUserID, email, rawUsername, name string) (*Session, error) {
	if strings.TrimSpace(clerkUserID) == "" {
		return nil, ErrNoClerkSubject
	}
	username, err := ValidateUsername(rawUsername)
	if err != nil {
		return nil, err
	}
	if _, err := s.userRepo.GetUserByUsername(username); err == nil {
		return nil, ErrUsernameTaken
	}
	// A second /auth/clerk/complete with the same signup token must not mint a
	// second account. The UNIQUE index on clerk_user_id is the real guard
	// (this check just turns the race's loser into a clean 409).
	if _, err := s.userRepo.GetUserByClerkID(clerkUserID); err == nil {
		return nil, ErrClerkAccountExists
	} else if !errors.Is(err, repository.ErrNotFound) {
		return nil, fmt.Errorf("user.UserService.CreateClerkUser: %w", err)
	}

	// The name comes from the identity provider, so it is cleaned, not
	// refused: one that breaks the name rule is left empty, and the screens
	// and sentences show the username instead.
	created, err := s.userRepo.AddUser(&db.User{
		ID:       uuid.New().String(),
		Username: username,
		Name:     CleanName(name),
		Email:    strings.TrimSpace(email),
		// No password: passwordless by construction, not by omission.
		Password:    "",
		ClerkUserID: clerkUserID,
		CreatedAt:   time.Now().UTC(),
	})
	if err != nil {
		// Two completions racing on one ticket both pass the checks above and
		// both insert; the UNIQUE indexes decide, and the loser gets the same
		// 409 the sequential path would have given. The 1062 message ends with
		// the violated index name, which is what we read; the duplicate value
		// before it is the person's own text, so only the end counts.
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			switch {
			case strings.HasSuffix(mysqlErr.Message, "clerk_user_id'"):
				return nil, ErrClerkAccountExists
			case strings.HasSuffix(mysqlErr.Message, "email'"):
				return nil, ErrEmailTaken
			}
			return nil, ErrUsernameTaken
		}
		return nil, err
	}

	s.provisionNewAccount(created.ID)
	return s.sessionFor(created)
}

// SessionForUserID mints a web session for a known account id — the last step
// of a credential-free sign-in that has ALREADY been authorized somewhere else
// (today: the device-flow claim, where a signed-in browser approved the code).
// It performs no authentication of its own, so callers must have established
// the right to act as this user before reaching it.
func (s *UserService) SessionForUserID(userID string) (*Session, error) {
	u, err := s.userRepo.GetUserByID(userID)
	if err != nil {
		return nil, fmt.Errorf("user.UserService.SessionForUserID: %w", err)
	}
	return s.sessionFor(u)
}

// sessionFor mints the web-session JWT and packages the /login payload.
func (s *UserService) sessionFor(u *db.User) (*Session, error) {
	token, err := auth.GenerateToken(u.ID, u.Username, s.jwtSecret, s.jwtTTL)
	if err != nil {
		return nil, err
	}
	return &Session{
		ID:       u.ID,
		Username: u.Username,
		Name:     u.Name,
		Email:    u.Email,
		Token:    token,
	}, nil
}

// Login authenticates a user and returns user information. addr is the
// client's address (auth.ClientAddr).
func (s *UserService) Login(req loginUserRequest, addr string) (*loginUserResponse, error) {
	user, err := s.checkPassword(req.Username, req.Password, addr)
	if err != nil {
		return nil, err
	}
	// Mint a session token — the credential for every protected web call.
	return s.sessionFor(user)
}

// checkPassword is the one password check, behind /login and the OAuth
// consent page. The username is trimmed, as sign-up trims it. It answers
// auth.ErrUnknownUser only when no account has the username; a lookup that
// fails is wrapped, for a 500. Tries are counted before bcrypt runs, per
// account and client address (addr) and per account alone: within
// auth.PasswordWindow, after auth.PasswordTries without a right password from
// one address it refuses that address with auth.ErrTooManyPasswords, and after
// auth.AccountPasswordTries from any addresses it refuses every address. So a
// stranger who knows a username shuts out only their own address. A right
// password clears both counts.
func (s *UserService) checkPassword(username, password, addr string) (*db.User, error) {
	user, err := s.userRepo.GetUserByUsername(strings.TrimSpace(username))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, auth.ErrUnknownUser
	}
	if err != nil {
		return nil, fmt.Errorf("user.UserService.checkPassword: %w", err)
	}
	// The account's count first: while it is shut, no address gets a count.
	if !s.accountFails.Take(user.ID) {
		return nil, auth.ErrTooManyPasswords
	}
	key := user.ID + " " + addr
	if !s.passwordFails.Take(key) {
		s.accountFails.Give(user.ID) // this try was not made
		return nil, auth.ErrTooManyPasswords
	}
	// Passwordless accounts (created through Clerk) can NEVER be entered here,
	// so the OAuth consent page is no way around Clerk either. bcrypt already
	// refuses an empty stored hash — CompareHashAndPassword returns
	// ErrHashTooShort before it looks at the candidate, so no password, empty
	// included, can match — but a stored hash is exactly the kind of invariant
	// that should not rest on a library's error path. Explicit guard, same
	// generic error as a wrong password (no account-type oracle).
	if !hasPassword(user) || auth.CheckPassword(user.Password, password) != nil {
		return nil, auth.ErrWrongPassword // its tries stay counted
	}
	s.passwordFails.Clear(key)
	s.accountFails.Clear(user.ID)
	return user, nil
}

// hasPassword reports whether the account has a usable password credential.
// Empty (or whitespace) means "no password login" — the Clerk-created shape.
func hasPassword(u *db.User) bool { return strings.TrimSpace(u.Password) != "" }

// VerifyPassword checks a username/password pair from the client address addr
// and returns the user's id + username on success. Backs the OAuth consent
// step (oauth.Authenticator) — no token is minted here; the OAuth service
// issues its own. Its errors are checkPassword's.
func (s *UserService) VerifyPassword(username, password, addr string) (userID, uname string, err error) {
	user, err := s.checkPassword(username, password, addr)
	if err != nil {
		return "", "", err
	}
	return user.ID, user.Username, nil
}

// GetUserByUsername retrieves a user by username
func (s *UserService) GetUserByUsername(username string) (*getUserResponse, error) {
	user, err := s.userRepo.GetUserByUsername(username)
	if err != nil {
		return nil, errors.New("user not found")
	}

	return &getUserResponse{
		ID:       user.ID,
		Username: user.Username,
		Name:     user.Name,
	}, nil
}

func (s *UserService) GetUserIDByUsername(username string) (string, error) {
	user, err := s.userRepo.GetUserByUsername(username)
	if err != nil {
		return "", errors.New("user not found")
	}
	return user.ID, nil
}

// GetMe returns the authenticated user's own profile + settings. It answers
// "user not found" only when no account has the id; a lookup that fails is
// wrapped, for a 500.
func (s *UserService) GetMe(userID string) (*meResponse, error) {
	user, err := s.userRepo.GetUserByID(userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("user not found")
	}
	if err != nil {
		return nil, fmt.Errorf("user.UserService.GetMe: %w", err)
	}
	return toMeResponse(user), nil
}

// UpdateMe overwrites the fields present in the request (nil = keep). A
// name must pass the name rule (CleanName), and is stored cleaned. A
// non-empty timezone must be a valid IANA zone — validated with LoadLocation
// (tzdata is embedded via cmd/server/main.go) so a bad zone can never reach
// the future time-of-day policy evaluation. "Local" is refused too: Go reads
// it as the server's own zone, not an IANA name. Empty string resets to UTC.
func (s *UserService) UpdateMe(userID string, req updateMeRequest) (*meResponse, error) {
	if req.Name != nil {
		name := CleanName(*req.Name)
		if name == "" {
			return nil, ErrNameShape
		}
		req.Name = &name
	}
	if req.Timezone != nil {
		tz := strings.TrimSpace(*req.Timezone)
		if tz == "" {
			tz = "UTC"
		} else if _, err := time.LoadLocation(tz); err != nil || tz == "Local" {
			return nil, errors.New("unknown timezone (want an IANA name like Asia/Kolkata)")
		}
		req.Timezone = &tz
	}
	if err := s.userRepo.UpdateProfile(userID, req.Name, req.Timezone); err != nil {
		return nil, err
	}
	return s.GetMe(userID)
}

func toMeResponse(u *db.User) *meResponse {
	return &meResponse{
		ID:       u.ID,
		Username: u.Username,
		Name:     u.Name,
		Email:    u.Email,
		Timezone: u.Timezone,
	}
}
