package user

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// Google sign in's outcomes that are not a server fault (internal/app/google
// gives each its status and sentence).
var (
	ErrUsernameTaken = errors.New("that username is already taken")
	// ErrGoogleAccountExists: another account has this Google account.
	ErrGoogleAccountExists = errors.New("this Google account has a hop account already")
	ErrEmailTaken          = errors.New("this email is already registered")
	// ErrCannotLink: the account of the email has a Google account or no
	// password, or got one meanwhile.
	ErrCannotLink = errors.New("this account cannot be linked to this Google account")
)

// errMaxOpen is the 400 of PUT /me on a number of open requests out of range.
var errMaxOpen = errors.New("Requests at once must be a whole number from 1 to 300.")

// Sign-up sentinels: 400s whose text the web app shows as it is.
var (
	ErrPasswordTooShort = errors.New("password must be at least 8 characters")
	// bcrypt reads at most 72 bytes of a password and refuses a longer one.
	ErrPasswordTooLong = errors.New("password must be at most 72 bytes (72 plain letters, fewer with accents or emoji)")
	ErrPasswordEasy    = errors.New("password must not be your username or a common password")
	ErrEmailTooLong    = errors.New("email must be at most 255 characters")
	ErrEmailShape      = errors.New("email must be an address like name@example.com")
)

// commonPasswords are the first guesses against any account, in lower case:
// only those the length rule lets through.
// ponytail: a short list stops the first guesses, not a long word list.
var commonPasswords = map[string]bool{
	"password": true, "password1": true, "password12": true, "password123": true, "passw0rd": true, "p@ssw0rd": true, "p@ssword": true,
	"12345678": true, "123456789": true, "1234567890": true, "87654321": true, "987654321": true, "0123456789": true, "123123123": true,
	"11111111": true, "00000000": true, "88888888": true, "12341234": true, "11223344": true,
	"qwertyui": true, "qwertyuiop": true, "qwerty12": true, "qwerty123": true, "qwerty1234": true, "asdfghjkl": true, "asdfasdf": true,
	"1q2w3e4r": true, "1q2w3e4r5t": true, "1qaz2wsx": true, "q1w2e3r4": true, "zaq12wsx": true,
	"abcd1234": true, "abc12345": true, "abcdefgh": true, "a1b2c3d4": true, "aa123456": true,
	"iloveyou": true, "sunshine": true, "princess": true, "football": true, "baseball": true, "superman": true, "starwars": true,
	"trustno1": true, "whatever": true, "computer": true, "internet": true, "welcome1": true, "welcome123": true,
	"letmein1": true, "changeme": true, "admin123": true, "administrator": true,
}

// UserService handles user-related business logic. jwtSecret/jwtTTL are used
// to mint a session token on successful login.
type UserService struct {
	userRepo  repository.UserRepository
	jwtSecret string
	jwtTTL    time.Duration
	maxOpen   int // the server's number of open requests, for a user with none of their own
	// passwordFails counts password tries per account and client address, and
	// accountFails per account alone, from the addresses not in signedIn, for
	// /login and the link of a Google account alike (checkPassword).
	passwordFails *auth.Attempts
	accountFails  *auth.Attempts
	signedIn      sync.Map // "<user id> <address>" of each right password
}

// NewUserService creates a new user service
// A new account has no resources until a device registers some.
func NewUserService(userRepo repository.UserRepository, jwtSecret string, jwtTTL time.Duration, maxOpen int) *UserService {
	return &UserService{
		userRepo:      userRepo,
		jwtSecret:     jwtSecret,
		jwtTTL:        jwtTTL,
		maxOpen:       maxOpen,
		passwordFails: auth.NewAttempts(auth.PasswordTries, auth.PasswordWindow),
		accountFails:  auth.NewAttempts(auth.AccountPasswordTries, auth.PasswordWindow),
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
	if strings.EqualFold(req.Password, username) || commonPasswords[strings.ToLower(req.Password)] {
		return nil, ErrPasswordEasy
	}
	email := strings.TrimSpace(req.Email)
	if utf8.RuneCountInString(email) > 255 { // the column's width
		return nil, ErrEmailTooLong
	}
	// ParseAddress also takes "Maya <maya@example.com>" and comments; only the
	// bare address comes back equal.
	if a, err := mail.ParseAddress(email); email != "" && (err != nil || a.Address != email) {
		return nil, ErrEmailShape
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
		Email:     email,
		Password:  hashedPassword,
		CreatedAt: time.Now().UTC(),
	}

	// Save user to database
	createdUser, err := s.userRepo.AddUser(&user)
	if err != nil {
		return nil, err
	}

	// Return response without password
	return &createUserResponse{
		ID:       createdUser.ID,
		Username: createdUser.Username,
		Name:     createdUser.Name,
		Email:    createdUser.Email,
	}, nil
}

// SessionForGoogleSub mints a session for the account linked to a Google
// account. ok=false means none is: not an error.
func (s *UserService) SessionForGoogleSub(sub string) (session *Session, ok bool, err error) {
	u, err := s.userRepo.GetUserByGoogleSub(sub)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("user.UserService.SessionForGoogleSub: %w", err)
	}
	sess, err := s.sessionFor(u)
	if err != nil {
		return nil, false, err
	}
	return sess, true, nil
}

