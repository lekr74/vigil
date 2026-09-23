package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/store"
	"github.com/go-chi/chi/v5"
)

type dashboardTestStore struct {
	store.Store
	sentinelErr         error
	availabilityStarted chan struct{}
	availabilityRelease chan struct{}
	checks              []db.ActiveCheck
	incidents           []db.Incident
	resultBlock         chan struct{}
	mu                  sync.Mutex
	loaded              []int64
	running, peak       int
}

func (st *dashboardTestStore) ListSentinels() ([]db.Sentinel, error) {
	if st.sentinelErr != nil {
		return nil, st.sentinelErr
	}
	return []db.Sentinel{{Name: `<script>alert(1)</script>`, Enabled: true}}, nil
}
func (st *dashboardTestStore) GetServiceAvailability(time.Time) ([]db.ServiceAvailability, error) {
	close(st.availabilityStarted)
	<-st.availabilityRelease
	return nil, nil
}
func (st *dashboardTestStore) ListActiveChecks() ([]db.ActiveCheck, error) { return st.checks, nil }
func (st *dashboardTestStore) GetOpenIncidents() ([]db.Incident, error)    { return st.incidents, nil }
func (st *dashboardTestStore) GetFailingActiveChecks() ([]db.ActiveCheckLatest, error) {
	panic("legacy latest must not supply dashboard health")
}
func (st *dashboardTestStore) GetLastActiveCheckResultPerSource(id int64) ([]db.ActiveCheckResult, error) {
	st.mu.Lock()
	st.loaded = append(st.loaded, id)
	st.running++
	if st.running > st.peak {
		st.peak = st.running
	}
	st.mu.Unlock()
	if st.resultBlock != nil {
		<-st.resultBlock
	}
	st.mu.Lock()
	st.running--
	st.mu.Unlock()
	return []db.ActiveCheckResult{{Timestamp: time.Now(), Status: "up"}, {Timestamp: time.Now(), Status: "down"}}, nil
}
func (*dashboardTestStore) GetActiveCheckHistory(int64, time.Time) ([]db.ActiveCheckHistoryPoint, error) {
	panic("history must not be loaded by dashboard preview")
}
func (*dashboardTestStore) GetLastActiveCheckResult(int64) (*db.ActiveCheckResult, error) {
	panic("a single source must not mask other sources")
}

func TestDashboardShellDoesNotAccessStore(t *testing.T) {
	ts, srv := setupTestServer(t)
	// The nil embedded interface panics on any datastore call, not just summary.
	srv.Store = &dashboardTestStore{}
	response, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != 200 {
		t.Fatalf("status %d", response.StatusCode)
	}
	for _, want := range []string{`data-dashboard-section="autodiscover"`, `data-dashboard-section="checks"`, `data-dashboard-section="availability"`, `id="live-checks-per-min"`, `id="live-logs"`, `/static/dashboard.js`, "Loading infrastructure overview"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("shell missing %s", want)
		}
	}
	if strings.Index(string(body), `data-dashboard-section="autodiscover"`) > strings.Index(string(body), `data-dashboard-section="checks"`) {
		t.Fatal("Autodiscover must be visible before the generic checks preview")
	}
	for _, bad := range []string{"all clear", "all passing", "0 failing", "0%"} {
		if strings.Contains(string(body), bad) {
			t.Fatalf("shell presents a false result %s", bad)
		}
	}
}

func TestDashboardSectionsFailIndependentlyAndEscapeHTML(t *testing.T) {
	ts, srv := setupTestServer(t)
	st := &dashboardTestStore{Store: srv.Store, availabilityStarted: make(chan struct{}), availabilityRelease: make(chan struct{})}
	srv.Store = st
	finished := make(chan struct{})
	go func() {
		response, err := http.Get(ts.URL + "/dashboard/sections/availability")
		if err == nil {
			response.Body.Close()
		}
		close(finished)
	}()
	<-st.availabilityStarted
	read := func(path string) (int, string) {
		t.Helper()
		response, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(body)
	}
	status, body := read("/dashboard/sections/sentinels")
	if status != 200 || !strings.Contains(body, `data-dashboard-fragment="sentinels"`) || strings.Contains(body, "<script>") {
		t.Fatalf("sentinels blocked or unsafe: %d %s", status, body)
	}
	// A retry cannot start another expensive job while the first is still running.
	status, _ = read("/dashboard/sections/availability")
	if status != 503 {
		t.Fatalf("busy availability status %d", status)
	}
	st.sentinelErr = errors.New("private database connection error")
	status, body = read("/dashboard/sections/sentinels")
	if status != 503 || strings.Contains(body, "private") || strings.Contains(body, "0 / ") {
		t.Fatal("store failure became a zero or exposed diagnostics")
	}
	status, _ = read("/dashboard/sections/unknown")
	if status != 404 {
		t.Fatal("unknown section accepted")
	}
	close(st.availabilityRelease)
	<-finished
}

