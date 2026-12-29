package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/conscience-ai/netlayer/internal/app/db"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// MaxDevices is how many devices an owner may have at once.
const MaxDevices = 20

// ErrTooManyDevices is Create's answer when the owner has MaxDevices.
var ErrTooManyDevices = errors.New("repository: too many devices")

// Device is one device of an owner as the owner's API shows it.
type Device struct {
	ID, OwnerID, Ident, Name string
	AnswerRequests           bool
	Agents                   []wire.Agent
	LastSeen                 *time.Time
	Online                   bool // last seen within the last 60 seconds
	Resources, ResourcesOn   int
	LastRequestAt            *time.Time
	CreatedAt                time.Time
}

// JoinedDevice is a device that joined an owner's devices, removed since or not.
type JoinedDevice struct {
	ID, Name  string
	CreatedAt time.Time
	Removed   bool
}

// DeviceCaller is who a device credential belongs to.
type DeviceCaller struct {
	DeviceID, OwnerID, Username string
}

// DeviceRepository persists the devices table (docs/internals.md, part 2).
// Every method but Authenticate takes the owner, so nobody reaches another
// owner's device.
type DeviceRepository interface {
	// Create adds a device with the identifier hop@<username>-<slug of
	// name>, numbered when that was ever taken. ErrTooManyDevices at
	// MaxDevices.
	Create(ownerID, username, name, tokenHash string) (*Device, error)
	// Authenticate finds the device of a credential's hash and marks it
	// seen. ErrNotFound for an unknown or removed device.
	Authenticate(tokenHash string) (*DeviceCaller, error)
	List(ownerID string) ([]*Device, error)
	// Joined is the devices that joined in the last 24 hours, newest first,
	// removed ones too: one that joins and removes itself still shows.
	Joined(ownerID string) ([]*JoinedDevice, error)
	Get(ownerID, id string) (*Device, error)
	Rename(ownerID, id, name string) error
	// Switch sets "Answer requests". Off fails the requests allowed for the
	// device and not yet sent, as unreachable.
	Switch(ownerID, id string, on bool) error
	// Remove ends the credential and the API keys it made, and the device's
	// resources go with their grants and requests (part 2). Its waiting
	// proposals are gone.
	Remove(ownerID, id string) error
	// SetAgents keeps the agents the client reports.
	SetAgents(id string, agents []wire.Agent) error
	// Renew gives a device of the owner that is not removed a new
	// credential, which ends the old one. ErrNotFound for any other id.
	Renew(ownerID, id, tokenHash string) (*Device, error)
	// SignOut ends the device's credential and the API keys it made: the
	// device stays with its resources, switches, grants and rules, its
	// agents read "not connected", it is offline at once, and the requests
	// allowed for it and not yet sent fail as unreachable.
	SignOut(id string) error
}

type deviceRepository struct {
	conn *sql.DB
}

func NewDeviceRepository(database *db.DB) DeviceRepository {
	return &deviceRepository{conn: database.Conn()}
}

// Slug is the device-name part of an identifier: lowercased, each run of
// characters other than a-z and 0-9 one "-", trimmed of "-", at most 30
// characters, "device" when empty (docs/internals.md, part 2).
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	s := b.String()
	if len(s) > 30 {
		s = strings.TrimRight(s[:30], "-")
	}
	if s == "" {
		return "device"
	}
	return s
}

