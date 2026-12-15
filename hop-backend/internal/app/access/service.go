// Package access implements the deterministic access-granting flow:
// request → pending approval on the owner's dashboard → approve/reject →
// grant (with TTL) → CheckAccess passes. No LLM sits anywhere in this path.
package access

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/repository"
	"github.com/conscience-ai/netlayer/internal/app/types"
)

// DefaultGrantTTL is applied when the approver doesn't pick a duration —
// product decision: grants are short-lived by default (1 hour).
const DefaultGrantTTL = time.Hour

// TTLForever is the sentinel callers pass as ttl_hours for a non-expiring
// grant (expires_at NULL).
const TTLForever = -1

// maxGrantEnd is 2038-01-19 03:14:07 UTC, the last second expires_at (a
// TIMESTAMP) holds, as for a rule's end. ttlTooLong is the 400 for a
// ttl_hours that would end the grant after it.
const (
	maxGrantEnd = 2147483647
	ttlTooLong  = "ttl_hours is too long: a grant must end by 2038-01-19, or use -1 for forever"
)

// hopFeedLimit caps how many hops the dashboard feed returns (newest first) —
// a poll-sized page, not the full history.
const hopFeedLimit = 100

type AccessService struct {
	userRepo     repository.UserRepository
	resourceRepo repository.ResourceRepository
	grantRepo    repository.AccessGrantRepository
	requestRepo  repository.AccessRequestRepository
	hopRepo      repository.HopRepository
}

func NewAccessService(
	userRepo repository.UserRepository,
	resourceRepo repository.ResourceRepository,
	grantRepo repository.AccessGrantRepository,
	requestRepo repository.AccessRequestRepository,
	hopRepo repository.HopRepository,
) *AccessService {
	return &AccessService{
		userRepo:     userRepo,
		resourceRepo: resourceRepo,
		grantRepo:    grantRepo,
		requestRepo:  requestRepo,
		hopRepo:      hopRepo,
	}
}

// missing answers a failed lookup: the sentence, which the handler answers
// with 404, when nothing matched, and the error wrapped, for a 500 without
// its text, when the lookup itself failed (the database is down).
func missing(err error, sentence string) error {
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, repository.ErrNotFound) {
		return errors.New(sentence)
	}
	return fmt.Errorf("access.AccessService: lookup: %w", err)
}

// resolveTriple turns (receiver username, type name, verb name) into the
// concrete (receiver, resource, permission) rows, with human-readable errors
// for each way the triple can fail to resolve. Once the receiver is found it
// is returned with the error too.
func (s *AccessService) resolveTriple(receiverUsername, resourceType, permission string) (*db.User, *db.Resource, *db.ResourcePermission, error) {
	receiver, err := s.userRepo.GetUserByUsername(receiverUsername)
	if err != nil {
		return nil, nil, nil, missing(err, "receiver not found")
	}
	rt, err := s.resourceRepo.GetResourceTypeInCatalog(receiver.ID, resourceType)
	if err != nil {
		return receiver, nil, nil, missing(err, "unknown resource type")
	}
	res, err := s.resourceRepo.GetResourceByOwnerAndType(receiver.ID, rt.ID)
	if err != nil {
		return receiver, nil, nil, missing(err, "receiver has no such resource")
	}
	perm, err := s.resourceRepo.GetPermissionByTypeAndName(rt.ID, permission)
	if err != nil {
		return receiver, nil, nil, missing(err, "unknown permission for this resource type")
	}
	return receiver, res, perm, nil
}

// ListPendingForOwner is the receiver's dashboard approval queue.
func (s *AccessService) ListPendingForOwner(username string) ([]*repository.RequestWithNames, error) {
	owner, err := s.userRepo.GetUserByUsername(username)
	if err != nil {
		return nil, missing(err, "user not found")
	}
	return s.requestRepo.ListPendingForOwner(owner.ID)
}

