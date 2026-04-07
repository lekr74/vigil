package migration

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/store"
)

func TestRunMigratesSQLiteToPostgresAndInflux(t *testing.T) {
	t.Helper()

	if os.Getenv("VIGIL_RUN_POSTGRES_INTEGRATION") != "1" || os.Getenv("VIGIL_RUN_INFLUX_INTEGRATION") != "1" {
		t.Skip("set both VIGIL_RUN_POSTGRES_INTEGRATION=1 and VIGIL_RUN_INFLUX_INTEGRATION=1 to run cutover integration tests")
	}

	postgresPassword := os.Getenv("VIGIL_POSTGRES_PASSWORD")
	influxURL := os.Getenv("VIGIL_INFLUX_URL")
	influxToken := os.Getenv("VIGIL_INFLUX_TOKEN")
	influxOrg := os.Getenv("VIGIL_INFLUX_ORG")
	influxBucket := os.Getenv("VIGIL_INFLUX_BUCKET")
	if postgresPassword == "" || influxURL == "" || influxToken == "" || influxOrg == "" || influxBucket == "" {
		t.Skip("set VIGIL_POSTGRES_PASSWORD and VIGIL_INFLUX_* variables to run cutover integration tests")
	}

	sourcePath := filepath.Join(t.TempDir(), "source.db")
	seedSourceSQLiteDatabase(t, sourcePath)

	postgresPort := getenvInt(t, "VIGIL_POSTGRES_PORT", 55432)
	postgresDB := getenvDefault("VIGIL_POSTGRES_DB", "vigil_codex_test")
	postgresUser := getenvDefault("VIGIL_POSTGRES_USER", "vigil")
	postgresHost := getenvDefault("VIGIL_POSTGRES_HOST", "127.0.0.1")
	postgresSSLMode := getenvDefault("VIGIL_POSTGRES_SSLMODE", "disable")

	cfg := &config.Config{
		Database: config.DatabaseConfig{
			Driver: "postgres",
			Postgres: config.PostgresConfig{
				Host:         postgresHost,
				Port:         postgresPort,
				Database:     postgresDB,
				Username:     postgresUser,
				Password:     postgresPassword,
				SSLMode:      postgresSSLMode,
				MaxOpenConns: 10,
				MaxIdleConns: 10,
			},
		},
		TimeSeries: config.TimeSeriesConfig{
			Driver: "influxdb",
			InfluxDB: config.InfluxDBConfig{
				URL:    influxURL,
				Token:  influxToken,
				Org:    influxOrg,
				Bucket: influxBucket,
			},
		},
	}

	report, err := Run(context.Background(), Options{
		SourceSQLitePath: sourcePath,
		TargetConfig:     cfg,
		TruncateTarget:   true,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}

	if report.RelationalCounts["hosts"] != 1 || report.RelationalCounts["active_checks"] != 1 || report.RelationalCounts["host_metrics"] != 1 {
		t.Fatalf("unexpected relational counts: %+v", report.RelationalCounts)
	}
	if report.ActiveCheckHistoryRows != 3 {
		t.Fatalf("unexpected history row count: %d", report.ActiveCheckHistoryRows)
	}

	relational, err := store.OpenPostgres(store.PostgresOptions{
		Host:         postgresHost,
		Port:         postgresPort,
		Database:     postgresDB,
		Username:     postgresUser,
		Password:     postgresPassword,
		SSLMode:      postgresSSLMode,
		MaxOpenConns: 5,
		MaxIdleConns: 5,
	})
	if err != nil {
		t.Fatalf("OpenPostgres failed: %v", err)
	}

	influxHistory, err := store.OpenInfluxActiveChecks(store.InfluxActiveCheckOptions{
		URL:       influxURL,
		Token:     influxToken,
		Org:       influxOrg,
		Bucket:    influxBucket,
		UserAgent: "vigil-cutover-integration-test",
	})
	if err != nil {
		_ = relational.Close()
		t.Fatalf("OpenInfluxActiveChecks failed: %v", err)
	}

	target := store.NewCompositeStore(relational, influxHistory)
	t.Cleanup(func() { _ = target.Close() })

	hostMetrics, err := target.GetHostMetrics(1)
	if err != nil {
		t.Fatalf("GetHostMetrics failed: %v", err)
	}
	if len(hostMetrics) != 1 || hostMetrics[0].MetricName != "disk_usage" {
		t.Fatalf("unexpected host metrics: %+v", hostMetrics)
	}

	last, err := target.GetLastActiveCheckResult(1)
	if err != nil {
		t.Fatalf("GetLastActiveCheckResult failed: %v", err)
	}
	if last == nil || last.Status != "up" || last.Message != "seed server ok" {
		t.Fatalf("unexpected last active check result: %+v", last)
	}

	results, err := target.ListActiveCheckResults(1, 10)
	if err != nil {
		t.Fatalf("ListActiveCheckResults failed: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("unexpected active check results: %+v", results)
	}

	availability, err := target.GetServiceAvailability(time.Now().Add(-24 * time.Hour))
	if err != nil {
		t.Fatalf("GetServiceAvailability failed: %v", err)
	}
	if len(availability) != 1 || availability[0].ServiceName != "seed-host-01" || availability[0].UptimePct != 66.67 {
		t.Fatalf("unexpected availability: %+v", availability)
	}
}

func seedSourceSQLiteDatabase(t *testing.T, path string) {
	t.Helper()

	database, err := db.Open(path)
	if err != nil {
		t.Fatalf("Open source sqlite failed: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	group := &db.ServiceGroup{Name: "infra", DisplayName: "Infra", Public: true}
	if err := db.CreateServiceGroup(database, group); err != nil {
		t.Fatalf("CreateServiceGroup failed: %v", err)
	}

	host := &db.Host{Hostname: "seed-host-01", GroupID: &group.ID}
	if err := db.CreateHost(database, host); err != nil {
		t.Fatalf("CreateHost failed: %v", err)
	}

	service := &db.ServiceDefinition{
		Name:          "seed-provider",
		Type:          "dummy",
		Category:      "provider",
		GroupID:       &group.ID,
		DisplayName:   "Seed Provider",
		Enabled:       true,
		Mandatory:     true,
		Public:        true,
		CheckInterval: 300,
	}
	if err := db.CreateServiceDefinition(database, service); err != nil {
		t.Fatalf("CreateServiceDefinition failed: %v", err)
	}

	now := time.Now().UTC()
	execSeed(t, database, `INSERT INTO host_expectations (host_id, service_id, expected) VALUES (?, ?, ?)`, host.ID, service.ID, true)
	execSeed(t, database, `INSERT INTO host_aliases (host_id, alias, source) VALUES (?, ?, ?)`, host.ID, "10.55.0.10", "ip")
	execSeed(t, database, `INSERT INTO check_latest (host_id, service_id, present, metadata, checked_at) VALUES (?, ?, ?, ?, ?)`, host.ID, service.ID, true, `{"state":"ok"}`, now.Add(-5*time.Minute))
	execSeed(t, database, `INSERT INTO sentinels (id, name, display_name, location, ip, ssh_user, arch, deploy_token, auth_token, username, has_ipv6, last_seen, enabled, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, 7, "seed-sentinel", "Seed Sentinel", "Paris", "2001:db8::7", "root", "amd64", "deploy", "auth", "seed-user", true, now.Add(-2*time.Minute), true, now.Add(-24*time.Hour))
	execSeed(t, database, `INSERT INTO active_check_latest (host_id, service_id, sentinel_id, success, latency_ms, message, metadata, checked_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, host.ID, service.ID, 7, true, 21.5, "ok", `{"source":"seed"}`, now.Add(-2*time.Minute))
	execSeed(t, database, `INSERT INTO sentinel_assignments (sentinel_id, service_id) VALUES (?, ?)`, 7, service.ID)
	execSeed(t, database, `INSERT INTO discovered_hosts (identifier, service_id, metadata, first_seen, dismissed) VALUES (?, ?, ?, ?, ?)`, "seed-host-01", service.ID, `{"source":"provider"}`, now.Add(-48*time.Hour), false)
	execSeed(t, database, `INSERT INTO audit_log (username, action, target, details, created_at) VALUES (?, ?, ?, ?, ?)`, "seed-user", "seed_action", "seed-host-01", "created by seed", now.Add(-6*time.Hour))

	activeCheck := &db.ActiveCheck{
		HostID:              host.ID,
		ServiceID:           &service.ID,
		PluginType:          "http",
		Target:              "https://example.com/health",
		Config:              json.RawMessage(`{"expected_status":200}`),
		CheckInterval:       60,
		Timeout:             10,
		Enabled:             true,
		NotifyDownThreshold: 2,
		NotifyUpThreshold:   1,
	}
	if err := db.CreateActiveCheck(database, activeCheck); err != nil {
		t.Fatalf("CreateActiveCheck failed: %v", err)
	}

	execSeed(t, database, `INSERT INTO active_check_results (id, check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, 1, activeCheck.ID, nil, now.Add(-3*time.Minute), "down", nil, "seed down", `{"http_status":503}`, false)
	execSeed(t, database, `INSERT INTO active_check_results (id, check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, 2, activeCheck.ID, 7, now.Add(-2*time.Minute), "up", 42, "seed sentinel ok", `{"http_status":200}`, true)
	execSeed(t, database, `INSERT INTO active_check_results (id, check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, 3, activeCheck.ID, nil, now.Add(-time.Minute), "up", 30, "seed server ok", `{"http_status":200}`, true)

	execSeed(t, database, `INSERT INTO api_tokens (id, name, token_hash, username, enabled, created_at) VALUES (?, ?, ?, ?, ?, ?)`, 9, "seed-token", "seed-hash", "seed-user", true, now.Add(-4*time.Hour))
	execSeed(t, database, `INSERT INTO sentinel_exclusions (sentinel_id, check_id) VALUES (?, ?)`, 7, activeCheck.ID)
	execSeed(t, database, `INSERT INTO notification_channels (id, name, type, url, enabled, username, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, 11, "seed-slack", "slack", "slack://seed", true, "seed-user", now.Add(-8*time.Hour))
	execSeed(t, database, `INSERT INTO host_channels (host_id, channel_id) VALUES (?, ?)`, host.ID, 11)
	execSeed(t, database, `INSERT INTO incidents (id, type, check_id, host_id, service_id, status, title, message, started_at, resolved_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, 13, "active_check", activeCheck.ID, host.ID, service.ID, "resolved", "seed incident", "resolved by seed", now.Add(-2*time.Hour), now.Add(-90*time.Minute))
	execSeed(t, database, `INSERT INTO settings (key, value) VALUES (?, ?)`, "gitlab_trigger_token", "encrypted-seed")
	execSeed(t, database, `INSERT INTO host_tags (host_id, key, value) VALUES (?, ?, ?)`, host.ID, "client", "support123")
	execSeed(t, database, `INSERT INTO host_metrics (id, host_id, metric_name, metric_value, unit, labels, status, message, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, 15, host.ID, "disk_usage", 82.5, "%", `{"mount":"/"}`, "warning", "high", now.Add(-30*time.Minute))
}

func execSeed(t *testing.T, database *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := database.Exec(query, args...); err != nil {
		t.Fatalf("seed exec failed: %v", err)
	}
}

func getenvDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getenvInt(t *testing.T, key string, fallback int) int {
	t.Helper()
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		t.Fatalf("invalid %s: %v", key, err)
	}
	return value
}
