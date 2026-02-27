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
	if p.config.DeviceGroup != "" {
		return p.collectByGroup(ctx)
	}
	return p.collectAllDevices(ctx)
}

// collectAllDevices fetches /api/v0/devices which returns full device objects.
func (p *librenmsProvider) collectAllDevices(ctx context.Context) ([]HostResult, error) {
	body, err := p.apiGet(ctx, "/api/v0/devices")
	if err != nil {
		return nil, err
	}

	var payload struct {
		Devices []librenmsDevice `json:"devices"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("librenms: parse response: %w", err)
	}

	return devicesToResults(payload.Devices, p.config.URL), nil
}

// collectByGroup fetches device IDs from the group, then fetches each device.
// The devicegroups endpoint only returns {"device_id": N}, not full objects.
func (p *librenmsProvider) collectByGroup(ctx context.Context) ([]HostResult, error) {
	body, err := p.apiGet(ctx, "/api/v0/devicegroups/"+p.config.DeviceGroup)
	if err != nil {
		return nil, err
	}

	var groupPayload struct {
		Devices []struct {
			DeviceID int `json:"device_id"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(body, &groupPayload); err != nil {
		return nil, fmt.Errorf("librenms: parse group response: %w", err)
	}

	var devices []librenmsDevice
	for _, entry := range groupPayload.Devices {
		devBody, err := p.apiGet(ctx, fmt.Sprintf("/api/v0/devices/%d", entry.DeviceID))
		if err != nil {
			return nil, err
		}
		var devPayload struct {
			Devices []librenmsDevice `json:"devices"`
		}
		if err := json.Unmarshal(devBody, &devPayload); err != nil {
			return nil, fmt.Errorf("librenms: parse device %d: %w", entry.DeviceID, err)
		}
		devices = append(devices, devPayload.Devices...)
	}

	return devicesToResults(devices, p.config.URL), nil
}

func (p *librenmsProvider) apiGet(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.config.URL+path, nil)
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
		return nil, fmt.Errorf("librenms: unexpected status %d for %s", resp.StatusCode, path)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("librenms: read body: %w", err)
	}
	return body, nil
}

type librenmsDevice struct {
	DeviceID int    `json:"device_id"`
	Hostname string `json:"hostname"`
	SysName  string `json:"sysName"`
	Status   any    `json:"status"`
	OS       string `json:"os"`
	IP       string `json:"ip"`
	Uptime   int64  `json:"uptime"`
}

// isUp returns true if the device status indicates the device is up.
// LibreNMS API returns status as int (1=up, 0=down) or bool (true/false).
func (d librenmsDevice) isUp() bool {
	switch v := d.Status.(type) {
	case float64:
		return v == 1
	case bool:
		return v
	default:
		return false
	}
}

func devicesToResults(devices []librenmsDevice, baseURL string) []HostResult {
	results := make([]HostResult, 0, len(devices))
	for _, d := range devices {
		identifier := d.SysName
		if identifier == "" {
			identifier = d.Hostname
		}
		meta := map[string]any{
			"ip":      d.IP,
			"os":      d.OS,
			"status":  d.Status,
			"sysName": d.SysName,
			"uptime":  d.Uptime,
		}
		if d.DeviceID > 0 {
			meta["device_id"] = d.DeviceID
			meta["device_url"] = fmt.Sprintf("%s/device/device=%d/", baseURL, d.DeviceID)
		}
		results = append(results, HostResult{
			Identifier: identifier,
			Present:    true, // device exists in LibreNMS = present
			Metadata:   meta,
		})
	}
	return results
}
