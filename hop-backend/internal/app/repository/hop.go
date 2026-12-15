package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// HopFeedItem is the dashboard read-model for one hop in a user's feed: the
// row reduced to the fields the "My Hops" panel renders, with the counterparty
// resolved to a username (LEFT JOINed so unresolved recipients fall back to
// ToHandle). Direction is filled in by the service relative to the caller —
// the SQL has no notion of "me". Message/ResponseText are full here; the
// service truncates them to snippets before serializing.
type HopFeedItem struct {
	ID              string    `json:"id"`
	FromUserID      string    `json:"from_user_id"`
	FromUsername    string    `json:"from_username"`
	ToUserID        *string   `json:"to_user_id"`
	ToUsername      *string   `json:"to_username"`
	ToHandle        string    `json:"to_handle"`
	ResourceType    *string   `json:"resource_type"`
	Action          *string   `json:"action"`
	Message         string    `json:"-"`
	Status          string    `json:"status"`
	StatusReason    *string   `json:"status_reason"`
	ResponseText    *string   `json:"-"`
	ResponseHasText bool      `json:"-"`
	CreatedAt       time.Time `json:"created_at"`
	// DecisionBasis is never serialized: a sender would read rule:<id> in it.
	DecisionBasis *string `json:"-"`
}

// HopRepository persists the hop lifecycle (one row per hop_send call,
// failures included — see db.HopStatus for the transitions). Replaces the
// old append-only AuditRepository: the row is created at receipt and its
// status updated as the hop progresses, doubling as the audit feed.
type HopRepository interface {
	Create(h *db.Hop) (*db.Hop, error)
	UpdateStatus(id string, status db.HopStatus, reason *string) error
	UpdateResponse(id string, status db.HopStatus, responseText *string, artifactCount int) error
	GetByID(id string) (*db.Hop, error)
	ListForUser(userID string, limit int) ([]*db.Hop, error)
	ListFeedForUser(userID string, limit int) ([]*HopFeedItem, error)
	FindRecentDuplicate(fromUserID, message string, window time.Duration) (*db.Hop, error)
	// Async-callback lifecycle (docs/daemon.md §5): arm a dispatched hop
	// with a single-use callback credential, atomically complete it when the
	// receiver posts back, and fail the ones whose callback never came.
	SetCallback(id, tokenHash string, ttl time.Duration) error
	CompleteCallback(id, tokenHash string, status db.HopStatus, responseText, statusReason *string) (bool, error)
	FailStaleDispatched(olderThan time.Duration, reason string) (int64, error)
	// FailDispatched fails a hop only while it is still dispatched, and says
	// whether it did: an answer that landed first stands.
	FailDispatched(id string, reason *string) (bool, error)
	// LinkAsk links a repeat to the waiting ask it joined, so a reject of that
	// ask refuses the repeat too, and gives the repeat the ask's answer when
	// that answer came after the repeat found the ask pending.
	LinkAsk(id, requestID string) error
	// Pull-transport queue (docs/daemon.md §3.5): queued hops wait for
	// the receiver daemon's long-poll; a claim atomically moves one to
	// dispatched, a result completes it, and the janitor fails the stale ones.
	ClaimNextQueued(toUserID string) (*db.Hop, error)
	CompleteQueued(id, toUserID string, status db.HopStatus, responseText, statusReason *string, artifactCount int) (bool, error)
	FailStaleQueued(olderThan time.Duration, reason string) (int64, error)
	FailStaleClaimed(olderThan time.Duration, reason string) (int64, error)
	// CountSentLastDay counts the hops a sender sent in the last 24 hours.
	CountSentLastDay(fromUserID string) (int, error)
}

type hopRepository struct {
	conn *sql.DB
}

func NewHopRepository(database *db.DB) HopRepository {
	return &hopRepository{conn: database.Conn()}
}

const hopColumns = `id, from_user_id, to_user_id, to_handle, resource_id, resource_type,
	        action, message, instruction, approval_request_id, decision_basis, status, status_reason, response_text, artifact_count,
	        created_at, updated_at`

