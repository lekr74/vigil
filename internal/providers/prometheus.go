package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type prometheusConfig struct {
	URL string `json:"url"`
}

type prometheusProvider struct {
	name   string
	config prometheusConfig
	client *http.Client
}

func init() {
	Register("prometheus", newPrometheus)
}

func newPrometheus(name, configJSON string) (Provider, error) {
	var cfg prometheusConfig
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return nil, fmt.Errorf("prometheus: invalid config: %w", err)
	}
	return &prometheusProvider{
		name:   name,
		config: cfg,
		client: &http.Client{},
	}, nil
}

func (p *prometheusProvider) Name() string { return p.name }

func (p *prometheusProvider) Validate() error {
	if p.config.URL == "" {
		return fmt.Errorf("prometheus: url is required")
	}
	return nil
}

func (p *prometheusProvider) Collect(ctx context.Context) ([]HostResult, error) {
	endpoint := p.config.URL + "/api/v1/targets"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("prometheus: build request: %w", err)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prometheus: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("prometheus: read body: %w", err)
	}

	var payload struct {
		Data struct {
			ActiveTargets []struct {
				Labels map[string]string `json:"labels"`
				Health string            `json:"health"`
			} `json:"activeTargets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("prometheus: parse response: %w", err)
	}

	// Deduplicate by hostname (multiple jobs may scrape the same host)
	seen := map[string]*HostResult{}
	for _, target := range payload.Data.ActiveTargets {
		instance := target.Labels["instance"]
		if instance == "" {
			continue
		}
		hostname := stripPort(instance)
		if hostname == "" {
			continue
		}

		job := target.Labels["job"]
		up := target.Health == "up"

		if existing, ok := seen[hostname]; ok {
			// If any target is up, the host is present
			if up {
				existing.Present = true
			}
		} else {
			seen[hostname] = &HostResult{
				Identifier: hostname,
				Present:    up,
				Metadata: map[string]any{
					"job":      job,
					"instance": instance,
					"health":   target.Health,
				},
			}
		}
	}

	results := make([]HostResult, 0, len(seen))
	for _, r := range seen {
		results = append(results, *r)
	}
	return results, nil
}

// stripPort removes the port from "host:port" and returns just the hostname.
func stripPort(instance string) string {
	// Handle IPv6 [::1]:9090
	if strings.HasPrefix(instance, "[") {
		if idx := strings.LastIndex(instance, "]:"); idx != -1 {
			return instance[1:idx]
		}
		return strings.Trim(instance, "[]")
	}
	// Handle host:port
	if idx := strings.LastIndex(instance, ":"); idx != -1 {
		return instance[:idx]
	}
	return instance
}
