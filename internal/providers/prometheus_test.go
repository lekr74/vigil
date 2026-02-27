package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrometheusValidate(t *testing.T) {
	p, _ := newPrometheus("test", `{}`)
	if err := p.Validate(); err == nil {
		t.Error("expected error for missing url")
	}

	p, _ = newPrometheus("test", `{"url":"http://localhost:9090"}`)
	if err := p.Validate(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestPrometheusCollect(t *testing.T) {
	targets := map[string]any{
		"data": map[string]any{
			"activeTargets": []map[string]any{
				{
					"labels": map[string]string{"instance": "srv-01:9100", "job": "node"},
					"health": "up",
				},
				{
					"labels": map[string]string{"instance": "srv-02:9100", "job": "node"},
					"health": "down",
				},
				{
					"labels": map[string]string{"instance": "srv-01:9090", "job": "prometheus"},
					"health": "up",
				},
			},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/targets" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(targets)
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `"}`
	p, err := newPrometheus("prom-test", cfg)
	if err != nil {
		t.Fatalf("newPrometheus failed: %v", err)
	}

	results, err := p.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}

	// srv-01 appears twice (different jobs), should be deduped
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}

	found := map[string]HostResult{}
	for _, r := range results {
		found[r.Identifier] = r
	}

	srv01, ok := found["srv-01"]
	if !ok {
		t.Fatal("srv-01 not found")
	}
	if !srv01.Present {
		t.Error("srv-01 should be present (at least one target is up)")
	}

	srv02, ok := found["srv-02"]
	if !ok {
		t.Fatal("srv-02 not found")
	}
	if srv02.Present {
		t.Error("srv-02 should not be present (health=down)")
	}
}

func TestPrometheusCollectError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	cfg := `{"url":"` + srv.URL + `"}`
	p, _ := newPrometheus("test", cfg)
	_, err := p.Collect(context.Background())
	if err == nil {
		t.Error("expected error for 503 response")
	}
}

func TestStripPort(t *testing.T) {
	cases := []struct {
		input, want string
	}{
		{"srv-01:9100", "srv-01"},
		{"my.host.com:9090", "my.host.com"},
		{"10.0.0.1:9100", "10.0.0.1"},
		{"[::1]:9090", "::1"},
		{"hostname", "hostname"},
	}
	for _, tc := range cases {
		got := stripPort(tc.input)
		if got != tc.want {
			t.Errorf("stripPort(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
