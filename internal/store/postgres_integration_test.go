package store

import (
	"database/sql"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestPostgresStoreRelationalIntegration(t *testing.T) {
	st := openPostgresIntegrationStore(t)

	group := &ServiceGroup{
		Name:        "infra",
		DisplayName: "Infra",
		Public:      true,
	}
	if err := st.CreateServiceGroup(group); err != nil {
		t.Fatalf("CreateServiceGroup failed: %v", err)
	}

	host := &Host{
		Hostname: "pg-host-01",
		GroupID:  &group.ID,
	}
	if err := st.CreateHost(host); err != nil {
		t.Fatalf("CreateHost failed: %v", err)
	}

	service := &ServiceDefinition{
		Name:          "pg-provider",
		Type:          "dummy",
		Category:      "provider",
		GroupID:       &group.ID,
		DisplayName:   "Provider",
		Enabled:       true,
		Mandatory:     true,
		CheckInterval: 300,
	}
	if err := st.CreateServiceDefinition(service); err != nil {
		t.Fatalf("CreateServiceDefinition failed: %v", err)
	}

	if err := st.EnsureDefaultExpectations(host.ID); err != nil {
		t.Fatalf("EnsureDefaultExpectations failed: %v", err)
	}

	exps, err := st.GetHostExpectations(host.ID)
	if err != nil {
		t.Fatalf("GetHostExpectations failed: %v", err)
	}
	if len(exps) != 1 || exps[0].ServiceID != service.ID || !exps[0].Expected {
		t.Fatalf("unexpected expectations: %+v", exps)
	}

	if err := st.CreateHostAlias(&HostAlias{HostID: host.ID, Alias: "10.9.0.1", Source: "ip"}); err != nil {
		t.Fatalf("CreateHostAlias failed: %v", err)
	}
	found, err := st.FindHostByIdentifier("10.9.0.1")
	if err != nil {
		t.Fatalf("FindHostByIdentifier failed: %v", err)
	}
	if found == nil || found.ID != host.ID {
		t.Fatalf("unexpected host lookup result: %+v", found)
	}

	if err := st.SetHostTags(host.ID, []Tag{{Key: "client", Value: "support123"}}); err != nil {
		t.Fatalf("SetHostTags failed: %v", err)
	}
	values, err := st.ListTagValues("client")
	if err != nil {
		t.Fatalf("ListTagValues failed: %v", err)
	}
	if len(values) != 1 || values[0] != "support123" {
		t.Fatalf("unexpected tag values: %+v", values)
	}

	if err := st.UpsertCheckLatest(host.ID, service.ID, true, `{"state":"ok"}`); err != nil {
		t.Fatalf("UpsertCheckLatest failed: %v", err)
	}
	gaps, err := st.GetGaps()
	if err != nil {
		t.Fatalf("GetGaps failed: %v", err)
	}
	if len(gaps) != 0 {
		t.Fatalf("expected no gaps, got %+v", gaps)
	}

	if _, err := st.CreateAPIToken("integration", "hash-value", "codex", nil); err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}
	token, err := st.GetAPITokenByHash("hash-value")
	if err != nil {
		t.Fatalf("GetAPITokenByHash failed: %v", err)
	}
	if token == nil || token.Username != "codex" {
		t.Fatalf("unexpected api token: %+v", token)
	}

	if err := st.SetSetting("gitlab_trigger_token", "encrypted"); err != nil {
		t.Fatalf("SetSetting failed: %v", err)
	}
	value, err := st.GetSetting("gitlab_trigger_token")
	if err != nil {
		t.Fatalf("GetSetting failed: %v", err)
	}
	if value != "encrypted" {
		t.Fatalf("unexpected setting value: %q", value)
	}

	summary, err := st.GetDashboardSummary()
	if err != nil {
		t.Fatalf("GetDashboardSummary failed: %v", err)
	}
	if summary.TotalHosts != 1 || summary.TotalServices != 1 || summary.TotalGroups != 1 {
		t.Fatalf("unexpected dashboard summary: %+v", summary)
	}
}

