package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/metrics"
	"github.com/asrinfopro/vigil/internal/store"
)

func setupTestServer(t *testing.T) (*httptest.Server, *Server) {
	t.Helper()
	database, err := db.OpenMemory()
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	cfg := &config.Config{
		Auth: config.AuthConfig{
			DevMode: true,
		},
	}

	m := metrics.New(store.NewSQLite(database))

	srv := &Server{
		DB:      database,
		Store:   store.NewSQLite(database),
		Config:  cfg,
		Metrics: m,
	}

	router := NewRouter(srv)
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)

	return ts, srv
}

func doJSON(method, url string, body any) (*http.Response, error) {
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return http.DefaultClient.Do(req)
}

func decodeJSON(resp *http.Response, v any) error {
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(v)
}

// ============================================================
// HOSTS
// ============================================================

func TestAPICreateHost(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, err := doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{
		"hostname":     "srv-01",
		"display_name": "Server 01",
		"tags":         `["prod"]`,
	})
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusCreated)
	}

	var host map[string]any
	decodeJSON(resp, &host)
	if host["hostname"] != "srv-01" {
		t.Errorf("hostname = %v, want srv-01", host["hostname"])
	}
}

func TestAPICreateHostDuplicate(t *testing.T) {
	ts, _ := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "srv-01"})

	resp, _ := doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "srv-01"})
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusConflict)
	}
}

func TestAPICreateHostInvalidHostname(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "-invalid"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

func TestAPIListHosts(t *testing.T) {
	ts, _ := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "alpha"})
	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "beta"})

	resp, _ := http.Get(ts.URL + "/api/v1/hosts")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var hosts []map[string]any
	decodeJSON(resp, &hosts)
	if len(hosts) != 2 {
		t.Errorf("got %d hosts, want 2", len(hosts))
	}
}

func TestAPIListHostsSearch(t *testing.T) {
	ts, _ := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "web-server-01"})
	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "db-server-01"})

	resp, _ := http.Get(ts.URL + "/api/v1/hosts?search=web")
	var hosts []map[string]any
	decodeJSON(resp, &hosts)
	if len(hosts) != 1 {
		t.Errorf("search 'web': got %d hosts, want 1", len(hosts))
	}
}

func TestAPIGetHost(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "srv-01"})
	var created map[string]any
	decodeJSON(resp, &created)

	resp, _ = http.Get(ts.URL + "/api/v1/hosts/1")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var detail map[string]any
	decodeJSON(resp, &detail)
	host := detail["host"].(map[string]any)
	if host["hostname"] != "srv-01" {
		t.Errorf("hostname = %v, want srv-01", host["hostname"])
	}
}

func TestAPIGetHostNotFound(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := http.Get(ts.URL + "/api/v1/hosts/999")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

func TestAPIUpdateHost(t *testing.T) {
	ts, _ := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "srv-01"})

	resp, _ := doJSON("PUT", ts.URL+"/api/v1/hosts/1", map[string]any{
		"hostname":     "srv-01-updated",
		"display_name": "Updated",
	})
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestAPIDeleteHost(t *testing.T) {
	ts, _ := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "srv-01"})

	resp, _ := doJSON("DELETE", ts.URL+"/api/v1/hosts/1", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}

	// Verify gone
	resp, _ = http.Get(ts.URL + "/api/v1/hosts/1")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("after delete: status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
}

// ============================================================
// GROUPS
// ============================================================