// Create tries the identifier, then -2, -3 and so on: the unique key holds
// every identifier ever given, removed devices' too.
func (r *deviceRepository) Create(ownerID, username, name, tokenHash string) (*Device, error) {
	ctx := context.Background()
	var n int
	if err := r.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM devices WHERE owner_id = ? AND removed_at IS NULL;`, ownerID).Scan(&n); err != nil {
		return nil, fmt.Errorf("repository.DeviceRepository.Create: count: %w", err)
	}
	if n >= MaxDevices {
		return nil, ErrTooManyDevices
	}
	id := uuid.NewString()
	base := "hop@" + username + "-" + Slug(name)
	for i := 1; ; i++ {
		ident := base
		if i > 1 {
			ident += "-" + strconv.Itoa(i)
		}
		_, err := r.conn.ExecContext(ctx,
			`INSERT INTO devices (id, owner_id, ident, name, token_hash) VALUES (?, ?, ?, ?, ?);`,
			id, ownerID, ident, name, tokenHash)
		if isDuplicate(err, "uniq_devices_ident") && i < 1000 {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("repository.DeviceRepository.Create: %w", err)
		}
		return r.Get(ownerID, id)
	}
}

// Authenticate also sets last_seen, at most once every 10 seconds.
func (r *deviceRepository) Authenticate(tokenHash string) (*DeviceCaller, error) {
	ctx := context.Background()
	var c DeviceCaller
	err := r.conn.QueryRowContext(ctx,
		`SELECT d.id, d.owner_id, u.username FROM devices d JOIN users u ON u.id = d.owner_id
		 WHERE d.token_hash = ? AND d.removed_at IS NULL;`, tokenHash).Scan(&c.DeviceID, &c.OwnerID, &c.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.DeviceRepository.Authenticate: %w", err)
	}
	// token_hash again: a sign out in the moment since the SELECT keeps the device offline.
	if err := retry(func() error {
		_, err := r.conn.ExecContext(ctx,
			`UPDATE devices SET last_seen = NOW()
			 WHERE id = ? AND token_hash = ? AND (last_seen IS NULL OR last_seen < NOW() - INTERVAL 10 SECOND);`, c.DeviceID, tokenHash)
		return err
	}); err != nil {
		return nil, fmt.Errorf("repository.DeviceRepository.Authenticate: seen: %w", err)
	}
	return &c, nil
}

// reachable is the SQL for "a device can be reached" (decision 38): not
// removed, online, and its "Answer requests" switch on.
const reachable = `(d.removed_at IS NULL AND d.answer_requests = 1 AND d.last_seen IS NOT NULL AND d.last_seen > NOW() - INTERVAL 60 SECOND)`

const deviceSelect = `SELECT d.id, d.owner_id, d.ident, d.name, d.answer_requests, COALESCE(d.agents, ''),
	UNIX_TIMESTAMP(d.last_seen), (d.last_seen IS NOT NULL AND d.last_seen > NOW() - INTERVAL 60 SECOND),
	(SELECT COUNT(*) FROM resources x WHERE x.device_id = d.id AND x.gone_at IS NULL),
	(SELECT COUNT(*) FROM resources x WHERE x.device_id = d.id AND x.gone_at IS NULL
	   AND EXISTS (SELECT 1 FROM actions a WHERE a.resource_id = x.id AND a.is_on = 1)),
	(SELECT UNIX_TIMESTAMP(MAX(q.created_at)) FROM requests q JOIN resources x ON x.id = q.resource_id WHERE x.device_id = d.id),
	UNIX_TIMESTAMP(d.created_at)
	FROM devices d`

func scanDevice(s scanner) (*Device, error) {
	var d Device
	var agents string
	var seen, lastRequest sql.NullInt64
	var created int64
	if err := s.Scan(&d.ID, &d.OwnerID, &d.Ident, &d.Name, &d.AnswerRequests, &agents,
		&seen, &d.Online, &d.Resources, &d.ResourcesOn, &lastRequest, &created); err != nil {
		return nil, err
	}
	d.Agents = []wire.Agent{}
	if agents != "" {
		_ = json.Unmarshal([]byte(agents), &d.Agents) // written by SetAgents only
	}
	d.LastSeen, d.LastRequestAt, d.CreatedAt = unixTime(seen), unixTime(lastRequest), fromUnix(created)
	return &d, nil
}

func (r *deviceRepository) List(ownerID string) ([]*Device, error) {
	rows, err := r.conn.QueryContext(context.Background(),
		deviceSelect+` WHERE d.owner_id = ? AND d.removed_at IS NULL ORDER BY d.created_at, d.id;`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("repository.DeviceRepository.List: %w", err)
	}
	defer rows.Close()
	out := []*Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, fmt.Errorf("repository.DeviceRepository.List: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *deviceRepository) Joined(ownerID string) ([]*JoinedDevice, error) {
	rows, err := r.conn.QueryContext(context.Background(),
		`SELECT id, name, UNIX_TIMESTAMP(created_at), removed_at IS NOT NULL FROM devices
		 WHERE owner_id = ? AND created_at > NOW() - INTERVAL 24 HOUR ORDER BY created_at DESC, id DESC;`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("repository.DeviceRepository.Joined: %w", err)
	}
	defer rows.Close()
	out := []*JoinedDevice{}
	for rows.Next() {
		var d JoinedDevice
		var created int64
		if err := rows.Scan(&d.ID, &d.Name, &created, &d.Removed); err != nil {
			return nil, fmt.Errorf("repository.DeviceRepository.Joined: %w", err)
		}
		d.CreatedAt = fromUnix(created)
		out = append(out, &d)
	}
	return out, rows.Err()
}

func (r *deviceRepository) Get(ownerID, id string) (*Device, error) {
	d, err := scanDevice(r.conn.QueryRowContext(context.Background(),
		deviceSelect+` WHERE d.owner_id = ? AND d.id = ? AND d.removed_at IS NULL;`, ownerID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repository.DeviceRepository.Get: %w", err)
	}
	return d, nil
}

// Rename changes the shown name only; the identifier stays (03 open point 7).
func (r *deviceRepository) Rename(ownerID, id, name string) error {
	if _, err := r.Get(ownerID, id); err != nil {
		return err
	}
	_, err := r.conn.ExecContext(context.Background(),
		`UPDATE devices SET name = ? WHERE id = ? AND owner_id = ? AND removed_at IS NULL;`, name, id, ownerID)
	if err != nil {
		return fmt.Errorf("repository.DeviceRepository.Rename: %w", err)
	}
	return nil
}

func (r *deviceRepository) Switch(ownerID, id string, on bool) error {
	if _, err := r.Get(ownerID, id); err != nil {
		return err
	}
	return inTx(r.conn, "repository.DeviceRepository.Switch", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`UPDATE devices SET answer_requests = ? WHERE id = ? AND owner_id = ? AND removed_at IS NULL;`,
			on, id, ownerID); err != nil {
			return fmt.Errorf("repository.DeviceRepository.Switch: %w", err)
		}
		if on {
			return nil
		}
		return failUnreachable(ctx, tx, `r.device_id = ?`, id)
	})
}

func (r *deviceRepository) Remove(ownerID, id string) error {
	return inTx(r.conn, "repository.DeviceRepository.Remove", func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE devices SET removed_at = NOW() WHERE id = ? AND owner_id = ? AND removed_at IS NULL;`, id, ownerID)
		if err := oneRow("repository.DeviceRepository.Remove", res, err); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE api_keys SET revoked_at = NOW() WHERE device_id = ? AND revoked_at IS NULL;`, id); err != nil {
			return fmt.Errorf("repository.DeviceRepository.Remove: keys: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE proposals SET state = 'gone', decided_at = NOW() WHERE device_id = ? AND state = 'waiting';`, id); err != nil {
			return fmt.Errorf("repository.DeviceRepository.Remove: proposals: %w", err)
		}
		ids, err := liveResourceIDs(ctx, tx, `device_id = ?`, id)
		if err != nil {
			return fmt.Errorf("repository.DeviceRepository.Remove: %w", err)
		}
		return goneResources(ctx, tx, ids)
	})
}

