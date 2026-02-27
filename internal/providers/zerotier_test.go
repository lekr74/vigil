package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestZeroTierValidate(t *testing.T) {
	cases := []struct {
		cfg     string
		wantErr bool
	}{
		{`{"controller_url":"http://localhost","auth_token":"tok","network_id":"abc"}`, false},
		{`{"auth_token":"tok","network_id":"abc"}`, true},
		{`{"controller_url":"http://localhost","network_id":"abc"}`, true},
		{`{"controller_url":"http://localhost","auth_token":"tok"}`, true},
	}

	for _, tc := range cases {
		p, _ := newZeroTier("test", tc.cfg)
		err := p.Validate()
		if tc.wantErr && err == nil {
			t.Errorf("cfg %s: expected error", tc.cfg)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("cfg %s: unexpected error: %v", tc.cfg, err)
		}
	}
}

func TestZeroTierCollect(t *testing.T) {
	mux := http.NewServeMux()

	// List members endpoint
	mux.HandleFunc("/controller/network/net123/member", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-ZT1-AUTH") != "test-token" {
			t.Errorf("missing or wrong X-ZT1-AUTH: %s", r.Header.Get("X-ZT1-AUTH"))
		}
		json.NewEncoder(w).Encode(map[string]any{
			"aabbccdd01": 0,
			"aabbccdd02": 0,
			"aabbccdd03": 0,
		})
	})

	// Member detail endpoints
	mux.HandleFunc("/controller/network/net123/member/aabbccdd01", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"id": "aabbccdd01", "name": "node-alpha", "authorized": true,
			"ipAssignments": []string{"10.147.17.1"},
		})
	})
	mux.HandleFunc("/controller/network/net123/member/aabbccdd02", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"id": "aabbccdd02", "name": "node-beta", "authorized": false,
			"ipAssignments": []string{"10.147.17.2"},
		})
	})
	mux.HandleFunc("/controller/network/net123/member/aabbccdd03", func(w http.ResponseWriter, r *http.Request) {
		// Unnamed member — should be skipped
		json.NewEncoder(w).Encode(map[string]any{
			"id": "aabbccdd03", "name": "", "authorized": true,
			"ipAssignments": []string{},
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	cfg := `{"controller_url":"` + srv.URL + `","auth_token":"test-token","network_id":"net123"}`
	p, err := newZeroTier("zt-test", cfg)
	if err != nil {
		t.Fatalf("newZeroTier failed: %v", err)
	}

	results, err := p.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}

	// 2 named members (unnamed is skipped)
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}

	// Find node-alpha and node-beta (order not guaranteed due to map iteration)
	found := map[string]HostResult{}
	for _, r := range results {
		found[r.Identifier] = r
	}

	alpha, ok := found["node-alpha"]
	if !ok {
		t.Fatal("node-alpha not found in results")
	}
	if !alpha.Present {
		t.Error("node-alpha should be present (authorized)")
	}
	if alpha.Metadata["zt_ip"] != "10.147.17.1" {
		t.Errorf("node-alpha zt_ip = %v, want 10.147.17.1", alpha.Metadata["zt_ip"])
	}

	beta, ok := found["node-beta"]
	if !ok {
		t.Fatal("node-beta not found in results")
	}
	if beta.Present {
		t.Error("node-beta should not be present (unauthorized)")
	}
}

func TestZeroTierCollectListError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	cfg := `{"controller_url":"` + srv.URL + `","auth_token":"tok","network_id":"net"}`
	p, _ := newZeroTier("test", cfg)
	_, err := p.Collect(context.Background())
	if err == nil {
		t.Error("expected error for 403 response")
	}
}
