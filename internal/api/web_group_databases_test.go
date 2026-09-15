package api

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
)

func databaseMetric(name, database string, value float64, status string, at time.Time) db.HostMetric {
	labels := map[string]string{}
	if database != "" {
		labels["database"] = database
	}
	return db.HostMetric{MetricName: name, Labels: labels, MetricValue: value, Status: status, UpdatedAt: at}
}

func databaseFixture(at time.Time) *groupMonitoringFixture {
	groupID := int64(1)
	fixture := &groupMonitoringFixture{metrics: make(map[int64][]db.HostMetric), metricErr: make(map[int64]error)}
	for id := int64(1); id <= 5; id++ {
		fixture.hosts = append(fixture.hosts, db.Host{ID: id, Hostname: fmt.Sprintf("ex%d.example.test", id), GroupID: &groupID})
		metrics := []db.HostMetric{databaseMetric(databaseMarker, "", 1, "ok", at), databaseMetric(databaseInventoryCount, "", 4, "ok", at)}
		for number := 1; number <= 4; number++ {
			name := fmt.Sprintf("DB%d", number)
			expected := id != 5 && (number != 4 || id == 1 || id == 3)
			if !expected {
				metrics = append(metrics, databaseMetric(databaseExpected, name, 0, "ok", at))
				continue
			}
			code := float64(2)
			if id == 1 {
				code = 1
			}
			metrics = append(metrics, databaseMetric(databaseExpected, name, 1, "ok", at), databaseMetric(databaseState, name, code, "ok", at), databaseMetric(databaseCopyQueue, name, 0, "ok", at), databaseMetric(databaseReplayQueue, name, 0, "ok", at))
		}
		fixture.metrics[id] = metrics
	}
	return fixture
}

func updateDatabaseFixture(f *groupMonitoringFixture, host int64, name, database string, change func(*db.HostMetric)) {
	for i := range f.metrics[host] {
		metric := &f.metrics[host][i]
		if metric.MetricName == name && metric.Labels["database"] == database {
			change(metric)
			return
		}
	}
	panic("fixture metric missing")
}

func loadDatabaseFixture(t *testing.T, f *groupMonitoringFixture, now time.Time) ([]GroupHostMonitoring, *GroupDatabaseMatrix) {
	t.Helper()
	hosts, _, matrix, err := loadGroupMonitoringWithDatabases(f, db.ServiceGroup{ID: 1, Name: "example-cluster"}, now)
	if err != nil {
		t.Fatal(err)
	}
	return hosts, matrix
}

func TestDatabaseMatrixUsesConfiguredCopiesAndOneHostRead(t *testing.T) {
	now := time.Now().UTC()
	fixture := databaseFixture(now)
	hosts, matrix := loadDatabaseFixture(t, fixture, now)
	if len(fixture.loaded) != 5 {
		t.Fatalf("expected one metric read per host, got %v", fixture.loaded)
	}
	if matrix.Total != 4 || matrix.Healthy != 4 || matrix.FreshnessSeconds != 180 {
		t.Fatalf("unexpected summary: %+v", matrix)
	}
	for _, row := range matrix.Rows {
		if row.Status != "ok" || row.ActiveHost == nil || row.ActiveHost.ID != 1 {
			t.Fatalf("unique active copy not identified: %+v", row)
		}
		if row.Cells[0].Label != "Active · Mounted" || row.Cells[2].Label != "Passive · Healthy" {
			t.Fatal("active/passive roles not shown")
		}
		if row.Cells[4].Status != "not_configured" || row.Cells[4].CopyQueue != nil || row.Cells[4].Expected {
			t.Fatal("non-member must be Not configured, not failed")
		}
		if row.Cells[0].CopyQueue == nil || *row.Cells[0].CopyQueue != 0 || row.Cells[0].ReplayQueue == nil {
			t.Fatal("queue values should be present for configured copies")
		}
	}
	if matrix.Rows[3].ExpectedCopies != 2 || matrix.Rows[3].Cells[1].Status != "not_configured" || matrix.Rows[3].Cells[3].Status != "not_configured" {
		t.Fatal("DB4 must not be expected on every host")
	}
	if hosts[4].DatabaseCollector.Status != "ok" {
		t.Fatal("complete inventory with no local copies is a successful collection")
	}
}