// Create inserts the hop row at receipt time. Lifecycle fields the caller
// hasn't reached yet stay nil; status is already the first decided one
// (nothing writes db.HopStatusReceived).
func (r *hopRepository) Create(h *db.Hop) (*db.Hop, error) {
	_, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO hops
		 (id, from_user_id, to_user_id, to_handle, resource_id, resource_type,
		  action, message, instruction, approval_request_id, decision_basis, status, status_reason, response_text, artifact_count)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?);`,
		h.ID, h.FromUserID, h.ToUserID, h.ToHandle, h.ResourceID, h.ResourceType,
		h.Action, h.Message, h.Instruction, h.ApprovalRequestID, h.DecisionBasis, string(h.Status), h.StatusReason, h.ResponseText, h.ArtifactCount,
	)
	if err != nil {
		return nil, err
	}
	return r.GetByID(h.ID)
}

// UpdateStatus moves the hop to a new lifecycle state, optionally recording
// why (invalid / denied / failed reasons). Passing nil clears the reason.
func (r *hopRepository) UpdateStatus(id string, status db.HopStatus, reason *string) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops SET status = ?, status_reason = ? WHERE id = ?;`,
		string(status), reason, id,
	)
	return err
}

// UpdateResponse records the daemon's reply: terminal status (responded /
// declined / failed) plus response_text and artifact_count.
func (r *hopRepository) UpdateResponse(id string, status db.HopStatus, responseText *string, artifactCount int) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops
		 SET status = ?, response_text = ?, artifact_count = ?
		 WHERE id = ?;`,
		string(status), responseText, artifactCount, id,
	)
	return err
}

func (r *hopRepository) GetByID(id string) (*db.Hop, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT `+hopColumns+` FROM hops WHERE id = ?;`,
		id,
	)
	h, err := scanHop(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return h, err
}

// ListForUser returns the most recent hops that involve the user either as
// sender or receiver, newest first. Backs the dashboard feed.
func (r *hopRepository) ListForUser(userID string, limit int) ([]*db.Hop, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT `+hopColumns+`
		 FROM hops
		 WHERE from_user_id = ? OR to_user_id = ?
		 ORDER BY created_at DESC
		 LIMIT ?;`,
		userID, userID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*db.Hop
	for rows.Next() {
		h, err := scanHop(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ListFeedForUser returns the dashboard read-model for every hop the user
// took part in (sender or receiver), newest first. The counterparty usernames
// are resolved here with two LEFT JOINs so the service makes no per-row user
// lookups; the receiver join is LEFT because to_user_id is NULL for hops whose
// recipient never resolved (the UI falls back to to_handle). Direction is the
// service's job — it knows who "me" is.
func (r *hopRepository) ListFeedForUser(userID string, limit int) ([]*HopFeedItem, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT h.id, h.from_user_id, fu.username,
		        h.to_user_id, tu.username, h.to_handle,
		        h.resource_type, h.action,
		        h.message, h.status, h.status_reason,
		        h.response_text, h.created_at, h.decision_basis
		 FROM hops h
		 JOIN users fu ON fu.id = h.from_user_id
		 LEFT JOIN users tu ON tu.id = h.to_user_id
		 WHERE h.from_user_id = ? OR h.to_user_id = ?
		 ORDER BY h.created_at DESC
		 LIMIT ?;`,
		userID, userID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*HopFeedItem
	for rows.Next() {
		var it HopFeedItem
		var toUserID, toUsername, resourceType, action, statusReason, responseText, decisionBasis sql.NullString
		var createdAtStr string
		if err := rows.Scan(
			&it.ID, &it.FromUserID, &it.FromUsername,
			&toUserID, &toUsername, &it.ToHandle,
			&resourceType, &action,
			&it.Message, &it.Status, &statusReason,
			&responseText, &createdAtStr, &decisionBasis,
		); err != nil {
			return nil, err
		}
		it.ToUserID = nullableString(toUserID)
		it.ToUsername = nullableString(toUsername)
		it.ResourceType = nullableString(resourceType)
		it.Action = nullableString(action)
		it.StatusReason = nullableString(statusReason)
		it.ResponseText = nullableString(responseText)
		it.DecisionBasis = nullableString(decisionBasis)
		it.ResponseHasText = responseText.Valid && responseText.String != ""
		it.CreatedAt, err = parseMySQLTime(createdAtStr)
		if err != nil {
			return nil, err
		}
		out = append(out, &it)
	}
	return out, rows.Err()
}

