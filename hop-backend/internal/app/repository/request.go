package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// RequestWithNames is the dashboard read-model for one access request: the
// row joined with the names the receiver's pending-approvals list needs.
type RequestWithNames struct {
	ID                string     `json:"id"`
	RequesterID       string     `json:"requester_id"`
	RequesterUsername string     `json:"requester_username"`
	ResourceID        string     `json:"resource_id"`
	ResourceType      string     `json:"resource_type"`
	Permission        string     `json:"permission"`
	HopID             *string    `json:"hop_id,omitempty"`
	Status            string     `json:"status"`
	CreatedAt         time.Time  `json:"created_at"`
	DecidedAt         *time.Time `json:"decided_at"`
}

// AccessRequestRepository persists the pending-approval queue. App rule
// (docs/db.md): one pending row per (requester, resource, permission) —
// callers must FindPending before Create and reuse the existing row.
type AccessRequestRepository interface {
	// Create files an ask only while the requester and the resource's owner
	// are connected. ErrNotFound, with nothing filed, when they are not.
	Create(req *db.AccessRequest) (*db.AccessRequest, error)
	GetByID(id string) (*db.AccessRequest, error)
	FindPending(requesterID, resourceID string, permissionID int) (*db.AccessRequest, error)
	ListPendingForOwner(ownerID string) ([]*RequestWithNames, error)
	Decide(id string, status db.AccessRequestStatus, approverID string) error
	// Approve approves a pending ask, makes its grant and marks the requests
	// still waiting on it, in one transaction. ErrNotFound, with nothing
	// changed, when the ask is no longer pending or the two are no longer
	// connected.
	Approve(req *db.AccessRequest, approverID string, ttlSeconds int64) error
	// Reject rejects a pending ask and refuses the requests still waiting on
	// it, in one transaction. ErrNotFound, with nothing changed, when the ask
	// is no longer pending.
	Reject(req *db.AccessRequest, approverID string) error
	// ClaimNextAsk hands out the oldest pending ask on the owner's resources
	// that no poll has handed out yet, for the owner's notification, and marks
	// it in the statement that claims it. ErrNotFound when there is none.
	ClaimNextAsk(ownerID string) (*WaitingAsk, error)
}

// WaitingAsk is a pending ask as a pull daemon's poll hands it out: who asks
// and for what. It carries nothing of the request: no hop, no message.
type WaitingAsk struct {
	RequestID  string `json:"request_id"`
	Sender     string `json:"sender"`      // the asker's username
	SenderName string `json:"sender_name"` // the asker's display name
	Scope      string `json:"scope"`       // "calendar/read"
}

type accessRequestRepository struct {
	conn *sql.DB
}

func NewAccessRequestRepository(database *db.DB) AccessRequestRepository {
	return &accessRequestRepository{conn: database.Conn()}
}

// requestColumns is the row shape every scanAccessRequest caller must select.
const requestColumns = `id, hop_id, requester_id, resource_id, permission_id, status,
		        approver_id, created_at, decided_at`

// Create inserts the ask only while the two are connected, reading their
// connection row with a shared lock, as a rule's save does. A Remove
// connection deletes that row first, so one at the same moment either commits
// first, and nothing is filed, or waits for this ask and then rejects it
// (decision 28).
func (r *accessRequestRepository) Create(req *db.AccessRequest) (*db.AccessRequest, error) {
	res, err := r.conn.ExecContext(
		context.Background(),
		`INSERT INTO access_requests (id, hop_id, requester_id, resource_id, permission_id, status)
		 SELECT ?, ?, ?, res.id, ?, ?
		 FROM resources res
		 JOIN connections c ON c.user_low = LEAST(?, res.owner_id) AND c.user_high = GREATEST(?, res.owner_id)
		 WHERE res.id = ? AND c.status = 'accepted'
		 FOR SHARE;`,
		req.ID, req.HopID, req.RequesterID, req.PermissionID, string(req.Status),
		req.RequesterID, req.RequesterID, req.ResourceID,
	)
	if err := oneRow("repository.AccessRequestRepository.Create", res, err); err != nil {
		return nil, err
	}
	return r.GetByID(req.ID)
}