// Decide approves or rejects a pending request, the owner's answer on the
// dashboard or on the notification. Only the resource owner may decide.
// Approval = grant upsert (TTL default 1h, ttlHours -1 = forever, made by the
// owner) + the request flips to approved, and nothing runs: the sender sends
// again. Rejection flips the request and, in the same transaction, refuses
// the requests still waiting on it, so the sender hears "Denied by the
// owner.".
func (s *AccessService) Decide(requestID, approverUsername, decision string, ttlHours *int) (*decideResponse, error) {
	if decision != "approve" && decision != "reject" {
		return nil, errors.New("decision must be approve or reject")
	}
	approver, err := s.userRepo.GetUserByUsername(approverUsername)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("approver not found")
	}
	if err != nil {
		return nil, fmt.Errorf("access.AccessService.Decide: approver: %w", err)
	}
	req, err := s.requestRepo.GetByID(requestID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, errors.New("request not found")
		}
		return nil, err
	}
	if req.Status != db.AccessRequestStatusPending {
		return nil, errors.New("request already decided")
	}
	res, err := s.resourceRepo.GetResourceByID(req.ResourceID)
	if err != nil {
		return nil, err
	}
	if res.OwnerID != approver.ID {
		return nil, errors.New("only the resource owner can decide this request")
	}

	if decision == "reject" {
		if err := s.requestRepo.Reject(req, approver.ID); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return nil, errors.New("request already decided")
			}
			return nil, err
		}
		slog.Info("access request rejected", "request_id", req.ID, "by", approver.Username)
		return &decideResponse{RequestID: req.ID, Status: "rejected"}, nil
	}

	ttl := DefaultGrantTTL
	if ttlHours != nil {
		if *ttlHours == TTLForever {
			ttl = 0 // forever — expires_at stays NULL
		} else if *ttlHours > 0 {
			// Checked before the multiply, which a huge number would wrap
			// round to the past, or to 0, which is forever.
			if int64(*ttlHours) > (maxGrantEnd-time.Now().Unix())/3600 {
				return nil, errors.New(ttlTooLong)
			}
			ttl = time.Duration(*ttlHours) * time.Hour
		} else {
			return nil, errors.New("ttl_hours must be positive or -1 for forever")
		}
	}
	// expires_at itself is computed DB-side from NOW() (see grantRepo.Upsert);
	// this Go-side copy is informational, for the response only.
	var expiresAt *time.Time
	if ttl > 0 {
		t := time.Now().UTC().Add(ttl)
		expiresAt = &t
	}

	// One transaction, so an ask a reject or a connection remove rejected
	// after the read above makes no grant.
	if err := s.requestRepo.Approve(req, approver.ID, int64(ttl.Seconds())); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, errors.New("request already decided")
		}
		return nil, err
	}
	slog.Info("access request approved", "request_id", req.ID, "by", approver.Username)
	return &decideResponse{RequestID: req.ID, Status: "approved", ExpiresAt: expiresAt}, nil
}

// CheckAccess answers the deterministic question directly: may requester
// perform (resource type, permission) on receiver's resource right now?
func (s *AccessService) CheckAccess(requesterUsername, receiverUsername, resourceType, permission string) (*checkAccessResponse, error) {
	requester, err := s.userRepo.GetUserByUsername(requesterUsername)
	if err != nil {
		return nil, missing(err, "requester not found")
	}
	receiver, res, perm, err := s.resolveTriple(receiverUsername, resourceType, permission)
	if err != nil {
		// Only the owner learns what is in their catalog: to anyone else, a
		// type or verb the owner does not have reads like one they hold no
		// grant on. A lookup that failed is still a 500.
		if receiver != nil && receiver.ID != requester.ID && serviceErrorStatus(err) != 0 {
			return &checkAccessResponse{Allowed: false, Reason: "no live grant"}, nil
		}
		return nil, err
	}
	if requester.ID == receiver.ID {
		return &checkAccessResponse{Allowed: true, Reason: "owner"}, nil
	}
	allowed, err := s.grantRepo.CheckAccess(requester.ID, res.ID, perm.ID)
	if err != nil {
		return nil, err
	}
	reason := "no live grant"
	if allowed {
		reason = "grant"
	}
	return &checkAccessResponse{Allowed: allowed, Reason: reason}, nil
}

// ListGrantsForOwner is the dashboard slider state ("who can do what on my
// stuff").
func (s *AccessService) ListGrantsForOwner(username string) ([]*repository.GrantWithNames, error) {
	owner, err := s.userRepo.GetUserByUsername(username)
	if err != nil {
		return nil, missing(err, "user not found")
	}
	return s.grantRepo.ListForOwner(owner.ID)
}

// RevokeGrant removes a grant the owner previously issued — the dashboard
// "revoke" button. The owner is the actor; the resource is resolved via
// owner+type, so only grants on the owner's *own* resources are reachable (a
// caller cannot revoke grants on someone else's resource). Idempotent: a
// delete that matches no row is still success (the grant was already gone /
// expired).
func (s *AccessService) RevokeGrant(ownerUsername, granteeUsername, resourceType, permission string) error {
	_, res, perm, err := s.resolveTriple(ownerUsername, resourceType, permission)
	if err != nil {
		return err
	}
	grantee, err := s.userRepo.GetUserByUsername(granteeUsername)
	if err != nil {
		return missing(err, "grantee not found")
	}
	return s.grantRepo.Revoke(grantee.ID, res.ID, perm.ID)
}

