package db

import (
	"database/sql"
	"testing"
	"time"
)

func setupTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := OpenMemory()
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestMigrations(t *testing.T) {
	db := setupTestDB(t)

	// Verify all tables exist
	tables := []string{
		"hosts", "service_groups", "service_definitions", "host_expectations",
		"host_aliases", "check_latest", "active_check_latest", "sentinels",
		"sentinel_assignments", "discovered_hosts", "audit_log",
	}
	for _, table := range tables {
		var count int
		err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count)
		if err != nil {
			t.Errorf("table %s does not exist: %v", table, err)
		}
	}
}

func TestForeignKeysEnabled(t *testing.T) {
	db := setupTestDB(t)

	var fk int
	db.QueryRow("PRAGMA foreign_keys").Scan(&fk)
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}
}

// ============================================================
// HOSTS
// ============================================================

func TestCreateHost(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01.example.com", DisplayName: "Server 01", Tags: `["prod","gpu"]`}
	if err := CreateHost(db, h); err != nil {
		t.Fatalf("CreateHost failed: %v", err)
	}
	if h.ID == 0 {
		t.Error("expected non-zero ID")
	}
}

func TestCreateHostDuplicate(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01"}
	CreateHost(db, h)

	h2 := &Host{Hostname: "srv-01"}
	err := CreateHost(db, h2)
	if err == nil {
		t.Fatal("expected error for duplicate hostname")
	}
	if err.Error() != "conflict: hostname already exists" {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestGetHost(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01", DisplayName: "Server 1"}
	CreateHost(db, h)

	got, err := GetHost(db, h.ID)
	if err != nil {
		t.Fatalf("GetHost failed: %v", err)
	}
	if got.Hostname != "srv-01" {
		t.Errorf("hostname = %s, want srv-01", got.Hostname)
	}
	if got.DisplayName != "Server 1" {
		t.Errorf("display_name = %s, want Server 1", got.DisplayName)
	}
}

func TestGetHostNotFound(t *testing.T) {
	db := setupTestDB(t)

	got, err := GetHost(db, 999)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Error("expected nil for nonexistent host")
	}
}

func TestListHosts(t *testing.T) {
	db := setupTestDB(t)

	CreateHost(db, &Host{Hostname: "alpha"})
	CreateHost(db, &Host{Hostname: "beta"})
	CreateHost(db, &Host{Hostname: "gamma", Tags: `["gpu"]`})

	// List all
	hosts, err := ListHosts(db, "", "", "")
	if err != nil {
		t.Fatalf("ListHosts failed: %v", err)
	}
	if len(hosts) != 3 {
		t.Errorf("got %d hosts, want 3", len(hosts))
	}

	// Search
	hosts, _ = ListHosts(db, "", "alp", "")
	if len(hosts) != 1 {
		t.Errorf("search 'alp': got %d hosts, want 1", len(hosts))
	}

	// Tag filter
	hosts, _ = ListHosts(db, "gpu", "", "")
	if len(hosts) != 1 {
		t.Errorf("tag 'gpu': got %d hosts, want 1", len(hosts))
	}
}

func TestUpdateHost(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01"}
	CreateHost(db, h)

	h.Hostname = "srv-01-renamed"
	h.DisplayName = "Updated"
	if err := UpdateHost(db, h); err != nil {
		t.Fatalf("UpdateHost failed: %v", err)
	}

	got, _ := GetHost(db, h.ID)
	if got.Hostname != "srv-01-renamed" {
		t.Errorf("hostname = %s, want srv-01-renamed", got.Hostname)
	}
}

func TestDeleteHost(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01"}
	CreateHost(db, h)

	if err := DeleteHost(db, h.ID); err != nil {
		t.Fatalf("DeleteHost failed: %v", err)
	}

	got, _ := GetHost(db, h.ID)
	if got != nil {
		t.Error("expected nil after delete")
	}
}

func TestDeleteHostCascade(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01"}
	CreateHost(db, h)

	// Create a service and expectation
	svc := &ServiceDefinition{Name: "test-svc", Type: "test", Category: "provider"}
	CreateServiceDefinition(db, svc)

	SetHostExpectations(db, h.ID, []HostExpectation{
		{HostID: h.ID, ServiceID: svc.ID, Expected: true},
	})

	CreateHostAlias(db, &HostAlias{HostID: h.ID, Alias: "alias-01", Source: "manual"})

	// Delete host - should cascade
	DeleteHost(db, h.ID)

	// Verify expectations are gone
	exps, _ := GetHostExpectations(db, h.ID)
	if len(exps) != 0 {
		t.Errorf("expectations not cascaded: got %d", len(exps))
	}

	// Verify aliases are gone
	aliases, _ := ListHostAliases(db, h.ID)
	if len(aliases) != 0 {
		t.Errorf("aliases not cascaded: got %d", len(aliases))
	}
}

// ============================================================
// SERVICE GROUPS
// ============================================================

func TestCRUDServiceGroup(t *testing.T) {
	db := setupTestDB(t)

	g := &ServiceGroup{Name: "monitoring", DisplayName: "Monitoring", Icon: "M"}
	if err := CreateServiceGroup(db, g); err != nil {
		t.Fatalf("CreateServiceGroup failed: %v", err)
	}

	got, _ := GetServiceGroup(db, g.ID)
	if got.Name != "monitoring" {
		t.Errorf("name = %s, want monitoring", got.Name)
	}

	groups, _ := ListServiceGroups(db)
	if len(groups) != 1 {
		t.Errorf("got %d groups, want 1", len(groups))
	}

	g.DisplayName = "Updated"
	UpdateServiceGroup(db, g)
	got, _ = GetServiceGroup(db, g.ID)
	if got.DisplayName != "Updated" {
		t.Errorf("display_name = %s, want Updated", got.DisplayName)
	}

	DeleteServiceGroup(db, g.ID)
	got, _ = GetServiceGroup(db, g.ID)
	if got != nil {
		t.Error("expected nil after delete")
	}
}

// ============================================================
// SERVICE DEFINITIONS
// ============================================================

func TestCRUDServiceDefinition(t *testing.T) {
	db := setupTestDB(t)

	s := &ServiceDefinition{Name: "librenms", Type: "librenms", Category: "provider", CheckInterval: 300}
	if err := CreateServiceDefinition(db, s); err != nil {
		t.Fatalf("CreateServiceDefinition failed: %v", err)
	}

	got, _ := GetServiceDefinition(db, s.ID)
	if got.Name != "librenms" {
		t.Errorf("name = %s, want librenms", got.Name)
	}

	services, _ := ListServiceDefinitions(db, "provider", nil)
	if len(services) != 1 {
		t.Errorf("got %d services, want 1", len(services))
	}

	s.DisplayName = "LibreNMS Updated"
	UpdateServiceDefinition(db, s)
	got, _ = GetServiceDefinition(db, s.ID)
	if got.DisplayName != "LibreNMS Updated" {
		t.Errorf("display_name = %s, want LibreNMS Updated", got.DisplayName)
	}

	DeleteServiceDefinition(db, s.ID)
	got, _ = GetServiceDefinition(db, s.ID)
	if got != nil {
		t.Error("expected nil after delete")
	}
}

// ============================================================
// EXPECTATIONS
// ============================================================

func TestHostExpectations(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01"}
	CreateHost(db, h)

	s1 := &ServiceDefinition{Name: "svc1", Type: "test", Category: "provider"}
	s2 := &ServiceDefinition{Name: "svc2", Type: "test", Category: "provider"}
	CreateServiceDefinition(db, s1)
	CreateServiceDefinition(db, s2)

	exps := []HostExpectation{
		{HostID: h.ID, ServiceID: s1.ID, Expected: true},
		{HostID: h.ID, ServiceID: s2.ID, Expected: true},
	}
	if err := SetHostExpectations(db, h.ID, exps); err != nil {
		t.Fatalf("SetHostExpectations failed: %v", err)
	}

	got, _ := GetHostExpectations(db, h.ID)
	if len(got) != 2 {
		t.Errorf("got %d expectations, want 2", len(got))
	}

	// Bulk replace
	SetHostExpectations(db, h.ID, []HostExpectation{
		{HostID: h.ID, ServiceID: s1.ID, Expected: false},
	})
	got, _ = GetHostExpectations(db, h.ID)
	if len(got) != 1 {
		t.Errorf("after replace: got %d expectations, want 1", len(got))
	}
}

// ============================================================
// ALIASES
// ============================================================

func TestHostAliases(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01"}
	CreateHost(db, h)

	a := &HostAlias{HostID: h.ID, Alias: "10.0.0.1", Source: "manual"}
	if err := CreateHostAlias(db, a); err != nil {
		t.Fatalf("CreateHostAlias failed: %v", err)
	}

	aliases, _ := ListHostAliases(db, h.ID)
	if len(aliases) != 1 {
		t.Errorf("got %d aliases, want 1", len(aliases))
	}

	DeleteHostAlias(db, h.ID, a.ID)
	aliases, _ = ListHostAliases(db, h.ID)
	if len(aliases) != 0 {
		t.Errorf("after delete: got %d aliases, want 0", len(aliases))
	}
}

// ============================================================
// SENTINELS
// ============================================================

func TestCRUDSentinel(t *testing.T) {
	db := setupTestDB(t)

	s := &Sentinel{Name: "paris-dc", Location: "Paris", AuthToken: "token123", Enabled: true}
	if err := CreateSentinel(db, s); err != nil {
		t.Fatalf("CreateSentinel failed: %v", err)
	}

	got, _ := GetSentinel(db, s.ID)
	if got.Name != "paris-dc" {
		t.Errorf("name = %s, want paris-dc", got.Name)
	}

	sentinels, _ := ListSentinels(db)
	if len(sentinels) != 1 {
		t.Errorf("got %d sentinels, want 1", len(sentinels))
	}

	s.DisplayName = "Paris DC Updated"
	UpdateSentinel(db, s)
	got, _ = GetSentinel(db, s.ID)
	if got.DisplayName != "Paris DC Updated" {
		t.Errorf("display_name = %s, want Paris DC Updated", got.DisplayName)
	}

	DeleteSentinel(db, s.ID)
	got, _ = GetSentinel(db, s.ID)
	if got != nil {
		t.Error("expected nil after delete")
	}
}

// ============================================================
// GAPS
// ============================================================

func TestGaps(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01"}
	CreateHost(db, h)

	svc := &ServiceDefinition{Name: "svc1", Type: "test", Category: "provider"}
	CreateServiceDefinition(db, svc)

	// Set expectation
	SetHostExpectations(db, h.ID, []HostExpectation{
		{HostID: h.ID, ServiceID: svc.ID, Expected: true},
	})

	// No check_latest yet → should be a gap
	gaps, err := GetGaps(db)
	if err != nil {
		t.Fatalf("GetGaps failed: %v", err)
	}
	if len(gaps) != 1 {
		t.Errorf("got %d gaps, want 1", len(gaps))
	}
	if gaps[0].Hostname != "srv-01" {
		t.Errorf("gap hostname = %s, want srv-01", gaps[0].Hostname)
	}

	// Add a check_latest with present=true → gap should disappear
	db.Exec("INSERT INTO check_latest (host_id, service_id, present, checked_at) VALUES (?, ?, true, CURRENT_TIMESTAMP)", h.ID, svc.ID)
	gaps, _ = GetGaps(db)
	if len(gaps) != 0 {
		t.Errorf("after check present: got %d gaps, want 0", len(gaps))
	}
}

// ============================================================
// AUDIT LOG
// ============================================================

func TestAuditLog(t *testing.T) {
	db := setupTestDB(t)

	CreateAuditLog(db, &AuditLogEntry{Username: "dev", Action: "create_host", Target: "srv-01"})
	CreateAuditLog(db, &AuditLogEntry{Username: "admin", Action: "delete_host", Target: "srv-02"})

	entries, err := ListAuditLog(db, "", "", "", "")
	if err != nil {
		t.Fatalf("ListAuditLog failed: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("got %d entries, want 2", len(entries))
	}

	// Filter by username
	entries, _ = ListAuditLog(db, "dev", "", "", "")
	if len(entries) != 1 {
		t.Errorf("filter by username: got %d, want 1", len(entries))
	}
}

// ============================================================
// DASHBOARD
// ============================================================

func TestDashboardSummary(t *testing.T) {
	db := setupTestDB(t)

	CreateHost(db, &Host{Hostname: "h1"})
	CreateHost(db, &Host{Hostname: "h2"})
	CreateServiceDefinition(db, &ServiceDefinition{Name: "s1", Type: "test", Category: "provider"})

	summary, err := GetDashboardSummary(db)
	if err != nil {
		t.Fatalf("GetDashboardSummary failed: %v", err)
	}
	if summary.TotalHosts != 2 {
		t.Errorf("total_hosts = %d, want 2", summary.TotalHosts)
	}
	if summary.TotalServices != 1 {
		t.Errorf("total_services = %d, want 1", summary.TotalServices)
	}
}

// ============================================================
// VALIDATION
// ============================================================

func TestValidateHostname(t *testing.T) {
	valid := []string{"srv-01", "my.host.name", "a", "a-b-c.d.e"}
	for _, h := range valid {
		if err := ValidateHostname(h); err != nil {
			t.Errorf("ValidateHostname(%q) = %v, want nil", h, err)
		}
	}

	invalid := []string{"", "-bad", ".bad", "has space", "has@char"}
	for _, h := range invalid {
		if err := ValidateHostname(h); err == nil {
			t.Errorf("ValidateHostname(%q) = nil, want error", h)
		}
	}
}

func TestValidateTags(t *testing.T) {
	if err := ValidateTags(""); err != nil {
		t.Errorf("empty tags should be valid: %v", err)
	}
	if err := ValidateTags(`["a","b"]`); err != nil {
		t.Errorf("valid tags: %v", err)
	}
	if err := ValidateTags("not json"); err == nil {
		t.Error("invalid tags should error")
	}
}

// ============================================================
// PROVIDER FUNCTIONS
// ============================================================

func TestUpsertCheckLatest(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01"}
	CreateHost(db, h)
	svc := &ServiceDefinition{Name: "librenms", Type: "librenms", Category: "provider"}
	CreateServiceDefinition(db, svc)

	// Insert
	if err := UpsertCheckLatest(db, h.ID, svc.ID, true, `{"os":"linux"}`); err != nil {
		t.Fatalf("UpsertCheckLatest insert failed: %v", err)
	}

	checks, _ := GetCheckLatestForHost(db, h.ID)
	if len(checks) != 1 {
		t.Fatalf("got %d checks, want 1", len(checks))
	}
	if !checks[0].Present {
		t.Error("expected present=true")
	}
	if checks[0].Metadata != `{"os":"linux"}` {
		t.Errorf("metadata = %s, want {\"os\":\"linux\"}", checks[0].Metadata)
	}

	// Update (upsert)
	if err := UpsertCheckLatest(db, h.ID, svc.ID, false, `{"os":"freebsd"}`); err != nil {
		t.Fatalf("UpsertCheckLatest update failed: %v", err)
	}

	checks, _ = GetCheckLatestForHost(db, h.ID)
	if len(checks) != 1 {
		t.Fatalf("after upsert: got %d checks, want 1", len(checks))
	}
	if checks[0].Present {
		t.Error("expected present=false after upsert")
	}
	if checks[0].Metadata != `{"os":"freebsd"}` {
		t.Errorf("metadata = %s, want {\"os\":\"freebsd\"}", checks[0].Metadata)
	}
}

func TestUpsertDiscoveredHost(t *testing.T) {
	db := setupTestDB(t)

	svc := &ServiceDefinition{Name: "librenms", Type: "librenms", Category: "provider"}
	CreateServiceDefinition(db, svc)

	// Insert
	if err := UpsertDiscoveredHost(db, "unknown-host", svc.ID, `{"ip":"10.0.0.5"}`); err != nil {
		t.Fatalf("UpsertDiscoveredHost insert failed: %v", err)
	}

	discovered, _ := ListDiscoveredHosts(db)
	if len(discovered) != 1 {
		t.Fatalf("got %d discovered, want 1", len(discovered))
	}
	if discovered[0].Identifier != "unknown-host" {
		t.Errorf("identifier = %s, want unknown-host", discovered[0].Identifier)
	}

	// Update (upsert) — metadata should change, no duplicate
	if err := UpsertDiscoveredHost(db, "unknown-host", svc.ID, `{"ip":"10.0.0.6"}`); err != nil {
		t.Fatalf("UpsertDiscoveredHost update failed: %v", err)
	}

	discovered, _ = ListDiscoveredHosts(db)
	if len(discovered) != 1 {
		t.Fatalf("after upsert: got %d discovered, want 1", len(discovered))
	}
	if discovered[0].Metadata != `{"ip":"10.0.0.6"}` {
		t.Errorf("metadata = %s, want {\"ip\":\"10.0.0.6\"}", discovered[0].Metadata)
	}
}

func TestFindHostByIdentifier(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "srv-01.example.com"}
	CreateHost(db, h)
	CreateHostAlias(db, &HostAlias{HostID: h.ID, Alias: "10.0.0.1", Source: "ip"})
	CreateHostAlias(db, &HostAlias{HostID: h.ID, Alias: "server-one", Source: "manual"})

	// Match by exact hostname
	found, err := FindHostByIdentifier(db, "srv-01.example.com")
	if err != nil {
		t.Fatalf("FindHostByIdentifier hostname failed: %v", err)
	}
	if found == nil || found.ID != h.ID {
		t.Errorf("expected host %d, got %v", h.ID, found)
	}

	// Match by alias
	found, err = FindHostByIdentifier(db, "10.0.0.1")
	if err != nil {
		t.Fatalf("FindHostByIdentifier alias failed: %v", err)
	}
	if found == nil || found.ID != h.ID {
		t.Errorf("expected host %d via alias, got %v", h.ID, found)
	}

	// Match by second alias
	found, err = FindHostByIdentifier(db, "server-one")
	if err != nil {
		t.Fatalf("FindHostByIdentifier alias2 failed: %v", err)
	}
	if found == nil || found.ID != h.ID {
		t.Errorf("expected host %d via alias2, got %v", h.ID, found)
	}

	// No match
	found, err = FindHostByIdentifier(db, "nonexistent")
	if err != nil {
		t.Fatalf("FindHostByIdentifier no match failed: %v", err)
	}
	if found != nil {
		t.Errorf("expected nil for nonexistent, got %v", found)
	}
}

func TestListEnabledProviderServices(t *testing.T) {
	db := setupTestDB(t)

	// Provider, enabled
	CreateServiceDefinition(db, &ServiceDefinition{Name: "librenms", Type: "librenms", Category: "provider", Enabled: true})
	// Provider, disabled
	CreateServiceDefinition(db, &ServiceDefinition{Name: "zt-disabled", Type: "zerotier", Category: "provider", Enabled: false})
	// Active (not provider), enabled
	CreateServiceDefinition(db, &ServiceDefinition{Name: "ping", Type: "ping", Category: "active", Enabled: true})

	services, err := ListEnabledProviderServices(db)
	if err != nil {
		t.Fatalf("ListEnabledProviderServices failed: %v", err)
	}
	if len(services) != 1 {
		t.Fatalf("got %d services, want 1", len(services))
	}
	if services[0].Name != "librenms" {
		t.Errorf("name = %s, want librenms", services[0].Name)
	}
}

func TestMarkHostsAbsentForService(t *testing.T) {
	db := setupTestDB(t)

	h1 := &Host{Hostname: "srv-01"}
	h2 := &Host{Hostname: "srv-02"}
	h3 := &Host{Hostname: "srv-03"}
	CreateHost(db, h1)
	CreateHost(db, h2)
	CreateHost(db, h3)

	svc := &ServiceDefinition{Name: "librenms", Type: "librenms", Category: "provider"}
	CreateServiceDefinition(db, svc)

	// All three present initially
	UpsertCheckLatest(db, h1.ID, svc.ID, true, "")
	UpsertCheckLatest(db, h2.ID, svc.ID, true, "")
	UpsertCheckLatest(db, h3.ID, svc.ID, true, "")

	// Mark absent except h1 — h2 and h3 should become absent
	now := time.Now()
	n, err := MarkHostsAbsentForService(db, svc.ID, []int64{h1.ID}, now)
	if err != nil {
		t.Fatalf("MarkHostsAbsentForService failed: %v", err)
	}
	if n != 2 {
		t.Errorf("rows affected = %d, want 2", n)
	}

	checks, _ := GetCheckLatestForHost(db, h1.ID)
	if len(checks) != 1 || !checks[0].Present {
		t.Error("h1 should still be present")
	}
	checks, _ = GetCheckLatestForHost(db, h2.ID)
	if len(checks) != 1 || checks[0].Present {
		t.Error("h2 should be absent")
	}
	checks, _ = GetCheckLatestForHost(db, h3.ID)
	if len(checks) != 1 || checks[0].Present {
		t.Error("h3 should be absent")
	}

	// Mark all absent (empty presentHostIDs)
	UpsertCheckLatest(db, h1.ID, svc.ID, true, "")
	n, err = MarkHostsAbsentForService(db, svc.ID, []int64{}, now)
	if err != nil {
		t.Fatalf("MarkHostsAbsentForService (all) failed: %v", err)
	}
	if n != 1 {
		t.Errorf("rows affected = %d, want 1", n)
	}
	checks, _ = GetCheckLatestForHost(db, h1.ID)
	if len(checks) != 1 || checks[0].Present {
		t.Error("h1 should be absent after mark-all")
	}
}

// ============================================================
// API TOKENS
// ============================================================

func TestCreateAndGetAPIToken(t *testing.T) {
	db := setupTestDB(t)

	id, err := CreateAPIToken(db, "my-token", "abc123hash", "testuser", nil)
	if err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}
	if id == 0 {
		t.Error("expected non-zero ID")
	}

	token, err := GetAPITokenByHash(db, "abc123hash")
	if err != nil {
		t.Fatalf("GetAPITokenByHash failed: %v", err)
	}
	if token == nil {
		t.Fatal("expected token, got nil")
	}
	if token.Name != "my-token" {
		t.Errorf("name = %s, want my-token", token.Name)
	}
	if token.Username != "testuser" {
		t.Errorf("username = %s, want testuser", token.Username)
	}
}

