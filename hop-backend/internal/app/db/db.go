package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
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
// Table order matters: a table comes after the tables its foreign keys name.
// The schema is docs/internals.md, part 2. No seed runs: a new account has
// no resources until a device registers some.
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

	// A database made before Version 1 has the old shapes of resources and
	// rules, which CREATE TABLE IF NOT EXISTS would leave as they are. The
	// server does not start on it (docs/internals.md, part 2).
	if err = refuseOldSchema(conn); err != nil {
		return nil, err
	}

	// USERS --------
	// timezone is the user's IANA zone, stored and shown by /api/v1/me only
	// (docs/contract.md); everything stored/compared in the DB stays UTC
	// regardless.
	// google_sub is the Google account linked to the account (the ID token's
	// sub: case-sensitive ASCII, at most 255 characters). NULL for an account
	// with no Google account, and MySQL lets any number of NULLs share the
	// unique key. email is NULL for an account with none, for the same reason.
	// A database made before Google sign in keeps the column and key of the
	// sign in service it had before, unused: InitDB drops nothing, and new
	// rows leave that column NULL.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS users (
			id CHAR(36) PRIMARY KEY,
			username VARCHAR(255) UNIQUE NOT NULL,
			name VARCHAR(255) NOT NULL,
			email VARCHAR(255) UNIQUE NULL,
			password VARCHAR(255) NOT NULL,
			timezone VARCHAR(64) NOT NULL DEFAULT 'UTC',
			google_sub VARCHAR(255) CHARACTER SET ascii COLLATE ascii_bin NULL,
			max_open INT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE KEY uniq_users_google_sub (google_sub)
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
	if err = ensureColumn(conn, "users", "google_sub", "VARCHAR(255) CHARACTER SET ascii COLLATE ascii_bin NULL"); err != nil {
		return nil, err
	}
	if err = ensureColumn(conn, "users", "max_open", "INT NULL"); err != nil {
		return nil, err
	}
	// Databases made when email was NOT NULL: before, an account with no email
	// stored '', and a second one clashed with it on the unique key.
	if err = emptyToNull(conn, "users", "email", "VARCHAR(255) NULL"); err != nil {
		return nil, err
	}
	// One Google account opens at most one hop account: the database decides,
	// not a check before the insert.
	if err = ensureIndex(conn, "users", "uniq_users_google_sub",
		"UNIQUE KEY uniq_users_google_sub (google_sub)"); err != nil {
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

	// devices --------
	// One device of an owner: one install of a client (00-overview.md,
	// decision 40). ident is hop@username-devicename, fixed when it joins;
	// name is what Rename changes. Only the SHA-256 of the device credential
	// (hopd_...) is kept. last_seen is the last call made with it.
	if err = create(conn, `CREATE TABLE IF NOT EXISTS devices (
			id CHAR(36) PRIMARY KEY,
			owner_id CHAR(36) NOT NULL,
			ident VARCHAR(100) NOT NULL,
			name VARCHAR(60) NOT NULL,
			token_hash CHAR(64) NOT NULL,
			answer_requests TINYINT(1) NOT NULL DEFAULT 1,
			agents TEXT NULL,
			last_seen TIMESTAMP NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			removed_at TIMESTAMP NULL,
			UNIQUE KEY uniq_devices_ident (ident),
			UNIQUE KEY uniq_devices_token (token_hash),
			INDEX idx_devices_owner (owner_id, removed_at),
			FOREIGN KEY (owner_id) REFERENCES users(id)
		)`); err != nil {
		return nil, err
	}

	// resources, actions --------
	// The server half of a resource (02-resources.md): a file or folder in a
	// hop folder, or a custom resource, never a path. A name is unique among
	// the owner's live resources, and a key among its device's, through the
	// generated columns that are NULL once the resource is gone. Names are
	// compared with case and accents ignored, keys exactly, as client.Check
	// compares them: resume.md and résumé.md are two files. Every action
	// starts switched on (decision 37), but for those the owner did not pick
	// when approving a proposal: the server writes is_on when it adds one,
	// whatever the column's own default.
	if err = create(conn, `CREATE TABLE IF NOT EXISTS resources (
			id CHAR(36) PRIMARY KEY,
			owner_id CHAR(36) NOT NULL,
			device_id CHAR(36) NOT NULL,
			client_key VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin NOT NULL,
			name VARCHAR(255) NOT NULL,
			kind ENUM('file','folder','custom') NOT NULL,
			about VARCHAR(100) NOT NULL DEFAULT '',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			gone_at TIMESTAMP NULL,
			live_name VARCHAR(300) AS (IF(gone_at IS NULL, CONCAT(owner_id, '/', name), NULL)) STORED,
			live_key VARCHAR(300) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin AS (IF(gone_at IS NULL, CONCAT(device_id, '/', client_key), NULL)) STORED,
			UNIQUE KEY uniq_resources_live_name (live_name),
			UNIQUE KEY uniq_resources_live_key (live_key),
			INDEX idx_resources_owner (owner_id, gone_at),
			INDEX idx_resources_device (device_id, gone_at),
			FOREIGN KEY (owner_id) REFERENCES users(id),
			FOREIGN KEY (device_id) REFERENCES devices(id)
		)`); err != nil {
		return nil, err
	}
	if err = exactKeys(conn); err != nil {
		return nil, err
	}
	if err = create(conn, `CREATE TABLE IF NOT EXISTS actions (
			id BIGINT PRIMARY KEY AUTO_INCREMENT,
			resource_id CHAR(36) NOT NULL,
			name VARCHAR(64) NOT NULL,
			needs TEXT NOT NULL,
			gives TEXT NOT NULL,
			is_on TINYINT(1) NOT NULL DEFAULT 0,
			position INT NOT NULL,
			UNIQUE KEY uniq_actions (resource_id, name),
			FOREIGN KEY (resource_id) REFERENCES resources(id)
		)`); err != nil {
		return nil, err
	}

	// proposals --------
	// A custom resource an agent on a device drafted, kept for the owner to
	// read and answer on any device or the web (the custom resources build,
	// contract 5.1). body is the draft's server and actions as the device sent
	// them, and "on", the actions the owner picked when approving. A row is
	// kept after it is answered and never deleted.
	// resources.proposal_id is the proposal whose definition the device says
	// it runs; next_proposal is a newer one the owner approved and the device has
	// not registered yet, or NULL.
	if err = create(conn, `CREATE TABLE IF NOT EXISTS proposals (
			id CHAR(36) PRIMARY KEY,
			owner_id CHAR(36) NOT NULL,
			device_id CHAR(36) NOT NULL,
			agent VARCHAR(100) NOT NULL,
			kind ENUM('add','change') NOT NULL,
			client_key VARCHAR(255) NOT NULL,
			name VARCHAR(180) NOT NULL,
			body MEDIUMTEXT NOT NULL,
			state ENUM('waiting','approved','denied','replaced','gone') NOT NULL DEFAULT 'waiting',
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			decided_at TIMESTAMP NULL,
			INDEX idx_proposals_owner (owner_id, state, created_at),
			INDEX idx_proposals_device (device_id, state),
			INDEX idx_proposals_key (device_id, client_key, state),
			FOREIGN KEY (owner_id) REFERENCES users(id),
			FOREIGN KEY (device_id) REFERENCES devices(id)
		)`); err != nil {
		return nil, err
	}
	for _, c := range []string{"proposal_id", "next_proposal"} {
		if err = ensureColumn(conn, "resources", c, "CHAR(36) NULL"); err != nil {
			return nil, err
		}
	}

	// rules --------
	// One row per accepted rule (01-policy-addition.md, "How rules are
	// stored"): the owner's answer, given in advance, to a grant request from
	// one person. A row is never edited, only revoked. A bigger id was
	// accepted later, and the newest rule that covers the moment answers. A
	// NULL action is every action of the resource. Rule times are exact
	// moments, written with FROM_UNIXTIME(?) and read with
	// UNIX_TIMESTAMP(col); an empty ends_at is forever.
	if err = create(conn, `CREATE TABLE IF NOT EXISTS rules (
			id BIGINT PRIMARY KEY AUTO_INCREMENT,
			owner_id CHAR(36) NOT NULL,
			sender_id CHAR(36) NOT NULL,
			resource_id CHAR(36) NOT NULL,
			action VARCHAR(64) NULL,
			access ENUM('allow','deny') NOT NULL,
			starts_at TIMESTAMP NOT NULL,
			ends_at TIMESTAMP NULL,
			status ENUM('active','revoked') NOT NULL DEFAULT 'active',
			typed_sentence TEXT NOT NULL,
			card_sentence TEXT NOT NULL,
			card_parts TEXT NOT NULL,
			conversation_id CHAR(36) NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			revoked_at TIMESTAMP NULL,
			INDEX idx_rules_answer (owner_id, sender_id, resource_id, status, id)
		)`); err != nil {
		return nil, err
	}

	// grants --------
	// One person may do one action on one resource for a time (decision 33).
	// At most one open row for a time or forever per person, resource and
	// action: open_key is NULL once something ended the grant, and for a once
	// grant, which serves only its own request, so several may stand. A grant is
	// live while it is open, not used (once) and its ends_at, when it has one, is
	// ahead.
	if err = create(conn, `CREATE TABLE IF NOT EXISTS grants (
			id BIGINT PRIMARY KEY AUTO_INCREMENT,
			owner_id CHAR(36) NOT NULL,
			holder_id CHAR(36) NOT NULL,
			resource_id CHAR(36) NOT NULL,
			action VARCHAR(64) NOT NULL,
			period ENUM('once','span','forever') NOT NULL,
			ends_at TIMESTAMP NULL,
			used_at TIMESTAMP NULL,
			made_by ENUM('owner','rule') NOT NULL,
			rule_id BIGINT NULL,
			request_id CHAR(36) NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			ended_at TIMESTAMP NULL,
			end_reason ENUM('ran_out','revoked','rule_revoked','deny_rule','connection_removed','gone') NULL,
			`+openKey+`,
			UNIQUE KEY uniq_grants_open (open_key),
			INDEX idx_grants_owner (owner_id, ended_at),
			INDEX idx_grants_holder (holder_id, ended_at),
			INDEX idx_grants_rule (rule_id),
			FOREIGN KEY (owner_id) REFERENCES users(id),
			FOREIGN KEY (holder_id) REFERENCES users(id),
			FOREIGN KEY (resource_id) REFERENCES resources(id)
		)`); err != nil {
		return nil, err
	}
	if err = onceOutOfOpenKey(conn); err != nil {
		return nil, err
	}

	// requests, result_files --------
	// Every request an asker's agent sends (decision 31), which is also the
	// activity log; and the bytes of a read on their way to the asker, kept
	// until they expire.
	if err = create(conn, `CREATE TABLE IF NOT EXISTS requests (
			id CHAR(36) PRIMARY KEY,
			asker_id CHAR(36) NOT NULL,
			owner_id CHAR(36) NOT NULL,
			agent VARCHAR(100) NOT NULL DEFAULT '',
			resource_id CHAR(36) NULL,
			resource_name VARCHAR(255) NOT NULL,
			action VARCHAR(64) NOT NULL,
			inputs TEXT NOT NULL,
			same_key CHAR(64) NOT NULL,
			period ENUM('once','span','forever') NOT NULL,
			period_seconds INT NULL,
			state ENUM('waiting','allowed','denied','lapsed','ran','failed') NOT NULL,
			reason VARCHAR(32) NULL,
			basis ENUM('own','grant','rule','owner') NULL,
			rule_id BIGINT NULL,
			grant_id BIGINT NULL,
			device_id CHAR(36) NULL,
			question_no INT NULL,
			result_kind ENUM('text','file','version','fields') NULL,
			result_text TEXT NULL,
			result_name VARCHAR(255) NULL,
			told_at TIMESTAMP NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			decided_at TIMESTAMP NULL,
			sent_at TIMESTAMP NULL,
			done_at TIMESTAMP NULL,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			INDEX idx_requests_owner (owner_id, created_at),
			INDEX idx_requests_owner_state (owner_id, state),
			INDEX idx_requests_asker (asker_id, created_at),
			INDEX idx_requests_same (asker_id, owner_id, same_key),
			INDEX idx_requests_device (device_id, state),
			INDEX idx_requests_resource (resource_id, created_at),
			FOREIGN KEY (asker_id) REFERENCES users(id),
			FOREIGN KEY (owner_id) REFERENCES users(id),
			FOREIGN KEY (resource_id) REFERENCES resources(id)
		)`); err != nil {
		return nil, err
	}
	// Of a run its device took: may_have_run, a custom action's call may have
	// gone out; gives, what the action gave when it was sent, whatever it
	// becomes; detail, the device's own reason for a failure, for the owner.
	for _, c := range [][2]string{{"may_have_run", "TINYINT(1) NOT NULL DEFAULT 0"}, {"gives", "TEXT NULL"}, {"detail", "VARCHAR(500) NULL"}} {
		if err = ensureColumn(conn, "requests", c[0], c[1]); err != nil {
			return nil, err
		}
	}
	// A Revoke looks the requests up by their grant.
	if err = ensureIndex(conn, "requests", "idx_requests_grant", "INDEX idx_requests_grant (grant_id)"); err != nil {
		return nil, err
	}
	// A custom run taken before those columns were there has no gives, which is
	// always written with the mark: its call may have gone out too.
	if _, err = conn.ExecContext(context.Background(), `UPDATE requests r JOIN resources x ON x.id = r.resource_id SET r.may_have_run = 1
		WHERE x.kind = 'custom' AND r.sent_at IS NOT NULL AND r.gives IS NULL AND r.state IN ('allowed', 'ran') AND NOT r.may_have_run`); err != nil {
		return nil, err
	}
	if err = create(conn, `CREATE TABLE IF NOT EXISTS result_files (
			request_id CHAR(36) PRIMARY KEY,
			name VARCHAR(255) NOT NULL,
			data LONGBLOB NOT NULL,
			token_hash CHAR(64) NULL,
			expires_at TIMESTAMP NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE KEY uniq_result_files_token (token_hash),
			FOREIGN KEY (request_id) REFERENCES requests(id)
		)`); err != nil {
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

	// device_codes --------
	// CLI-login device flow (internal/app/device): `hop init` starts a login it
	// cannot finish on its own — it holds a device_secret nobody else has — and
	// the human approves the matching HOP-XXXXXX code in a browser that is
	// already signed in. Claiming it mints a token that adds one device to the
	// bound user's account, which is how an account with no password (made with
	// Google) can set up a device at all.
	//
	// Neither credential is stored in the clear (both SHA-256). user_id is NULL
	// until an approval binds an account, and deliberately carries NO foreign
	// key: the row is a transient handshake, not a user relation, and must be
	// insertable before any identity is known. Expiry (10 min) is enforced at
	// touch time by the WHERE clauses, so the 'expired' enum value is only ever
	// a label, never a written state. The janitor deletes a row an hour after it.
	// started_from is the address of the computer that started it, for the
	// approval page's warning; it is never shown.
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
	if err = ensureColumn(conn, "device_codes", "started_from", "VARCHAR(45) NOT NULL DEFAULT ''"); err != nil {
		return nil, err
	}
	if err = ensureIndex(conn, "device_codes", "idx_device_codes_expires", "INDEX idx_device_codes_expires (expires_at)"); err != nil {
		return nil, err
	}

	// oauth_clients --------
	// OAuth 2.1 clients for /mcp (docs/contract.md): MCP hosts that authenticate
	// with an access token instead of a static hop_ key — the only path the
	// no-custom-header UIs (claude.ai connectors, ChatGPT) can take. Registered
	// dynamically (RFC 7591 DCR); public clients (PKCE, no secret).
	// redirect_uris is a JSON array. The janitor deletes a client that nobody
	// allowed in 30 days.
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
	if err = ensureIndex(conn, "oauth_clients", "idx_oauth_clients_created", "INDEX idx_oauth_clients_created (created_at)"); err != nil {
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

	// oauth_requests --------
	// An agent's sign in that waits for its person on the app's page /allow: the
	// checked request of /oauth/authorize, under the SHA-256 of the id in the
	// page's address. It lasts 10 minutes and is answered once (used_at); the
	// janitor deletes it an hour later. state is the agent's own text, kept byte
	// for byte.
	if err = create(conn, `CREATE TABLE IF NOT EXISTS oauth_requests (
			id_hash CHAR(64) PRIMARY KEY,
			client_id CHAR(36) NOT NULL,
			redirect_uri VARCHAR(2048) NOT NULL,
			code_challenge VARCHAR(255) NOT NULL,
			scope VARCHAR(255) NOT NULL DEFAULT '',
			resource VARCHAR(2048) NOT NULL DEFAULT '',
			state BLOB NOT NULL,
			expires_at TIMESTAMP NOT NULL,
			used_at TIMESTAMP NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_oauth_requests_expires (expires_at),
			FOREIGN KEY (client_id) REFERENCES oauth_clients(client_id)
		)`); err != nil {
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

	// web_agents --------
	// An agent connected straight to the server over OAuth, with no device: one
	// row per person and OAuth client. The code exchange opens it, Disconnect
	// ends it (ended_at), and /mcp takes the client's tokens only while it is
	// open. A row is never deleted.
	if err = create(conn, `CREATE TABLE IF NOT EXISTS web_agents (
			id CHAR(36) PRIMARY KEY,
			user_id CHAR(36) NOT NULL,
			client_id CHAR(36) NOT NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			last_used_at TIMESTAMP NULL,
			last_asked_at TIMESTAMP NULL,
			ended_at TIMESTAMP NULL,
			UNIQUE KEY uniq_web_agents (user_id, client_id),
			FOREIGN KEY (user_id) REFERENCES users(id),
			FOREIGN KEY (client_id) REFERENCES oauth_clients(client_id)
		)`); err != nil {
		return nil, err
	}
	// The agents connected before this table was there stay connected: each has a
	// live refresh token, and its oldest one says since when. Only while the
	// table is empty, which it is once: every token made since comes with a row.
	if _, err = conn.ExecContext(context.Background(), `INSERT INTO web_agents (id, user_id, client_id, created_at)
		SELECT UUID(), user_id, client_id, MIN(created_at) FROM oauth_refresh_tokens
		WHERE NOT EXISTS (SELECT 1 FROM web_agents)
		GROUP BY user_id, client_id HAVING SUM(revoked = 0 AND expires_at > NOW()) > 0`); err != nil {
		return nil, err
	}

	// api_keys --------
	// Long-lived per-user credentials for the /mcp connection (hop "personal
	// access tokens"). The full key is shown once at creation; we persist only
	// its SHA-256 hash (key_hash, UNIQUE so validation is an O(1) lookup) plus a
	// short display prefix. A user may hold several (one per device), each
	// revocable independently (revoked_at). The sender's MCP client presents the
	// key as `Authorization: Bearer <key>`; see internal/app/mcp/auth.go.
	// device_id is the device whose credential made the key, as the client
	// makes Claude Code's: removing the device revokes it. NULL for a key made
	// with a web session.
	_, err = conn.ExecContext(
		context.Background(),
		`CREATE TABLE IF NOT EXISTS api_keys (
			id CHAR(36) PRIMARY KEY,
			user_id CHAR(36) NOT NULL,
			key_hash CHAR(64) NOT NULL UNIQUE,
			prefix VARCHAR(16) NOT NULL,
			label VARCHAR(100) NOT NULL DEFAULT '',
			device_id CHAR(36) NULL,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			last_used_at TIMESTAMP NULL,
			revoked_at TIMESTAMP NULL,
			INDEX idx_api_keys_device (device_id),
			FOREIGN KEY (user_id) REFERENCES users(id)
		)`,
	)
	if err != nil {
		return nil, err
	}
	if err = ensureColumn(conn, "api_keys", "device_id", "CHAR(36) NULL"); err != nil {
		return nil, err
	}
	if err = ensureIndex(conn, "api_keys", "idx_api_keys_device", "INDEX idx_api_keys_device (device_id)"); err != nil {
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
// "UNIQUE KEY uniq_users_google_sub (google_sub)", and indexName must be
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

// exactKeys makes a resources table from before keys were compared exactly
// compare them so. It runs once, and changes how keys compare, never a key or
// a row: keys that differed with case and accents ignored still differ.
func exactKeys(conn *sql.DB) error {
	var collation string
	err := conn.QueryRowContext(
		context.Background(),
		`SELECT COLLATION_NAME FROM information_schema.COLUMNS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'resources' AND COLUMN_NAME = 'live_key'`,
	).Scan(&collation)
	if err != nil || collation == "utf8mb4_0900_bin" {
		return err
	}
	_, err = conn.ExecContext(context.Background(), `ALTER TABLE resources
		MODIFY COLUMN client_key VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin NOT NULL,
		MODIFY COLUMN live_key VARCHAR(300) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_bin AS (IF(gone_at IS NULL, CONCAT(device_id, '/', client_key), NULL)) STORED`)
	return err
}

// openKey is the grants column that holds one open grant for a time or forever
// per person, resource and action.
const openKey = `open_key VARCHAR(140) AS (IF(ended_at IS NULL AND period <> 'once', CONCAT(holder_id, '/', resource_id, '/', action), NULL)) STORED`

// onceOutOfOpenKey makes a grants table whose open_key held once grants too
// leave them out. It runs once, and changes no grant.
func onceOutOfOpenKey(conn *sql.DB) error {
	var as string
	err := conn.QueryRowContext(
		context.Background(),
		`SELECT GENERATION_EXPRESSION FROM information_schema.COLUMNS
		 WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'grants' AND COLUMN_NAME = 'open_key'`,
	).Scan(&as)
	if err != nil || strings.Contains(as, "period") {
		return err
	}
	_, err = conn.ExecContext(context.Background(), `ALTER TABLE grants MODIFY COLUMN `+openKey)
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

// create runs one CREATE TABLE IF NOT EXISTS.
func create(conn *sql.DB, ddl string) error {
	_, err := conn.ExecContext(context.Background(), ddl)
	return err
}

// ErrOldSchema is InitDB's answer on a database made before Version 1.
var ErrOldSchema = errors.New(`db.InitDB: this database has the schema from before Version 1; drop it and create it again (docs/db.md, "Full reset")`)

// refuseOldSchema answers ErrOldSchema when resources exists without
// client_key, or rules without resource_id.
func refuseOldSchema(conn *sql.DB) error {
	for _, c := range [][2]string{{"resources", "client_key"}, {"rules", "resource_id"}} {
		var tables, columns int
		if err := conn.QueryRowContext(context.Background(),
			`SELECT (SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ?),
			        (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = ? AND COLUMN_NAME = ?)`,
			c[0], c[0], c[1]).Scan(&tables, &columns); err != nil {
			return fmt.Errorf("db.InitDB: schema check: %w", err)
		}
		if tables > 0 && columns == 0 {
			return ErrOldSchema
		}
	}
	return nil
}
