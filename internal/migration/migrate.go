package migration

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/store"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

type Options struct {
	SourceSQLitePath        string
	TargetConfig            *config.Config
	TruncateTarget          bool
	AllowNonEmptyTimeSeries bool
	SkipRelational          bool
	SkipActiveCheckHistory  bool
}

type Report struct {
	StartedAt              time.Time
	FinishedAt             time.Time
	SourceSQLitePath       string
	RelationalDriver       string
	TimeSeriesDriver       string
	RelationalCounts       map[string]int64
	ActiveCheckHistoryRows int64
}

type tableCopySpec struct {
	Name    string
	OrderBy string
}

const influxActiveCheckHistoryWorkers = 1

var relationalCopySpecs = []tableCopySpec{
	{Name: "service_groups", OrderBy: "id"},
	{Name: "hosts", OrderBy: "id"},
	{Name: "service_definitions", OrderBy: "id"},
	{Name: "host_expectations", OrderBy: "host_id, service_id"},
	{Name: "host_aliases", OrderBy: "id"},
	{Name: "check_latest", OrderBy: "host_id, service_id"},
	{Name: "sentinels", OrderBy: "id"},
	{Name: "active_check_latest", OrderBy: "host_id, service_id, sentinel_id"},
	{Name: "sentinel_assignments", OrderBy: "sentinel_id, service_id"},
	{Name: "discovered_hosts", OrderBy: "id"},
	{Name: "audit_log", OrderBy: "id"},
	{Name: "active_checks", OrderBy: "id"},
	{Name: "api_tokens", OrderBy: "id"},
	{Name: "active_check_results", OrderBy: "id"},
	{Name: "sentinel_exclusions", OrderBy: "sentinel_id, check_id"},
	{Name: "notification_channels", OrderBy: "id"},
	{Name: "host_channels", OrderBy: "host_id, channel_id"},
	{Name: "incidents", OrderBy: "id"},
	{Name: "settings", OrderBy: "key"},
	{Name: "host_tags", OrderBy: "host_id, key, value"},
	{Name: "host_metrics", OrderBy: "id"},
}

var postgresSequenceTables = []string{
	"service_groups",
	"hosts",
	"service_definitions",
	"host_aliases",
	"sentinels",
	"discovered_hosts",
	"audit_log",
	"active_checks",
	"api_tokens",
	"active_check_results",
	"notification_channels",
	"incidents",
	"host_metrics",
}

func Run(ctx context.Context, opts Options) (*Report, error) {
	if opts.SourceSQLitePath == "" {
		return nil, fmt.Errorf("migration: source sqlite path is required")
	}
	if opts.TargetConfig == nil {
		return nil, fmt.Errorf("migration: target config is required")
	}
	if opts.TargetConfig.Database.EffectiveDriver() != "postgres" {
		return nil, fmt.Errorf("migration: target database.driver must be postgres, got %q", opts.TargetConfig.Database.EffectiveDriver())
	}
	switch opts.TargetConfig.TimeSeries.EffectiveDriver() {
	case "sqlite", "influxdb":
	default:
		return nil, fmt.Errorf("migration: unsupported timeseries driver %q", opts.TargetConfig.TimeSeries.EffectiveDriver())
	}

	report := &Report{
		StartedAt:        time.Now().UTC(),
		SourceSQLitePath: opts.SourceSQLitePath,
		RelationalDriver: opts.TargetConfig.Database.EffectiveDriver(),
		TimeSeriesDriver: opts.TargetConfig.TimeSeries.EffectiveDriver(),
		RelationalCounts: make(map[string]int64),
	}

	sourceDB, err := openSourceSQLiteReadOnly(opts.SourceSQLitePath)
	if err != nil {
		return nil, err
	}
	defer sourceDB.Close()

	targetDB, err := openTargetPostgres(ctx, opts.TargetConfig.Database.Postgres)
	if err != nil {
		return nil, err
	}
	defer targetDB.Close()

	var influxHistory *store.InfluxActiveCheckStore
	if !opts.SkipActiveCheckHistory && opts.TargetConfig.TimeSeries.EffectiveDriver() == "influxdb" {
		influxHistory, err = store.OpenInfluxActiveChecks(store.InfluxActiveCheckOptions{
			URL:       opts.TargetConfig.TimeSeries.InfluxDB.URL,
			Token:     opts.TargetConfig.TimeSeries.InfluxDB.Token,
			Org:       opts.TargetConfig.TimeSeries.InfluxDB.Org,
			Bucket:    opts.TargetConfig.TimeSeries.InfluxDB.Bucket,
			UserAgent: "vigil-migrate",
			Timeout:   10 * time.Minute,
		})
		if err != nil {
			return nil, err
		}
		defer influxHistory.Close()
	}

	if influxHistory != nil {
		if opts.TruncateTarget {
			slog.Info("migration: clearing target influx bucket", "bucket", opts.TargetConfig.TimeSeries.InfluxDB.Bucket)
			if err := influxHistory.DeleteAll(ctx); err != nil {
				return nil, err
			}
		} else if !opts.AllowNonEmptyTimeSeries {
			hasData, err := influxHistory.HasData(ctx)
			if err != nil {
				return nil, err
			}
			if hasData {
				return nil, fmt.Errorf("migration: target influx bucket %q is not empty; rerun with -truncate-target or use an empty bucket", opts.TargetConfig.TimeSeries.InfluxDB.Bucket)
			}
		}
	}

	if !opts.SkipRelational {
		if err := prepareTargetPostgres(ctx, targetDB, opts.TruncateTarget); err != nil {
			return nil, err
		}

		if err := copyRelational(ctx, sourceDB, targetDB, report, opts.TargetConfig.TimeSeries.EffectiveDriver(), opts.SkipActiveCheckHistory); err != nil {
			return nil, err
		}
	}

	if influxHistory != nil {
		rows, err := copyActiveCheckHistoryToInflux(ctx, sourceDB, influxHistory)
		if err != nil {
			return nil, err
		}
		report.ActiveCheckHistoryRows = rows
	}

	report.FinishedAt = time.Now().UTC()
	return report, nil
}