func TestGetAPITokenByHash_NotFound(t *testing.T) {
	db := setupTestDB(t)

	token, err := GetAPITokenByHash(db, "nonexistent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != nil {
		t.Error("expected nil for nonexistent hash")
	}
}

func TestGetAPITokenByHash_Expired(t *testing.T) {
	db := setupTestDB(t)

	past := time.Now().Add(-1 * time.Hour)
	CreateAPIToken(db, "expired-token", "expiredhash", "user", &past)

	token, err := GetAPITokenByHash(db, "expiredhash")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != nil {
		t.Error("expected nil for expired token")
	}
}

func TestGetAPITokenByHash_Disabled(t *testing.T) {
	db := setupTestDB(t)

	CreateAPIToken(db, "disabled-token", "disabledhash", "user", nil)
	db.Exec("UPDATE api_tokens SET enabled = false WHERE token_hash = 'disabledhash'")

	token, err := GetAPITokenByHash(db, "disabledhash")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != nil {
		t.Error("expected nil for disabled token")
	}
}

func TestListAPITokens(t *testing.T) {
	db := setupTestDB(t)

	CreateAPIToken(db, "token-1", "hash1", "alice", nil)
	CreateAPIToken(db, "token-2", "hash2", "alice", nil)
	CreateAPIToken(db, "token-3", "hash3", "bob", nil)

	tokens, err := ListAPITokens(db, "alice")
	if err != nil {
		t.Fatalf("ListAPITokens failed: %v", err)
	}
	if len(tokens) != 2 {
		t.Errorf("got %d tokens for alice, want 2", len(tokens))
	}

	tokens, err = ListAPITokens(db, "bob")
	if err != nil {
		t.Fatalf("ListAPITokens failed: %v", err)
	}
	if len(tokens) != 1 {
		t.Errorf("got %d tokens for bob, want 1", len(tokens))
	}
}