func TestPostgresStoreRuntimeIntegration(t *testing.T) {
	st := openPostgresIntegrationStore(t)

	host := &Host{Hostname: "pg-active-01"}
	if err := st.CreateHost(host); err != nil {
		t.Fatalf("CreateHost failed: %v", err)
	}

	ac := &ActiveCheck{
		HostID:              host.ID,
		PluginType:          "http",
		Target:              "https://example.com/health",
		Config:              json.RawMessage(`{"expected_status":200}`),
		Conditions:          "",
		CheckInterval:       60,
		Timeout:             10,
		Enabled:             true,
		NotifyDownThreshold: 2,
		NotifyUpThreshold:   1,
	}
	if err := st.CreateActiveCheck(ac); err != nil {
		t.Fatalf("CreateActiveCheck failed: %v", err)
	}

	results, err := st.ListDueActiveChecks()
	if err != nil {
		t.Fatalf("ListDueActiveChecks failed: %v", err)
	}
	if len(results) != 1 || results[0].ID != ac.ID {
		t.Fatalf("unexpected due active checks: %+v", results)
	}

	latency := 42
	conditionsMet := true
	result := &ActiveCheckResult{
		CheckID:       ac.ID,
		Status:        "up",
		LatencyMs:     &latency,
		Message:       "ok",
		Details:       json.RawMessage(`{"http_status":200}`),
		ConditionsMet: &conditionsMet,
	}
	if err := st.InsertActiveCheckResult(result); err != nil {
		t.Fatalf("InsertActiveCheckResult failed: %v", err)
	}

	last, err := st.GetLastActiveCheckResult(ac.ID)
	if err != nil {
		t.Fatalf("GetLastActiveCheckResult failed: %v", err)
	}
	if last == nil || last.Status != "up" {
		t.Fatalf("unexpected last result: %+v", last)
	}

	if err := st.UpdateNextRunAt(ac.ID, ac.CheckInterval); err != nil {
		t.Fatalf("UpdateNextRunAt failed: %v", err)
	}

	channel := &NotificationChannel{
		Name:     "ops",
		Type:     "slack",
		URL:      "slack://token",
		Enabled:  true,
		Username: "codex",
	}
	if err := st.CreateNotificationChannel(channel); err != nil {
		t.Fatalf("CreateNotificationChannel failed: %v", err)
	}
	if err := st.SetHostChannels(host.ID, []int64{channel.ID}); err != nil {
		t.Fatalf("SetHostChannels failed: %v", err)
	}
	urls, err := st.ListChannelURLsForHost(host.ID)
	if err != nil {
		t.Fatalf("ListChannelURLsForHost failed: %v", err)
	}
	if len(urls) != 1 || urls[0] != "slack://token" {
		t.Fatalf("unexpected channel urls: %+v", urls)
	}

	incident := &Incident{
		Type:    "active_check",
		CheckID: &ac.ID,
		HostID:  &host.ID,
		Title:   "integration incident",
		Message: "opened by test",
	}
	if err := st.OpenIncident(incident); err != nil {
		t.Fatalf("OpenIncident failed: %v", err)
	}
	if err := st.ResolveIncidents(ac.ID); err != nil {
		t.Fatalf("ResolveIncidents failed: %v", err)
	}

	incidents, err := st.ListIncidents(time.Now().Add(-time.Hour), "")
	if err != nil {
		t.Fatalf("ListIncidents failed: %v", err)
	}
	if len(incidents) != 1 || incidents[0].Status != "resolved" {
		t.Fatalf("unexpected incidents: %+v", incidents)
	}

	metric := HostMetric{
		MetricName:  "disk_usage",
		MetricValue: 80,
		Unit:        "%",
		Labels:      map[string]string{"mount": "/"},
		Status:      "warning",
		Message:     "high",
	}
	if err := st.UpsertHostMetric(host.ID, &metric); err != nil {
		t.Fatalf("UpsertHostMetric failed: %v", err)
	}
	alerts, err := st.ListMetricAlerts()
	if err != nil {
		t.Fatalf("ListMetricAlerts failed: %v", err)
	}
	if len(alerts) != 1 || alerts[0].MetricName != "disk_usage" {
		t.Fatalf("unexpected metric alerts: %+v", alerts)
	}
}

func openPostgresIntegrationStore(t *testing.T) *PostgresStore {
	t.Helper()
	if os.Getenv("VIGIL_RUN_POSTGRES_INTEGRATION") != "1" {
		t.Skip("set VIGIL_RUN_POSTGRES_INTEGRATION=1 to run PostgreSQL integration tests")
	}

	password := os.Getenv("VIGIL_POSTGRES_PASSWORD")
	if password == "" {
		t.Skip("set VIGIL_POSTGRES_PASSWORD to run PostgreSQL integration tests")
	}

	port := 55432
	if raw := os.Getenv("VIGIL_POSTGRES_PORT"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			t.Fatalf("invalid VIGIL_POSTGRES_PORT: %v", err)
		}
		port = parsed
	}

	st, err := OpenPostgres(PostgresOptions{
		Host:         getenvDefault("VIGIL_POSTGRES_HOST", "127.0.0.1"),
		Port:         port,
		Database:     getenvDefault("VIGIL_POSTGRES_DB", "vigil_codex_test"),
		Username:     getenvDefault("VIGIL_POSTGRES_USER", "vigil"),
		Password:     password,
		SSLMode:      getenvDefault("VIGIL_POSTGRES_SSLMODE", "disable"),
		MaxOpenConns: 5,
		MaxIdleConns: 5,
	})
	if err != nil {
		t.Fatalf("OpenPostgres failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	resetPostgresIntegrationDatabase(t, st.db)
	return st
}

func resetPostgresIntegrationDatabase(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`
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
		RESTART IDENTITY CASCADE
	`)
	if err != nil {
		t.Fatalf("failed to reset postgres integration database: %v", err)
	}
}

func getenvDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
