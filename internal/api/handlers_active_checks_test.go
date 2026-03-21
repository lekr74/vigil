package api

import (
	"net/http"
	"testing"

	_ "github.com/asrinfopro/vigil/internal/activechecks/plugins"
)

func TestValidateTargetSOCKS5RequiresHostPort(t *testing.T) {
	if err := validateTarget("socks5", "not-a-host-port"); err == nil {
		t.Fatal("expected socks5 target validation to require host:port")
	}
	if err := validateTarget("socks5", "proxy.example.com:1080"); err != nil {
		t.Fatalf("expected valid socks5 target, got %v", err)
	}
}

func TestListPluginsIncludesMetadata(t *testing.T) {
	ts, _ := setupTestServer(t)

	resp, err := http.Get(ts.URL + "/api/v1/active-checks/plugins")
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	var plugins []map[string]any
	if err := decodeJSON(resp, &plugins); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(plugins) == 0 {
		t.Fatal("expected at least one plugin")
	}

	var found bool
	for _, plugin := range plugins {
		if plugin["type"] == "socks5" {
			found = true
			if plugin["display_name"] != "SOCKS5 Proxy" {
				t.Fatalf("display_name = %v, want SOCKS5 Proxy", plugin["display_name"])
			}
			if plugin["placeholder"] != "154.41.95.130:30052" {
				t.Fatalf("placeholder = %v, want socks5 placeholder", plugin["placeholder"])
			}
			if plugin["condition_hint"] != "Connected == true && ResponseTime < 5000" {
				t.Fatalf("condition_hint = %v, want socks5 hint", plugin["condition_hint"])
			}
			if plugin["default_config"] == nil {
				t.Fatal("expected default_config to be present")
			}
		}
	}
	if !found {
		t.Fatal("expected socks5 plugin in response")
	}
}