func TestDeleteAPIToken(t *testing.T) {
	db := setupTestDB(t)

	id, _ := CreateAPIToken(db, "to-delete", "deletehash", "alice", nil)

	// Wrong user
	err := DeleteAPIToken(db, id, "bob")
	if err == nil || err.Error() != "not found" {
		t.Errorf("expected 'not found' for wrong user, got %v", err)
	}

	// Correct user
	err = DeleteAPIToken(db, id, "alice")
	if err != nil {
		t.Fatalf("DeleteAPIToken failed: %v", err)
	}

	token, _ := GetAPITokenByHash(db, "deletehash")
	if token != nil {
		t.Error("expected nil after delete")
	}
}

func TestUpdateAPITokenLastUsed(t *testing.T) {
	db := setupTestDB(t)

	id, _ := CreateAPIToken(db, "used-token", "usedhash", "user", nil)

	err := UpdateAPITokenLastUsed(db, id)
	if err != nil {
		t.Fatalf("UpdateAPITokenLastUsed failed: %v", err)
	}

	token, _ := GetAPITokenByHash(db, "usedhash")
	if token == nil {
		t.Fatal("expected token, got nil")
	}
	if token.LastUsed == nil {
		t.Error("expected last_used to be set")
	}
}

// ============================================================
// SENTINEL EXCLUSIONS & USERNAME
// ============================================================

