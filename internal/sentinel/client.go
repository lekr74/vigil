package sentinel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Client communicates with the Vigil server API.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

func NewClient(baseURL, token string) *Client {
	return &Client{
		baseURL: baseURL,
		token:   token,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// RemoteCheck is an active check as received from the Vigil server.
type RemoteCheck struct {
	ID            int64           `json:"id"`
	HostID        int64           `json:"host_id"`
	ServiceID     *int64          `json:"service_id,omitempty"`
	PluginType    string          `json:"plugin_type"`
	Target        string          `json:"target"`
	Config        json.RawMessage `json:"config"`
	Conditions    string          `json:"conditions"`
	CheckInterval int             `json:"check_interval"`
	Timeout       int             `json:"timeout"`
}

// RemoteSentinel is the sentinel info returned by the server.
type RemoteSentinel struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ConfigResponse is the response from GET /api/v1/sentinel/config.
type ConfigResponse struct {
	Sentinel RemoteSentinel `json:"sentinel"`
	Checks   []RemoteCheck  `json:"checks"`
}

// FetchConfig retrieves the sentinel configuration from the Vigil server.
func (c *Client) FetchConfig(name string) (*ConfigResponse, error) {
	u, _ := url.Parse(c.baseURL + "/api/v1/sentinel/config")
	q := u.Query()
	q.Set("name", name)
	u.RawQuery = q.Encode()
	req, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("client: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("client: fetch config: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp struct {
			Error string `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&errResp)
		return nil, fmt.Errorf("client: fetch config: HTTP %d: %s", resp.StatusCode, errResp.Error)
	}

	var result ConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("client: decode config: %w", err)
	}
	return &result, nil
}

// CheckResultPayload is a single result to push to the server.
type CheckResultPayload struct {
	CheckID       int64           `json:"check_id"`
	Status        string          `json:"status"`
	LatencyMs     *int            `json:"latency_ms"`
	Message       string          `json:"message"`
	Details       json.RawMessage `json:"details,omitempty"`
	ConditionsMet *bool           `json:"conditions_met"`
}

// PushOption configures optional fields on the results payload.
type PushOption func(body map[string]any)

// WithIPv6Status adds has_ipv6 to the payload.
func WithIPv6Status(hasIPv6 bool) PushOption {
	return func(body map[string]any) {
		body["has_ipv6"] = hasIPv6
	}
}

// PushResults sends check results to the Vigil server.
func (c *Client) PushResults(sentinelName string, results []CheckResultPayload, opts ...PushOption) error {
	body := map[string]any{
		"sentinel_name": sentinelName,
		"results":       results,
	}
	for _, opt := range opts {
		opt(body)
	}
	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("client: marshal results: %w", err)
	}

	req, err := http.NewRequest("POST", c.baseURL+"/api/v1/sentinel/results", bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("client: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("client: push results: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errResp struct {
			Error string `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&errResp)
		return fmt.Errorf("client: push results: HTTP %d: %s", resp.StatusCode, errResp.Error)
	}

	return nil
}
