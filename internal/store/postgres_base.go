package store

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type PostgresOptions struct {
	Host         string
	Port         int
	Database     string
	Username     string
	Password     string
	SSLMode      string
	MaxOpenConns int
	MaxIdleConns int
}

type PostgresStore struct {
	db *sql.DB
}

type postgresTx struct {
	tx *sql.Tx
}

type postgresStmt struct {
	stmt *sql.Stmt
}

const postgresSchema = `
CREATE TABLE IF NOT EXISTS service_groups (
    id BIGSERIAL PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    icon TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0,
    public BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS hosts (
    id BIGSERIAL PRIMARY KEY,
    hostname TEXT UNIQUE NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    tags TEXT NOT NULL DEFAULT '',
    group_id BIGINT REFERENCES service_groups(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS service_definitions (
    id BIGSERIAL PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    type TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT 'provider',
    group_id BIGINT REFERENCES service_groups(id) ON DELETE SET NULL,
    display_name TEXT NOT NULL DEFAULT '',
    config TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT true,
    mandatory BOOLEAN NOT NULL DEFAULT true,
    public BOOLEAN NOT NULL DEFAULT false,
    check_interval INTEGER NOT NULL DEFAULT 300,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS host_expectations (
    host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    service_id BIGINT NOT NULL REFERENCES service_definitions(id) ON DELETE CASCADE,
    expected BOOLEAN NOT NULL DEFAULT true,
    PRIMARY KEY (host_id, service_id)
);

CREATE TABLE IF NOT EXISTS host_aliases (
    id BIGSERIAL PRIMARY KEY,
    host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    alias TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT '',
    UNIQUE (alias, source)
);

CREATE TABLE IF NOT EXISTS check_latest (
    host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    service_id BIGINT NOT NULL REFERENCES service_definitions(id) ON DELETE CASCADE,
    present BOOLEAN NOT NULL,
    metadata TEXT NOT NULL DEFAULT '',
    checked_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (host_id, service_id)
);

CREATE TABLE IF NOT EXISTS sentinels (
    id BIGSERIAL PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    location TEXT NOT NULL DEFAULT '',
    ip TEXT NOT NULL DEFAULT '',
    ssh_user TEXT NOT NULL DEFAULT 'root',
    arch TEXT NOT NULL DEFAULT 'amd64',
    deploy_token TEXT NOT NULL DEFAULT '',
    auth_token TEXT NOT NULL DEFAULT '',
    username TEXT NOT NULL DEFAULT '',
    has_ipv6 BOOLEAN NOT NULL DEFAULT false,
    last_seen TIMESTAMPTZ,
    enabled BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS active_check_latest (
    host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    service_id BIGINT NOT NULL REFERENCES service_definitions(id) ON DELETE CASCADE,
    sentinel_id BIGINT NOT NULL REFERENCES sentinels(id) ON DELETE CASCADE,
    success BOOLEAN NOT NULL,
    latency_ms DOUBLE PRECISION NOT NULL DEFAULT 0,
    message TEXT NOT NULL DEFAULT '',
    metadata TEXT NOT NULL DEFAULT '',
    checked_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (host_id, service_id, sentinel_id)
);

CREATE TABLE IF NOT EXISTS sentinel_assignments (
    sentinel_id BIGINT NOT NULL REFERENCES sentinels(id) ON DELETE CASCADE,
    service_id BIGINT NOT NULL REFERENCES service_definitions(id) ON DELETE CASCADE,
    PRIMARY KEY (sentinel_id, service_id)
);

CREATE TABLE IF NOT EXISTS discovered_hosts (
    id BIGSERIAL PRIMARY KEY,
    identifier TEXT NOT NULL,
    service_id BIGINT NOT NULL REFERENCES service_definitions(id) ON DELETE CASCADE,
    metadata TEXT NOT NULL DEFAULT '',
    first_seen TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    dismissed BOOLEAN NOT NULL DEFAULT false,
    UNIQUE (identifier, service_id)
);

CREATE TABLE IF NOT EXISTS audit_log (
    id BIGSERIAL PRIMARY KEY,
    username TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    target TEXT NOT NULL DEFAULT '',
    details TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS active_checks (
    id BIGSERIAL PRIMARY KEY,
    host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    service_id BIGINT REFERENCES service_definitions(id) ON DELETE SET NULL,
    plugin_type TEXT NOT NULL,
    target TEXT NOT NULL,
    config TEXT NOT NULL DEFAULT '{}',
    conditions TEXT NOT NULL DEFAULT '',
    check_interval INTEGER NOT NULL DEFAULT 300,
    timeout INTEGER NOT NULL DEFAULT 10,
    enabled BOOLEAN NOT NULL DEFAULT true,
    next_run_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    notify_urls TEXT NOT NULL DEFAULT '',
    notify_down_threshold INTEGER NOT NULL DEFAULT 3,
    notify_up_threshold INTEGER NOT NULL DEFAULT 1,
    UNIQUE (host_id, plugin_type, target)
);

CREATE TABLE IF NOT EXISTS api_tokens (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    username TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT true,
    last_used TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS active_check_results (
    id BIGSERIAL PRIMARY KEY,
    check_id BIGINT NOT NULL REFERENCES active_checks(id) ON DELETE CASCADE,
    sentinel_id BIGINT REFERENCES sentinels(id) ON DELETE SET NULL,
    timestamp TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    status TEXT NOT NULL,
    latency_ms INTEGER,
    message TEXT NOT NULL DEFAULT '',
    details TEXT,
    conditions_met BOOLEAN
);

CREATE TABLE IF NOT EXISTS sentinel_exclusions (
    sentinel_id BIGINT NOT NULL REFERENCES sentinels(id) ON DELETE CASCADE,
    check_id BIGINT NOT NULL REFERENCES active_checks(id) ON DELETE CASCADE,
    PRIMARY KEY (sentinel_id, check_id)
);

CREATE TABLE IF NOT EXISTS notification_channels (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL,
    type TEXT NOT NULL,
    url TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT true,
    username TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (username, name)
);

CREATE TABLE IF NOT EXISTS host_channels (
    host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    channel_id BIGINT NOT NULL REFERENCES notification_channels(id) ON DELETE CASCADE,
    PRIMARY KEY (host_id, channel_id)
);

CREATE TABLE IF NOT EXISTS incidents (
    id BIGSERIAL PRIMARY KEY,
    type TEXT NOT NULL,
    check_id BIGINT REFERENCES active_checks(id) ON DELETE SET NULL,
    host_id BIGINT REFERENCES hosts(id) ON DELETE SET NULL,
    service_id BIGINT REFERENCES service_definitions(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'open',
    title TEXT NOT NULL,
    message TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    resolved_at TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS host_tags (
    host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    key TEXT NOT NULL,
    value TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (host_id, key, value)
);

CREATE TABLE IF NOT EXISTS host_metrics (
    id BIGSERIAL PRIMARY KEY,
    host_id BIGINT NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    metric_name TEXT NOT NULL,
    metric_value DOUBLE PRECISION NOT NULL,
    unit TEXT NOT NULL DEFAULT '',
    labels TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'ok',
    message TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (host_id, metric_name, labels)
);

CREATE INDEX IF NOT EXISTS idx_hosts_tags ON hosts(tags);
CREATE INDEX IF NOT EXISTS idx_hosts_group ON hosts(group_id);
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
CREATE INDEX IF NOT EXISTS idx_ac_next_run ON active_checks(next_run_at);
CREATE INDEX IF NOT EXISTS idx_ac_host ON active_checks(host_id);
CREATE INDEX IF NOT EXISTS idx_ac_service ON active_checks(service_id);
CREATE INDEX IF NOT EXISTS idx_acr_check_id ON active_check_results(check_id);
CREATE INDEX IF NOT EXISTS idx_acr_timestamp ON active_check_results(timestamp);
CREATE INDEX IF NOT EXISTS idx_acr_sentinel ON active_check_results(sentinel_id);
CREATE INDEX IF NOT EXISTS idx_api_tokens_hash ON api_tokens(token_hash);
CREATE INDEX IF NOT EXISTS idx_api_tokens_username ON api_tokens(username);
CREATE INDEX IF NOT EXISTS idx_nc_username ON notification_channels(username);
CREATE INDEX IF NOT EXISTS idx_incidents_status ON incidents(status);
CREATE INDEX IF NOT EXISTS idx_incidents_started_at ON incidents(started_at);
CREATE INDEX IF NOT EXISTS idx_host_tags_key_value ON host_tags(key, value);
CREATE INDEX IF NOT EXISTS idx_hm_host ON host_metrics(host_id);
CREATE INDEX IF NOT EXISTS idx_hm_name ON host_metrics(metric_name);
CREATE INDEX IF NOT EXISTS idx_hm_status ON host_metrics(status);
`