func TestCreateSentinelWithUsername(t *testing.T) {
	db := setupTestDB(t)

	s := &Sentinel{Name: "paris-dc", AuthToken: "", Username: "testuser", Enabled: true}
	if err := CreateSentinel(db, s); err != nil {
		t.Fatalf("CreateSentinel failed: %v", err)
	}

	got, _ := GetSentinel(db, s.ID)
	if got.Username != "testuser" {
		t.Errorf("username = %q, want testuser", got.Username)
	}
}

func TestGetSentinelByName(t *testing.T) {
	db := setupTestDB(t)

	s := &Sentinel{Name: "lyon-dc", AuthToken: "", Username: "owner1", Enabled: true}
	CreateSentinel(db, s)

	got, err := GetSentinelByName(db, "lyon-dc")
	if err != nil {
		t.Fatalf("GetSentinelByName failed: %v", err)
	}
	if got == nil {
		t.Fatal("expected sentinel, got nil")
	}
	if got.Username != "owner1" {
		t.Errorf("username = %q, want owner1", got.Username)
	}

	// Not found
	got, err = GetSentinelByName(db, "nonexistent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Error("expected nil for nonexistent sentinel")
	}
}

func TestSentinelExclusions(t *testing.T) {
	db := setupTestDB(t)

	// Create sentinel + host + active check
	s := &Sentinel{Name: "excl-test", AuthToken: "", Username: "u", Enabled: true}
	CreateSentinel(db, s)

	h := &Host{Hostname: "excl-host"}
	CreateHost(db, h)

	ac := &ActiveCheck{HostID: h.ID, PluginType: "http", Target: "https://example.com", Config: []byte("{}"), CheckInterval: 60, Timeout: 10, Enabled: true}
	CreateActiveCheck(db, ac)

	// No exclusions initially
	ids, _ := ListSentinelExclusions(db, s.ID)
	if len(ids) != 0 {
		t.Errorf("expected 0 exclusions, got %d", len(ids))
	}

	// Create exclusion
	if err := CreateSentinelExclusion(db, s.ID, ac.ID); err != nil {
		t.Fatalf("CreateSentinelExclusion failed: %v", err)
	}

	ids, _ = ListSentinelExclusions(db, s.ID)
	if len(ids) != 1 || ids[0] != ac.ID {
		t.Errorf("expected [%d], got %v", ac.ID, ids)
	}

	// Duplicate insert should not fail (INSERT OR IGNORE)
	if err := CreateSentinelExclusion(db, s.ID, ac.ID); err != nil {
		t.Fatalf("duplicate CreateSentinelExclusion failed: %v", err)
	}

	// Delete exclusion
	if err := DeleteSentinelExclusion(db, s.ID, ac.ID); err != nil {
		t.Fatalf("DeleteSentinelExclusion failed: %v", err)
	}
	ids, _ = ListSentinelExclusions(db, s.ID)
	if len(ids) != 0 {
		t.Errorf("expected 0 after delete, got %d", len(ids))
	}
}