// AccountForEmail is the account whose email is email, case ignored, or
// repository.ErrNotFound. The database's collation ignores accents too, so a
// match counts only when strings.EqualFold agrees.
func (s *UserService) AccountForEmail(email string) (*db.User, error) {
	u, err := s.userRepo.GetUserByEmail(email)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(u.Email, email) {
		return nil, repository.ErrNotFound
	}
	return u, nil
}

// LinkGoogle checks the password of the account username exactly as /login
// does, with the same counts, then links the Google account sub to it and
// mints its session. ErrCannotLink when the account has a Google account
// already, by now.
func (s *UserService) LinkGoogle(username, password, addr, sub string) (*Session, error) {
	u, err := s.checkPassword(username, password, addr)
	if errors.Is(err, auth.ErrUnknownUser) || errors.Is(err, auth.ErrGoogleOnly) {
		return nil, ErrCannotLink // it changed since the email lookup
	}
	if err != nil {
		return nil, err
	}
	linked, err := s.userRepo.LinkGoogleSub(u.ID, sub)
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return nil, ErrCannotLink // another account took this Google account meanwhile
	}
	if err != nil {
		return nil, fmt.Errorf("user.UserService.LinkGoogle: %w", err)
	}
	if !linked {
		return nil, ErrCannotLink
	}
	return s.sessionFor(u)
}

// CreateGoogleUser makes the account of a Google account, with no password,
// and mints its session. The username is checked as sign up checks it; the
// email is Google's as Google gives it; a name that breaks the name rule is
// left empty, and the screens show the username.
func (s *UserService) CreateGoogleUser(sub, email, rawUsername, name string) (*Session, error) {
	if sub == "" {
		return nil, errors.New("user.UserService.CreateGoogleUser: no Google account")
	}
	username, err := ValidateUsername(rawUsername)
	if err != nil {
		return nil, err
	}
	if _, err := s.userRepo.GetUserByUsername(username); err == nil {
		return nil, ErrUsernameTaken
	}
	if _, err := s.userRepo.GetUserByGoogleSub(sub); err == nil {
		return nil, ErrGoogleAccountExists
	} else if !errors.Is(err, repository.ErrNotFound) {
		return nil, fmt.Errorf("user.UserService.CreateGoogleUser: %w", err)
	}
	created, err := s.userRepo.AddUser(&db.User{
		ID:        uuid.New().String(),
		Username:  username,
		Name:      CleanName(name),
		Email:     email,
		Password:  "", // no password: it signs in only with Google
		GoogleSub: sub,
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		// Two at once both pass the checks above; the unique keys decide. Two
		// swaps of one Google sign in clash on the email's key first, so the
		// Google account is looked up again. Else the 1062 message ends with
		// the key's name, which is what is read: the value before it is the
		// person's own text.
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			if _, err := s.userRepo.GetUserByGoogleSub(sub); err == nil {
				return nil, ErrGoogleAccountExists
			}
			switch {
			case strings.HasSuffix(mysqlErr.Message, "google_sub'"):
				return nil, ErrGoogleAccountExists
			case strings.HasSuffix(mysqlErr.Message, "email'"):
				return nil, ErrEmailTaken
			}
			return nil, ErrUsernameTaken
		}
		return nil, fmt.Errorf("user.UserService.CreateGoogleUser: %w", err)
	}
	return s.sessionFor(created)
}

// SuggestUsername is the username offered to a person who signs up with
// Google: the email before "@", cut at the first "+", lower-cased, each "."
// a "-", every other character outside a-z, 0-9, "_" and "-" dropped, and
// what comes before the first letter, cut to 32. That, then that cut to 31
// with 2, 3, ... 9 after it: the first that ValidateUsername takes and no
// account has. "" when none is.
func (s *UserService) SuggestUsername(email string) (string, error) {
	local, _, _ := strings.Cut(email, "@")
	local, _, _ = strings.Cut(local, "+")
	var b strings.Builder
	for _, r := range strings.ToLower(local) {
		switch {
		case r == '.':
			b.WriteByte('-')
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		}
	}
	base := b.String()
	first := strings.IndexFunc(base, func(r rune) bool { return r >= 'a' && r <= 'z' })
	if first < 0 {
		return "", nil
	}
	base = base[first:]
	base = base[:min(len(base), 32)]
	for n := 1; n <= 9; n++ {
		try := base
		if n > 1 {
			try = base[:min(len(base), 31)] + strconv.Itoa(n)
		}
		if _, err := ValidateUsername(try); err != nil {
			continue
		}
		_, err := s.userRepo.GetUserByUsername(try)
		if errors.Is(err, sql.ErrNoRows) {
			return try, nil
		}
		if err != nil {
			return "", fmt.Errorf("user.UserService.SuggestUsername: %w", err)
		}
	}
	return "", nil
}

