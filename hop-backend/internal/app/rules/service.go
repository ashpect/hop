// Package rules serves an owner's rules: the list, one rule and revoke, the
// code that checks a preset and writes its sentences, and the rule
// conversation, the only way a rule is created: the owner types it, a graph
// with a Claude node fills the preset, the combiner shows the card, and
// Accept saves it.
package rules

import (
	"errors"
	"fmt"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/repository"
)

// ErrRuleNotFound is the one answer for an unknown id and for someone else's
// rule, so nobody can probe whether a rule exists. It carries the HTTP text.
var ErrRuleNotFound = errors.New("rule not found")

// Service reads and revokes the caller's own rules. Every method takes the
// owner's id from the login token.
type Service struct {
	rules repository.RuleRepository
}

func NewService(rules repository.RuleRepository) *Service {
	return &Service{rules: rules}
}

// List returns the owner's rules, newest first, active and revoked.
func (s *Service) List(ownerID string) ([]*repository.RuleWithNames, error) {
	list, err := s.rules.List(ownerID)
	if err != nil {
		return nil, fmt.Errorf("rules.Service.List: %w", err)
	}
	if list == nil {
		list = []*repository.RuleWithNames{}
	}
	return list, nil
}

// Get returns one of the owner's rules.
func (s *Service) Get(ownerID string, id int64) (*repository.RuleWithNames, error) {
	rule, err := s.rules.Get(id, ownerID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrRuleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("rules.Service.Get: %w", err)
	}
	return rule, nil
}

// Revoke revokes one of the owner's rules, and the grants it made with it,
// and returns Hop's sentence about what it will answer from now on about that
// person and resource: an older rule may answer again (01-policy-addition.md,
// "After Accept"). A rule the owner already revoked answers the same and
// changes nothing.
func (s *Service) Revoke(ownerID string, id int64) (string, error) {
	if _, err := s.rules.Revoke(id, ownerID); err != nil {
		return "", fmt.Errorf("rules.Service.Revoke: %w", err)
	}
	// Read after the revoke. An id that is not among the owner's rules is
	// unknown or someone else's, and the revoke changed nothing.
	list, err := s.rules.List(ownerID)
	if err != nil {
		return "", fmt.Errorf("rules.Service.Revoke: %w", err)
	}
	for _, r := range list {
		if r.ID == id {
			return Done(list, []*repository.RuleWithNames{r}, time.Now()), nil
		}
	}
	return "", ErrRuleNotFound
}