func TestListActiveChecksForSentinel(t *testing.T) {
	db := setupTestDB(t)

	s := &Sentinel{Name: "filter-test", AuthToken: "", Username: "u", Enabled: true}
	CreateSentinel(db, s)

	h := &Host{Hostname: "filter-host"}
	CreateHost(db, h)

	ac1 := &ActiveCheck{HostID: h.ID, PluginType: "http", Target: "https://a.com", Config: []byte("{}"), CheckInterval: 60, Timeout: 10, Enabled: true}
	CreateActiveCheck(db, ac1)

	ac2 := &ActiveCheck{HostID: h.ID, PluginType: "tcp", Target: "b.com:443", Config: []byte("{}"), CheckInterval: 60, Timeout: 10, Enabled: true}
	CreateActiveCheck(db, ac2)

	ac3 := &ActiveCheck{HostID: h.ID, PluginType: "dns", Target: "c.com", Config: []byte("{}"), CheckInterval: 60, Timeout: 10, Enabled: false}
	CreateActiveCheck(db, ac3)

	// All enabled checks (2/3)
	checks, err := ListActiveChecksForSentinel(db, s.ID)
	if err != nil {
		t.Fatalf("ListActiveChecksForSentinel failed: %v", err)
	}
	if len(checks) != 2 {
		t.Fatalf("expected 2 checks, got %d", len(checks))
	}

	// Exclude ac1
	CreateSentinelExclusion(db, s.ID, ac1.ID)
	checks, _ = ListActiveChecksForSentinel(db, s.ID)
	if len(checks) != 1 {
		t.Fatalf("expected 1 check after exclusion, got %d", len(checks))
	}
	if checks[0].ID != ac2.ID {
		t.Errorf("expected check %d, got %d", ac2.ID, checks[0].ID)
	}
}

