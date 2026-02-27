package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLibreNMSValidate(t *testing.T) {
	// Missing URL
	p, _ := newLibreNMS("test", `{"api_token":"tok"}`)
	if err := p.Validate(); err == nil {
		t.Error("expected error for missing url")
	}

	// Missing token
	p, _ = newLibreNMS("test", `{"url":"http://localhost"}`)
	if err := p.Validate(); err == nil {
		t.Error("expected error for missing api_token")
	}

	// Valid
	p, _ = newLibreNMS("test", `{"url":"http://localhost","api_token":"tok"}`)
	if err := p.Validate(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestLibreNMSCollect(t *testing.T) {
	devices := map[string]any{
		"devices": []map[string]any{
			{"device_id": 10, "hostname": "srv-01", "sysName": "srv-01.local", "status": 1, "os": "linux", "ip": "10.0.0.1", "uptime": 86400},
			{"device_id": 20, "hostname": "srv-02", "sysName": "srv-02.local", "status": 0, "os": "freebsd", "ip": "10.0.0.2", "uptime": 0},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth-Token") != "test-token" {
			t.Errorf("missing or wrong X-Auth-Token: %s", r.Header.Get("X-Auth-Token"))
		}
		if r.URL.Path != "/api/v0/devices" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(devices)
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `","api_token":"test-token"}`
	p, err := newLibreNMS("librenms-test", cfg)
	if err != nil {
		t.Fatalf("newLibreNMS failed: %v", err)
	}

	results, err := p.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}

	// sysName is preferred over hostname
	if results[0].Identifier != "srv-01.local" || !results[0].Present {
		t.Errorf("result[0] = %+v, want srv-01.local present", results[0])
	}
	// All devices returned by LibreNMS are present (existence = presence)
	if results[1].Identifier != "srv-02.local" || !results[1].Present {
		t.Errorf("result[1] = %+v, want srv-02.local present", results[1])
	}

	// Check device_id and device_url in metadata
	if id, ok := results[0].Metadata["device_id"]; !ok || id != 10 {
		t.Errorf("result[0] device_id = %v, want 10", id)
	}
	expectedURL := srv.URL + "/device/device=10/"
	if url, ok := results[0].Metadata["device_url"]; !ok || url != expectedURL {
		t.Errorf("result[0] device_url = %v, want %s", url, expectedURL)
	}
}

func TestLibreNMSCollectDeviceGroup(t *testing.T) {
	// The devicegroups endpoint returns only device IDs,
	// then each device is fetched individually.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v0/devicegroups/prod":
			json.NewEncoder(w).Encode(map[string]any{
				"devices": []map[string]any{
					{"device_id": 42},
				},
			})
		case "/api/v0/devices/42":
			json.NewEncoder(w).Encode(map[string]any{
				"devices": []map[string]any{
					{"device_id": 42, "hostname": "10.0.1.1", "sysName": "prod-01", "status": 1, "os": "linux", "ip": "10.0.1.1"},
				},
			})
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `","api_token":"tok","device_group":"prod"}`
	p, err := newLibreNMS("test", cfg)
	if err != nil {
		t.Fatalf("newLibreNMS failed: %v", err)
	}

	results, err := p.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if len(results) != 1 || results[0].Identifier != "prod-01" {
		t.Errorf("unexpected results: %+v", results)
	}
	if url, ok := results[0].Metadata["device_url"]; !ok || url != srv.URL+"/device/device=42/" {
		t.Errorf("device_url = %v, want %s/device/device=42/", url, srv.URL)
	}
}

func TestLibreNMSCollectBoolStatus(t *testing.T) {
	// LibreNMS sometimes returns status as bool instead of int.
	// Both should parse without error; all devices are present.
	devices := map[string]any{
		"devices": []map[string]any{
			{"hostname": "sw-01", "sysName": "sw-01.local", "status": true, "os": "linux", "ip": "10.0.0.1"},
			{"hostname": "sw-02", "sysName": "sw-02.local", "status": false, "os": "linux", "ip": "10.0.0.2"},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(devices)
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `","api_token":"tok"}`
	p, _ := newLibreNMS("test", cfg)
	results, err := p.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if !results[0].Present || !results[1].Present {
		t.Error("all devices returned by LibreNMS should be present")
	}
}

func TestLibreNMSCollectError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `","api_token":"tok"}`
	p, _ := newLibreNMS("test", cfg)
	_, err := p.Collect(context.Background())
	if err == nil {
		t.Error("expected error for 500 response")
	}
}
