package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type sshmanagerConfig struct {
	URL      string `json:"url"`
	APIToken string `json:"api_token"`
}

type sshmanagerProvider struct {
	name   string
	config sshmanagerConfig
	client *http.Client
}

func init() {
	Register("sshmanager", newSSHManager)
}

func newSSHManager(name, configJSON string) (Provider, error) {
	var cfg sshmanagerConfig
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return nil, fmt.Errorf("sshmanager: invalid config: %w", err)
	}
	return &sshmanagerProvider{
		name:   name,
		config: cfg,
		client: &http.Client{},
	}, nil
}

func (p *sshmanagerProvider) Name() string { return p.name }

func (p *sshmanagerProvider) Validate() error {
	if p.config.URL == "" {
		return fmt.Errorf("sshmanager: url is required")
	}
	if p.config.APIToken == "" {
		return fmt.Errorf("sshmanager: api_token is required")
	}
	return nil
}

func (p *sshmanagerProvider) Collect(ctx context.Context) ([]HostResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.config.URL+"/api/v1/hosts", nil)
	if err != nil {
		return nil, fmt.Errorf("sshmanager: build request: %w", err)
	}
	req.Header.Set("X-API-Token", p.config.APIToken)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sshmanager: request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sshmanager: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("sshmanager: read body: %w", err)
	}

	var hosts []sshmanagerHost
	if err := json.Unmarshal(body, &hosts); err != nil {
		return nil, fmt.Errorf("sshmanager: parse response: %w", err)
	}

	results := make([]HostResult, 0, len(hosts))
	for _, h := range hosts {
		meta := map[string]any{
			"ip":    h.IP,
			"user":  h.User,
			"group": h.Group,
		}
		results = append(results, HostResult{
			Identifier: h.Hostname,
			Present:    true,
			Metadata:   meta,
		})
	}
	return results, nil
}

type sshmanagerHost struct {
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
	User     string `json:"user"`
	Group    string `json:"group"`
}