func TestInsertActiveCheckResultWithSentinel(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "sentinel-result-host"}
	CreateHost(db, h)

	ac := &ActiveCheck{HostID: h.ID, PluginType: "http", Target: "https://x.com", Config: []byte("{}"), CheckInterval: 60, Timeout: 10, Enabled: true}
	CreateActiveCheck(db, ac)

	s := &Sentinel{Name: "result-sentinel", AuthToken: "", Username: "u", Enabled: true}
	CreateSentinel(db, s)

	// Insert result with sentinel_id
	condMet := true
	latency := 42
	r := &ActiveCheckResult{
		CheckID:       ac.ID,
		SentinelID:    &s.ID,
		Status:        "up",
		LatencyMs:     &latency,
		Message:       "OK",
		ConditionsMet: &condMet,
	}
	if err := InsertActiveCheckResult(db, r); err != nil {
		t.Fatalf("InsertActiveCheckResult failed: %v", err)
	}

	got, _ := GetLastActiveCheckResult(db, ac.ID)
	if got == nil {
		t.Fatal("expected result, got nil")
	}
	if got.SentinelID == nil || *got.SentinelID != s.ID {
		t.Errorf("sentinel_id = %v, want %d", got.SentinelID, s.ID)
	}

	// Insert result without sentinel_id (server central)
	r2 := &ActiveCheckResult{
		CheckID:       ac.ID,
		Status:        "up",
		LatencyMs:     &latency,
		Message:       "OK from server",
		ConditionsMet: &condMet,
	}
	if err := InsertActiveCheckResult(db, r2); err != nil {
		t.Fatalf("InsertActiveCheckResult (no sentinel) failed: %v", err)
	}

	results, _ := ListActiveCheckResults(db, ac.ID, 10)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// Verify one has sentinel_id set and one doesn't
	hasSentinel := 0
	hasNil := 0
	for _, r := range results {
		if r.SentinelID != nil {
			hasSentinel++
		} else {
			hasNil++
		}
	}
	if hasSentinel != 1 || hasNil != 1 {
		t.Errorf("expected 1 with sentinel + 1 without, got %d with + %d without", hasSentinel, hasNil)
	}
}

func TestUpdateSentinelLastSeen(t *testing.T) {
	db := setupTestDB(t)

	s := &Sentinel{Name: "lastseen-test", AuthToken: "", Username: "u", Enabled: true}
	CreateSentinel(db, s)

	got, _ := GetSentinel(db, s.ID)
	if got.LastSeen != nil {
		t.Error("expected nil last_seen initially")
	}

	if err := UpdateSentinelLastSeen(db, s.ID); err != nil {
		t.Fatalf("UpdateSentinelLastSeen failed: %v", err)
	}

	got, _ = GetSentinel(db, s.ID)
	if got.LastSeen == nil {
		t.Error("expected last_seen to be set")
	}
}

// ============================================================
// DEFAULT PING CHECKS
// ============================================================

func TestEnsureDefaultPingChecks(t *testing.T) {
	db := setupTestDB(t)

	h := &Host{Hostname: "ping-test-host"}
	CreateHost(db, h)

	// First call should create ping4 + ping6
	if err := EnsureDefaultPingChecks(db, h.ID, h.Hostname); err != nil {
		t.Fatalf("EnsureDefaultPingChecks failed: %v", err)
	}

	checks, err := ListActiveChecksByHost(db, h.ID)
	if err != nil {
		t.Fatalf("ListActiveChecks failed: %v", err)
	}
	if len(checks) != 2 {
		t.Fatalf("expected 2 checks (ping4+ping6), got %d", len(checks))
	}

	types := map[string]bool{}
	for _, c := range checks {
		types[c.PluginType] = true
		if c.Target != h.Hostname {
			t.Errorf("expected target %q, got %q", h.Hostname, c.Target)
		}
	}
	if !types["ping4"] || !types["ping6"] {
		t.Fatalf("expected ping4 and ping6, got %v", types)
	}

	// Second call should be idempotent (no duplicates)
	if err := EnsureDefaultPingChecks(db, h.ID, h.Hostname); err != nil {
		t.Fatalf("EnsureDefaultPingChecks (idempotent) failed: %v", err)
	}

	checks, _ = ListActiveChecksByHost(db, h.ID)
	if len(checks) != 2 {
		t.Fatalf("expected 2 checks after idempotent call, got %d", len(checks))
	}
}