func openSourceSQLiteReadOnly(path string) (*sql.DB, error) {
	database, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro", path))
	if err != nil {
		return nil, fmt.Errorf("migration: open source sqlite: %w", err)
	}

	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	database.SetConnMaxLifetime(0)

	if _, err := database.Exec("PRAGMA query_only=ON"); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("migration: enable sqlite query_only: %w", err)
	}
	if _, err := database.Exec("PRAGMA foreign_keys=ON"); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("migration: enable sqlite foreign_keys: %w", err)
	}
	if _, err := database.Exec("PRAGMA busy_timeout=5000"); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("migration: set sqlite busy_timeout: %w", err)
	}
	if err := database.Ping(); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("migration: ping source sqlite: %w", err)
	}

	return database, nil
}

func openTargetPostgres(ctx context.Context, cfg config.PostgresConfig) (*sql.DB, error) {
	initializer, err := store.OpenPostgres(store.PostgresOptions{
		Host:         cfg.Host,
		Port:         cfg.Port,
		Database:     cfg.Database,
		Username:     cfg.Username,
		Password:     cfg.Password,
		SSLMode:      cfg.SSLMode,
		MaxOpenConns: cfg.MaxOpenConns,
		MaxIdleConns: cfg.MaxIdleConns,
	})
	if err != nil {
		return nil, err
	}
	_ = initializer.Close()

	dsn := fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		cfg.Host, cfg.Port, cfg.Database, cfg.Username, cfg.Password, cfg.SSLMode,
	)
	database, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("migration: open target postgres: %w", err)
	}
	database.SetMaxOpenConns(cfg.MaxOpenConns)
	database.SetMaxIdleConns(cfg.MaxIdleConns)

	pingCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := database.PingContext(pingCtx); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("migration: ping target postgres: %w", err)
	}

	return database, nil
}

func prepareTargetPostgres(ctx context.Context, target *sql.DB, truncate bool) error {
	if truncate {
		slog.Info("migration: truncating target postgres database")
		_, err := target.ExecContext(ctx, `
TRUNCATE TABLE
	host_channels,
	notification_channels,
	api_tokens,
	active_check_results,
	active_checks,
	active_check_latest,
	sentinel_exclusions,
	incidents,
	settings,
	host_metrics,
	host_tags,
	audit_log,
	discovered_hosts,
	sentinel_assignments,
	sentinels,
	check_latest,
	host_aliases,
	host_expectations,
	service_definitions,
	hosts,
	service_groups
RESTART IDENTITY CASCADE`)
		if err != nil {
			return fmt.Errorf("migration: truncate target postgres: %w", err)
		}
		return nil
	}

	for _, spec := range relationalCopySpecs {
		count, err := countRows(ctx, target, spec.Name)
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("migration: target postgres table %q is not empty (%d rows); rerun with -truncate-target or use an empty database", spec.Name, count)
		}
	}
	return nil
}