var (
	reDateTimeSeconds = regexp.MustCompile(`datetime\('now',\s*([^)]+?)\s*\|\|\s*' seconds'\)`)
	reDateTimeDays    = regexp.MustCompile(`datetime\('now',\s*([^)]+?)\s*\|\|\s*' days'\)`)
)

func OpenPostgres(opts PostgresOptions) (*PostgresStore, error) {
	if opts.Host == "" {
		return nil, fmt.Errorf("store: postgres host is required")
	}
	if opts.Database == "" {
		return nil, fmt.Errorf("store: postgres database is required")
	}
	if opts.Username == "" {
		return nil, fmt.Errorf("store: postgres username is required")
	}
	if opts.Port == 0 {
		opts.Port = 5432
	}
	if opts.SSLMode == "" {
		opts.SSLMode = "prefer"
	}
	if opts.MaxOpenConns == 0 {
		opts.MaxOpenConns = 25
	}
	if opts.MaxIdleConns == 0 {
		opts.MaxIdleConns = 10
	}

	dsn := fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		opts.Host, opts.Port, opts.Database, opts.Username, opts.Password, opts.SSLMode,
	)

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open postgres: %w", err)
	}

	db.SetMaxOpenConns(opts.MaxOpenConns)
	db.SetMaxIdleConns(opts.MaxIdleConns)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping postgres: %w", err)
	}

	if _, err := db.Exec(postgresSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: init postgres schema: %w", err)
	}

	return &PostgresStore{db: db}, nil
}