// FindRecentDuplicate returns the newest hop with the same sender and exact
// message within the window, or ErrNotFound.
//
// NOT WIRED in v1: the message-window duplicate guard was removed from the hop
// flow (reads are idempotent; write double-fire is an accepted v1 caveat —
// docs/research/write-concurrency.md). Kept as the building block for the v2 idempotency
// work, which keys on hop_id rather than the raw message.
func (r *hopRepository) FindRecentDuplicate(fromUserID, message string, window time.Duration) (*db.Hop, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT `+hopColumns+`
		 FROM hops
		 WHERE from_user_id = ?
		   AND message = ?
		   AND created_at > DATE_SUB(NOW(), INTERVAL ? SECOND)
		 ORDER BY created_at DESC
		 LIMIT 1;`,
		fromUserID, message, int(window.Seconds()),
	)
	h, err := scanHop(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return h, err
}

// SetCallback arms a dispatched hop for an async reply: stores the SHA-256
// hash of the per-hop callback token plus its expiry. The expiry is computed
// in SQL against NOW() (UTC session — never a Go-side timestamp, per the
// project's time invariant).
func (r *hopRepository) SetCallback(id, tokenHash string, ttl time.Duration) error {
	_, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops
		 SET callback_token_hash = ?, callback_expires_at = DATE_ADD(NOW(), INTERVAL ? SECOND)
		 WHERE id = ?;`,
		tokenHash, int(ttl.Seconds()), id,
	)
	return err
}