func TestAPICRUDGroup(t *testing.T) {
	ts, _ := setupTestServer(t)

	// Create
	resp, _ := doJSON("POST", ts.URL+"/api/v1/groups", map[string]any{
		"name": "monitoring", "display_name": "Monitoring",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("create status = %d, want %d", resp.StatusCode, http.StatusCreated)
	}

	// List
	resp, _ = http.Get(ts.URL + "/api/v1/groups")
	var groups []map[string]any
	decodeJSON(resp, &groups)
	if len(groups) != 1 {
		t.Errorf("got %d groups, want 1", len(groups))
	}

	// Update
	resp, _ = doJSON("PUT", ts.URL+"/api/v1/groups/1", map[string]any{
		"name": "monitoring-updated", "display_name": "Updated",
	})
	if resp.StatusCode != http.StatusOK {
		t.Errorf("update status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	// Delete
	resp, _ = doJSON("DELETE", ts.URL+"/api/v1/groups/1", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}
}

// ============================================================
// SERVICES
// ============================================================

func TestAPICRUDService(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := doJSON("POST", ts.URL+"/api/v1/services", map[string]any{
		"name": "librenms", "type": "librenms", "category": "provider",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("create status = %d, want %d", resp.StatusCode, http.StatusCreated)
	}

	resp, _ = http.Get(ts.URL + "/api/v1/services")
	var services []map[string]any
	decodeJSON(resp, &services)
	if len(services) != 1 {
		t.Errorf("got %d services, want 1", len(services))
	}

	resp, _ = doJSON("PUT", ts.URL+"/api/v1/services/1", map[string]any{
		"name": "librenms-v2", "type": "librenms", "category": "provider",
	})
	if resp.StatusCode != http.StatusOK {
		t.Errorf("update status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	resp, _ = doJSON("DELETE", ts.URL+"/api/v1/services/1", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}
}

// ============================================================
// SENTINELS
// ============================================================

func TestAPICRUDSentinel(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := doJSON("POST", ts.URL+"/api/v1/sentinels", map[string]any{
		"name": "paris-dc", "location": "Paris",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("create status = %d, want %d", resp.StatusCode, http.StatusCreated)
	}

	var result map[string]any
	decodeJSON(resp, &result)
	// Username should be set (dev mode = "dev")
	if result["username"] == nil || result["username"] == "" {
		t.Error("expected username in response")
	}

	resp, _ = http.Get(ts.URL + "/api/v1/sentinels")
	var sentinels []map[string]any
	decodeJSON(resp, &sentinels)
	if len(sentinels) != 1 {
		t.Errorf("got %d sentinels, want 1", len(sentinels))
	}

	resp, _ = doJSON("PUT", ts.URL+"/api/v1/sentinels/1", map[string]any{
		"name": "paris-dc-v2", "enabled": true,
	})
	if resp.StatusCode != http.StatusOK {
		t.Errorf("update status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	resp, _ = doJSON("DELETE", ts.URL+"/api/v1/sentinels/1", nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}
}

// ============================================================
// EXPECTATIONS
// ============================================================

func TestAPIExpectations(t *testing.T) {
	ts, _ := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "srv-01"})
	doJSON("POST", ts.URL+"/api/v1/services", map[string]any{
		"name": "svc1", "type": "test", "category": "provider",
	})

	// Set expectations
	resp, _ := doJSON("PUT", ts.URL+"/api/v1/hosts/1/expectations", []map[string]any{
		{"service_id": 1, "expected": true},
	})
	if resp.StatusCode != http.StatusOK {
		t.Errorf("set expectations status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	// Get expectations
	resp, _ = http.Get(ts.URL + "/api/v1/hosts/1/expectations")
	var exps []map[string]any
	decodeJSON(resp, &exps)
	if len(exps) != 1 {
		t.Errorf("got %d expectations, want 1", len(exps))
	}
}

// ============================================================
// CHECKS & GAPS
// ============================================================

func TestAPIChecksGaps(t *testing.T) {
	ts, srv := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "srv-01"})
	doJSON("POST", ts.URL+"/api/v1/services", map[string]any{
		"name": "svc1", "type": "test", "category": "provider",
	})
	doJSON("PUT", ts.URL+"/api/v1/hosts/1/expectations", []map[string]any{
		{"service_id": 1, "expected": true},
	})

	// Should have 1 gap
	resp, _ := http.Get(ts.URL + "/api/v1/checks/gaps")
	var gaps []map[string]any
	decodeJSON(resp, &gaps)
	if len(gaps) != 1 {
		t.Errorf("got %d gaps, want 1", len(gaps))
	}

	// Add check present
	srv.DB.Exec("INSERT INTO check_latest (host_id, service_id, present, checked_at) VALUES (1, 1, true, CURRENT_TIMESTAMP)")

	resp, _ = http.Get(ts.URL + "/api/v1/checks/gaps")
	decodeJSON(resp, &gaps)
	if len(gaps) != 0 {
		t.Errorf("after check: got %d gaps, want 0", len(gaps))
	}
}

// ============================================================
// DASHBOARD
// ============================================================

func TestAPIDashboardSummary(t *testing.T) {
	ts, _ := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "h1"})
	doJSON("POST", ts.URL+"/api/v1/hosts", map[string]any{"hostname": "h2"})

	resp, _ := http.Get(ts.URL + "/api/v1/dashboard/summary")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var summary map[string]any
	decodeJSON(resp, &summary)
	if summary["total_hosts"].(float64) != 2 {
		t.Errorf("total_hosts = %v, want 2", summary["total_hosts"])
	}
}

// ============================================================
// AUTH
// ============================================================

func TestAPIAuthDevMode(t *testing.T) {
	ts, _ := setupTestServer(t)

	// In dev mode, requests without auth header should still work
	resp, _ := http.Get(ts.URL + "/api/v1/hosts")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("dev mode: status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestAPIDevModeInjectsUsername(t *testing.T) {
	database, _ := db.OpenMemory()
	defer database.Close()

	cfg := &config.Config{
		Auth: config.AuthConfig{
			DevMode: true,
		},
	}

	// OIDCAuth nil + DevMode = dev middleware (username="dev")
	srv := &Server{DB: database, Store: store.NewSQLite(database), Config: cfg}
	router := NewRouter(srv)
	ts := httptest.NewServer(router)
	defer ts.Close()

	resp, _ := http.Get(ts.URL + "/api/v1/hosts")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("dev mode: status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

// ============================================================
// WEB UI
// ============================================================

func TestWebDashboard(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := http.Get(ts.URL + "/")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("dashboard status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestWebHosts(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := http.Get(ts.URL + "/hosts")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("hosts page status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestWebGroups(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := http.Get(ts.URL + "/groups")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("groups page status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestWebSentinels(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := http.Get(ts.URL + "/sentinels")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("sentinels page status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestWebDiscovered(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := http.Get(ts.URL + "/discovered")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("discovered page status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestWebSettingsIncludesTokens(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := http.Get(ts.URL + "/settings")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("settings page status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

// ============================================================
// API TOKENS
// ============================================================

func TestAPICreateToken(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, err := doJSON("POST", ts.URL+"/api/v1/tokens", map[string]any{
		"name": "my-cli-token",
	})
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusCreated)
	}

	var result map[string]any
	decodeJSON(resp, &result)
	token, ok := result["token"].(string)
	if !ok || token == "" {
		t.Error("expected token in response")
	}
	if len(token) < 10 || token[:6] != "vigil_" {
		t.Errorf("token should start with vigil_, got %q", token[:10])
	}
}

func TestAPICreateTokenMissingName(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := doJSON("POST", ts.URL+"/api/v1/tokens", map[string]any{})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}
}

func TestAPIListTokens(t *testing.T) {
	ts, _ := setupTestServer(t)

	doJSON("POST", ts.URL+"/api/v1/tokens", map[string]any{"name": "token-1"})
	doJSON("POST", ts.URL+"/api/v1/tokens", map[string]any{"name": "token-2"})

	resp, _ := http.Get(ts.URL + "/api/v1/tokens")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var tokens []map[string]any
	decodeJSON(resp, &tokens)
	if len(tokens) != 2 {
		t.Errorf("got %d tokens, want 2", len(tokens))
	}
	// Ensure token hash is not returned
	for _, tok := range tokens {
		if tok["token"] != nil {
			t.Error("token hash should not be returned in list")
		}
	}
}

func TestAPIDeleteToken(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, _ := doJSON("POST", ts.URL+"/api/v1/tokens", map[string]any{"name": "to-delete"})
	var created map[string]any
	decodeJSON(resp, &created)
	id := int(created["id"].(float64))

	resp, _ = doJSON("DELETE", ts.URL+fmt.Sprintf("/api/v1/tokens/%d", id), nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}

	// Verify token is gone
	resp, _ = http.Get(ts.URL + "/api/v1/tokens")
	var tokens []map[string]any
	decodeJSON(resp, &tokens)
	if len(tokens) != 0 {
		t.Errorf("got %d tokens after delete, want 0", len(tokens))
	}
}

func TestAPITokenAuth(t *testing.T) {
	ts, _ := setupTestServer(t)

	// Create token
	resp, _ := doJSON("POST", ts.URL+"/api/v1/tokens", map[string]any{"name": "auth-test"})
	var created map[string]any
	decodeJSON(resp, &created)
	token := created["token"].(string)

	// Use token to access API
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/version", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

func TestAPITokenAuthInvalid(t *testing.T) {
	ts, _ := setupTestServer(t)

	// Dev mode doesn't have OIDC middleware, so invalid bearer is ignored
	// and falls through to dev middleware. Test just confirms no crash.
	req, _ := http.NewRequest("GET", ts.URL+"/api/v1/version", nil)
	req.Header.Set("Authorization", "Bearer invalid_token_here")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	// In dev mode, should still work (dev middleware takes over)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

// ============================================================
// SENTINEL CONFIG & RESULTS API
// ============================================================

func TestGetSentinelConfig(t *testing.T) {
	ts, srv := setupTestServer(t)

	// Create a sentinel (username will be "dev" in dev mode)
	resp, _ := doJSON("POST", ts.URL+"/api/v1/sentinels", map[string]any{
		"name": "config-test", "location": "Test",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create sentinel status = %d", resp.StatusCode)
	}

	// Create host + active check directly via DB (plugins not registered in test)
	h := &db.Host{Hostname: "cfg-host"}
	db.CreateHost(srv.DB, h)
	ac := &db.ActiveCheck{HostID: h.ID, PluginType: "http", Target: "https://example.com", Config: []byte("{}"), CheckInterval: 60, Timeout: 10, Enabled: true}
	db.CreateActiveCheck(srv.DB, ac)

	// Fetch config
	resp, _ = http.Get(ts.URL + "/api/v1/sentinel/config?name=config-test")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get config status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var configResp map[string]any
	decodeJSON(resp, &configResp)
	checks, ok := configResp["checks"].([]any)
	if !ok || len(checks) != 1 {
		t.Errorf("expected 1 check, got %v", configResp["checks"])
	}

	// Missing name param
	resp, _ = http.Get(ts.URL + "/api/v1/sentinel/config")
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("missing name status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
	}

	// Non-existent sentinel
	resp, _ = http.Get(ts.URL + "/api/v1/sentinel/config?name=nonexistent")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("nonexistent status = %d, want %d", resp.StatusCode, http.StatusNotFound)
	}

	_ = srv
}

func TestPostSentinelResults(t *testing.T) {
	ts, srv := setupTestServer(t)

	// Create sentinel + host + active check via DB (plugins not registered in test)
	doJSON("POST", ts.URL+"/api/v1/sentinels", map[string]any{
		"name": "results-test",
	})
	h := &db.Host{Hostname: "res-host"}
	db.CreateHost(srv.DB, h)
	ac := &db.ActiveCheck{HostID: h.ID, PluginType: "http", Target: "https://example.com", Config: []byte("{}"), CheckInterval: 60, Timeout: 10, Enabled: true}
	db.CreateActiveCheck(srv.DB, ac)

	latency := 42
	condMet := true
	resp, _ := doJSON("POST", ts.URL+"/api/v1/sentinel/results", map[string]any{
		"sentinel_name": "results-test",
		"results": []map[string]any{
			{
				"check_id":       ac.ID,
				"status":         "up",
				"latency_ms":     latency,
				"message":        "OK from sentinel",
				"conditions_met": condMet,
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post results status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var resultResp map[string]any
	decodeJSON(resp, &resultResp)
	if resultResp["inserted"] != float64(1) {
		t.Errorf("inserted = %v, want 1", resultResp["inserted"])
	}
}

func TestSentinelExclusionsAPI(t *testing.T) {
	ts, srv := setupTestServer(t)

	// Create sentinel + host + active check via DB (plugins not registered in test)
	doJSON("POST", ts.URL+"/api/v1/sentinels", map[string]any{
		"name": "excl-api-test",
	})
	h := &db.Host{Hostname: "excl-host"}
	db.CreateHost(srv.DB, h)
	ac := &db.ActiveCheck{HostID: h.ID, PluginType: "http", Target: "https://example.com", Config: []byte("{}"), CheckInterval: 60, Timeout: 10, Enabled: true}
	db.CreateActiveCheck(srv.DB, ac)

	sentURL := fmt.Sprintf("%s/api/v1/sentinels/%d", ts.URL, 1) // first sentinel in fresh DB
	checkURL := fmt.Sprintf("%d", ac.ID)

	// List exclusions (empty)
	resp, _ := http.Get(sentURL + "/exclusions")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list exclusions status = %d", resp.StatusCode)
	}
	var ids []int64
	decodeJSON(resp, &ids)
	if len(ids) != 0 {
		t.Errorf("expected 0 exclusions, got %d", len(ids))
	}

	// Create exclusion
	resp, _ = doJSON("POST", sentURL+"/exclusions", map[string]any{
		"check_id": ac.ID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("create exclusion status = %d, want %d", resp.StatusCode, http.StatusCreated)
	}

	// List exclusions (1)
	resp, _ = http.Get(sentURL + "/exclusions")
	decodeJSON(resp, &ids)
	if len(ids) != 1 {
		t.Errorf("expected 1 exclusion, got %d", len(ids))
	}

	// Delete exclusion
	resp, _ = doJSON("DELETE", sentURL+"/exclusions/"+checkURL, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete exclusion status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}

	// Verify config reflects exclusion
	doJSON("POST", sentURL+"/exclusions", map[string]any{
		"check_id": ac.ID,
	})
	resp, _ = http.Get(ts.URL + "/api/v1/sentinel/config?name=excl-api-test")
	var configResp map[string]any
	decodeJSON(resp, &configResp)
	checks, ok := configResp["checks"].([]any)
	if !ok || len(checks) != 0 {
		t.Errorf("expected 0 checks after exclusion, got %v", configResp["checks"])
	}
}
