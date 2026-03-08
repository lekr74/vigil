package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS hosts (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    hostname        TEXT UNIQUE NOT NULL,
    display_name    TEXT,
    description     TEXT,
    tags            TEXT,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS service_groups (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT UNIQUE NOT NULL,
    display_name    TEXT,
    description     TEXT,
    icon            TEXT,
    sort_order      INTEGER DEFAULT 0,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS service_definitions (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT UNIQUE NOT NULL,
    type            TEXT NOT NULL,
    category        TEXT NOT NULL DEFAULT 'provider',
    group_id        INTEGER REFERENCES service_groups(id) ON DELETE SET NULL,
    display_name    TEXT,
    config          TEXT,
    enabled         BOOLEAN DEFAULT true,
    check_interval  INTEGER DEFAULT 300,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS host_expectations (
    host_id         INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    expected        BOOLEAN DEFAULT true,
    PRIMARY KEY (host_id, service_id)
);

CREATE TABLE IF NOT EXISTS host_aliases (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id         INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
    alias           TEXT NOT NULL,
    source          TEXT,
    UNIQUE(alias, source)
);

CREATE TABLE IF NOT EXISTS check_latest (
    host_id         INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    present         BOOLEAN NOT NULL,
    metadata        TEXT,
    checked_at      TIMESTAMP,
    PRIMARY KEY (host_id, service_id)
);

CREATE TABLE IF NOT EXISTS sentinels (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT UNIQUE NOT NULL,
    display_name    TEXT,
    location        TEXT,
    auth_token      TEXT NOT NULL,
    last_seen       TIMESTAMP,
    enabled         BOOLEAN DEFAULT true,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS active_check_latest (
    host_id         INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    sentinel_id     INTEGER REFERENCES sentinels(id) ON DELETE CASCADE,
    success         BOOLEAN NOT NULL,
    latency_ms      REAL,
    message         TEXT,
    metadata        TEXT,
    checked_at      TIMESTAMP,
    PRIMARY KEY (host_id, service_id, sentinel_id)
);

CREATE TABLE IF NOT EXISTS sentinel_assignments (
    sentinel_id     INTEGER REFERENCES sentinels(id) ON DELETE CASCADE,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    PRIMARY KEY (sentinel_id, service_id)
);

CREATE TABLE IF NOT EXISTS discovered_hosts (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    identifier      TEXT NOT NULL,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    metadata        TEXT,
    first_seen      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    dismissed       BOOLEAN DEFAULT false,
    UNIQUE(identifier, service_id)
);

CREATE TABLE IF NOT EXISTS audit_log (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    username        TEXT,
    action          TEXT NOT NULL,
    target          TEXT,
    details         TEXT,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_hosts_tags ON hosts(tags);
CREATE INDEX IF NOT EXISTS idx_check_latest_present ON check_latest(present);
CREATE INDEX IF NOT EXISTS idx_check_latest_service ON check_latest(service_id);
CREATE INDEX IF NOT EXISTS idx_active_check_latest_service ON active_check_latest(service_id);
CREATE INDEX IF NOT EXISTS idx_active_check_latest_sentinel ON active_check_latest(sentinel_id);
CREATE INDEX IF NOT EXISTS idx_host_aliases_alias ON host_aliases(alias);
CREATE INDEX IF NOT EXISTS idx_host_expectations_service ON host_expectations(service_id);
CREATE INDEX IF NOT EXISTS idx_service_definitions_group ON service_definitions(group_id);
CREATE INDEX IF NOT EXISTS idx_service_definitions_category ON service_definitions(category);
CREATE INDEX IF NOT EXISTS idx_audit_log_created_at ON audit_log(created_at);
CREATE INDEX IF NOT EXISTS idx_audit_log_username ON audit_log(username);
CREATE INDEX IF NOT EXISTS idx_discovered_hosts_dismissed ON discovered_hosts(dismissed);
CREATE INDEX IF NOT EXISTS idx_sentinels_enabled ON sentinels(enabled);
`

func Open(dbPath string) (*sql.DB, error) {
	dsn := fmt.Sprintf("file:%s", dbPath)

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("db: failed to open: %w", err)
	}

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	// Configure SQLite pragmas explicitly (DSN params not reliable with modernc.org/sqlite)
	pragmas := []string{
		"PRAGMA journal_mode=wal",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			return nil, fmt.Errorf("db: failed to set %s: %w", p, err)
		}
	}

	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		return nil, fmt.Errorf("db: failed to check journal_mode: %w", err)
	}
	if journalMode != "wal" {
		return nil, fmt.Errorf("db: WAL mode not active, got %s", journalMode)
	}

	var fkEnabled int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&fkEnabled); err != nil {
		return nil, fmt.Errorf("db: failed to check foreign_keys: %w", err)
	}
	if fkEnabled != 1 {
		return nil, fmt.Errorf("db: foreign_keys not enabled")
	}

	// Restrict DB file permissions (owner-only read/write)
	if err := os.Chmod(dbPath, 0600); err != nil {
		slog.Warn("db: failed to set file permissions", "path", dbPath, "error", err)
	}

	slog.Info("database opened", "path", dbPath, "journal_mode", journalMode, "foreign_keys", fkEnabled)

	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("db: failed to run migrations: %w", err)
	}

	// Apply incremental migrations
	applyMigrations(db)

	slog.Info("database migrations applied")
	return db, nil
}

func applyMigrations(db *sql.DB) {
	// Add group_id column to hosts if it doesn't exist
	var count int
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('hosts') WHERE name = 'group_id'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE hosts ADD COLUMN group_id INTEGER REFERENCES service_groups(id) ON DELETE SET NULL`)
		db.Exec(`CREATE INDEX IF NOT EXISTS idx_hosts_group ON hosts(group_id)`)
		slog.Info("migration: added group_id to hosts")
	}

	// Add mandatory column to service_definitions if it doesn't exist (default true for backcompat)
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('service_definitions') WHERE name = 'mandatory'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE service_definitions ADD COLUMN mandatory BOOLEAN DEFAULT true`)
		slog.Info("migration: added mandatory to service_definitions")
	}

	// Create active_checks table
	db.Exec(`CREATE TABLE IF NOT EXISTS active_checks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		service_id INTEGER REFERENCES service_definitions(id) ON DELETE SET NULL,
		plugin_type TEXT NOT NULL,
		target TEXT NOT NULL,
		config TEXT NOT NULL DEFAULT '{}',
		conditions TEXT NOT NULL DEFAULT '',
		check_interval INTEGER NOT NULL DEFAULT 300,
		timeout INTEGER NOT NULL DEFAULT 10,
		enabled BOOLEAN NOT NULL DEFAULT true,
		next_run_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(host_id, plugin_type, target)
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_ac_next_run ON active_checks(next_run_at)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_ac_host ON active_checks(host_id)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_ac_service ON active_checks(service_id)`)
	slog.Info("migration: ensured active_checks table")

	// Migrate active_checks: make service_id nullable and change UNIQUE constraint
	// Check if the old NOT NULL constraint is still in place
	var notNull int
	db.QueryRow(`SELECT "notnull" FROM pragma_table_info('active_checks') WHERE name = 'service_id'`).Scan(&notNull)
	if notNull == 1 {
		slog.Info("migration: migrating active_checks to nullable service_id")
		// Must drop active_check_results first (FK references active_checks)
		db.Exec(`DROP TABLE IF EXISTS active_check_results`)
		db.Exec(`ALTER TABLE active_checks RENAME TO active_checks_old`)
		db.Exec(`CREATE TABLE active_checks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
			service_id INTEGER REFERENCES service_definitions(id) ON DELETE SET NULL,
			plugin_type TEXT NOT NULL,
			target TEXT NOT NULL,
			config TEXT NOT NULL DEFAULT '{}',
			conditions TEXT NOT NULL DEFAULT '',
			check_interval INTEGER NOT NULL DEFAULT 300,
			timeout INTEGER NOT NULL DEFAULT 10,
			enabled BOOLEAN NOT NULL DEFAULT true,
			next_run_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(host_id, plugin_type, target)
		)`)
		db.Exec(`INSERT INTO active_checks (id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at)
			SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at FROM active_checks_old`)
		db.Exec(`DROP TABLE active_checks_old`)
		db.Exec(`CREATE INDEX IF NOT EXISTS idx_ac_next_run ON active_checks(next_run_at)`)
		db.Exec(`CREATE INDEX IF NOT EXISTS idx_ac_host ON active_checks(host_id)`)
		db.Exec(`CREATE INDEX IF NOT EXISTS idx_ac_service ON active_checks(service_id)`)
		slog.Info("migration: active_checks migrated successfully")
	}

	// Fix active_check_results FK referencing old table name (from botched migration)
	var acrFKTable string
	db.QueryRow(`SELECT "table" FROM pragma_foreign_key_list('active_check_results') WHERE "from" = 'check_id' LIMIT 1`).Scan(&acrFKTable)
	if acrFKTable == "active_checks_old" {
		slog.Info("migration: rebuilding active_check_results with correct FK")
		db.Exec(`ALTER TABLE active_check_results RENAME TO active_check_results_bad`)
		db.Exec(`CREATE TABLE active_check_results (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			check_id INTEGER NOT NULL REFERENCES active_checks(id) ON DELETE CASCADE,
			timestamp DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			status TEXT NOT NULL,
			latency_ms INTEGER,
			message TEXT,
			details TEXT,
			conditions_met BOOLEAN
		)`)
		db.Exec(`INSERT INTO active_check_results SELECT * FROM active_check_results_bad`)
		db.Exec(`DROP TABLE active_check_results_bad`)
		db.Exec(`CREATE INDEX IF NOT EXISTS idx_acr_check_id ON active_check_results(check_id)`)
		db.Exec(`CREATE INDEX IF NOT EXISTS idx_acr_timestamp ON active_check_results(timestamp)`)
		slog.Info("migration: active_check_results rebuilt successfully")
	}

	// Create api_tokens table
	db.Exec(`CREATE TABLE IF NOT EXISTS api_tokens (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		name        TEXT NOT NULL,
		token_hash  TEXT NOT NULL UNIQUE,
		username    TEXT NOT NULL,
		enabled     BOOLEAN DEFAULT true,
		last_used   TIMESTAMP,
		created_at  TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		expires_at  TIMESTAMP
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_api_tokens_hash ON api_tokens(token_hash)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_api_tokens_username ON api_tokens(username)`)
	slog.Info("migration: ensured api_tokens table")

	// Create active_check_results table
	db.Exec(`CREATE TABLE IF NOT EXISTS active_check_results (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		check_id INTEGER NOT NULL REFERENCES active_checks(id) ON DELETE CASCADE,
		timestamp DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		status TEXT NOT NULL,
		latency_ms INTEGER,
		message TEXT,
		details TEXT,
		conditions_met BOOLEAN
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_acr_check_id ON active_check_results(check_id)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_acr_timestamp ON active_check_results(timestamp)`)
	slog.Info("migration: ensured active_check_results table")

	// Add sentinel_id to active_check_results
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('active_check_results') WHERE name = 'sentinel_id'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE active_check_results ADD COLUMN sentinel_id INTEGER REFERENCES sentinels(id) ON DELETE SET NULL`)
		db.Exec(`CREATE INDEX IF NOT EXISTS idx_acr_sentinel ON active_check_results(sentinel_id)`)
		slog.Info("migration: added sentinel_id to active_check_results")
	}

	// Create sentinel_exclusions table
	db.Exec(`CREATE TABLE IF NOT EXISTS sentinel_exclusions (
		sentinel_id INTEGER NOT NULL REFERENCES sentinels(id) ON DELETE CASCADE,
		check_id    INTEGER NOT NULL REFERENCES active_checks(id) ON DELETE CASCADE,
		PRIMARY KEY (sentinel_id, check_id)
	)`)
	slog.Info("migration: ensured sentinel_exclusions table")

	// Add username to sentinels
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sentinels') WHERE name = 'username'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE sentinels ADD COLUMN username TEXT NOT NULL DEFAULT ''`)
		slog.Info("migration: added username to sentinels")
	}

	// Add ip column to sentinels
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sentinels') WHERE name = 'ip'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE sentinels ADD COLUMN ip TEXT NOT NULL DEFAULT ''`)
		slog.Info("migration: added ip to sentinels")
	}

	// Add notification columns to active_checks
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('active_checks') WHERE name = 'notify_urls'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE active_checks ADD COLUMN notify_urls TEXT NOT NULL DEFAULT ''`)
		db.Exec(`ALTER TABLE active_checks ADD COLUMN notify_down_threshold INTEGER NOT NULL DEFAULT 3`)
		db.Exec(`ALTER TABLE active_checks ADD COLUMN notify_up_threshold INTEGER NOT NULL DEFAULT 1`)
		slog.Info("migration: added notification columns to active_checks")
	}

	// Create notification_channels table
	db.Exec(`CREATE TABLE IF NOT EXISTS notification_channels (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		name        TEXT NOT NULL,
		type        TEXT NOT NULL DEFAULT 'generic',
		url         TEXT NOT NULL,
		enabled     BOOLEAN DEFAULT true,
		username    TEXT NOT NULL,
		created_at  TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(name, username)
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_nc_username ON notification_channels(username)`)
	slog.Info("migration: ensured notification_channels table")

	// Create host_channels junction table (channels attached per host)
	db.Exec(`CREATE TABLE IF NOT EXISTS host_channels (
		host_id     INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		channel_id  INTEGER NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
		PRIMARY KEY (host_id, channel_id)
	)`)
	slog.Info("migration: ensured host_channels table")

	// Migrate from active_check_channels to host_channels if needed
	db.Exec(`INSERT OR IGNORE INTO host_channels (host_id, channel_id)
		SELECT DISTINCT ac.host_id, acc.channel_id
		FROM active_check_channels acc
		JOIN active_checks ac ON ac.id = acc.check_id`)
	db.Exec(`DROP TABLE IF EXISTS active_check_channels`)

	// Create incidents table
	db.Exec(`CREATE TABLE IF NOT EXISTS incidents (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		type        TEXT NOT NULL,
		check_id    INTEGER REFERENCES active_checks(id) ON DELETE CASCADE,
		host_id     INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
		service_id  INTEGER REFERENCES service_definitions(id) ON DELETE SET NULL,
		status      TEXT NOT NULL DEFAULT 'open',
		title       TEXT NOT NULL,
		message     TEXT,
		started_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		resolved_at TIMESTAMP
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_incidents_status ON incidents(status)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_incidents_started_at ON incidents(started_at)`)
	slog.Info("migration: ensured incidents table")

	// Add public column to service_groups
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('service_groups') WHERE name = 'public'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE service_groups ADD COLUMN public BOOLEAN NOT NULL DEFAULT false`)
		slog.Info("migration: added public column to service_groups")
	}

	// Add public column to service_definitions
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('service_definitions') WHERE name = 'public'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE service_definitions ADD COLUMN public BOOLEAN NOT NULL DEFAULT false`)
		slog.Info("migration: added public column to service_definitions")
	}

	// Add ssh_user column to sentinels
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sentinels') WHERE name = 'ssh_user'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE sentinels ADD COLUMN ssh_user TEXT NOT NULL DEFAULT 'root'`)
		slog.Info("migration: added ssh_user to sentinels")
	}

	// Add arch column to sentinels
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sentinels') WHERE name = 'arch'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE sentinels ADD COLUMN arch TEXT NOT NULL DEFAULT 'amd64'`)
		slog.Info("migration: added arch to sentinels")
	}

	// Add deploy_token column to sentinels (encrypted raw token for deployment)
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sentinels') WHERE name = 'deploy_token'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE sentinels ADD COLUMN deploy_token TEXT NOT NULL DEFAULT ''`)
		slog.Info("migration: added deploy_token to sentinels")
	}

	// Add has_ipv6 column to sentinels
	count = 0
	db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sentinels') WHERE name = 'has_ipv6'`).Scan(&count)
	if count == 0 {
		db.Exec(`ALTER TABLE sentinels ADD COLUMN has_ipv6 BOOLEAN NOT NULL DEFAULT false`)
		slog.Info("migration: added has_ipv6 to sentinels")
	}

	// Create settings table (key-value store for system config, values are encrypted)
	db.Exec(`CREATE TABLE IF NOT EXISTS settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`)
	slog.Info("migration: ensured settings table")

	// Create host_tags table (key:value tags on hosts)
	db.Exec(`CREATE TABLE IF NOT EXISTS host_tags (
		host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		key     TEXT NOT NULL,
		value   TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (host_id, key, value)
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_host_tags_key_value ON host_tags(key, value)`)
	slog.Info("migration: ensured host_tags table")

	// Migrate existing JSON tags to host_tags table
	migrateJSONTagsToHostTags(db)

	// Create host_metrics table (current-state metrics pushed by sentinels/scripts)
	db.Exec(`CREATE TABLE IF NOT EXISTS host_metrics (
		id           INTEGER PRIMARY KEY AUTOINCREMENT,
		host_id      INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		metric_name  TEXT NOT NULL,
		metric_value REAL NOT NULL,
		unit         TEXT NOT NULL DEFAULT '',
		labels       TEXT NOT NULL DEFAULT '{}',
		status       TEXT NOT NULL DEFAULT 'ok',
		message      TEXT NOT NULL DEFAULT '',
		updated_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		UNIQUE(host_id, metric_name, labels)
	)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_hm_host ON host_metrics(host_id)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_hm_name ON host_metrics(metric_name)`)
	db.Exec(`CREATE INDEX IF NOT EXISTS idx_hm_status ON host_metrics(status)`)
	slog.Info("migration: ensured host_metrics table")
}