// ============================================================
// HOST TAGS
// ============================================================

func TestSetAndGetHostTags(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "tag-host-01"}
	CreateHost(db, h)

	tags := []Tag{
		{Key: "client", Value: "acme"},
		{Key: "role", Value: "exchange"},
		{Key: "env", Value: "production"},
	}
	if err := SetHostTags(db, h.ID, tags); err != nil {
		t.Fatalf("SetHostTags failed: %v", err)
	}

	got, err := GetHostTags(db, h.ID)
	if err != nil {
		t.Fatalf("GetHostTags failed: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 tags, got %d", len(got))
	}
	// Tags are ordered by key, value
	if got[0].Key != "client" || got[0].Value != "acme" {
		t.Errorf("tag[0] = %v, want client:acme", got[0])
	}
}

func TestSetHostTags_Replace(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "tag-host-02"}
	CreateHost(db, h)

	SetHostTags(db, h.ID, []Tag{{Key: "old", Value: "val"}})
	SetHostTags(db, h.ID, []Tag{{Key: "new", Value: "val"}})

	got, _ := GetHostTags(db, h.ID)
	if len(got) != 1 {
		t.Fatalf("expected 1 tag after replace, got %d", len(got))
	}
	if got[0].Key != "new" {
		t.Errorf("expected key=new, got %s", got[0].Key)
	}
}

func TestListHostsByTag(t *testing.T) {
	db := setupTestDB(t)
	h1 := &Host{Hostname: "exchange-01"}
	h2 := &Host{Hostname: "web-01"}
	CreateHost(db, h1)
	CreateHost(db, h2)

	SetHostTags(db, h1.ID, []Tag{{Key: "client", Value: "acme"}})
	SetHostTags(db, h2.ID, []Tag{{Key: "client", Value: "other"}})

	hosts, err := ListHostsByTag(db, "client", "acme")
	if err != nil {
		t.Fatalf("ListHostsByTag failed: %v", err)
	}
	if len(hosts) != 1 {
		t.Fatalf("expected 1 host, got %d", len(hosts))
	}
	if hosts[0].Hostname != "exchange-01" {
		t.Errorf("expected exchange-01, got %s", hosts[0].Hostname)
	}
}

func TestListTagKeysAndValues(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "tagkv-host"}
	CreateHost(db, h)

	SetHostTags(db, h.ID, []Tag{
		{Key: "client", Value: "acme"},
		{Key: "role", Value: "exchange"},
	})

	keys, err := ListTagKeys(db)
	if err != nil {
		t.Fatalf("ListTagKeys failed: %v", err)
	}
	if len(keys) != 2 {
		t.Fatalf("expected 2 keys, got %d", len(keys))
	}

	values, err := ListTagValues(db, "client")
	if err != nil {
		t.Fatalf("ListTagValues failed: %v", err)
	}
	if len(values) != 1 || values[0] != "acme" {
		t.Errorf("expected [acme], got %v", values)
	}
}

func TestListHostsWithTagFilter(t *testing.T) {
	db := setupTestDB(t)
	h1 := &Host{Hostname: "filter-host-01"}
	h2 := &Host{Hostname: "filter-host-02"}
	CreateHost(db, h1)
	CreateHost(db, h2)

	SetHostTags(db, h1.ID, []Tag{{Key: "client", Value: "IMS"}})
	SetHostTags(db, h2.ID, []Tag{{Key: "client", Value: "other"}})

	hosts, err := ListHosts(db, "client:IMS", "", "")
	if err != nil {
		t.Fatalf("ListHosts with tag filter failed: %v", err)
	}
	if len(hosts) != 1 {
		t.Fatalf("expected 1 host, got %d", len(hosts))
	}
	if hosts[0].Hostname != "filter-host-01" {
		t.Errorf("expected filter-host-01, got %s", hosts[0].Hostname)
	}
}

// ============================================================
// HOST METRICS
// ============================================================

func TestUpsertAndGetHostMetrics(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "metric-host-01"}
	CreateHost(db, h)

	m := &HostMetric{
		MetricName:  "mailbox_size_bytes",
		MetricValue: 5120000000,
		Unit:        "bytes",
		Labels:      map[string]string{"user": "dupont@client.fr"},
		Status:      "critical",
		Message:     "Quota 96% used",
	}
	if err := UpsertHostMetric(db, h.ID, m); err != nil {
		t.Fatalf("UpsertHostMetric failed: %v", err)
	}

	metrics, err := GetHostMetrics(db, h.ID)
	if err != nil {
		t.Fatalf("GetHostMetrics failed: %v", err)
	}
	if len(metrics) != 1 {
		t.Fatalf("expected 1 metric, got %d", len(metrics))
	}
	if metrics[0].MetricName != "mailbox_size_bytes" {
		t.Errorf("name = %s, want mailbox_size_bytes", metrics[0].MetricName)
	}
	if metrics[0].Status != "critical" {
		t.Errorf("status = %s, want critical", metrics[0].Status)
	}
	if metrics[0].Labels["user"] != "dupont@client.fr" {
		t.Errorf("labels[user] = %s, want dupont@client.fr", metrics[0].Labels["user"])
	}
}

