package clerkauth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/conscience-ai/netlayer/internal/app/user"
)

// Accounts is the slice of the user service this package needs — declared as
// an interface so clerkauth depends on the account BEHAVIOUR, not on the
// concrete service, and so the tests can drive it without a DB.
//
// Both methods are the shared account paths: CreateClerkUser runs the same
// provisioning (default resources) that classic
// registration runs, and both return the same Session /login returns.
type Accounts interface {
	SessionForClerkID(clerkUserID string) (*user.Session, bool, error)
	CreateClerkUser(clerkUserID, email, username, name string) (*user.Session, error)
}

// Service turns a verified Clerk token into a hop session, minting the
// pick-a-username ticket when no account is linked yet.
type Service struct {
	verifier  *Verifier
	accounts  Accounts
	jwtSecret string // signs the signup ticket (same key as web sessions)
}

func NewService(verifier *Verifier, accounts Accounts, jwtSecret string) *Service {
	return &Service{verifier: verifier, accounts: accounts, jwtSecret: jwtSecret}
}

// Enabled reports whether Clerk sign-in is configured (CLERK_ISSUER set).
func (s *Service) Enabled() bool { return s.verifier != nil && s.verifier.Enabled() }

// ExchangeResult is one of two things: a session (the account exists) or a
// signup ticket (it does not). Never both.
type ExchangeResult struct {
	Session     *user.Session
	SignupToken string
}

// Exchange verifies a Clerk token and either signs the caller in or returns a
// ticket for the username step.
func (s *Service) Exchange(ctx context.Context, clerkToken string) (*ExchangeResult, error) {
	if !s.Enabled() {
		return nil, ErrNotConfigured
	}
	id, err := s.verifier.Verify(ctx, clerkToken)
	if err != nil {
		return nil, err
	}

	session, found, err := s.accounts.SessionForClerkID(id.Subject)
	if err != nil {
		return nil, fmt.Errorf("clerkauth.Service.Exchange: %w", err)
	}
	if found {
		return &ExchangeResult{Session: session}, nil
	}

	ticket, err := mintSignupToken(s.jwtSecret, id)
	if err != nil {
		return nil, fmt.Errorf("clerkauth.Service.Exchange: %w", err)
	}
	return &ExchangeResult{SignupToken: ticket}, nil
}

// Complete spends a signup ticket: it creates the account under the chosen
// username and returns a session. The Clerk subject and email come from the
// TICKET, never from the request body — the client only picks a name.
func (s *Service) Complete(ctx context.Context, signupToken, username, name string) (*user.Session, error) {
	if !s.Enabled() {
		return nil, ErrNotConfigured
	}
	id, err := parseSignupToken(s.jwtSecret, signupToken)
	if err != nil {
		return nil, err
	}
	session, err := s.accounts.CreateClerkUser(id.Subject, id.Email, username, strings.TrimSpace(name))
	if err != nil {
		// Sentinels pass through for the handler's status mapping; anything
		// else is a server fault.
		if errors.Is(err, user.ErrUsernameShape) || errors.Is(err, user.ErrUsernameReserved) ||
			errors.Is(err, user.ErrUsernameTaken) || errors.Is(err, user.ErrClerkAccountExists) ||
			errors.Is(err, user.ErrEmailTaken) || errors.Is(err, user.ErrNoClerkSubject) {
			return nil, err
		}
		return nil, fmt.Errorf("clerkauth.Service.Complete: %w", err)
	}
	return session, nil
}