func copyRelational(ctx context.Context, source, target *sql.DB, report *Report, timeSeriesDriver string, skipActiveHistory bool) error {
	tx, err := target.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migration: begin target transaction: %w", err)
	}
	defer tx.Rollback()

	for _, spec := range relationalCopySpecs {
		if spec.Name == "active_check_results" && (timeSeriesDriver == "influxdb" || skipActiveHistory) {
			slog.Info("migration: skipping relational active_check_results copy", "driver", timeSeriesDriver)
			continue
		}

		rowsCopied, err := copyTable(ctx, source, tx, spec)
		if err != nil {
			return err
		}
		report.RelationalCounts[spec.Name] = rowsCopied
	}

	if err := resetPostgresSequences(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("migration: commit target transaction: %w", err)
	}

	return nil
}

func copyTable(ctx context.Context, source *sql.DB, targetTx *sql.Tx, spec tableCopySpec) (int64, error) {
	query := fmt.Sprintf("SELECT * FROM %s", quoteIdent(spec.Name))
	if spec.OrderBy != "" {
		query += " ORDER BY " + spec.OrderBy
	}

	rows, err := source.QueryContext(ctx, query)
	if err != nil {
		return 0, fmt.Errorf("migration: query source table %q: %w", spec.Name, err)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return 0, fmt.Errorf("migration: read source columns for %q: %w", spec.Name, err)
	}

	targetTypes, err := loadTargetColumnTypes(ctx, targetTx, spec.Name)
	if err != nil {
		return 0, err
	}

	insertSQL := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s)",
		quoteIdent(spec.Name),
		joinQuoted(columns),
		postgresPlaceholders(len(columns)),
	)
	stmt, err := targetTx.PrepareContext(ctx, insertSQL)
	if err != nil {
		return 0, fmt.Errorf("migration: prepare insert for %q: %w", spec.Name, err)
	}
	defer stmt.Close()

	values := make([]any, len(columns))
	scanTargets := make([]any, len(columns))
	for i := range values {
		scanTargets[i] = &values[i]
	}

	var copied int64
	for rows.Next() {
		if err := rows.Scan(scanTargets...); err != nil {
			return copied, fmt.Errorf("migration: scan row from %q: %w", spec.Name, err)
		}

		args := make([]any, len(columns))
		for i, column := range columns {
			args[i] = normalizeSQLiteValue(values[i], targetTypes[column])
		}

		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			return copied, fmt.Errorf("migration: insert row into %q: %w", spec.Name, err)
		}

		copied++
		if copied%1000 == 0 {
			slog.Info("migration: copied relational rows", "table", spec.Name, "rows", copied)
		}
	}
	if err := rows.Err(); err != nil {
		return copied, fmt.Errorf("migration: iterate source table %q: %w", spec.Name, err)
	}

	slog.Info("migration: copied relational table", "table", spec.Name, "rows", copied)
	return copied, nil
}