func TestDatabaseMatrixRequiresCompleteFreshBatch(t *testing.T) {
	now := time.Now().UTC()
	cases := []struct {
		name             string
		host             int64
		metric, database string
		change           func(*db.HostMetric)
	}{
		{"stale marker", 1, databaseMarker, "", func(m *db.HostMetric) { m.UpdatedAt = now.Add(-181 * time.Second) }},
		{"future marker", 1, databaseMarker, "", func(m *db.HostMetric) { m.UpdatedAt = now.Add(time.Second) }},
		{"failed marker", 5, databaseMarker, "", func(m *db.HostMetric) { m.Status = "critical"; m.MetricValue = 0 }},
		{"partial inventory count", 1, databaseInventoryCount, "", func(m *db.HostMetric) { m.MetricValue = 5 }},
		{"missing inventory count", 1, databaseInventoryCount, "", func(m *db.HostMetric) { m.MetricName = "removed" }},
		{"old count", 1, databaseInventoryCount, "", func(m *db.HostMetric) { m.UpdatedAt = now.Add(-time.Minute) }},
		{"missing placement", 1, databaseExpected, "DB1", func(m *db.HostMetric) { m.MetricName = "removed" }},
		{"old not configured", 5, databaseExpected, "DB1", func(m *db.HostMetric) { m.UpdatedAt = now.Add(-time.Minute) }},
		{"missing configured state", 1, databaseState, "DB1", func(m *db.HostMetric) { m.MetricName = "removed" }},
		{"old healthy state", 1, databaseState, "DB1", func(m *db.HostMetric) { m.UpdatedAt = now.Add(-181 * time.Second) }},
		{"future state", 1, databaseState, "DB1", func(m *db.HostMetric) { m.UpdatedAt = now.Add(time.Second) }},
		{"fresh but different batch", 1, databaseState, "DB1", func(m *db.HostMetric) { m.UpdatedAt = now.Add(-time.Second) }},
		{"missing replay queue", 1, databaseReplayQueue, "DB1", func(m *db.HostMetric) { m.MetricName = "removed" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := databaseFixture(now)
			updateDatabaseFixture(fixture, tc.host, tc.metric, tc.database, tc.change)
			hosts, matrix := loadDatabaseFixture(t, fixture, now)
			if matrix.Healthy != 0 || matrix.Rows[0].Status == "ok" || matrix.Rows[0].ActiveHost != nil {
				t.Fatalf("partial/stale batch must never establish database health: %+v", matrix.Rows[0])
			}
			if hosts[tc.host-1].DatabaseCollector.Status == "ok" {
				t.Fatal("collector must expose incomplete/current data problem")
			}
			if tc.host == 5 && matrix.Rows[0].Cells[4].Status == "not_configured" {
				t.Fatal("expected=0 requires a current complete batch")
			}
		})
	}
}

func TestDatabaseMatrixActiveCopyAndFailureStates(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		name           string
		host           int64
		code           float64
		reported, want string
	}{
		{"failed passive", 2, 3, "critical", "Unhealthy"},
		{"suspended passive", 2, 4, "critical", "Unhealthy"},
		{"zero active", 1, 2, "ok", "No active copy"},
		{"two active", 2, 1, "ok", "Multiple active copies"},
		{"invalid state", 2, 99, "critical", "Incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := databaseFixture(now)
			updateDatabaseFixture(fixture, tc.host, databaseState, "DB1", func(m *db.HostMetric) { m.MetricValue = tc.code; m.Status = tc.reported })
			_, matrix := loadDatabaseFixture(t, fixture, now)
			row := matrix.Rows[0]
			if row.Label != tc.want || row.Status == "ok" || matrix.Healthy != 3 {
				t.Fatalf("unexpected database diagnosis: %+v", row)
			}
			if tc.code == 3 && row.Cells[1].Label != "Failed" {
				t.Fatal("failed copy state must be explicit")
			}
			if (tc.want == "No active copy" || tc.want == "Multiple active copies" || tc.want == "Incomplete") && row.ActiveHost != nil {
				t.Fatal("cannot select an active host without unique complete evidence")
			}
		})
	}
}