func TestUpsertHostMetric_Update(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "metric-update-host"}
	CreateHost(db, h)

	m := &HostMetric{
		MetricName:  "dag_healthy",
		MetricValue: 1,
		Unit:        "",
		Labels:      map[string]string{"database": "DB01"},
		Status:      "ok",
		Message:     "All copies healthy",
	}
	UpsertHostMetric(db, h.ID, m)

	// Update same metric
	m.MetricValue = 0
	m.Status = "critical"
	m.Message = "Unhealthy"
	if err := UpsertHostMetric(db, h.ID, m); err != nil {
		t.Fatalf("UpsertHostMetric (update) failed: %v", err)
	}

	metrics, _ := GetHostMetrics(db, h.ID)
	if len(metrics) != 1 {
		t.Fatalf("expected 1 metric after upsert, got %d", len(metrics))
	}
	if metrics[0].MetricValue != 0 {
		t.Errorf("value = %f, want 0", metrics[0].MetricValue)
	}
	if metrics[0].Status != "critical" {
		t.Errorf("status = %s, want critical", metrics[0].Status)
	}
}

func TestUpsertHostMetrics_Batch(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "metric-batch-host"}
	CreateHost(db, h)

	metrics := []HostMetric{
		{MetricName: "mailbox_size_bytes", MetricValue: 1000, Unit: "bytes", Labels: map[string]string{"user": "a@b.com"}, Status: "ok"},
		{MetricName: "mailbox_size_bytes", MetricValue: 2000, Unit: "bytes", Labels: map[string]string{"user": "c@d.com"}, Status: "warning"},
		{MetricName: "dag_healthy", MetricValue: 1, Unit: "", Labels: map[string]string{"database": "DB01"}, Status: "ok"},
	}
	if err := UpsertHostMetrics(db, h.ID, metrics); err != nil {
		t.Fatalf("UpsertHostMetrics failed: %v", err)
	}

	got, _ := GetHostMetrics(db, h.ID)
	if len(got) != 3 {
		t.Fatalf("expected 3 metrics, got %d", len(got))
	}
}

func TestGetHostMetricsByName(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "metric-filter-host"}
	CreateHost(db, h)

	UpsertHostMetrics(db, h.ID, []HostMetric{
		{MetricName: "mailbox_size_bytes", MetricValue: 1000, Labels: map[string]string{"user": "a@b.com"}, Status: "ok"},
		{MetricName: "dag_healthy", MetricValue: 1, Labels: map[string]string{"database": "DB01"}, Status: "ok"},
	})

	got, err := GetHostMetricsByName(db, h.ID, "mailbox_size_bytes")
	if err != nil {
		t.Fatalf("GetHostMetricsByName failed: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1, got %d", len(got))
	}
}

func TestListMetricAlerts(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "alert-host"}
	CreateHost(db, h)

	UpsertHostMetrics(db, h.ID, []HostMetric{
		{MetricName: "metric_ok", MetricValue: 1, Labels: map[string]string{}, Status: "ok"},
		{MetricName: "metric_warn", MetricValue: 80, Labels: map[string]string{}, Status: "warning", Message: "high usage"},
		{MetricName: "metric_crit", MetricValue: 99, Labels: map[string]string{}, Status: "critical", Message: "very high"},
	})

	alerts, err := ListMetricAlerts(db)
	if err != nil {
		t.Fatalf("ListMetricAlerts failed: %v", err)
	}
	if len(alerts) != 2 {
		t.Fatalf("expected 2 alerts (warning+critical), got %d", len(alerts))
	}
	// Critical should come first
	if alerts[0].Status != "critical" {
		t.Errorf("first alert status = %s, want critical", alerts[0].Status)
	}
	if alerts[0].Hostname != "alert-host" {
		t.Errorf("hostname = %s, want alert-host", alerts[0].Hostname)
	}
}

func TestDeleteStaleMetrics(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "stale-host"}
	CreateHost(db, h)

	UpsertHostMetric(db, h.ID, &HostMetric{
		MetricName: "old_metric", MetricValue: 1, Labels: map[string]string{}, Status: "ok",
	})

	// Force updated_at to be old
	db.Exec("UPDATE host_metrics SET updated_at = datetime('now', '-48 hours')")

	count, err := DeleteStaleMetrics(db, 24*time.Hour)
	if err != nil {
		t.Fatalf("DeleteStaleMetrics failed: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 deleted, got %d", count)
	}

	remaining, _ := GetHostMetrics(db, h.ID)
	if len(remaining) != 0 {
		t.Errorf("expected 0 remaining metrics, got %d", len(remaining))
	}
}

func TestListMetricNames(t *testing.T) {
	db := setupTestDB(t)
	h := &Host{Hostname: "names-host"}
	CreateHost(db, h)

	UpsertHostMetrics(db, h.ID, []HostMetric{
		{MetricName: "mailbox_size_bytes", MetricValue: 1, Labels: map[string]string{}, Status: "ok"},
		{MetricName: "dag_healthy", MetricValue: 1, Labels: map[string]string{}, Status: "ok"},
	})

	names, err := ListMetricNames(db)
	if err != nil {
		t.Fatalf("ListMetricNames failed: %v", err)
	}
	if len(names) != 2 {
		t.Fatalf("expected 2 names, got %d", len(names))
	}
}

func TestMigrations_HostTags(t *testing.T) {
	db := setupTestDB(t)

	// Verify host_tags table exists
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM host_tags").Scan(&count)
	if err != nil {
		t.Errorf("host_tags table does not exist: %v", err)
	}
}

func TestMigrations_HostMetrics(t *testing.T) {
	db := setupTestDB(t)

	// Verify host_metrics table exists
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM host_metrics").Scan(&count)
	if err != nil {
		t.Errorf("host_metrics table does not exist: %v", err)
	}
}
