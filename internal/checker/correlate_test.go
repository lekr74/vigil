package checker

import (
	"testing"

	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/providers"
	"github.com/asrinfopro/vigil/internal/store"
)

func TestCorrelateExactHostname(t *testing.T) {
	database := db.OpenMemoryForTest(t)

	h := &db.Host{Hostname: "srv-01"}
	db.CreateHost(database, h)

	svc := &db.ServiceDefinition{Name: "librenms", Type: "librenms", Category: "provider"}
	db.CreateServiceDefinition(database, svc)

	results := []providers.HostResult{
		{Identifier: "srv-01", Present: true, Metadata: map[string]any{"os": "linux"}},
	}

	cr, matchedIDs := Correlate(store.NewSQLite(database), svc.ID, results)

	if cr.Matched != 1 {
		t.Errorf("matched = %d, want 1", cr.Matched)
	}
	if cr.Discovered != 0 {
		t.Errorf("discovered = %d, want 0", cr.Discovered)
	}
	if len(matchedIDs) != 1 || matchedIDs[0] != h.ID {
		t.Errorf("matchedIDs = %v, want [%d]", matchedIDs, h.ID)
	}

	// Verify check_latest was created
	checks, _ := db.GetCheckLatestForHost(database, h.ID)
	if len(checks) != 1 {
		t.Fatalf("got %d checks, want 1", len(checks))
	}
	if !checks[0].Present {
		t.Error("expected present=true")
	}
}

func TestCorrelateByAlias(t *testing.T) {
	database := db.OpenMemoryForTest(t)

	h := &db.Host{Hostname: "srv-01"}
	db.CreateHost(database, h)
	db.CreateHostAlias(database, &db.HostAlias{HostID: h.ID, Alias: "10.0.0.1", Source: "ip"})

	svc := &db.ServiceDefinition{Name: "librenms", Type: "librenms", Category: "provider"}
	db.CreateServiceDefinition(database, svc)

	// Provider returns the IP, not the hostname
	results := []providers.HostResult{
		{Identifier: "10.0.0.1", Present: true, Metadata: map[string]any{"ip": "10.0.0.1"}},
	}

	cr, matchedIDs := Correlate(store.NewSQLite(database), svc.ID, results)

	if cr.Matched != 1 {
		t.Errorf("matched = %d, want 1", cr.Matched)
	}
	if len(matchedIDs) != 1 || matchedIDs[0] != h.ID {
		t.Errorf("matchedIDs = %v, want [%d]", matchedIDs, h.ID)
	}

	checks, _ := db.GetCheckLatestForHost(database, h.ID)
	if len(checks) != 1 || !checks[0].Present {
		t.Error("expected check present=true via alias match")
	}
}

func TestCorrelateNotFound(t *testing.T) {
	database := db.OpenMemoryForTest(t)

	svc := &db.ServiceDefinition{Name: "librenms", Type: "librenms", Category: "provider"}
	db.CreateServiceDefinition(database, svc)

	// No hosts in DB — should go to discovered
	results := []providers.HostResult{
		{Identifier: "unknown-host", Present: true, Metadata: map[string]any{"os": "linux"}},
	}

	cr, matchedIDs := Correlate(store.NewSQLite(database), svc.ID, results)

	if cr.Matched != 0 {
		t.Errorf("matched = %d, want 0", cr.Matched)
	}
	if cr.Discovered != 1 {
		t.Errorf("discovered = %d, want 1", cr.Discovered)
	}
	if len(matchedIDs) != 0 {
		t.Errorf("matchedIDs = %v, want empty", matchedIDs)
	}

	// Verify discovered_hosts was created
	discovered, _ := db.ListDiscoveredHosts(database)
	if len(discovered) != 1 {
		t.Fatalf("got %d discovered, want 1", len(discovered))
	}
	if discovered[0].Identifier != "unknown-host" {
		t.Errorf("identifier = %s, want unknown-host", discovered[0].Identifier)
	}
}

func TestCorrelateMixed(t *testing.T) {
	database := db.OpenMemoryForTest(t)

	h := &db.Host{Hostname: "srv-01"}
	db.CreateHost(database, h)
	db.CreateHostAlias(database, &db.HostAlias{HostID: h.ID, Alias: "server-one", Source: "manual"})

	svc := &db.ServiceDefinition{Name: "prom", Type: "prometheus", Category: "provider"}
	db.CreateServiceDefinition(database, svc)

	results := []providers.HostResult{
		{Identifier: "srv-01", Present: true},     // exact match
		{Identifier: "server-one", Present: true}, // alias match (same host)
		{Identifier: "new-host", Present: true},   // no match → discovered
	}

	cr, matchedIDs := Correlate(store.NewSQLite(database), svc.ID, results)

	// srv-01 and server-one both match the same host
	if cr.Matched != 2 {
		t.Errorf("matched = %d, want 2", cr.Matched)
	}
	if cr.Discovered != 1 {
		t.Errorf("discovered = %d, want 1", cr.Discovered)
	}
	// Both matched IDs should be the same host
	if len(matchedIDs) != 2 {
		t.Errorf("matchedIDs length = %d, want 2", len(matchedIDs))
	}
	for _, id := range matchedIDs {
		if id != h.ID {
			t.Errorf("unexpected matched ID %d, want %d", id, h.ID)
		}
	}
}