func (r *accessRequestRepository) GetByID(id string) (*db.AccessRequest, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT `+requestColumns+`
		 FROM access_requests WHERE id = ?;`,
		id,
	)
	req, err := scanAccessRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return req, err
}

// FindPending returns the existing pending request for the triple, or
// ErrNotFound. This is the dedup lookup — exactly one pending row per
// (requester, resource, permission).
func (r *accessRequestRepository) FindPending(requesterID, resourceID string, permissionID int) (*db.AccessRequest, error) {
	row := r.conn.QueryRowContext(
		context.Background(),
		`SELECT `+requestColumns+`
		 FROM access_requests
		 WHERE requester_id = ? AND resource_id = ? AND permission_id = ?
		   AND status = 'pending'
		 ORDER BY created_at DESC
		 LIMIT 1;`,
		requesterID, resourceID, permissionID,
	)
	req, err := scanAccessRequest(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return req, err
}

// ListPendingForOwner returns the pending requests targeting resources the
// owner holds — the receiver's dashboard approval queue.
func (r *accessRequestRepository) ListPendingForOwner(ownerID string) ([]*RequestWithNames, error) {
	rows, err := r.conn.QueryContext(
		context.Background(),
		`SELECT ar.id, ar.requester_id, u.username, ar.resource_id, rt.name, rp.name,
		        ar.hop_id, ar.status, ar.created_at, ar.decided_at
		 FROM access_requests ar
		 JOIN resources res ON res.id = ar.resource_id
		 JOIN resource_types rt ON rt.id = res.resource_type_id
		 JOIN resource_permissions rp ON rp.id = ar.permission_id
		 JOIN users u ON u.id = ar.requester_id
		 WHERE res.owner_id = ? AND ar.status = 'pending'
		 ORDER BY ar.created_at ASC;`,
		ownerID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*RequestWithNames
	for rows.Next() {
		var rq RequestWithNames
		var createdAtStr string
		var hopID, decidedAt sql.NullString
		if err := rows.Scan(&rq.ID, &rq.RequesterID, &rq.RequesterUsername, &rq.ResourceID,
			&rq.ResourceType, &rq.Permission, &hopID, &rq.Status,
			&createdAtStr, &decidedAt); err != nil {
			return nil, err
		}
		rq.HopID = nullableString(hopID)
		rq.CreatedAt, err = parseMySQLTime(createdAtStr)
		if err != nil {
			return nil, err
		}
		rq.DecidedAt, err = parseMySQLTimeNullable(decidedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, &rq)
	}
	return out, rows.Err()
}

// Decide flips a pending request to approved/rejected and stamps who and when.
// Guarded on status='pending' so a request can only be decided once.
func (r *accessRequestRepository) Decide(id string, status db.AccessRequestStatus, approverID string) error {
	res, err := r.conn.ExecContext(
		context.Background(),
		`UPDATE access_requests
		 SET status = ?, approver_id = ?, decided_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND status = 'pending';`,
		string(status), approverID, id,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Approve runs the approve transaction, up to three times in all while MySQL
// reports a deadlock (error 1213), as Reject does. A connection remove of the
// same pair takes the connection row first, as the approve does, so the two
// wait for each other instead of deadlocking; the retry stays for any other
// deadlock. A later try finds an ask a remove rejected, and answers
// ErrNotFound.
func (r *accessRequestRepository) Approve(req *db.AccessRequest, approverID string, ttlSeconds int64) error {
	err := r.approve(req, approverID, ttlSeconds)
	var mysqlErr *mysql.MySQLError
	for try := 2; try <= 3 && errors.As(err, &mysqlErr) && mysqlErr.Number == 1213; try++ {
		err = r.approve(req, approverID, ttlSeconds)
	}
	return err
}

// approve reads the pair's connection row with a shared lock, then flips the
// ask, makes the grant and marks the requests still waiting on it, and
// commits all of it together. No request runs: the marked requests stay
// pending_approval and tell the sender to send again. A Remove connection
// deletes that row first, so one at the same moment either commits first,
// and this finds no connection and changes nothing, or waits and then
// deletes the grant made here. An ask a reject has already rejected flips
// nothing, so no grant is made and nothing is marked.
func (r *accessRequestRepository) approve(req *db.AccessRequest, approverID string, ttlSeconds int64) error {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repository.AccessRequestRepository.Approve: begin: %w", err)
	}
	defer tx.Rollback()

	var one int
	err = tx.QueryRowContext(ctx,
		`SELECT 1 FROM resources res
		 JOIN connections c ON c.user_low = LEAST(?, res.owner_id) AND c.user_high = GREATEST(?, res.owner_id)
		 WHERE res.id = ? AND c.status = 'accepted'
		 FOR SHARE;`,
		req.RequesterID, req.RequesterID, req.ResourceID,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("repository.AccessRequestRepository.Approve: connection: %w", err)
	}

	res, err := tx.ExecContext(ctx,
		`UPDATE access_requests
		 SET status = 'approved', approver_id = ?, decided_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND status = 'pending';`,
		approverID, req.ID,
	)
	if err := oneRow("repository.AccessRequestRepository.Approve: ask", res, err); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, grantUpsertSQL,
		req.RequesterID, req.ResourceID, req.PermissionID, ttlSeconds, ttlSeconds); err != nil {
		return fmt.Errorf("repository.AccessRequestRepository.Approve: grant: %w", err)
	}
	// The same requests a reject refuses, and to_user_id for idx_to_user.
	if _, err := tx.ExecContext(ctx,
		`UPDATE hops SET decision_basis = 'owner-approve'
		 WHERE to_user_id = ? AND (id = ? OR approval_request_id = ?) AND status = 'pending_approval';`,
		approverID, req.HopID, req.ID,
	); err != nil {
		return fmt.Errorf("repository.AccessRequestRepository.Approve: hops: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("repository.AccessRequestRepository.Approve: commit: %w", err)
	}
	return nil
}

// Reject runs the reject transaction, up to three times in all while MySQL
// reports a deadlock (error 1213): a reject can deadlock with a connection
// remove of the same pair, which takes the hops before the ask (tested). A
// later try finds the ask the remove rejected, and answers ErrNotFound.
func (r *accessRequestRepository) Reject(req *db.AccessRequest, approverID string) error {
	err := r.reject(req, approverID)
	var mysqlErr *mysql.MySQLError
	for try := 2; try <= 3 && errors.As(err, &mysqlErr) && mysqlErr.Number == 1213; try++ {
		err = r.reject(req, approverID)
	}
	return err
}

// reject flips the ask first, then refuses every request still waiting on it:
// the hop that filed it, and the repeats that joined it. The sender hears the
// same sentence as for a rule's deny.
func (r *accessRequestRepository) reject(req *db.AccessRequest, approverID string) error {
	ctx := context.Background()
	tx, err := r.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repository.AccessRequestRepository.Reject: begin: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`UPDATE access_requests
		 SET status = 'rejected', approver_id = ?, decided_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND status = 'pending';`,
		approverID, req.ID,
	)
	if err := oneRow("repository.AccessRequestRepository.Reject: ask", res, err); err != nil {
		return err
	}
	// to_user_id (the owner) lets the statement use idx_to_user: the marker
	// has no index.
	if _, err := tx.ExecContext(ctx,
		`UPDATE hops SET status = 'denied', status_reason = ?, decision_basis = 'owner-reject'
		 WHERE to_user_id = ? AND (id = ? OR approval_request_id = ?) AND status = 'pending_approval';`,
		db.DeniedByOwner, approverID, req.HopID, req.ID,
	); err != nil {
		return fmt.Errorf("repository.AccessRequestRepository.Reject: hops: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("repository.AccessRequestRepository.Reject: commit: %w", err)
	}
	return nil
}

// ClaimNextAsk reads the oldest pending ask nobody was notified of, then
// claims it: the UPDATE sets notified_at only while the ask still waits and
// no other poll has claimed it, so exactly one poll gets each ask. A lost race
// tries the next one, as ClaimNextQueued does.
func (r *accessRequestRepository) ClaimNextAsk(ownerID string) (*WaitingAsk, error) {
	ctx := context.Background()
	for attempt := 0; attempt < 3; attempt++ {
		var a WaitingAsk
		err := r.conn.QueryRowContext(ctx,
			`SELECT ar.id, u.username, u.name, CONCAT(rt.name, '/', rp.name)
			 FROM access_requests ar
			 JOIN resources res ON res.id = ar.resource_id
			 JOIN resource_types rt ON rt.id = res.resource_type_id
			 JOIN resource_permissions rp ON rp.id = ar.permission_id
			 JOIN users u ON u.id = ar.requester_id
			 WHERE res.owner_id = ? AND ar.status = 'pending' AND ar.notified_at IS NULL
			 ORDER BY ar.created_at ASC LIMIT 1;`,
			ownerID,
		).Scan(&a.RequestID, &a.Sender, &a.SenderName, &a.Scope)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("repository.AccessRequestRepository.ClaimNextAsk: read: %w", err)
		}
		res, err := r.conn.ExecContext(ctx,
			`UPDATE access_requests SET notified_at = CURRENT_TIMESTAMP
			 WHERE id = ? AND status = 'pending' AND notified_at IS NULL;`,
			a.RequestID,
		)
		err = oneRow("repository.AccessRequestRepository.ClaimNextAsk: claim", res, err)
		if err == nil {
			return &a, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		// Another poll claimed it, or it was decided a moment ago: try the next.
	}
	return nil, ErrNotFound
}

func scanAccessRequest(s scanner) (*db.AccessRequest, error) {
	var req db.AccessRequest
	var status string
	var hopID, approverID sql.NullString
	var createdAtStr string
	var decidedAt sql.NullString
	if err := s.Scan(
		&req.ID, &hopID, &req.RequesterID, &req.ResourceID, &req.PermissionID,
		&status, &approverID, &createdAtStr, &decidedAt,
	); err != nil {
		return nil, err
	}
	req.Status = db.AccessRequestStatus(status)
	req.HopID = nullableString(hopID)
	req.ApproverID = nullableString(approverID)

	var err error
	req.CreatedAt, err = parseMySQLTime(createdAtStr)
	if err != nil {
		return nil, err
	}
	req.DecidedAt, err = parseMySQLTimeNullable(decidedAt)
	if err != nil {
		return nil, err
	}
	return &req, nil
}