func TestDashboardSectionsPreserveAdminBoundary(t *testing.T) {
	srv := &Server{Config: &config.Config{}, Store: &dashboardTestStore{}}
	router := chi.NewRouter()
	registerProtectedRoutes(router, srv)
	for _, path := range []string{"/", "/dashboard/sections/checks", "/dashboard/sections/autodiscover"} {
		request := httptest.NewRequest("GET", path, nil).WithContext(context.WithValue(context.Background(), auth.RoleKey, auth.RoleViewer))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if path == "/" && response.Code != 302 {
			t.Fatalf("viewer home %d", response.Code)
		}
		if path != "/" && (response.Code != 302 || response.Header().Get("Location") != "/status") {
			t.Fatalf("viewer fragment %d", response.Code)
		}
	}
}

func TestDashboardPreviewBoundsWorkAndPrioritizesIncidents(t *testing.T) {
	_, srv := setupTestServer(t)
	id := int64(25)
	st := &dashboardTestStore{Store: srv.Store, incidents: []db.Incident{{CheckID: &id}}, resultBlock: make(chan struct{})}
	for id := int64(1); id <= 25; id++ {
		st.checks = append(st.checks, db.ActiveCheck{ID: id, Enabled: true})
	}
	srv.Store = st
	result := make(chan dashboardChecksData)
	go func() {
		data, err := srv.dashboardChecks(context.Background())
		if err != nil {
			panic(err)
		}
		result <- data.(dashboardChecksData)
	}()
	deadline := time.Now().Add(time.Second)
	for {
		st.mu.Lock()
		running := st.running
		st.mu.Unlock()
		if running == 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("workers never started")
		}
		time.Sleep(time.Millisecond)
	}
	st.mu.Lock()
	if st.peak > 4 {
		t.Fatal("unbounded history requests")
	}
	st.mu.Unlock()
	close(st.resultBlock)
	data := <-result
	if data.Enabled != 25 || len(data.Checks) != 20 || data.Checks[0].Check.ID != 25 {
		t.Fatalf("unexpected preview %+v", data)
	}
	if len(st.loaded) != 20 || st.peak > 4 {
		t.Fatalf("loaded %d peak %d", len(st.loaded), st.peak)
	}
	for _, row := range data.Checks {
		if row.Status != "down" || row.Sources != 2 {
			t.Fatal("a successful source masked a failing source")
		}
	}
}

func TestDashboardCheckStateDoesNotConfirmStaleOrUnknownSources(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		results []db.ActiveCheckResult
		want    string
	}{
		{"empty", nil, "unknown"},
		{"all current", []db.ActiveCheckResult{{Timestamp: now, Status: "up"}}, "up"},
		{"stale source", []db.ActiveCheckResult{{Timestamp: now, Status: "up"}, {Timestamp: now.Add(-4 * time.Minute), Status: "up"}}, "unknown"},
		{"future", []db.ActiveCheckResult{{Timestamp: now.Add(time.Second), Status: "up"}}, "unknown"},
		{"warning", []db.ActiveCheckResult{{Timestamp: now, Status: "degraded"}}, "degraded"},
		{"invalid", []db.ActiveCheckResult{{Timestamp: now, Status: "unexpected"}}, "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := dashboardCheckState(db.ActiveCheck{CheckInterval: 60}, "host", tc.results, now)
			if row.Status != tc.want {
				t.Fatalf("got %+v", row)
			}
		})
	}
}