// CompleteCallback atomically claims an armed hop: the UPDATE only fires when
// the token hash matches, the credential hasn't expired, and the hop is still
// 'dispatched' — so a replayed callback is a no-op (claimed=false) and the
// caller can diagnose which precondition failed. The credential is cleared on
// success (single-use).
func (r *hopRepository) CompleteCallback(id, tokenHash string, status db.HopStatus, responseText, statusReason *string) (bool, error) {
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops
		 SET status = ?, response_text = ?, status_reason = ?,
		     callback_token_hash = NULL, callback_expires_at = NULL
		 WHERE id = ? AND callback_token_hash = ? AND callback_expires_at > NOW()
		   AND status = 'dispatched';`,
		string(status), responseText, statusReason, id, tokenHash,
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// FailStaleDispatched is the babysitter sweep: async-dispatched hops (armed
// with a callback credential) whose receiver never posted back move to
// 'failed' so rows can't hang in 'dispatched' forever. Sync dispatches are
// untouched (no callback_token_hash).
func (r *hopRepository) FailStaleDispatched(olderThan time.Duration, reason string) (int64, error) {
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops
		 SET status = 'failed', status_reason = ?,
		     callback_token_hash = NULL, callback_expires_at = NULL
		 WHERE status = 'dispatched' AND callback_token_hash IS NOT NULL
		   AND updated_at < DATE_SUB(NOW(), INTERVAL ? SECOND);`,
		reason, int(olderThan.Seconds()),
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FailDispatched moves a hop to failed only while it is 'dispatched'. A hop
// whose receiver already answered, such as an async agent whose callback
// landed before its trigger call failed, keeps that answer (failed=false).
func (r *hopRepository) FailDispatched(id string, reason *string) (bool, error) {
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops SET status = 'failed', status_reason = ? WHERE id = ? AND status = 'dispatched';`,
		reason, id,
	)
	if err != nil {
		return false, fmt.Errorf("repository.HopRepository.FailDispatched: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("repository.HopRepository.FailDispatched: %w", err)
	}
	return n == 1, nil
}

// LinkAsk sets the marker on a hop still waiting for the owner. A reject or
// a remove refuses the hops waiting on its ask, and an approve marks them.
// An answer given after the caller found the ask pending, but before this
// link, did not see the hop, so the hop gets that answer here. The ask is
// read after the link: an answer still to commit has locked the owner's
// waiting hops, so the link either waits for it and then reads it, or comes
// first and is seen by it.
func (r *hopRepository) LinkAsk(id, requestID string) error {
	ctx := context.Background()
	if _, err := r.conn.ExecContext(ctx,
		`UPDATE hops SET approval_request_id = ? WHERE id = ? AND status = 'pending_approval';`,
		requestID, id,
	); err != nil {
		return fmt.Errorf("repository.HopRepository.LinkAsk: %w", err)
	}
	var status string
	var approver sql.NullString
	if err := r.conn.QueryRowContext(ctx,
		`SELECT status, approver_id FROM access_requests WHERE id = ?;`, requestID,
	).Scan(&status, &approver); err != nil {
		return fmt.Errorf("repository.HopRepository.LinkAsk: ask: %w", err)
	}
	// The marks AccessRequestRepository.Approve and Reject and a connection
	// remove (no approver) give.
	set, args := `status = 'denied', status_reason = ?, decision_basis = 'owner-reject'`, []any{db.DeniedByOwner}
	switch {
	case status == string(db.AccessRequestStatusPending):
		return nil
	case status == string(db.AccessRequestStatusApproved):
		set, args = `decision_basis = 'owner-approve'`, nil
	case !approver.Valid:
		set, args = `status = 'denied', status_reason = ?, decision_basis = 'connection-removed'`, []any{db.NotConnected}
	}
	if _, err := r.conn.ExecContext(ctx,
		`UPDATE hops SET `+set+` WHERE id = ? AND status = 'pending_approval';`, append(args, id)...,
	); err != nil {
		return fmt.Errorf("repository.HopRepository.LinkAsk: answer: %w", err)
	}
	return nil
}

// queuedStillAllowed holds while a queued hop may go out: its sender owns the
// resource, or holds a live grant on it for the hop's action. A revoke, a
// grant's end or a removed connection (which deletes the grants) ends it.
const queuedStillAllowed = `EXISTS (
	SELECT 1 FROM resources r
	WHERE r.id = h.resource_id
	  AND (r.owner_id = h.from_user_id OR EXISTS (
	    SELECT 1 FROM resource_permissions rp
	    JOIN access_grants ag ON ag.permission_id = rp.id
	    WHERE rp.resource_type_id = r.resource_type_id AND rp.name = h.action
	      AND ag.resource_id = r.id AND ag.user_id = h.from_user_id
	      AND (ag.expires_at IS NULL OR ag.expires_at > NOW()))))`

// ClaimNextQueued atomically claims the oldest queued hop for a receiver:
// the winner's status moves queued → dispatched and the full row is returned;
// ErrNotFound when nothing is queued. The claim checks the grant again, so a
// hop whose access ended while it waited is never handed out (00-overview.md
// decision 24): it fails with db.AccessEnded, and the next row is tried. A queued
// hop with an ask's id (an older server queued it so the approval card could
// hold it) has no grant, so it is never claimed. MySQL has no
// UPDATE…RETURNING, so this is an optimistic select-then-CAS loop — a lost
// race just tries the next row.
func (r *hopRepository) ClaimNextQueued(toUserID string) (*db.Hop, error) {
	for lost := 0; lost < 3; {
		var id string
		err := r.conn.QueryRowContext(
			context.Background(),
			`SELECT id FROM hops
			 WHERE to_user_id = ? AND status = 'queued' AND approval_request_id IS NULL
			 ORDER BY created_at ASC LIMIT 1;`,
			toUserID,
		).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		res, err := r.conn.ExecContext(
			context.Background(),
			`UPDATE hops h SET h.status = 'dispatched' WHERE h.id = ? AND h.status = 'queued' AND `+queuedStillAllowed+`;`,
			id,
		)
		if err != nil {
			return nil, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return nil, err
		} else if n == 1 {
			return r.GetByID(id)
		}
		res, err = r.conn.ExecContext(
			context.Background(),
			`UPDATE hops h SET h.status = 'failed', h.status_reason = ?
			 WHERE h.id = ? AND h.status = 'queued' AND NOT `+queuedStillAllowed+`;`,
			db.AccessEnded, id,
		)
		if err != nil {
			return nil, fmt.Errorf("repository.HopRepository.ClaimNextQueued: access ended: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return nil, err
		} else if n == 0 {
			lost++ // raced with another poller — loop and pick the next queued row
		}
	}
	return nil, ErrNotFound
}

// CountSentLastDay counts the hops a sender sent in the last 24 hours, every
// status included. The window is computed in SQL.
func (r *hopRepository) CountSentLastDay(fromUserID string) (int, error) {
	var n int
	if err := r.conn.QueryRowContext(
		context.Background(),
		`SELECT COUNT(*) FROM hops WHERE from_user_id = ? AND created_at > NOW() - INTERVAL 1 DAY;`,
		fromUserID,
	).Scan(&n); err != nil {
		return 0, fmt.Errorf("repository.HopRepository.CountSentLastDay: %w", err)
	}
	return n, nil
}

// CompleteQueued records a pull daemon's result: the UPDATE only fires when
// the hop belongs to that receiver and is still 'dispatched' with no armed
// callback (i.e. a claimed pull hop), so a replayed result is a no-op — a
// terminal-state dedup at the result route.
func (r *hopRepository) CompleteQueued(id, toUserID string, status db.HopStatus, responseText, statusReason *string, artifactCount int) (bool, error) {
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops
		 SET status = ?, response_text = ?, status_reason = ?, artifact_count = ?
		 WHERE id = ? AND to_user_id = ? AND status = 'dispatched'
		   AND callback_token_hash IS NULL;`,
		string(status), responseText, statusReason, artifactCount, id, toUserID,
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// FailStaleQueued fails queued hops nothing ever claimed (the pull daemon
// never polled) — the pull-transport sibling of FailStaleDispatched.
func (r *hopRepository) FailStaleQueued(olderThan time.Duration, reason string) (int64, error) {
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops
		 SET status = 'failed', status_reason = ?
		 WHERE status = 'queued'
		   AND updated_at < DATE_SUB(NOW(), INTERVAL ? SECOND);`,
		reason, int(olderThan.Seconds()),
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FailStaleClaimed fails dispatched hops with NO armed callback that never
// went terminal: claimed pull hops whose daemon died mid-execution, and (as a
// leak fix) sync push dispatches orphaned by a server crash. Live sync
// dispatches are safe — they resolve within the 120s dispatch timeout, far
// under any sane olderThan.
func (r *hopRepository) FailStaleClaimed(olderThan time.Duration, reason string) (int64, error) {
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE hops
		 SET status = 'failed', status_reason = ?
		 WHERE status = 'dispatched' AND callback_token_hash IS NULL
		   AND updated_at < DATE_SUB(NOW(), INTERVAL ? SECOND);`,
		reason, int(olderThan.Seconds()),
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// scanner works for both *sql.Row and *sql.Rows because both expose Scan.
type scanner interface {
	Scan(dest ...any) error
}

func scanHop(s scanner) (*db.Hop, error) {
	var h db.Hop
	var status string
	var toUserID, resourceID, resourceType, action, instruction, approvalReqID, decisionBasis, statusReason, responseText sql.NullString
	var createdAtStr, updatedAtStr string
	if err := s.Scan(
		&h.ID, &h.FromUserID, &toUserID, &h.ToHandle, &resourceID, &resourceType,
		&action, &h.Message, &instruction, &approvalReqID, &decisionBasis, &status, &statusReason, &responseText, &h.ArtifactCount,
		&createdAtStr, &updatedAtStr,
	); err != nil {
		return nil, err
	}
	h.Status = db.HopStatus(status)
	h.ToUserID = nullableString(toUserID)
	h.ResourceID = nullableString(resourceID)
	h.ResourceType = nullableString(resourceType)
	h.Action = nullableString(action)
	h.Instruction = nullableString(instruction)
	h.ApprovalRequestID = nullableString(approvalReqID)
	h.DecisionBasis = nullableString(decisionBasis)
	h.StatusReason = nullableString(statusReason)
	h.ResponseText = nullableString(responseText)

	var err error
	h.CreatedAt, err = parseMySQLTime(createdAtStr)
	if err != nil {
		return nil, err
	}
	h.UpdatedAt, err = parseMySQLTime(updatedAtStr)
	if err != nil {
		return nil, err
	}
	return &h, nil
}

func nullableString(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	return &ns.String
}