// RevokeAllForGrantee removes every grant the owner has issued to one grantee
// across all of the owner's resources — the dashboard "revoke all" button. The
// owner is the actor; the repo scopes the delete to the owner's own resources,
// so a caller cannot revoke grants on someone else's stuff. Idempotent: a
// delete that matches no row is still success.
func (s *AccessService) RevokeAllForGrantee(ownerUsername, granteeUsername string) error {
	owner, err := s.userRepo.GetUserByUsername(ownerUsername)
	if err != nil {
		return missing(err, "user not found")
	}
	grantee, err := s.userRepo.GetUserByUsername(granteeUsername)
	if err != nil {
		return missing(err, "grantee not found")
	}
	return s.grantRepo.RevokeAllForGrantee(owner.ID, grantee.ID)
}

// GetCatalog returns a user's resource catalog (builtins + their custom
// types, each with verbs) — the same shape the parser classifies against,
// for the dashboard's "My Resources" view. The user is whoever is asking
// about their own resources.
func (s *AccessService) GetCatalog(username string) (types.Catalog, error) {
	user, err := s.userRepo.GetUserByUsername(username)
	if err != nil {
		return nil, missing(err, "user not found")
	}
	return s.resourceRepo.GetCatalogForUser(user.ID)
}

// hopMessageSnippet caps the message/response text the feed serializes so a
// long delegated instruction or a 64 KB daemon reply doesn't bloat the poll
// payload — the panel only shows a one-line preview.
const hopMessageSnippet = 200

// ListHopsForUser is the dashboard "My Hops" feed: every hop the user sent or
// received, newest first, capped at hopFeedLimit. Direction is derived per row
// relative to the caller (sent when from_user_id == me), and message/response
// text are truncated to snippets here so the read-model stays a thin DB join.
func (s *AccessService) ListHopsForUser(username string) ([]hopView, error) {
	user, err := s.userRepo.GetUserByUsername(username)
	if err != nil {
		return nil, missing(err, "user not found")
	}
	items, err := s.hopRepo.ListFeedForUser(user.ID, hopFeedLimit)
	if err != nil {
		return nil, err
	}
	views := make([]hopView, 0, len(items))
	for _, it := range items {
		v := hopView{
			ID:              it.ID,
			Status:          it.Status,
			StatusReason:    it.StatusReason,
			ResourceType:    it.ResourceType,
			Action:          it.Action,
			Message:         snippet(it.Message),
			ResponseText:    snippetNullable(it.ResponseText),
			ResponseHasText: it.ResponseHasText,
			CreatedAt:       it.CreatedAt,
			Approved:        it.DecisionBasis != nil && *it.DecisionBasis == "owner-approve",
		}
		// Direction + counterparty are relative to the caller. A sent hop's
		// counterparty is the receiver (a resolved username, else the raw
		// to_handle the parser extracted); a received hop's is the sender.
		if it.FromUserID == user.ID {
			v.Direction = "sent"
			if it.ToUsername != nil {
				v.Counterparty = *it.ToUsername
			} else {
				v.Counterparty = it.ToHandle
			}
		} else {
			v.Direction = "received"
			v.Counterparty = it.FromUsername
			if it.Status == string(db.HopStatusDenied) && it.DecisionBasis != nil {
				v.RuleID, v.DeniedBy = deniedBy(*it.DecisionBasis)
			}
		}
		views = append(views, v)
	}
	return views, nil
}

// deniedBy reads who refused a received hop from its basis, for the owner's
// log: a rule (with its id, for the link) or the owner's reject. Anything else
// (the injection screen, a removed connection) is neither.
func deniedBy(basis string) (*int64, *string) {
	if n, ok := strings.CutPrefix(basis, "rule:"); ok {
		if id, err := strconv.ParseInt(n, 10, 64); err == nil {
			by := "rule"
			return &id, &by
		}
	}
	if basis == "owner-reject" {
		by := "owner"
		return nil, &by
	}
	return nil, nil
}

// snippet truncates a string to hopMessageSnippet runes, appending an ellipsis
// when it cut anything. Rune-aware so multibyte text isn't sliced mid-character.
func snippet(s string) string {
	r := []rune(s)
	if len(r) <= hopMessageSnippet {
		return s
	}
	return string(r[:hopMessageSnippet]) + "…"
}

func snippetNullable(s *string) *string {
	if s == nil {
		return nil
	}
	out := snippet(*s)
	return &out
}
