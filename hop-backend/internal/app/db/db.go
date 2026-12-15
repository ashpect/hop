package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"strings"

	_ "github.com/go-sql-driver/mysql"
)

// DB represents the database connection
type DB struct {
	conn *sql.DB
}

// InitDB initializes the MySQL database connection and creates tables if they don't exist
// dsn should be in the format: "user:password@tcp(host:port)/dbname"
// Returns a DB instance that can be used for database operations
//
// Table order matters: hops must exist before access_requests (FK), and
// everything referencing users comes after users. Schema reference: docs/db.md.
func InitDB(dsn string) (database *DB, err error) {
	conn, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}

	// Test the connection
	if err = conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, err
	}

	// Several server instances may start against the same database at once
	// (rolling deploys do this, and `go test ./...` runs the MySQL-backed
	// packages concurrently). The migrations below contain necessarily-racy
	// check-then-ALTER operations because MySQL lacks ADD COLUMN IF NOT EXISTS.
	// Serialize the complete schema pass with a database-scoped advisory lock.
	// A dedicated connection owns the lock while the pool performs the DDL.
	releaseSchemaLock, err := acquireSchemaInitLock(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	defer func() {
		releaseErr := releaseSchemaLock()
		if err == nil && releaseErr != nil {
			database = nil
			err = releaseErr
		}
		if err != nil {
			_ = conn.Close()
		}
	}()

	// USERS --------
	// timezone is the user's IANA zone, stored and shown by /api/v1/me only
	// (docs/contract.md); everything stored/compared in the DB stays UTC
	// regardless.
	// clerk_user_id is the external identity from "sign in with Google via
	// Clerk" (the Clerk `sub`). NULL for password accounts — and MySQL UNIQUE
	// treats NULLs as distinct, so every password account can coexist under
	// one unique index. email is NULL for an account with none (a Google
	// sign-in whose token carries no email), for the same reason.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS users (
			id CHAR(36) PRIMARY KEY,
			username VARCHAR(255) UNIQUE NOT NULL,
			name VARCHAR(255) NOT NULL,
			email VARCHAR(255) UNIQUE NULL,
			password VARCHAR(255) NOT NULL,
			timezone VARCHAR(64) NOT NULL DEFAULT 'UTC',
			clerk_user_id VARCHAR(64) NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE KEY uniq_users_clerk_user_id (clerk_user_id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// Databases created before these columns existed: CREATE TABLE IF NOT
	// EXISTS won't touch an existing table, so add them idempotently here
	// (MySQL has no ADD COLUMN IF NOT EXISTS).
	if err = ensureColumn(conn, "users", "timezone", "VARCHAR(64) NOT NULL DEFAULT 'UTC'"); err != nil {
		return nil, err
	}
	if err = ensureColumn(conn, "users", "clerk_user_id", "VARCHAR(64) NULL"); err != nil {
		return nil, err
	}
	// Databases made when email was NOT NULL: before, an account with no email
	// stored '', and a second one clashed with it on the unique key.
	if err = emptyToNull(conn, "users", "email", "VARCHAR(255) NULL"); err != nil {
		return nil, err
	}
	// The uniqueness is the whole security property: one Clerk identity maps
	// to at most one hop account, enforced by the DB rather than by a
	// check-then-insert race in the exchange handler.
	if err = ensureIndex(conn, "users", "uniq_users_clerk_user_id",
		"UNIQUE KEY uniq_users_clerk_user_id (clerk_user_id)"); err != nil {
		return nil, err
	}

	// RESOURCES --------
	// owner_id NULL = builtin taxonomy (calendar/file/reminder); non-NULL = a
	// user-defined custom type. Shadowing builtin/own names is forbidden, but
	// MySQL UNIQUE treats NULLs as distinct, so builtin-name uniqueness is
	// enforced by the seed query + the create-custom-type path, not the index.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS resource_types (
			id INT PRIMARY KEY AUTO_INCREMENT,
			owner_id CHAR(36) NULL,
			name VARCHAR(100) NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (owner_id, name),
			FOREIGN KEY (owner_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS resource_permissions (
			id INT PRIMARY KEY AUTO_INCREMENT,
			resource_type_id INT NOT NULL,
			name VARCHAR(100) NOT NULL,
			UNIQUE (resource_type_id, name),
			FOREIGN KEY (resource_type_id) REFERENCES resource_types(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// One row per (owner, type) — enforced; the unique key doubles as the
	// index the grant check needs.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS resources (
			id CHAR(36) PRIMARY KEY,
			resource_type_id INT NOT NULL,
			owner_id CHAR(36) NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE (owner_id, resource_type_id),
			FOREIGN KEY (resource_type_id) REFERENCES resource_types(id),
			FOREIGN KEY (owner_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// Access Levels --------
	// The authorization triple. Every grant carries a TTL (expires_at, UI
	// default 1h); the canonical auth check in docs/db.md filters on it.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS access_grants (
			user_id CHAR(36) NOT NULL,
			resource_id CHAR(36) NOT NULL,
			permission_id INT NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			expires_at TIMESTAMP NULL,
			PRIMARY KEY (user_id, resource_id, permission_id),
			FOREIGN KEY (user_id) REFERENCES users(id),
			FOREIGN KEY (resource_id) REFERENCES resources(id),
			FOREIGN KEY (permission_id) REFERENCES resource_permissions(id)
		)`,
	)
	if err != nil {
		return nil, err
	}
	// How each grant was made (00-overview.md decision 18): by the owner's
	// approval, or by a rule. rule_id lets revoking the rule revoke its grants.
	if err = ensureColumn(conn, "access_grants", "made_by", "ENUM('owner','rule') NOT NULL DEFAULT 'owner'"); err != nil {
		return nil, err
	}
	if err = ensureColumn(conn, "access_grants", "rule_id", "BIGINT NULL"); err != nil {
		return nil, err
	}
	if err = ensureIndex(conn, "access_grants", "idx_access_grants_rule", "INDEX idx_access_grants_rule (rule_id)"); err != nil {
		return nil, err
	}

	// Flow to verify access:
	// check_access(user_id, resource_id, permission_id)
	// then if resource_id.owner == user_id, okay, don't even check the access table
	// else the (user_id, resource_id, permission_id) row must exist AND not be expired.

	// hops --------
	// One row per hop_send call — failures included — tracking the full
	// lifecycle. Replaces the old audit_events table; doubles as the audit
	// feed and the dashboard hops view. Must be created before
	// access_requests (FK).
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS hops (
			id CHAR(36) PRIMARY KEY,
			from_user_id CHAR(36) NOT NULL,
			to_user_id CHAR(36) NULL,
			to_handle VARCHAR(255) NOT NULL,
			resource_id CHAR(36) NULL,
			resource_type VARCHAR(100) NULL,
			action VARCHAR(100) NULL,
			message TEXT NOT NULL,
			status ENUM('received','invalid','pending_approval','denied',
			            'dispatched','responded','declined','failed') NOT NULL,
			status_reason TEXT NULL,
			response_text TEXT NULL,
			artifact_count INT NOT NULL DEFAULT 0,
			callback_token_hash CHAR(64) NULL,
			callback_expires_at TIMESTAMP NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			INDEX idx_from_user (from_user_id, created_at),
			INDEX idx_to_user (to_user_id, created_at),
			FOREIGN KEY (from_user_id) REFERENCES users(id),
			FOREIGN KEY (to_user_id) REFERENCES users(id),
			FOREIGN KEY (resource_id) REFERENCES resources(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// Async dispatch (Case A agent receivers, docs/daemon.md §5): a
	// per-hop single-use callback credential. The token itself is never
	// stored — only its SHA-256 hash; callback_expires_at bounds its life.
	// Both cleared when the callback lands or the babysitter fails the hop.
	if err = ensureColumn(conn, "hops", "callback_token_hash", "CHAR(64) NULL"); err != nil {
		return nil, err
	}
	if err = ensureColumn(conn, "hops", "callback_expires_at", "TIMESTAMP NULL"); err != nil {
		return nil, err
	}

	// Pull transport (docs/daemon.md §3.5): hops to a pull daemon wait
	// in 'queued' until the daemon's long-poll claims them ('dispatched').
	// The enum member is appended at the end (metadata-only MODIFY).
	if err = ensureEnumMember(conn, "hops", "status", "queued",
		`ENUM('received','invalid','pending_approval','denied',
		      'dispatched','responded','declined','failed','queued') NOT NULL`); err != nil {
		return nil, err
	}
	// The cleaned instruction from classification, persisted for every
	// queued (pull) hop: the durable queue must carry what gets executed,
	// since delivery happens on a later request. message stays the raw audit
	// truth; push dispatches keep passing the instruction in-memory as before.
	if err = ensureColumn(conn, "hops", "instruction", "TEXT NULL"); err != nil {
		return nil, err
	}
	// A repeat that joined a waiting ask carries the ask's id here, so a
	// reject or a connection remove refuses it with the hop that filed the
	// ask. No FK: the row is cleaned up by status, not cascade.
	if err = ensureColumn(conn, "hops", "approval_request_id", "CHAR(36) NULL"); err != nil {
		return nil, err
	}
	// Decision basis: WHY the hop was allowed or denied, as a row the
	// dashboard can show — "owner", "grant:direct", "rule:<id>" (a rule
	// answered), "baseline-injection", "owner-reject" (the owner rejected
	// its ask), "connection-removed" (a remove rejected its ask),
	// "owner-approve" (the owner approved its ask: it still waits, and the
	// sender sends it again). NULL for hops that never reached a decision
	// (invalid/failed pre-check, or still waiting for the owner) and for a
	// not-connected refusal.
	if err = ensureColumn(conn, "hops", "decision_basis", "VARCHAR(191) NULL"); err != nil {
		return nil, err
	}
	// Pending-approval queue, surfaced as pending toggles on the dashboard.
	// hop_id links back to the hop that triggered the request. App rule: one
	// pending row per (requester, resource, permission) — reuse, don't insert.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS access_requests (
			id CHAR(36) PRIMARY KEY,
			hop_id CHAR(36) NULL,
			requester_id CHAR(36) NOT NULL,
			resource_id CHAR(36) NOT NULL,
			permission_id INT NOT NULL,
			status ENUM('pending','approved','rejected') NOT NULL,
			approver_id CHAR(36) NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			decided_at TIMESTAMP NULL,
			FOREIGN KEY (hop_id) REFERENCES hops(id),
			FOREIGN KEY (requester_id) REFERENCES users(id),
			FOREIGN KEY (resource_id) REFERENCES resources(id),
			FOREIGN KEY (permission_id) REFERENCES resource_permissions(id),
			FOREIGN KEY (approver_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}
	// When a pull daemon's poll handed the ask out for the owner's
	// notification. The statement that claims an ask sets it, so each ask is
	// handed out once. NULL until then.
	if err = ensureColumn(conn, "access_requests", "notified_at", "TIMESTAMP NULL"); err != nil {
		return nil, err
	}

	// connections --------
	// One row per pair of people, whoever asked, the smaller user id first
	// (the CHECK also refuses a person paired with themselves). Only a
	// connection can ask for access. Decline, cancel and remove delete the row.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS connections (
			id BIGINT PRIMARY KEY AUTO_INCREMENT,
			user_low CHAR(36) NOT NULL,
			user_high CHAR(36) NOT NULL,
			requested_by CHAR(36) NOT NULL,
			status ENUM('pending','accepted') NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			accepted_at TIMESTAMP NULL,
			UNIQUE KEY uniq_connections_pair (user_low, user_high),
			INDEX idx_connections_high (user_high),
			CONSTRAINT chk_connections_order CHECK (user_low < user_high)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// rules --------
	// One row per accepted rule (01-policy-addition.md "How rules are
	// stored"): the owner's answer, given in advance, to a grant request from
	// one person. A row is never edited, only revoked. A bigger id was accepted
	// later, and the newest rule that covers the moment answers. Rule times are
	// exact moments, written with FROM_UNIXTIME(?) and read with
	// UNIX_TIMESTAMP(col), so the session time zone never shifts them; an empty
	// ends_at is forever (11-data.md). The index is what the answer query
	// reads. No foreign keys: the plan lists none.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS rules (
			id BIGINT PRIMARY KEY AUTO_INCREMENT,
			owner_id CHAR(36) NOT NULL,
			sender_id CHAR(36) NOT NULL,
			resource_type VARCHAR(100) NOT NULL,
			permission VARCHAR(100) NOT NULL,
			access ENUM('allow','deny') NOT NULL,
			starts_at TIMESTAMP NOT NULL,
			ends_at TIMESTAMP NULL,
			status ENUM('active','revoked') NOT NULL DEFAULT 'active',
			typed_sentence TEXT NOT NULL,
			card_sentence TEXT NOT NULL,
			conversation_id CHAR(36) NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			revoked_at TIMESTAMP NULL,
			INDEX idx_rules_answer (owner_id, sender_id, resource_type, permission, status, id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// rule_conversations, rule_messages --------
	// The owner's rule conversation (11-data.md): the flow's saved state and
	// the pause it waits at, and the chat as the owner sees it, rows only
	// added. open_owner holds one open conversation per owner: a second open
	// row for the same owner fails its unique key. pause_id is empty while a
	// turn runs; the claim (pause_id = NULL) stamps updated_at, which the
	// dead-turn close reads, so updated_at also needs its default at INSERT.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS rule_conversations (
			id CHAR(36) PRIMARY KEY,
			owner_id CHAR(36) NOT NULL,
			status ENUM('open','saved','given_up','closed') NOT NULL DEFAULT 'open',
			pause_id VARCHAR(64) NULL,
			waiting_for ENUM('reply','decision') NULL,
			card_id CHAR(36) NULL,
			prompt_hash CHAR(64) NOT NULL,
			state MEDIUMBLOB NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			open_owner CHAR(36) AS (IF(status = 'open', owner_id, NULL)) STORED,
			UNIQUE KEY uniq_rule_conversations_open_owner (open_owner),
			INDEX idx_rule_conversations_owner (owner_id)
		)`,
	)
	if err != nil {
		return nil, err
	}
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS rule_messages (
			id BIGINT PRIMARY KEY AUTO_INCREMENT,
			conversation_id CHAR(36) NOT NULL,
			role ENUM('owner','hop') NOT NULL,
			kind ENUM('text','card','done','give_up') NOT NULL,
			body TEXT NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_rule_messages_conversation (conversation_id, id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// daemons --------
	// Each user has exactly one receiver daemon endpoint URL. PK on user_id.
	// secret is generated at registration, shown once on the dashboard, and
	// presented by the server as X-Hop-Secret on every dispatch — so it must
	// stay recoverable: sealed at rest by the daemon repo (internal/app/crypto,
	// AES-256-GCM, enc:v1: prefix; dev pass-through when ENCRYPTION_KEY is
	// unset). HMAC request signing is the v2 upgrade. Contract:
	// docs/daemon.md. last_seen is updated after each successful dispatch.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS daemons (
			user_id CHAR(36) PRIMARY KEY,
			endpoint_url VARCHAR(2048) NOT NULL,
			secret VARCHAR(255) NOT NULL,
			kind ENUM('daemon','agent') NOT NULL DEFAULT 'daemon',
			adapter ENUM('generic','openclaw','hermes') NOT NULL DEFAULT 'generic',
			mode ENUM('sync','async') NOT NULL DEFAULT 'sync',
			inbound_token VARCHAR(512) NOT NULL DEFAULT '',
			last_seen TIMESTAMP NULL,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			FOREIGN KEY (user_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}
	// daemons.kind distinguishes what the endpoint IS: 'daemon' = the hop-daemon
	// (Case B wire contract, POST {url}/hop with schema_version), 'agent' = a
	// bare agent webhook (Case A — the server's checks are the only layer;
	// dispatch POSTs the generic instruction payload to the URL as registered).
	// ensureColumn backfills DBs created before the column shipped.
	if err = ensureColumn(conn, "daemons", "kind", "ENUM('daemon','agent') NOT NULL DEFAULT 'daemon'"); err != nil {
		return nil, err
	}
	// The connector adapter model (docs/daemon.md §5), kind='agent' only:
	// adapter selects the trigger's payload/auth/path flavor, mode whether the
	// reply comes in the HTTP response (sync) or via the per-hop callback
	// (async — openclaw). inbound_token is the AGENT'S own trigger credential
	// (OpenClaw hooks.token / Hermes API_SERVER_KEY), presented in the
	// adapter's scheme; sealed at rest like secret (internal/app/crypto,
	// same trust level).
	if err = ensureColumn(conn, "daemons", "adapter", "ENUM('generic','openclaw','hermes') NOT NULL DEFAULT 'generic'"); err != nil {
		return nil, err
	}
	if err = ensureColumn(conn, "daemons", "mode", "ENUM('sync','async') NOT NULL DEFAULT 'sync'"); err != nil {
		return nil, err
	}
	if err = ensureColumn(conn, "daemons", "inbound_token", "VARCHAR(512) NOT NULL DEFAULT ''"); err != nil {
		return nil, err
	}
	// transport: how dispatch reaches this receiver. 'push' = the server POSTs
	// to endpoint_url (daemons and agent webhooks); 'pull' = the daemon dials
	// OUT with a secret-authed long-poll (GET /api/v1/daemon/jobs) — the
	// laptop-behind-NAT answer (docs/daemon.md §3.5). Pull rows keep
	// endpoint_url = '' (nothing to dial).
	if err = ensureColumn(conn, "daemons", "transport", "ENUM('push','pull') NOT NULL DEFAULT 'push'"); err != nil {
		return nil, err
	}
	// Encrypt-at-rest widens these presented-secret columns: an AES-256-GCM
	// sealed value is longer than the plaintext it replaces. Idempotent — only
	// MODIFYs a column that is currently narrower (DBs created before
	// encrypt-at-rest had secret VARCHAR(64), inbound_token VARCHAR(255)).
	if err = widenVarchar(conn, "daemons", "secret", 255, "VARCHAR(255) NOT NULL"); err != nil {
		return nil, err
	}
	if err = widenVarchar(conn, "daemons", "inbound_token", 512, "VARCHAR(512) NOT NULL DEFAULT ''"); err != nil {
		return nil, err
	}

	// daemon_capabilities --------
	// The receiver agent's self-reported tool manifest (hop_sync_capabilities,
	// docs/db.md). ADVISORY ONLY — never consulted by the grant check, and
	// nothing else reads it either. mapped_type is the builtin resource
	// type a curated table matched the tool onto (NULL = unmapped, recorded
	// raw for the owner to review). Re-sync replaces the whole set.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS daemon_capabilities (
			user_id CHAR(36) NOT NULL,
			tool_name VARCHAR(255) NOT NULL,
			description TEXT NULL,
			mapped_type VARCHAR(100) NULL,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			PRIMARY KEY (user_id, tool_name),
			FOREIGN KEY (user_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// pairing_codes --------
	// Short-lived device-flow-style codes (docs/contract.md): the
	// dashboard mints one (HOP-XXXXXX) for a logged-in user; the connecting
	// agent exchanges it at POST /api/v1/pair/claim for a freshly minted
	// hop_ API key, so the raw key never rides the paste-prompt. Only the
	// SHA-256 hash of the code is stored; single-use (status flip), TTL'd.
	// api_key_id records which key a claim produced (audit / status view).
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS pairing_codes (
			id CHAR(36) PRIMARY KEY,
			user_id CHAR(36) NOT NULL,
			code_hash CHAR(64) NOT NULL UNIQUE,
			status ENUM('pending','claimed','expired') NOT NULL DEFAULT 'pending',
			api_key_id CHAR(36) NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			expires_at TIMESTAMP NOT NULL,
			claimed_at TIMESTAMP NULL,
			INDEX idx_pairing_user (user_id, status),
			FOREIGN KEY (user_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// device_codes --------
	// CLI-login device flow (internal/app/device): `hop init` starts a login it
	// cannot finish on its own — it holds a device_secret nobody else has — and
	// the human approves the matching HOP-XXXXXX code in a browser that is
	// already signed in. Claiming it mints a normal web session for the bound
	// user, which is how a PASSWORDLESS account (Google/Clerk) can onboard a
	// daemon at all.
	//
	// Neither credential is stored in the clear (both SHA-256). user_id is NULL
	// until an approval binds an account, and deliberately carries NO foreign
	// key: the row is a transient handshake, not a user relation, and must be
	// insertable before any identity is known. Expiry (10 min) is enforced at
	// touch time by the WHERE clauses, so there is no janitor and the 'expired'
	// enum value is only ever a label, never a written state.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS device_codes (
			id CHAR(36) PRIMARY KEY,
			user_code_hash CHAR(64) NOT NULL UNIQUE,
			device_secret_hash CHAR(64) NOT NULL,
			status ENUM('pending','approved','denied','claimed','expired') NOT NULL DEFAULT 'pending',
			user_id CHAR(36) NULL,
			hostname VARCHAR(120) NOT NULL DEFAULT '',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			expires_at TIMESTAMP NOT NULL,
			approved_at TIMESTAMP NULL,
			INDEX idx_device_user (user_id, status)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// oauth_clients --------
	// OAuth 2.1 clients for /mcp (docs/contract.md): MCP hosts that authenticate
	// with an access token instead of a static hop_ key — the only path the
	// no-custom-header UIs (claude.ai connectors, ChatGPT) can take. Registered
	// dynamically (RFC 7591 DCR); public clients (PKCE, no secret).
	// redirect_uris is a JSON array.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS oauth_clients (
			client_id CHAR(36) PRIMARY KEY,
			redirect_uris TEXT NOT NULL,
			client_name VARCHAR(255) NOT NULL DEFAULT '',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`,
	)
	if err != nil {
		return nil, err
	}

	// oauth_codes --------
	// Short-lived authorization codes (RFC 6749 + PKCE S256). Only the SHA-256
	// hash is stored; single-use (consumed flag flipped atomically), bound to
	// the client, redirect_uri, PKCE challenge, user, scope, and resource.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS oauth_codes (
			code_hash CHAR(64) PRIMARY KEY,
			client_id CHAR(36) NOT NULL,
			user_id CHAR(36) NOT NULL,
			redirect_uri VARCHAR(2048) NOT NULL,
			code_challenge VARCHAR(255) NOT NULL,
			scope VARCHAR(255) NOT NULL DEFAULT '',
			resource VARCHAR(2048) NOT NULL DEFAULT '',
			consumed TINYINT NOT NULL DEFAULT 0,
			expires_at TIMESTAMP NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (client_id) REFERENCES oauth_clients(client_id),
			FOREIGN KEY (user_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// oauth_refresh_tokens --------
	// Long-lived refresh tokens (opaque, SHA-256-hashed). Rotated on use
	// (revoked flag) so a stolen refresh token is single-use.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS oauth_refresh_tokens (
			token_hash CHAR(64) PRIMARY KEY,
			client_id CHAR(36) NOT NULL,
			user_id CHAR(36) NOT NULL,
			scope VARCHAR(255) NOT NULL DEFAULT '',
			resource VARCHAR(2048) NOT NULL DEFAULT '',
			revoked TINYINT NOT NULL DEFAULT 0,
			expires_at TIMESTAMP NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (client_id) REFERENCES oauth_clients(client_id),
			FOREIGN KEY (user_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	// api_keys --------
	// Long-lived per-user credentials for the /mcp connection (hop "personal
	// access tokens"). The full key is shown once at creation; we persist only
	// its SHA-256 hash (key_hash, UNIQUE so validation is an O(1) lookup) plus a
	// short display prefix. A user may hold several (one per device), each
	// revocable independently (revoked_at). The sender's MCP client presents the
	// key as `Authorization: Bearer <key>`; see internal/app/mcp/hop_send.go.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS api_keys (
			id CHAR(36) PRIMARY KEY,
			user_id CHAR(36) NOT NULL,
			key_hash CHAR(64) NOT NULL UNIQUE,
			prefix VARCHAR(16) NOT NULL,
			label VARCHAR(100) NOT NULL DEFAULT '',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			last_used_at TIMESTAMP NULL,
			revoked_at TIMESTAMP NULL,
			FOREIGN KEY (user_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}

	return &DB{conn: conn}, nil
}

const schemaInitLockTimeoutSeconds = 30

// acquireSchemaInitLock holds a MySQL named lock on a dedicated session until
// the returned release function is called. The lock name is derived from the
// active database so independent databases on the same MySQL server do not
// block one another.
func acquireSchemaInitLock(conn *sql.DB) (func() error, error) {
	ctx := context.Background()
	lockConn, err := conn.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("reserve schema-lock connection: %w", err)
	}

	var databaseName string
	if err := lockConn.QueryRowContext(ctx, `SELECT DATABASE()`).Scan(&databaseName); err != nil {
		_ = lockConn.Close()
		return nil, fmt.Errorf("resolve schema-lock database: %w", err)
	}
	if databaseName == "" {
		_ = lockConn.Close()
		return nil, fmt.Errorf("resolve schema-lock database: DSN has no database name")
	}

	digest := sha256.Sum256([]byte(databaseName))
	lockName := fmt.Sprintf("hop:schema:%x", digest[:16])
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(
		ctx,
		`SELECT GET_LOCK(?, ?)`,
		lockName,
		schemaInitLockTimeoutSeconds,
	).Scan(&acquired); err != nil {
		_ = lockConn.Close()
		return nil, fmt.Errorf("acquire schema lock: %w", err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		_ = lockConn.Close()
		return nil, fmt.Errorf("acquire schema lock: timed out after %d seconds", schemaInitLockTimeoutSeconds)
	}

	return func() error {
		defer lockConn.Close()
		var released sql.NullInt64
		if err := lockConn.QueryRowContext(ctx, `SELECT RELEASE_LOCK(?)`, lockName).Scan(&released); err != nil {
			return fmt.Errorf("release schema lock: %w", err)
		}
		if !released.Valid || released.Int64 != 1 {
			return fmt.Errorf("release schema lock: lock was not owned by this session")
		}
		return nil
	}, nil
}

// ensureColumn adds a column to an existing table if it's missing. MySQL has
// no ADD COLUMN IF NOT EXISTS, so existence is checked via information_schema
// first; the check + ALTER run on every boot and are idempotent.
func ensureColumn(conn *sql.DB, table, column, definition string) error {
	var n int
	err := conn.QueryRowContext(
		context.Background(),
		`SELECT COUNT(*) FROM information_schema.COLUMNS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`,
		table, column,
	).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err = conn.ExecContext(
		context.Background(),
		`ALTER TABLE `+table+` ADD COLUMN `+column+` `+definition,
	)
	return err
}

// ensureIndex adds a named index to an existing table if it's missing. MySQL
// has no CREATE INDEX IF NOT EXISTS, so existence is checked via
// information_schema.STATISTICS first; the check + ALTER run on every boot and
// are idempotent. definition is the full index clause the ALTER appends, e.g.
// "UNIQUE KEY uniq_users_clerk_user_id (clerk_user_id)" — indexName must be
// the name inside it (that's what the guard looks for).
func ensureIndex(conn *sql.DB, table, indexName, definition string) error {
	var n int
	err := conn.QueryRowContext(
		context.Background(),
		`SELECT COUNT(*) FROM information_schema.STATISTICS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND INDEX_NAME = ?`,
		table, indexName,
	).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err = conn.ExecContext(
		context.Background(),
		`ALTER TABLE `+table+` ADD `+definition,
	)
	return err
}

// ensureEnumMember widens an ENUM column to include member by re-declaring
// it with definition. Guarded by an information_schema COLUMN_TYPE check so
// the ALTER runs once (same idempotence pattern as ensureColumn; append-at-
// end enum MODIFYs are metadata-only in MySQL).
func ensureEnumMember(conn *sql.DB, table, column, member, definition string) error {
	var colType string
	err := conn.QueryRowContext(
		context.Background(),
		`SELECT COLUMN_TYPE FROM information_schema.COLUMNS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`,
		table, column,
	).Scan(&colType)
	if err != nil {
		return err
	}
	if strings.Contains(colType, "'"+member+"'") {
		return nil
	}
	_, err = conn.ExecContext(
		context.Background(),
		`ALTER TABLE `+table+` MODIFY COLUMN `+column+` `+definition,
	)
	return err
}

// widenVarchar MODIFYs a VARCHAR column up to minLen when it is currently
// narrower. MySQL has no idempotent widen, so existence/width is checked via
// information_schema first; the check + optional ALTER run every boot and are
// a no-op once the column is already wide enough. definition is the full
// column spec used in the MODIFY (type + NOT NULL/DEFAULT), matching CREATE.
func widenVarchar(conn *sql.DB, table, column string, minLen int, definition string) error {
	var current sql.NullInt64
	err := conn.QueryRowContext(
		context.Background(),
		`SELECT CHARACTER_MAXIMUM_LENGTH FROM information_schema.COLUMNS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`,
		table, column,
	).Scan(&current)
	if err != nil {
		return err
	}
	if current.Valid && current.Int64 >= int64(minLen) {
		return nil
	}
	_, err = conn.ExecContext(
		context.Background(),
		`ALTER TABLE `+table+` MODIFY COLUMN `+column+` `+definition,
	)
	return err
}

// emptyToNull lets a NOT NULL column hold NULL (definition is its new spec)
// and turns its empty strings into NULL. It runs once: a later boot finds the
// column nullable and does nothing. A unique key on the column stays, and then
// takes any number of rows with no value.
func emptyToNull(conn *sql.DB, table, column, definition string) error {
	var nullable string
	err := conn.QueryRowContext(
		context.Background(),
		`SELECT IS_NULLABLE FROM information_schema.COLUMNS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?`,
		table, column,
	).Scan(&nullable)
	if err != nil || nullable == "YES" {
		return err
	}
	if _, err := conn.ExecContext(context.Background(),
		`ALTER TABLE `+table+` MODIFY COLUMN `+column+` `+definition); err != nil {
		return err
	}
	_, err = conn.ExecContext(context.Background(),
		`UPDATE `+table+` SET `+column+` = NULL WHERE `+column+` = ''`)
	return err
}

// Close closes the database connection
func (d *DB) Close() error {
	return d.conn.Close()
}

// Conn returns the underlying sql.DB connection (for advanced use cases)
func (d *DB) Conn() *sql.DB {
	return d.conn
}

// PopulateDefaultResources seeds the builtin resource taxonomy (owner_id NULL).
// Receivers decide how to back each type concretely — the hop server only
// deals in these abstract names.
//
// INSERT IGNORE can't be used here: UNIQUE(owner_id, name) treats NULL-owner
// rows as distinct in MySQL, so IGNORE would duplicate the builtins on every
// boot. The NOT EXISTS guard makes the seed idempotent instead.
func (d *DB) PopulateDefaultResources() error {
	_, err := d.conn.ExecContext(
		context.Background(),
		`INSERT INTO resource_types (owner_id, name)
		 SELECT NULL, t.name
		 FROM (SELECT 'calendar' AS name
		       UNION ALL SELECT 'documents'
		       UNION ALL SELECT 'reminder'
		       UNION ALL SELECT 'notes'
		       UNION ALL SELECT 'contacts') t
		 WHERE NOT EXISTS (
		     SELECT 1 FROM resource_types rt
		     WHERE rt.owner_id IS NULL AND rt.name = t.name
		 )`,
	)
	if err != nil {
		return err
	}
	return nil
}

// PopulateDefaultPermissions seeds the verbs for each builtin resource type.
// Verbs are per-type data, not a hardcoded pair — contacts is read-only by
// design (delegated writes to someone's address book make no sense).
// Relies on the resource_types rows seeded by PopulateDefaultResources.
// INSERT IGNORE is safe here: (resource_type_id, name) are both NOT NULL.
func (d *DB) PopulateDefaultPermissions() error {
	_, err := d.conn.ExecContext(
		context.Background(),
		`INSERT IGNORE INTO resource_permissions (resource_type_id, name)
		 SELECT rt.id, p.perm
		 FROM resource_types rt
		 JOIN (
		     SELECT 'calendar' AS tname, 'read' AS perm
		     UNION ALL SELECT 'calendar', 'write'
		     UNION ALL SELECT 'documents', 'read'
		     UNION ALL SELECT 'documents', 'write'
		     UNION ALL SELECT 'reminder', 'read'
		     UNION ALL SELECT 'reminder', 'write'
		     UNION ALL SELECT 'notes', 'read'
		     UNION ALL SELECT 'notes', 'write'
		     UNION ALL SELECT 'contacts', 'read'
		 ) p ON p.tname = rt.name
		 WHERE rt.owner_id IS NULL`,
	)
	if err != nil {
		return err
	}
	return nil
}

// PopulateDefaultUserResources backfills a resources row for every
// (user × builtin type) pair that is missing — so every user automatically
// "has" the builtin resources others can be granted access to. Runs on every
// boot; idempotent and self-healing (covers users whose registration-time
// provisioning failed). Registration-time provisioning for new users lives in
// repository.ResourceRepository.EnsureDefaultResources.
func (d *DB) PopulateDefaultUserResources() error {
	_, err := d.conn.ExecContext(
		context.Background(),
		`INSERT INTO resources (id, resource_type_id, owner_id)
		 SELECT UUID(), rt.id, u.id
		 FROM users u
		 CROSS JOIN resource_types rt
		 WHERE rt.owner_id IS NULL
		   AND NOT EXISTS (
		       SELECT 1 FROM resources r
		       WHERE r.owner_id = u.id AND r.resource_type_id = rt.id
		   )`,
	)
	if err != nil {
		return err
	}
	return nil
}