func (s *PostgresStore) Close() error {
	return s.db.Close()
}

func (s *PostgresStore) begin() (*postgresTx, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	return &postgresTx{tx: tx}, nil
}

func (s *PostgresStore) exec(query string, args ...any) (sql.Result, error) {
	return s.db.Exec(translatePostgresSQL(query), args...)
}

func (s *PostgresStore) query(query string, args ...any) (*sql.Rows, error) {
	return s.db.Query(translatePostgresSQL(query), args...)
}

func (s *PostgresStore) queryRow(query string, args ...any) *sql.Row {
	return s.db.QueryRow(translatePostgresSQL(query), args...)
}

func (s *PostgresStore) prepare(query string) (*postgresStmt, error) {
	stmt, err := s.db.Prepare(translatePostgresSQL(query))
	if err != nil {
		return nil, err
	}
	return &postgresStmt{stmt: stmt}, nil
}

func (tx *postgresTx) exec(query string, args ...any) (sql.Result, error) {
	return tx.tx.Exec(translatePostgresSQL(query), args...)
}

func (tx *postgresTx) query(query string, args ...any) (*sql.Rows, error) {
	return tx.tx.Query(translatePostgresSQL(query), args...)
}

func (tx *postgresTx) queryRow(query string, args ...any) *sql.Row {
	return tx.tx.QueryRow(translatePostgresSQL(query), args...)
}

func (tx *postgresTx) prepare(query string) (*postgresStmt, error) {
	stmt, err := tx.tx.Prepare(translatePostgresSQL(query))
	if err != nil {
		return nil, err
	}
	return &postgresStmt{stmt: stmt}, nil
}

func (tx *postgresTx) commit() error {
	return tx.tx.Commit()
}

func (tx *postgresTx) rollback() error {
	return tx.tx.Rollback()
}

func (s *postgresStmt) Exec(args ...any) (sql.Result, error) {
	return s.stmt.Exec(args...)
}

func (s *postgresStmt) Close() error {
	return s.stmt.Close()
}

func translatePostgresSQL(query string) string {
	query = strings.TrimSpace(query)
	if strings.HasPrefix(strings.ToUpper(query), "INSERT OR IGNORE INTO ") {
		query = strings.Replace(query, "INSERT OR IGNORE INTO ", "INSERT INTO ", 1)
		query += " ON CONFLICT DO NOTHING"
	}

	query = rebindPostgresPlaceholders(query)
	query = reDateTimeSeconds.ReplaceAllString(query, "CURRENT_TIMESTAMP + (($1)::bigint * INTERVAL '1 second')")
	query = reDateTimeDays.ReplaceAllString(query, "CURRENT_TIMESTAMP + (($1)::bigint * INTERVAL '1 day')")
	query = strings.ReplaceAll(query, "datetime('now')", "CURRENT_TIMESTAMP")
	return query
}

func rebindPostgresPlaceholders(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 8)

	inSingleQuote := false
	index := 1
	for i := 0; i < len(query); i++ {
		ch := query[i]
		if ch == '\'' {
			inSingleQuote = !inSingleQuote
			b.WriteByte(ch)
			continue
		}
		if ch == '?' && !inSingleQuote {
			b.WriteString(fmt.Sprintf("$%d", index))
			index++
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func isPostgresUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
