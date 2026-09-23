package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
)

type autodiscoverFixture struct {
	checks       []db.ActiveCheck
	sentinels    []db.Sentinel
	results      map[int64][]db.ActiveCheckResult
	exclusions   map[int64][]int64
	readErr      map[int64]error
	exclusionErr error
	mu           sync.Mutex
	loaded       []int64
}

func (f *autodiscoverFixture) ListActiveChecks() ([]db.ActiveCheck, error) { return f.checks, nil }
func (f *autodiscoverFixture) ListSentinels() ([]db.Sentinel, error)       { return f.sentinels, nil }
func (f *autodiscoverFixture) ListSentinelExclusions(id int64) ([]int64, error) {
	return f.exclusions[id], f.exclusionErr
}
func (f *autodiscoverFixture) GetLastActiveCheckResultPerSource(id int64) ([]db.ActiveCheckResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loaded = append(f.loaded, id)
	return f.results[id], f.readErr[id]
}
func healthyAutodiscoverResult(now time.Time, source *int64) db.ActiveCheckResult {
	return db.ActiveCheckResult{Timestamp: now, SentinelID: source, Status: "up", Details: json.RawMessage(`{"AutodiscoverValid":true,"Status":200}`)}
}
func TestAutodiscoverMatrixIncludesExpectedSourcesAndGroupBoundary(t *testing.T) {
	now := time.Now()
	one, two, three := int64(1), int64(2), int64(3)
	f := &autodiscoverFixture{checks: []db.ActiveCheck{{ID: 104, HostID: 14, PluginType: "autodiscover4", Enabled: true, CheckInterval: 60}, {ID: 105, HostID: 15, PluginType: "autodiscover4", Enabled: true}, {ID: 106, HostID: 14, PluginType: "exchange4", Enabled: true}, {ID: 107, HostID: 14, PluginType: "autodiscover6"}}, sentinels: []db.Sentinel{{ID: 1, Name: "Oracle", Enabled: true}, {ID: 2, Name: "Fenrir", Enabled: true}, {ID: 3, Name: "Old", Enabled: false}}, results: map[int64][]db.ActiveCheckResult{104: {healthyAutodiscoverResult(now, nil), healthyAutodiscoverResult(now, &one), healthyAutodiscoverResult(now, &three)}}}
	view, err := loadAutodiscoverMonitoring(context.Background(), f, []db.Host{{ID: 14, Hostname: "ex1"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Rows) != 2 || len(view.Sources) != 3 || view.Expected != 3 || view.Healthy != 2 {
		t.Fatalf("incorrect membership or totals: %+v", view)
	}
	if view.Rows[0].Cells[2].Status != "missing" || view.Rows[1].Cells[0].Status != "disabled" {
		t.Fatal("missing or disabled source shown healthy")
	}
	if len(f.loaded) != 1 || f.loaded[0] != 104 {
		t.Fatalf("unrelated or disabled checks queried: %v", f.loaded)
	}
	f.exclusions = map[int64][]int64{two: {104}}
	view, err = loadAutodiscoverMonitoring(context.Background(), f, []db.Host{{ID: 14}}, now)
	if err != nil || view.Expected != 2 || view.Healthy != 2 || view.Rows[0].Cells[2].Status != "excluded" {
		t.Fatal("excluded source counted")
	}
	f.readErr = map[int64]error{104: errors.New("secret backend diagnostic")}
	view, err = loadAutodiscoverMonitoring(context.Background(), f, []db.Host{{ID: 14}}, now)
	if err != nil || view.Healthy != 0 || view.Rows[0].Cells[0].Status != "error" || strings.Contains(view.Rows[0].Cells[0].Message, "secret") {
		t.Fatal("read failure must be safe and unavailable")
	}
	f.exclusionErr = errors.New("unavailable")
	if _, err = loadAutodiscoverMonitoring(context.Background(), f, []db.Host{{ID: 14}}, now); err == nil {
		t.Fatal("unknown assignment must fail closed")
	}
}
func TestAutodiscoverCellFreshnessAndValidatedSuccess(t *testing.T) {
	now := time.Now()
	c := db.ActiveCheck{CheckInterval: 60}
	failedCondition := false
	for _, tc := range []struct {
		name   string
		result db.ActiveCheckResult
		want   string
	}{
		{"healthy", healthyAutodiscoverResult(now, nil), "ok"},
		{"Influx compact success", db.ActiveCheckResult{Timestamp: now, Status: "up"}, "ok"},
		{"Influx compact failure", db.ActiveCheckResult{Timestamp: now, Status: "down"}, "critical"},
		{"Influx compact degraded", db.ActiveCheckResult{Timestamp: now, Status: "degraded"}, "warning"},
		{"Influx compact unknown", db.ActiveCheckResult{Timestamp: now, Status: "unknown"}, "unknown"},
		{"Influx compact stale", db.ActiveCheckResult{Timestamp: now.Add(-181 * time.Second), Status: "up"}, "stale"},
		{"Influx compact future", db.ActiveCheckResult{Timestamp: now.Add(time.Second), Status: "up"}, "unknown"},
		{"Influx compact missing timestamp", db.ActiveCheckResult{Status: "up"}, "missing"},
		{"failed condition", db.ActiveCheckResult{Timestamp: now, Status: "up", ConditionsMet: &failedCondition}, "critical"},
		{"malformed details", db.ActiveCheckResult{Timestamp: now, Status: "up", Details: json.RawMessage(`{`)}, "unknown"},
		{"stale", healthyAutodiscoverResult(now.Add(-181*time.Second), nil), "stale"},
		{"future", healthyAutodiscoverResult(now.Add(time.Second), nil), "unknown"},
		{"generic success", db.ActiveCheckResult{Timestamp: now, Status: "up", Details: json.RawMessage(`{"Status":200}`)}, "unknown"},
		{"bad XML", db.ActiveCheckResult{Timestamp: now, Status: "down", Message: "private data", Details: json.RawMessage(`{"Status":200,"Stage":"autodiscover","Body":"private XML"}`)}, "critical"},
		{"auth denied", db.ActiveCheckResult{Timestamp: now, Status: "down", Details: json.RawMessage(`{"Status":401,"Stage":"authentication"}`)}, "critical"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cell := autodiscoverCell(c, tc.result, now)
			if cell.Status != tc.want || strings.Contains(cell.Message, "private") {
				t.Fatalf("unexpected cell: %+v", cell)
			}
		})
	}
	c.CheckInterval = 300
	if autodiscoverCell(c, healthyAutodiscoverResult(now.Add(-4*time.Minute), nil), now).Status != "ok" {
		t.Fatal("configured longer interval ignored")
	}
}

func TestAutodiscoverMatrixCompactProductionResults(t *testing.T) {
	// Influx's active_check_latest measurement contains status, timestamp and
	// latency, but no Details or ConditionsMet (unlike SQLite test fixtures).
	now := time.Now()
	latency := 42
	f := &autodiscoverFixture{
		sentinels: []db.Sentinel{{ID: 1, Name: "Oracle", Enabled: true}, {ID: 2, Name: "Fenrir", Enabled: true}},
		results:   make(map[int64][]db.ActiveCheckResult),
	}
	var hosts []db.Host
	for id := int64(1); id <= 5; id++ {
		hosts = append(hosts, db.Host{ID: id, Hostname: fmt.Sprintf("ex%d", id)})
		f.checks = append(f.checks, db.ActiveCheck{ID: id, HostID: id, PluginType: "autodiscover4", Enabled: true, CheckInterval: 60})
		for source := int64(0); source <= 2; source++ {
			r := db.ActiveCheckResult{CheckID: id, Timestamp: now.Add(-time.Minute), Status: "up", LatencyMs: &latency}
			if source != 0 {
				sourceID := source
				r.SentinelID = &sourceID
			}
			f.results[id] = append(f.results[id], r)
		}
	}
	view, err := loadAutodiscoverMonitoring(context.Background(), f, hosts, now)
	if err != nil || view.Healthy != 15 || view.Expected != 15 {
		t.Fatalf("compact production results: view=%+v err=%v", view, err)
	}
	for _, row := range view.Rows {
		for _, cell := range row.Cells {
			if cell.Status != "ok" || cell.LatencyText != "42 ms" {
				t.Fatalf("unexpected compact result cell: %+v", cell)
			}
		}
	}
}
func TestGroupAutodiscoverVisibleWithoutServices(t *testing.T) {
	ts, s := setupTestServer(t)
	g := &db.ServiceGroup{Name: "mail-cluster"}
	if e := s.Store.CreateServiceGroup(g); e != nil {
		t.Fatal(e)
	}
	h := &db.Host{Hostname: "ex1.mail.test", GroupID: &g.ID, Tags: "[]"}
	if e := s.Store.CreateHost(h); e != nil {
		t.Fatal(e)
	}
	c := &db.ActiveCheck{HostID: h.ID, PluginType: "autodiscover4", Target: h.Hostname, Enabled: true, CheckInterval: 60, Timeout: 60, Config: json.RawMessage(`{"password":"must-not-render"}`)}
	if e := s.Store.CreateActiveCheck(c); e != nil {
		t.Fatal(e)
	}
	r := healthyAutodiscoverResult(time.Now(), nil)
	r.Details = nil // Match the production latest-per-source projection.
	r.CheckID = c.ID
	if e := s.Store.InsertActiveCheckResult(&r); e != nil {
		t.Fatal(e)
	}
	resp, e := http.Get(fmt.Sprintf("%s/groups/%d", ts.URL, g.ID))
	if e != nil {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	body := string(b)
	for _, want := range []string{`id="autodiscover"`, "Exchange Autodiscover", "1 / 1 vérifications réussies", "Vigil", fmt.Sprintf(`/active-checks/%d`, c.ID), "data-live-monitoring-status"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(body, "must-not-render") {
		t.Fatal("secret exposed")
	}
}