func TestDatabaseMatrixIgnoresHistoricalRowsForUnconfiguredCopy(t *testing.T) {
	now := time.Now().UTC()
	fixture := databaseFixture(now)
	fixture.metrics[5] = append(fixture.metrics[5], databaseMetric(databaseState, "DB1", 3, "critical", now.Add(-time.Hour)), databaseMetric(databaseCopyQueue, "DB1", 100, "critical", now.Add(-time.Hour)))
	_, matrix := loadDatabaseFixture(t, fixture, now)
	if matrix.Rows[0].Cells[4].Status != "not_configured" || matrix.Healthy != 4 {
		t.Fatal("current absence supersedes historical failed copy rows")
	}
}

func TestDatabaseMatrixExactNameScopeStoreErrorsAndQueueWarnings(t *testing.T) {
	now := time.Now().UTC()
	fixture := databaseFixture(now)
	for _, name := range []string{"Mailbox Database 1", "DB1<script>", "DB1-old", " DB1", "OtherDB2"} {
		fixture.metrics[1] = append(fixture.metrics[1], databaseMetric(databaseState, name, 3, "critical", now))
	}
	fixture.metrics[1] = append(fixture.metrics[1], databaseMetric(databaseState, "db1", 1, "ok", now))
	_, matrix := loadDatabaseFixture(t, fixture, now)
	if matrix.Total != 4 || matrix.Healthy != 4 {
		t.Fatal("only exact DBx names, case insensitive, should be included")
	}
	updateDatabaseFixture(fixture, 2, databaseCopyQueue, "DB1", func(m *db.HostMetric) { m.MetricValue = 15; m.Status = "warning"; m.Message = "Copy backlog" })
	_, matrix = loadDatabaseFixture(t, fixture, now)
	if matrix.Rows[0].Status != "warning" || matrix.Healthy != 3 {
		t.Fatal("queue warnings must affect database summary")
	}
	fixture.metricErr[2] = errors.New("storage unavailable")
	hosts, matrix := loadDatabaseFixture(t, fixture, now)
	if hosts[1].DatabaseCollector.Status != "error" || matrix.Rows[0].Cells[1].Status != "error" || matrix.Healthy != 0 {
		t.Fatal("storage errors must not look healthy")
	}
}

func TestDatabaseMatrixRetiredInventoryAndMissingFirstReport(t *testing.T) {
	now := time.Now().UTC()
	fixture := databaseFixture(now)
	for id := range fixture.metrics {
		fixture.metrics[id] = append(fixture.metrics[id], databaseMetric(databaseExpected, "DB99", 0, "ok", now.Add(-time.Hour)))
	}
	_, matrix := loadDatabaseFixture(t, fixture, now)
	if matrix.Total != 4 {
		t.Fatal("a retired DB must not override complete current inventories")
	}
	fixture.metrics[1] = nil
	hosts, matrix := loadDatabaseFixture(t, fixture, now)
	if hosts[0].DatabaseCollector.Status != "missing" || matrix.Healthy != 0 || matrix.Rows[0].Cells[0].Status != "missing" {
		t.Fatal("a host that never reported must remain unknown")
	}
}

func TestDatabaseMatrixRejectsCurrentDataForUnconfiguredCopy(t *testing.T) {
	now := time.Now().UTC()
	for _, metricName := range []string{databaseState, databaseCopyQueue, databaseReplayQueue} {
		t.Run(metricName, func(t *testing.T) {
			fixture := databaseFixture(now)
			fixture.metrics[5] = append(fixture.metrics[5], databaseMetric(metricName, "DB1", 0, "ok", now))
			hosts, matrix := loadDatabaseFixture(t, fixture, now)
			if hosts[4].DatabaseCollector.Status == "ok" || matrix.Healthy != 0 || matrix.Rows[0].Cells[4].Status == "not_configured" {
				t.Fatal("contradictory current-batch data cannot confirm an unconfigured copy or database health")
			}
		})
	}
}
