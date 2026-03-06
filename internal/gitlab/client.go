package gitlab

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client triggers GitLab CI/CD pipelines using a Trigger Token.
type Client struct {
	baseURL      string
	projectID    string
	triggerToken string
	httpClient   *http.Client
}

// PipelineResponse contains the pipeline information returned by GitLab.
type PipelineResponse struct {
	ID     int    `json:"id"`
	WebURL string `json:"web_url"`
	Status string `json:"status"`
}

// New creates a new GitLab trigger client.
func New(baseURL, projectID, triggerToken string) *Client {
	return &Client{
		baseURL:      strings.TrimRight(baseURL, "/"),
		projectID:    projectID,
		triggerToken: triggerToken,
		httpClient:   &http.Client{Timeout: 30 * time.Second},
	}
}

// TriggerPipeline triggers a pipeline via the CI/CD Trigger Token API.
// Variables are passed as form fields: variables[KEY]=VALUE.
func (c *Client) TriggerPipeline(ref string, variables map[string]string) (*PipelineResponse, error) {
	encodedProject := url.PathEscape(c.projectID)
	endpoint := fmt.Sprintf("%s/api/v4/projects/%s/trigger/pipeline", c.baseURL, encodedProject)

	form := url.Values{}
	form.Set("token", c.triggerToken)
	form.Set("ref", ref)
	for k, v := range variables {
		form.Set("variables["+k+"]", v)
	}

	resp, err := c.httpClient.Post(endpoint, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("gitlab: trigger request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("gitlab: trigger returned HTTP %d", resp.StatusCode)
	}

	var pipeline PipelineResponse
	if err := json.NewDecoder(resp.Body).Decode(&pipeline); err != nil {
		return nil, fmt.Errorf("gitlab: decode response: %w", err)
	}
	return &pipeline, nil
}
