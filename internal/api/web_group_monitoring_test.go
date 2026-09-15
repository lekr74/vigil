package api

import (
	"errors"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/store"
)

type groupMonitoringFixture struct {
	hosts     []db.Host
	metrics   map[int64][]db.HostMetric
	listErr   error
	metricErr map[int64]error
	group     string
	loaded    []int64
}

func (f *groupMonitoringFixture) ListHosts(_, _, group string) ([]db.Host, error) {
	f.group = group
	return f.hosts, f.listErr
}

func (f *groupMonitoringFixture) GetHostMetrics(id int64) ([]db.HostMetric, error) {
	f.loaded = append(f.loaded, id)
	return f.metrics[id], f.metricErr[id]
}

func TestGroupMonitoringIsolationAndMissingDirections(t *testing.T) {
	groupID, otherID := int64(7), int64(8)
	group := db.ServiceGroup{ID: groupID, Name: "example-cluster"}
	now := time.Date(2026, 9, 15, 12, 0, 0, 0, time.UTC)
	fixture := &groupMonitoringFixture{hosts: []db.Host{
		{ID: 2, Hostname: "ex2.example.test", GroupID: &groupID},
		{ID: 3, Hostname: "ex1.other.test", GroupID: &otherID},
		{ID: 4, Hostname: "ungrouped.example.test"},
		{ID: 1, Hostname: "ex1.example.test", GroupID: &groupID},
	}}
	hosts, matrix, err := loadGroupMonitoring(fixture, group, now)
	if err != nil {
		t.Fatal(err)
	}
	if fixture.group != group.Name || len(hosts) != 2 || len(fixture.loaded) != 2 {
		t.Fatalf("group scope lost: filter=%q, hosts=%v, loaded=%v", fixture.group, hosts, fixture.loaded)
	}
	if matrix == nil || matrix.Expected != 2 || matrix.Healthy != 0 || matrix.FreshnessSeconds != 180 || !matrix.ObservedAt.Equal(now) {
		t.Fatalf("unexpected matrix summary: %+v", matrix)
	}
	if matrix.Columns[0].ID != 1 || matrix.Columns[1].ID != 2 {
		t.Fatalf("columns not deterministic or leaked another group: %v", matrix.Columns)
	}
	for i, row := range matrix.Rows {
		if row.Collector.Status != "missing" || hosts[i].Collector.Label != "No data" {
			t.Fatalf("missing collector should remain visible: %+v", row.Collector)
		}
		for j, cell := range row.Cells {
			if i == j {
				if cell.Status != "self" {
					t.Fatalf("diagonal should be distinct: %+v", cell)
				}
			} else if cell.Status != "missing" || cell.Label != "No data" {
				t.Fatalf("missing direction is not No data: %+v", cell)
			}
		}
	}
}

func TestGroupMonitoringPreservesDirectedPeerResults(t *testing.T) {
	groupID := int64(1)
	now := time.Now().UTC()
	fixture := &groupMonitoringFixture{
		hosts: []db.Host{{ID: 1, Hostname: "ex1.example.test", GroupID: &groupID}, {ID: 2, Hostname: "ex2.example.test", GroupID: &groupID}},
		metrics: map[int64][]db.HostMetric{
			1: {
				{ID: 1, MetricName: "exchange_peer_reachable", Labels: map[string]string{"peer": "EX2.EXAMPLE.TEST."}, MetricValue: 1, Status: "ok", Message: "ICMP success", UpdatedAt: now},
				{ID: 2, MetricName: "exchange_peer_collector_health", MetricValue: 1, Status: "ok", UpdatedAt: now},
				{ID: 3, MetricName: "exchange_peer_reachable", Labels: map[string]string{"peer": "ex2.other.test"}, MetricValue: 0, Status: "critical", UpdatedAt: now},
				{ID: 4, MetricName: "exchange_peer_reachable", Labels: map[string]string{"peer": "ex2"}, MetricValue: 0, Status: "critical", UpdatedAt: now},
			},
			2: {
				{ID: 5, MetricName: "exchange_peer_reachable", Labels: map[string]string{"peer": "ex1.example.test"}, MetricValue: 0, Status: "critical", Message: "ICMP timeout", UpdatedAt: now},
				{ID: 6, MetricName: "exchange_peer_collector_health", MetricValue: 0, Status: "critical", UpdatedAt: now},
			},
		},
	}
	_, matrix, err := loadGroupMonitoring(fixture, db.ServiceGroup{ID: groupID, Name: "cluster"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if matrix.Rows[0].Cells[1].Status != "ok" || matrix.Rows[1].Cells[0].Status != "critical" || matrix.Healthy != 1 {
		t.Fatalf("direction or exact hostname identity lost: %+v", matrix)
	}
	if matrix.Rows[0].Collector.Status != "ok" || matrix.Rows[1].Collector.Status != "critical" {
		t.Fatal("collector status must remain separate per source host")
	}
	if matrix.Rows[1].Cells[0].Message != "ICMP timeout" || !matrix.Rows[0].Cells[1].UpdatedAt.Equal(now) {
		t.Fatal("direction diagnostics and timestamps must be preserved")
	}
	fixture.metrics[1][0].UpdatedAt = now.Add(-181 * time.Second)
	fixture.metrics[1][1].UpdatedAt = now.Add(-181 * time.Second)
	_, matrix, err = loadGroupMonitoring(fixture, db.ServiceGroup{ID: groupID, Name: "cluster"}, now)
	if err != nil || matrix.Healthy != 0 || matrix.Rows[0].Cells[1].Status != "stale" || matrix.Rows[0].Collector.Status != "stale" {
		t.Fatalf("old healthy observations must stop counting as healthy: matrix=%+v err=%v", matrix, err)
	}
}

func TestPeerMetricFreshnessAndUnknownAreConservative(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		name, reported, want string
		value                float64
		updated              time.Time
	}{
		{"fresh healthy", "ok", "ok", 1, now},
		{"threshold inclusive", "ok", "ok", 1, now.Add(-180 * time.Second)},
		{"old healthy", "ok", "stale", 1, now.Add(-181 * time.Second)},
		{"no timestamp", "ok", "stale", 1, time.Time{}},
		{"future timestamp", "ok", "unknown", 1, now.Add(2 * time.Minute)},
		{"unknown status", "up", "unknown", 1, now},
		{"contradictory value", "ok", "unknown", 0, now},
		{"warning", "warning", "warning", 1, now},
		{"critical", "critical", "critical", 0, now},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := peerMetricState(db.HostMetric{Status: tc.reported, MetricValue: tc.value, UpdatedAt: tc.updated}, now)
			if state.Status != tc.want {
				t.Fatalf("got %+v, want %s", state, tc.want)
			}
		})
	}
}