// AddDeviceSession is the /login payload with a token that adds one device to a
// known account and opens nothing else: the last step of a device sign in that
// a signed-in browser has ALREADY approved. It performs no authentication of
// its own, so callers must have established the right to act as this user
// before reaching it.
func (s *UserService) AddDeviceSession(userID string) (*Session, error) {
	u, err := s.userRepo.GetUserByID(userID)
	if err != nil {
		return nil, fmt.Errorf("user.UserService.AddDeviceSession: %w", err)
	}
	token, err := auth.GenerateAddDeviceToken(u.ID, u.Username, s.jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("user.UserService.AddDeviceSession: %w", err)
	}
	return session(u, token), nil
}

// sessionFor mints the web-session JWT and packages the /login payload.
func (s *UserService) sessionFor(u *db.User) (*Session, error) {
	token, err := auth.GenerateToken(u.ID, u.Username, s.jwtSecret, s.jwtTTL)
	if err != nil {
		return nil, err
	}
	return session(u, token), nil
}

func session(u *db.User, token string) *Session {
	return &Session{
		ID:       u.ID,
		Username: u.Username,
		Name:     u.Name,
		Email:    u.Email,
		Token:    token,
	}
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

// checkPassword is the one password check, behind /login and the link of a
// Google account. The username is trimmed, as sign-up trims it. It answers
// auth.ErrUnknownUser only when no account has the username, and
// auth.ErrGoogleOnly, counting nothing, for an account with no password; a
// lookup that fails is wrapped, for a 500. Tries are counted before bcrypt runs, per
// account and client address (addr) and per account alone: within
// auth.PasswordWindow, after auth.PasswordTries without a right password from
// one address it refuses that address with auth.ErrTooManyPasswords, and after
// auth.AccountPasswordTries from all the addresses that never signed in to the
// account it refuses every such address. An address that did sign in has only
// its own count, so strangers elsewhere cannot shut the owner out there. A
// right password clears its address's count, and the account's only from a new
// address: else each sign in of the owner would give strangers their guesses
// back.
// ponytail: signedIn is in memory, so a restart forgets it, and the owner at a
// new address is still shut out while strangers keep trying.
func (s *UserService) checkPassword(username, password, addr string) (*db.User, error) {
	user, err := s.userRepo.GetUserByUsername(strings.TrimSpace(username))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, auth.ErrUnknownUser
	}
	if err != nil {
		return nil, fmt.Errorf("user.UserService.checkPassword: %w", err)
	}
	// An account made with Google has no password, so no password can open it
	// and no try is counted. It says so plainly, on purpose: the owner asked
	// for the clear sentence over hiding what kind of account this is.
	if !HasPassword(user) {
		return nil, auth.ErrGoogleOnly
	}
	key := user.ID + " " + addr
	_, known := s.signedIn.Load(key)
	// The account's count first: while it is shut, no new address gets a count.
	if !known && !s.accountFails.Take(user.ID) {
		return nil, auth.ErrTooManyPasswords
	}
	if !s.passwordFails.Take(key) {
		if !known {
			s.accountFails.Give(user.ID) // this try was not made
		}
		return nil, auth.ErrTooManyPasswords
	}
	if auth.CheckPassword(user.Password, password) != nil {
		return nil, auth.ErrWrongPassword // its tries stay counted
	}
	s.passwordFails.Clear(key)
	if !known {
		s.accountFails.Clear(user.ID)
		s.signedIn.Store(key, true)
	}
	return user, nil
}

// HasPassword reports whether the account has a password. Empty (or white
// space) is an account made with Google, which signs in only with Google.
func HasPassword(u *db.User) bool { return strings.TrimSpace(u.Password) != "" }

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
	return s.toMeResponse(user), nil
}

// UpdateMe overwrites the fields present in the request (nil = keep). A
// name must pass the name rule (CleanName), and is stored cleaned. A
// non-empty timezone must be a valid IANA zone — validated with LoadLocation
// (tzdata is embedded via cmd/server/main.go) so a bad zone can never reach
// the future time-of-day policy evaluation. "Local" is refused too: Go reads
// it as the server's own zone, not an IANA name. Empty string resets to UTC.
// max_open is 1 to 300: the daily limit of requests is 300.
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
	if req.MaxOpen != nil && (*req.MaxOpen < 1 || *req.MaxOpen > 300) {
		return nil, errMaxOpen
	}
	if err := s.userRepo.UpdateProfile(userID, req.Name, req.Timezone, req.MaxOpen); err != nil {
		return nil, err
	}
	return s.GetMe(userID)
}

func (s *UserService) toMeResponse(u *db.User) *meResponse {
	return &meResponse{
		ID:       u.ID,
		Username: u.Username,
		Name:     u.Name,
		Email:    u.Email,
		Timezone: u.Timezone,
		MaxOpen:  cmp.Or(u.MaxOpen, s.maxOpen),
	}
}
