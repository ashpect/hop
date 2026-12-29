package connection

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/auth"
	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// askTries asks to connect from one person to another within askWindow shut
// that person for a whole askWindow, so a declined one cannot keep asking.
const (
	askTries  = 3
	askWindow = 24 * time.Hour
)

// The service's errors carry the exact HTTP error texts.
var (
	ErrUserNotFound = errors.New("user not found")
	ErrYourself     = errors.New("you cannot connect with yourself")
	ErrNoRequest    = errors.New("connection request not found")
	ErrNotConnected = errors.New("connection not found")
	ErrTooManyAsks  = errors.New("You have asked this person to connect too many times. Try again in 24 hours.")
)

// Service is the connections flow. Every method takes the caller's id from
// the login token and names the other person by username, so the pair it
// acts on always contains the caller.
type Service struct {
	users  repository.UserRepository
	conns  repository.ConnectionRepository
	grants repository.GrantRepository
	asks   *auth.Attempts // new asks, by "<asker's id> <other's id>"
}

func NewService(users repository.UserRepository, conns repository.ConnectionRepository, grants repository.GrantRepository) *Service {
	return &Service{users: users, conns: conns, grants: grants, asks: auth.NewAttempts(askTries, askWindow)}
}

// RevokeEverything ends the named person's access to the caller's
// resources: every live grant, and every active allow rule about them.
func (s *Service) RevokeEverything(callerID, username string) (grants, rules int64, err error) {
	u, err := s.other(username)
	if err != nil {
		return 0, 0, err
	}
	grants, rules, err = s.grants.RevokeEverything(callerID, u.ID)
	if err != nil {
		return 0, 0, fmt.Errorf("connection.Service.RevokeEverything: %w", err)
	}
	return grants, rules, nil
}

func (s *Service) other(username string) (*db.User, error) {
	u, err := s.users.GetUserByUsername(strings.TrimSpace(username))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("connection.Service.other: %w", err)
	}
	return u, nil
}

// stateOf reads a row from the caller's side.
func stateOf(status db.ConnectionStatus, requestedBy, callerID string) string {
	switch {
	case status == db.ConnectionStatusAccepted:
		return StateConnected
	case requestedBy == callerID:
		return StateSent
	}
	return StateReceived
}

func (s *Service) state(callerID, otherID string) (string, error) {
	if callerID == otherID {
		return StateSelf, nil
	}
	c, err := s.conns.Get(callerID, otherID)
	if errors.Is(err, repository.ErrNotFound) {
		return StateNone, nil
	}
	if err != nil {
		return "", err
	}
	return stateOf(c.Status, c.RequestedBy, callerID), nil
}

// Lookup is the user search: username, name and the connection state.
func (s *Service) Lookup(callerID, username string) (*Person, error) {
	u, err := s.other(username)
	if err != nil {
		return nil, err
	}
	st, err := s.state(callerID, u.ID)
	if err != nil {
		return nil, fmt.Errorf("connection.Service.Lookup: %w", err)
	}
	return &Person{Username: u.Username, Name: u.Name, State: st}, nil
}

func (s *Service) List(callerID string) ([]Row, error) {
	rows, err := s.conns.List(callerID)
	if err != nil {
		return nil, fmt.Errorf("connection.Service.List: %w", err)
	}
	out := []Row{}
	for _, c := range rows {
		out = append(out, Row{Username: c.Username, Name: c.Name,
			State: stateOf(c.Status, c.RequestedBy, callerID), CreatedAt: c.CreatedAt, AcceptedAt: c.AcceptedAt,
			LastAskedAt: c.LastAskedAt})
	}
	return out, nil
}

// Request asks to connect, and answers with the state read back: sent, or
// connected when the other person had already asked the caller. Past askTries
// new asks to one person it is ErrTooManyAsks.
func (s *Service) Request(callerID, username string) (*Person, error) {
	u, err := s.other(username)
	if err != nil {
		return nil, err
	}
	if u.ID == callerID {
		return nil, ErrYourself
	}
	st, err := s.state(callerID, u.ID)
	if err != nil {
		return nil, fmt.Errorf("connection.Service.Request: %w", err)
	}
	// Only a new ask counts: a repeat of a waiting one changes nothing, and answering theirs connects.
	if st == StateNone && !s.asks.Take(callerID+" "+u.ID) {
		return nil, ErrTooManyAsks
	}
	if err := s.conns.Request(callerID, u.ID); err != nil {
		return nil, fmt.Errorf("connection.Service.Request: %w", err)
	}
	st, err = s.state(callerID, u.ID)
	if err != nil {
		return nil, fmt.Errorf("connection.Service.Request: %w", err)
	}
	return &Person{Username: u.Username, Name: u.Name, State: st}, nil
}

// act runs one of accept, decline or remove on the caller's pair with the
// named person, mapping "no such row" onto notFound.
func (s *Service) act(callerID, username, after string, notFound error,
	do func(callerID, otherID string) error) (*Person, error) {
	u, err := s.other(username)
	if err != nil {
		return nil, err
	}
	if err := do(callerID, u.ID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, notFound
		}
		return nil, fmt.Errorf("connection.Service.act: %w", err)
	}
	return &Person{Username: u.Username, Name: u.Name, State: after}, nil
}

// Accept accepts the ask the named person sent the caller.
func (s *Service) Accept(callerID, username string) (*Person, error) {
	return s.act(callerID, username, StateConnected, ErrNoRequest, s.conns.Accept)
}

// Decline declines an ask the named person sent, or cancels the caller's own.
func (s *Service) Decline(callerID, username string) (*Person, error) {
	return s.act(callerID, username, StateNone, ErrNoRequest, s.conns.Decline)
}

// Remove ends a connection (decision 28): each one's rules about the other
// are revoked, the grants each holds on the other's resources end, the
// requests between them that have not run are denied, and a result that was
// not handed over never is, in both directions.
func (s *Service) Remove(callerID, username string) (*Person, error) {
	return s.act(callerID, username, StateNone, ErrNotConnected, s.conns.Remove)
}
