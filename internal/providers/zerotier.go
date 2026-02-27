package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type zerotierConfig struct {
	ControllerURL string `json:"controller_url"`
	AuthToken     string `json:"auth_token"`
	NetworkID     string `json:"network_id"`
}

type zerotierProvider struct {
	name   string
	config zerotierConfig
	client *http.Client
}

func init() {
	Register("zerotier", newZeroTier)
}

func newZeroTier(name, configJSON string) (Provider, error) {
	var cfg zerotierConfig
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil {
		return nil, fmt.Errorf("zerotier: invalid config: %w", err)
	}
	return &zerotierProvider{
		name:   name,
		config: cfg,
		client: &http.Client{},
	}, nil
}

func (p *zerotierProvider) Name() string { return p.name }

func (p *zerotierProvider) Validate() error {
	if p.config.ControllerURL == "" {
		return fmt.Errorf("zerotier: controller_url is required")
	}
	if p.config.AuthToken == "" {
		return fmt.Errorf("zerotier: auth_token is required")
	}
	if p.config.NetworkID == "" {
		return fmt.Errorf("zerotier: network_id is required")
	}
	return nil
}

func (p *zerotierProvider) Collect(ctx context.Context) ([]HostResult, error) {
	// List all member IDs
	listURL := fmt.Sprintf("%s/controller/network/%s/member", p.config.ControllerURL, p.config.NetworkID)
	memberIDs, err := p.listMemberIDs(ctx, listURL)
	if err != nil {
		return nil, err
	}

	// Fetch each member's details
	results := make([]HostResult, 0, len(memberIDs))
	for _, mid := range memberIDs {
		detailURL := fmt.Sprintf("%s/controller/network/%s/member/%s", p.config.ControllerURL, p.config.NetworkID, mid)
		result, err := p.fetchMember(ctx, detailURL, mid)
		if err != nil {
			return nil, err
		}
		if result != nil {
			results = append(results, *result)
		}
	}

	return results, nil
}

func (p *zerotierProvider) listMemberIDs(ctx context.Context, url string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("zerotier: build list request: %w", err)
	}
	req.Header.Set("X-ZT1-AUTH", p.config.AuthToken)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("zerotier: list request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("zerotier: list unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("zerotier: read list body: %w", err)
	}

	// Response is a JSON object with member IDs as keys
	var memberMap map[string]any
	if err := json.Unmarshal(body, &memberMap); err != nil {
		return nil, fmt.Errorf("zerotier: parse list response: %w", err)
	}

	ids := make([]string, 0, len(memberMap))
	for id := range memberMap {
		ids = append(ids, id)
	}
	return ids, nil
}

func (p *zerotierProvider) fetchMember(ctx context.Context, url, nodeID string) (*HostResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("zerotier: build member request: %w", err)
	}
	req.Header.Set("X-ZT1-AUTH", p.config.AuthToken)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("zerotier: member request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("zerotier: member unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("zerotier: read member body: %w", err)
	}

	var member struct {
		Name       string   `json:"name"`
		NodeID     string   `json:"id"`
		Authorized bool     `json:"authorized"`
		IPAssignments []string `json:"ipAssignments"`
	}
	if err := json.Unmarshal(body, &member); err != nil {
		return nil, fmt.Errorf("zerotier: parse member response: %w", err)
	}

	// Skip unnamed members
	if member.Name == "" {
		return nil, nil
	}

	var ztIP string
	if len(member.IPAssignments) > 0 {
		ztIP = member.IPAssignments[0]
	}

	return &HostResult{
		Identifier: member.Name,
		Present:    member.Authorized,
		Metadata: map[string]any{
			"node_id":    nodeID,
			"authorized": member.Authorized,
			"zt_ip":      ztIP,
		},
	}, nil
}
