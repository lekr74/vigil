package checker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/metrics"
	_ "github.com/asrinfopro/vigil/internal/providers" // register providers
	"github.com/asrinfopro/vigil/internal/store"
)

func TestCheckerRunAll(t *testing.T) {
	database := db.OpenMemoryForTest(t)
	m := metrics.New(store.NewSQLite(database))

	// Create a host
	h := &db.Host{Hostname: "srv-01"}
	db.CreateHost(database, h)

	// Create a mock LibreNMS server
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"devices": []map[string]any{
				{"hostname": "srv-01", "status": 1, "os": "linux", "ip": "10.0.0.1"},
				{"hostname": "unknown-host", "status": 1, "os": "freebsd", "ip": "10.0.0.99"},
			},
		})
	}))
	defer srv.Close()

	// Create a provider service pointing to mock server
	config := `{"url":"` + srv.URL + `","api_token":"test"}`
	svc := &db.ServiceDefinition{
		Name:          "test-librenms",
		Type:          "librenms",
		Category:      "provider",
		Config:        config,
		Enabled:       true,
		CheckInterval: 300,
	}
	db.CreateServiceDefinition(database, svc)

	// Set expectation
	db.SetHostExpectations(database, h.ID, []db.HostExpectation{
		{HostID: h.ID, ServiceID: svc.ID, Expected: true},
	})

	// Run the checker
	chk := New(store.NewSQLite(database), m, "", nil)
	chk.RunAll(context.Background())

	// Verify: srv-01 should be present in check_latest
	checks, err := db.GetCheckLatestForHost(database, h.ID)
	if err != nil {
		t.Fatalf("GetCheckLatestForHost failed: %v", err)
	}
	if len(checks) != 1 {
		t.Fatalf("got %d checks, want 1", len(checks))
	}
	if !checks[0].Present {
		t.Error("srv-01 should be present")
	}

	// Verify: unknown-host should be in discovered_hosts
	discovered, _ := db.ListDiscoveredHosts(database)
	if len(discovered) != 1 {
		t.Fatalf("got %d discovered, want 1", len(discovered))
	}
	if discovered[0].Identifier != "unknown-host" {
		t.Errorf("discovered identifier = %s, want unknown-host", discovered[0].Identifier)
	}

	// Verify: gaps should be 0 (srv-01 is present)
	gaps, _ := db.GetGaps(database)
	if len(gaps) != 0 {
		t.Errorf("got %d gaps, want 0", len(gaps))
	}

	// Verify: audit log entry exists
	entries, _ := db.ListAuditLog(database, "", "check_run", "", "")
	if len(entries) != 1 {
		t.Errorf("got %d audit entries, want 1", len(entries))
	}
}

func TestCheckerRunService(t *testing.T) {
	database := db.OpenMemoryForTest(t)
	m := metrics.New(store.NewSQLite(database))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"devices": []map[string]any{
				{"hostname": "srv-01", "status": 1, "os": "linux", "ip": "10.0.0.1"},
			},
		})
	}))
	defer srv.Close()

	h := &db.Host{Hostname: "srv-01"}
	db.CreateHost(database, h)

	config := `{"url":"` + srv.URL + `","api_token":"test"}`
	svc := &db.ServiceDefinition{
		Name: "test-lnms", Type: "librenms", Category: "provider",
		Config: config, Enabled: true, CheckInterval: 300,
	}
	db.CreateServiceDefinition(database, svc)

	chk := New(store.NewSQLite(database), m, "", nil)
	if err := chk.RunService(context.Background(), svc.ID); err != nil {
		t.Fatalf("RunService failed: %v", err)
	}

	checks, _ := db.GetCheckLatestForHost(database, h.ID)
	if len(checks) != 1 || !checks[0].Present {
		t.Error("expected srv-01 to be present after RunService")
	}
}