// migrateJSONTagsToHostTags migrates old JSON array tags from hosts.tags to the host_tags table.
// A simple tag "exchange" becomes key="tag", value="exchange".
// This is idempotent: it only migrates hosts that have JSON tags but no entries in host_tags yet.
func migrateJSONTagsToHostTags(db *sql.DB) {
	rows, err := db.Query(`SELECT id, tags FROM hosts WHERE tags IS NOT NULL AND tags != '' AND tags != '[]'`)
	if err != nil {
		slog.Warn("migration: failed to query hosts for tag migration", "error", err)
		return
	}
	defer rows.Close()

	var migrated int
	for rows.Next() {
		var hostID int64
		var tagsJSON string
		if err := rows.Scan(&hostID, &tagsJSON); err != nil {
			continue
		}

		// Check if already migrated (has any host_tags entries)
		var count int
		db.QueryRow(`SELECT COUNT(*) FROM host_tags WHERE host_id = ?`, hostID).Scan(&count)
		if count > 0 {
			continue
		}

		var tags []string
		if err := json.Unmarshal([]byte(tagsJSON), &tags); err != nil {
			continue
		}
		for _, t := range tags {
			db.Exec(`INSERT OR IGNORE INTO host_tags (host_id, key, value) VALUES (?, 'tag', ?)`, hostID, t)
		}
		migrated++
	}
	if migrated > 0 {
		slog.Info("migration: migrated JSON tags to host_tags", "hosts", migrated)
	}
}

// OpenMemoryForTest opens an in-memory SQLite database and registers cleanup.
// Exported for use by other packages' tests.
func OpenMemoryForTest(t interface{ Helper(); Cleanup(func()); Fatalf(string, ...any) }) *sql.DB {
	t.Helper()
	db, err := OpenMemory()
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// TestDB is an alias kept for backward compatibility.
type TestDB = sql.DB

// OpenTestDB is an alias for OpenMemoryForTest.
func OpenTestDB(t interface{ Helper(); Cleanup(func()); Fatalf(string, ...any) }) *TestDB {
	return OpenMemoryForTest(t)
}

// OpenMemory opens an in-memory SQLite database for testing.
func OpenMemory() (*sql.DB, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("db: failed to open memory db: %w", err)
	}

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	// Enable foreign keys explicitly for in-memory databases
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return nil, fmt.Errorf("db: failed to enable foreign keys: %w", err)
	}

	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("db: failed to run migrations: %w", err)
	}

	applyMigrations(db)

	return db, nil
}