func TestDashboardCancellationWaitsForStartedReadsAndStopsLaunching(t *testing.T) {
	_, srv := setupTestServer(t)
	st := &dashboardTestStore{Store: srv.Store, resultBlock: make(chan struct{})}
	for id := int64(1); id <= 25; id++ {
		st.checks = append(st.checks, db.ActiveCheck{ID: id, Enabled: true})
	}
	srv.Store = st
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := srv.dashboardChecks(ctx); done <- err }()
	deadline := time.Now().Add(time.Second)
	for {
		st.mu.Lock()
		running := st.running
		st.mu.Unlock()
		if running == 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("workers never started")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case <-done:
		t.Fatal("request returned before already running reads ended")
	case <-time.After(10 * time.Millisecond):
	}
	close(st.resultBlock)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error %v", err)
	}
	if len(st.loaded) != 4 {
		t.Fatalf("launched %d reads after cancellation", len(st.loaded))
	}
}

type dashboardAutodiscoverTestStore struct {
	*dashboardTestStore
	hosts   []db.Host
	hostErr error
}

func (st *dashboardAutodiscoverTestStore) ListHosts(string, string, string) ([]db.Host, error) {
	return st.hosts, st.hostErr
}
func (*dashboardAutodiscoverTestStore) ListSentinelExclusions(int64) ([]int64, error) {
	return nil, nil
}

func TestDashboardAutodiscoverIsIndependentOfChecksPreview(t *testing.T) {
	ts, srv := setupTestServer(t)
	st := &dashboardAutodiscoverTestStore{dashboardTestStore: &dashboardTestStore{Store: srv.Store}}
	for id := int64(1); id <= dashboardCheckPreviewLimit; id++ {
		st.checks = append(st.checks, db.ActiveCheck{ID: id, HostID: 1, PluginType: "http", Enabled: true})
	}
	for id := int64(101); id <= 105; id++ {
		host := db.Host{ID: id, Hostname: fmt.Sprintf("ex%d.monmailpro.lu", id-100)}
		st.hosts = append(st.hosts, host)
		st.checks = append(st.checks, db.ActiveCheck{ID: id, HostID: id, Target: host.Hostname, PluginType: "autodiscover4", Enabled: true, CheckInterval: 60, Config: []byte(`{"password":"private-check-password"}`)})
	}
	srv.Store = st
	response, err := http.Get(ts.URL + "/dashboard/sections/autodiscover")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || response.Header.Get("X-Vigil-Dashboard-Section") != "autodiscover" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Autodiscover fragment unavailable: status %d", response.StatusCode)
	}
	for _, want := range []string{`data-dashboard-fragment="autodiscover"`, "Exchange Autodiscover", "/active-checks?plugin_type=autodiscover4", "ex1.monmailpro.lu", "ex5.monmailpro.lu"} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("Autodiscover fragment missing %q: %s", want, body)
		}
	}
	if strings.Contains(string(body), "private-check-password") {
		t.Fatal("Autodiscover fragment exposed check credentials")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.loaded) != 5 {
		t.Fatalf("loaded %d results; need only the five Autodiscover checks", len(st.loaded))
	}
	for _, id := range st.loaded {
		if id < 101 || id > 105 {
			t.Fatalf("loaded unrelated preview check %d", id)
		}
	}
}

func TestDashboardAutodiscoverFailureAndBusyGate(t *testing.T) {
	ts, srv := setupTestServer(t)
	st := &dashboardAutodiscoverTestStore{dashboardTestStore: &dashboardTestStore{Store: srv.Store}, hostErr: errors.New("private host query failure")}
	srv.Store = st
	response, err := http.Get(ts.URL + "/dashboard/sections/autodiscover")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable || strings.Contains(string(body), "private") {
		t.Fatalf("database failure was exposed or presented as healthy: %d %s", response.StatusCode, body)
	}
	gate := dashboardHeavySections["autodiscover"]
	gate <- struct{}{}
	defer func() { <-gate }()
	response, err = http.Get(ts.URL + "/dashboard/sections/autodiscover")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("busy Autodiscover must not start another expensive read: %d", response.StatusCode)
	}
	response, err = http.Get(ts.URL + "/dashboard/sections/sentinels")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("busy Autodiscover must not block other sections: %d", response.StatusCode)
	}
}