func copyActiveCheckHistoryToInflux(ctx context.Context, source *sql.DB, target *store.InfluxActiveCheckStore) (int64, error) {
	rows, err := source.QueryContext(ctx, `
SELECT
	r.id,
	r.check_id,
	ac.host_id,
	r.sentinel_id,
	r.timestamp,
	r.status,
	r.latency_ms,
	r.message,
	r.details,
	r.conditions_met
FROM active_check_results r
JOIN active_checks ac ON ac.id = r.check_id
ORDER BY r.id`)
	if err != nil {
		return 0, fmt.Errorf("migration: query active_check_results history: %w", err)
	}
	defer rows.Close()

	writeCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	writes := make(chan store.ActiveCheckResultWrite, influxActiveCheckHistoryWorkers*2)
	var copied atomic.Int64
	var firstErr atomic.Value
	var workers sync.WaitGroup

	recordErr := func(err error) {
		if err == nil {
			return
		}
		if firstErr.Load() == nil {
			firstErr.Store(err)
		}
		cancel()
	}

	for i := 0; i < influxActiveCheckHistoryWorkers; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()

			for {
				select {
				case <-writeCtx.Done():
					return
				case write, ok := <-writes:
					if !ok {
						return
					}
					if err := target.InsertActiveCheckResult(write.Result, write.Meta); err != nil {
						recordErr(fmt.Errorf("migration: insert active check history into influxdb: %w", err))
						return
					}

					total := copied.Add(1)
					if total%1000 == 0 {
						slog.Info("migration: copied active check history rows", "rows", total)
					}
				}
			}
		}()
	}

	for rows.Next() {
		var (
			id            int64
			checkID       int64
			hostID        int64
			sentinelID    sql.NullInt64
			timestamp     time.Time
			status        string
			latencyMs     sql.NullInt64
			message       sql.NullString
			details       sql.NullString
			conditionsMet sql.NullBool
		)
		if err := rows.Scan(
			&id,
			&checkID,
			&hostID,
			&sentinelID,
			&timestamp,
			&status,
			&latencyMs,
			&message,
			&details,
			&conditionsMet,
		); err != nil {
			return copied.Load(), fmt.Errorf("migration: scan active_check_results history: %w", err)
		}

		result := &store.ActiveCheckResult{
			ID:        id,
			CheckID:   checkID,
			Timestamp: timestamp,
			Status:    status,
		}
		if sentinelID.Valid {
			result.SentinelID = &sentinelID.Int64
		}
		if latencyMs.Valid {
			latency := int(latencyMs.Int64)
			result.LatencyMs = &latency
		}
		if message.Valid {
			result.Message = message.String
		}
		if details.Valid && details.String != "" {
			result.Details = json.RawMessage(details.String)
		}
		if conditionsMet.Valid {
			result.ConditionsMet = &conditionsMet.Bool
		}

		select {
		case <-writeCtx.Done():
			break
		case writes <- store.ActiveCheckResultWrite{
			Result: result,
			Meta:   store.ActiveCheckResultMeta{HostID: hostID},
		}:
		}
		if writeCtx.Err() != nil {
			break
		}
	}
	close(writes)
	workers.Wait()

	total := copied.Load()
	if err := rows.Err(); err != nil {
		return total, fmt.Errorf("migration: iterate active_check_results history: %w", err)
	}
	if err, _ := firstErr.Load().(error); err != nil {
		return total, err
	}

	slog.Info("migration: copied active check history", "rows", total)
	return total, nil
}

func resetPostgresSequences(ctx context.Context, tx *sql.Tx) error {
	for _, table := range postgresSequenceTables {
		query := fmt.Sprintf(`
SELECT setval(
	pg_get_serial_sequence(%s, 'id'),
	COALESCE((SELECT MAX(id) FROM %s), 1),
	(SELECT COUNT(*) > 0 FROM %s)
)`,
			sqlStringLiteral(table),
			quoteIdent(table),
			quoteIdent(table),
		)
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("migration: reset postgres sequence for %q: %w", table, err)
		}
	}
	return nil
}

func loadTargetColumnTypes(ctx context.Context, tx *sql.Tx, table string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf("SELECT * FROM %s LIMIT 0", quoteIdent(table)))
	if err != nil {
		return nil, fmt.Errorf("migration: inspect target columns for %q: %w", table, err)
	}
	defer rows.Close()

	columnTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, fmt.Errorf("migration: load target column types for %q: %w", table, err)
	}

	result := make(map[string]string, len(columnTypes))
	for _, columnType := range columnTypes {
		result[columnType.Name()] = strings.ToUpper(columnType.DatabaseTypeName())
	}
	return result, nil
}

func countRows(ctx context.Context, db *sql.DB, table string) (int64, error) {
	var count int64
	if err := db.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM %s", quoteIdent(table))).Scan(&count); err != nil {
		return 0, fmt.Errorf("migration: count rows in %q: %w", table, err)
	}
	return count, nil
}

func normalizeSQLiteValue(value any, targetType string) any {
	if value == nil {
		return nil
	}

	switch v := value.(type) {
	case []byte:
		value = string(v)
	case json.RawMessage:
		value = string(v)
	}

	switch targetType {
	case "BOOL", "BOOLEAN":
		switch v := value.(type) {
		case bool:
			return v
		case int64:
			return v != 0
		case int32:
			return v != 0
		case int:
			return v != 0
		case string:
			return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "t")
		}
	}

	return value
}

func postgresPlaceholders(n int) string {
	values := make([]string, n)
	for i := 0; i < n; i++ {
		values[i] = fmt.Sprintf("$%d", i+1)
	}
	return strings.Join(values, ", ")
}

func joinQuoted(columns []string) string {
	values := make([]string, len(columns))
	for i, column := range columns {
		values[i] = quoteIdent(column)
	}
	return strings.Join(values, ", ")
}

func quoteIdent(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

func sqlStringLiteral(value string) string {
	return `'` + strings.ReplaceAll(value, `'`, `''`) + `'`
}
