package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type librenmsConfig struct {
	URL         string `json:"url"`
	APIToken    string `json:"api_token"`
	DeviceGroup string `json:"device_group,omitempty"`
}

type librenmsProvider struct {
	name   string
	config librenmsConfig
	client *http.Client
}

func init() {
	Register("librenms", newLibreNMS)
}

func newLibreNMS(name, configJSON string) (Provider, error) {
	var cfg librenmsConfig
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return nil, fmt.Errorf("librenms: invalid config: %w", err)
	}
	return &librenmsProvider{
		name:   name,
		config: cfg,
		client: &http.Client{},
	}, nil
}

func (p *librenmsProvider) Name() string { return p.name }

func (p *librenmsProvider) Validate() error {
	if p.config.URL == "" {
		return fmt.Errorf("librenms: url is required")
	}
	if p.config.APIToken == "" {
		return fmt.Errorf("librenms: api_token is required")
	}
	return nil
}

func (p *librenmsProvider) Collect(ctx context.Context) ([]HostResult, error) {
	endpoint := p.config.URL + "/api/v0/devices"
	if p.config.DeviceGroup != "" {
		endpoint = p.config.URL + "/api/v0/devicegroups/" + p.config.DeviceGroup
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("librenms: build request: %w", err)
	}
	req.Header.Set("X-Auth-Token", p.config.APIToken)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("librenms: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("librenms: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("librenms: read body: %w", err)
	}

	var payload struct {
		Devices []struct {
			Hostname string `json:"hostname"`
			SysName  string `json:"sysName"`
			Status   int    `json:"status"`
			OS       string `json:"os"`
			IP       string `json:"ip"`
			Uptime   int64  `json:"uptime"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("librenms: parse response: %w", err)
	}

	results := make([]HostResult, 0, len(payload.Devices))
	for _, d := range payload.Devices {
		identifier := d.SysName
		if identifier == "" {
			identifier = d.Hostname
		}
		results = append(results, HostResult{
			Identifier: identifier,
			Present:    d.Status == 1,
			Metadata: map[string]any{
				"ip":      d.IP,
				"os":      d.OS,
				"status":  d.Status,
				"sysName": d.SysName,
				"uptime":  d.Uptime,
			},
		})
	}

	return results, nil
}