func (r *deviceRepository) SetAgents(id string, agents []wire.Agent) error {
	b, err := json.Marshal(agents)
	if err != nil {
		return fmt.Errorf("repository.DeviceRepository.SetAgents: %w", err)
	}
	// Not signed out: a call checked in the moment before a sign out writes nothing.
	if _, err := r.conn.ExecContext(context.Background(),
		`UPDATE devices SET agents = ? WHERE id = ? AND removed_at IS NULL AND token_hash NOT LIKE 'signed out %';`, string(b), id); err != nil {
		return fmt.Errorf("repository.DeviceRepository.SetAgents: %w", err)
	}
	return nil
}

func (r *deviceRepository) Renew(ownerID, id, tokenHash string) (*Device, error) {
	res, err := r.conn.ExecContext(context.Background(),
		`UPDATE devices SET token_hash = ? WHERE id = ? AND owner_id = ? AND removed_at IS NULL;`, tokenHash, id, ownerID)
	if err := oneRow("repository.DeviceRepository.Renew", res, err); err != nil {
		return nil, err
	}
	return r.Get(ownerID, id)
}

func (r *deviceRepository) SignOut(id string) error {
	return inTx(r.conn, "repository.DeviceRepository.SignOut", func(ctx context.Context, tx *sql.Tx) error {
		// token_hash: unique, and no SHA-256 hex has a space. last_seen: a
		// minute back, so offline now. agents: as SetAgents wrote them, where
		// a name's own quotes are escaped.
		res, err := tx.ExecContext(ctx,
			`UPDATE devices SET token_hash = CONCAT('signed out ', id), last_seen = LEAST(last_seen, NOW() - INTERVAL 60 SECOND),
			 agents = REPLACE(agents, '"state":"connected"', '"state":"not connected"')
			 WHERE id = ? AND removed_at IS NULL;`, id)
		if err := oneRow("repository.DeviceRepository.SignOut", res, err); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE api_keys SET revoked_at = NOW() WHERE device_id = ? AND revoked_at IS NULL;`, id); err != nil {
			return fmt.Errorf("repository.DeviceRepository.SignOut: keys: %w", err)
		}
		if err := failUnreachable(ctx, tx, `r.device_id = ?`, id); err != nil {
			return fmt.Errorf("repository.DeviceRepository.SignOut: %w", err)
		}
		return nil
	})
}
