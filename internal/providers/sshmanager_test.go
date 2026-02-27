package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSSHManagerValidate(t *testing.T) {
	// Missing URL
	p, _ := newSSHManager("test", `{"api_token":"tok"}`)
	if err := p.Validate(); err == nil {
		t.Error("expected error for missing url")
	}

	// Missing token
	p, _ = newSSHManager("test", `{"url":"http://localhost"}`)
	if err := p.Validate(); err == nil {
		t.Error("expected error for missing api_token")
	}

	// Valid
	p, _ = newSSHManager("test", `{"url":"http://localhost","api_token":"tok"}`)
	if err := p.Validate(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSSHManagerCollect(t *testing.T) {
	hosts := []sshmanagerHost{
		{Hostname: "pve1-moji", IP: "10.0.0.1", User: "root", Group: "proxmox"},
		{Hostname: "web-01", IP: "10.0.1.10", User: "admin", Group: "web"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Token") != "test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/hosts" {
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(hosts)
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `","api_token":"test-token"}`
	p, err := newSSHManager("sshman-test", cfg)
	if err != nil {
		t.Fatalf("newSSHManager failed: %v", err)
	}

	results, err := p.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}

	if results[0].Identifier != "pve1-moji" || !results[0].Present {
		t.Errorf("result[0] = %+v, want pve1-moji present", results[0])
	}
	if results[1].Identifier != "web-01" || !results[1].Present {
		t.Errorf("result[1] = %+v, want web-01 present", results[1])
	}

	// Check metadata
	if ip, ok := results[0].Metadata["ip"]; !ok || ip != "10.0.0.1" {
		t.Errorf("result[0] ip = %v, want 10.0.0.1", ip)
	}
	if user, ok := results[0].Metadata["user"]; !ok || user != "root" {
		t.Errorf("result[0] user = %v, want root", user)
	}
	if group, ok := results[0].Metadata["group"]; !ok || group != "proxmox" {
		t.Errorf("result[0] group = %v, want proxmox", group)
	}
}

func TestSSHManagerCollectUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `","api_token":"bad-token"}`
	p, _ := newSSHManager("test", cfg)
	_, err := p.Collect(context.Background())
	if err == nil {
		t.Error("expected error for 401 response")
	}
}

func TestSSHManagerCollectError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `","api_token":"tok"}`
	p, _ := newSSHManager("test", cfg)
	_, err := p.Collect(context.Background())
	if err == nil {
		t.Error("expected error for 500 response")
	}
}

func TestSSHManagerCollectEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]sshmanagerHost{})
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `","api_token":"tok"}`
	p, _ := newSSHManager("test", cfg)
	results, err := p.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("got %d results, want 0", len(results))
	}
}