func TestGroupMonitoringStoreErrorsNeverShowHealthy(t *testing.T) {
	groupID := int64(1)
	now := time.Now().UTC()
	fixture := &groupMonitoringFixture{
		hosts:     []db.Host{{ID: 1, Hostname: "one.example.test", GroupID: &groupID}, {ID: 2, Hostname: "two.example.test", GroupID: &groupID}},
		metrics:   map[int64][]db.HostMetric{1: {{MetricName: "exchange_peer_reachable", Labels: map[string]string{"peer": "two.example.test"}, Status: "ok", MetricValue: 1, UpdatedAt: now}}},
		metricErr: map[int64]error{1: errors.New("database unavailable")},
	}
	hosts, matrix, err := loadGroupMonitoring(fixture, db.ServiceGroup{ID: 1, Name: "cluster"}, now)
	if err != nil || hosts[0].Collector.Status != "error" || matrix.Rows[0].Cells[1].Status != "error" || matrix.Healthy != 0 {
		t.Fatalf("partial error must invalidate source data: hosts=%v matrix=%+v err=%v", hosts, matrix, err)
	}
	fixture.listErr = errors.New("host lookup unavailable")
	hosts, matrix, err = loadGroupMonitoring(fixture, db.ServiceGroup{ID: 1, Name: "cluster"}, now)
	if err == nil || hosts != nil || matrix != nil {
		t.Fatalf("host list failure should propagate visibly: hosts=%v matrix=%v err=%v", hosts, matrix, err)
	}
}

func TestGroupMonitoringDuplicatePeerLabelsUseNewestAndConservativeTie(t *testing.T) {
	now := time.Now().UTC()
	older := db.HostMetric{ID: 1, Status: "critical", UpdatedAt: now.Add(-time.Minute)}
	newer := db.HostMetric{ID: 2, Status: "ok", MetricValue: 1, UpdatedAt: now}
	if !preferPeerMetric(newer, older, now) {
		t.Fatal("new healthy observation should resolve older failure")
	}
	older.UpdatedAt = now
	if preferPeerMetric(newer, older, now) {
		t.Fatal("timestamp tie must not hide a failure with green")
	}
}

func TestGroupMonitoringLoadsActualHostGroupMembership(t *testing.T) {
	database, err := db.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := store.NewSQLite(database)
	first := &db.ServiceGroup{Name: "first-cluster"}
	second := &db.ServiceGroup{Name: "second-cluster"}
	for _, group := range []*db.ServiceGroup{first, second} {
		if err := st.CreateServiceGroup(group); err != nil {
			t.Fatal(err)
		}
	}
	for _, host := range []*db.Host{
		{Hostname: "one.first.test", Tags: "[]", GroupID: &first.ID},
		{Hostname: "two.first.test", Tags: "[]", GroupID: &first.ID},
		{Hostname: "one.second.test", Tags: "[]", GroupID: &second.ID},
	} {
		if err := st.CreateHost(host); err != nil {
			t.Fatal(err)
		}
	}
	hosts, matrix, err := loadGroupMonitoring(st, *first, time.Now().UTC())
	if err != nil || len(hosts) != 2 || matrix == nil || matrix.Expected != 2 {
		t.Fatalf("group with hosts but no services must expose hosts/matrix: %v %+v %v", hosts, matrix, err)
	}
	hosts, matrix, err = loadGroupMonitoring(st, *second, time.Now().UTC())
	if err != nil || len(hosts) != 1 || matrix != nil {
		t.Fatalf("single host should remain visible without matrix: %v %+v %v", hosts, matrix, err)
	}
}
