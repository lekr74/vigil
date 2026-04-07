package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/gitlab"
	"github.com/go-chi/chi/v5"
)

func (s *Server) ListSentinels(w http.ResponseWriter, r *http.Request) {
	sentinels, err := s.dataStore().ListSentinels()
	if err != nil {
		slog.Error("failed to list sentinels", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if sentinels == nil {
		sentinels = []db.Sentinel{}
	}
	writeJSON(w, http.StatusOK, sentinels)
}

func (s *Server) CreateSentinel(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	var sent db.Sentinel
	if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if sent.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	sent.Username = username
	sent.AuthToken = ""
	sent.Enabled = true
	if sent.SSHUser == "" {
		sent.SSHUser = "root"
	}
	if sent.Arch == "" {
		sent.Arch = "amd64"
	}

	if err := s.dataStore().CreateSentinel(&sent); err != nil {
		if err.Error() == "conflict: sentinel name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to create sentinel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	// Auto-create a dedicated API token for this sentinel
	tokenName := "sentinel:" + sent.Name
	_, token, err := s.generateAPIToken(tokenName, username, nil)
	if err != nil {
		slog.Error("failed to create API token for sentinel", "error", err)
		// Sentinel was created but token failed — clean up
		s.dataStore().DeleteSentinel(sent.ID)
		writeError(w, http.StatusInternalServerError, "failed to create auth token")
		return
	}

	// Store encrypted deploy token for automated deployment
	if s.Config != nil && s.Config.EncryptionKey != "" {
		if encToken, err := crypto.Encrypt(token, s.Config.EncryptionKey); err == nil {
			s.dataStore().UpdateSentinelDeployToken(sent.ID, encToken)
		}
	}

	s.audit(r, "create_sentinel", sent.Name, fmt.Sprintf("id=%d", sent.ID))
	s.audit(r, "create_api_token", tokenName, "auto-created for sentinel")
	s.refreshMetrics()

	// If IP is provided, attempt push-register to the sentinel's setup server
	pushResult := ""
	if sent.IP != "" {
		pushResult = s.pushRegisterSentinel(r, sent.IP, sent.Name, token)
	}

	resp := map[string]any{
		"id":           sent.ID,
		"name":         sent.Name,
		"display_name": sent.DisplayName,
		"location":     sent.Location,
		"ip":           sent.IP,
		"ssh_user":     sent.SSHUser,
		"arch":         sent.Arch,
		"username":     sent.Username,
		"enabled":      sent.Enabled,
		"token":        token,
	}
	if pushResult != "" {
		resp["push_result"] = pushResult
	}

	writeJSON(w, http.StatusCreated, resp)
}

// pushRegisterSentinel sends the token to a sentinel's setup server at ip:8080.
// Returns empty string on success, or an error message on failure.
func (s *Server) pushRegisterSentinel(r *http.Request, ip, name, token string) string {
	// Determine the Vigil URL that the sentinel should use to reach us
	scheme := "https"
	if r.TLS == nil {
		scheme = "http"
	}
	vigilURL := scheme + "://" + r.Host

	body, _ := json.Marshal(map[string]string{
		"url":   vigilURL,
		"name":  name,
		"token": token,
	})

	setupURL := fmt.Sprintf("http://%s/setup", net.JoinHostPort(ip, "8080"))
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(setupURL, "application/json", bytes.NewReader(body))
	if err != nil {
		slog.Warn("push-register failed", "sentinel", name, "ip", ip, "error", err)
		return "push-register failed: " + err.Error()
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errBody struct {
			Error string `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&errBody)
		msg := fmt.Sprintf("push-register returned %d", resp.StatusCode)
		if errBody.Error != "" {
			msg += ": " + errBody.Error
		}
		slog.Warn(msg, "sentinel", name, "ip", ip)
		return msg
	}

	slog.Info("push-register succeeded", "sentinel", name, "ip", ip)
	return ""
}

func (s *Server) UpdateSentinel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var sent db.Sentinel
	if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	sent.ID = id

	if sent.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	if err := s.dataStore().UpdateSentinel(&sent); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "sentinel not found")
			return
		}
		if err.Error() == "conflict: sentinel name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to update sentinel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "update_sentinel", sent.Name, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	writeJSON(w, http.StatusOK, sent)
}

func (s *Server) DeleteSentinel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	sent, err := s.dataStore().GetSentinel(id)
	if err != nil {
		slog.Error("failed to get sentinel for delete", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if sent == nil {
		writeError(w, http.StatusNotFound, "sentinel not found")
		return
	}

	if err := s.dataStore().DeleteSentinel(id); err != nil {
		slog.Error("failed to delete sentinel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_sentinel", sent.Name, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	w.WriteHeader(http.StatusNoContent)
}

// DeploySentinels triggers a GitLab CI pipeline to deploy sentinel(s).
// POST /api/v1/sentinels/deploy — deploy all enabled sentinels
// POST /api/v1/sentinels/{id}/deploy — deploy a single sentinel
func (s *Server) DeploySentinels(w http.ResponseWriter, r *http.Request) {
	if s.Config == nil || s.Config.GitLab.URL == "" {
		writeError(w, http.StatusServiceUnavailable, "GitLab deployment not configured (set gitlab.url and gitlab.project_id in config)")
		return
	}

	encKey := s.Config.EncryptionKey

	// Get GitLab trigger token from settings
	encTriggerToken, err := s.dataStore().GetSetting("gitlab_trigger_token")
	if err != nil || encTriggerToken == "" {
		writeError(w, http.StatusServiceUnavailable, "GitLab trigger token not configured")
		return
	}
	triggerToken, err := crypto.DecryptIfNeeded(encTriggerToken, encKey)
	if err != nil {
		slog.Error("failed to decrypt GitLab trigger token", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to decrypt trigger token")
		return
	}

	// Single sentinel or all?
	var sentinels []db.Sentinel
	idStr := chi.URLParam(r, "id")
	if idStr != "" {
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid id")
			return
		}
		sent, err := s.dataStore().GetSentinel(id)
		if err != nil {
			slog.Error("failed to get sentinel for deploy", "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if sent == nil {
			writeError(w, http.StatusNotFound, "sentinel not found")
			return
		}
		if sent.IP == "" || sent.DeployToken == "" {
			writeError(w, http.StatusBadRequest, "sentinel missing IP or deploy token")
			return
		}
		sentinels = []db.Sentinel{*sent}
	} else {
		var err error
		sentinels, err = s.dataStore().ListDeployableSentinels()
		if err != nil {
			slog.Error("failed to list deployable sentinels", "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
	}

	if len(sentinels) == 0 {
		writeError(w, http.StatusBadRequest, "no deployable sentinels (need IP and deploy token)")
		return
	}

	// Build SENTINEL_DATA JSON
	type sentinelDeployData struct {
		Name  string `json:"name"`
		Host  string `json:"host"`
		User  string `json:"user"`
		Arch  string `json:"arch"`
		Token string `json:"token"`
	}
	var deployData []sentinelDeployData
	for _, sent := range sentinels {
		rawToken, err := crypto.DecryptIfNeeded(sent.DeployToken, encKey)
		if err != nil {
			slog.Error("failed to decrypt deploy token", "sentinel", sent.Name, "error", err)
			continue
		}
		user := sent.SSHUser
		if user == "" {
			user = "root"
		}
		arch := sent.Arch
		if arch == "" {
			arch = "amd64"
		}
		deployData = append(deployData, sentinelDeployData{
			Name:  sent.Name,
			Host:  sent.IP,
			User:  user,
			Arch:  arch,
			Token: rawToken,
		})
	}

	if len(deployData) == 0 {
		writeError(w, http.StatusBadRequest, "no sentinels with valid deploy tokens")
		return
	}

	dataJSON, _ := json.Marshal(deployData)

	ref := s.Config.GitLab.Ref
	if ref == "" {
		ref = "main"
	}
	glClient := gitlab.New(s.Config.GitLab.URL, s.Config.GitLab.ProjectID, triggerToken)
	pipeline, err := glClient.TriggerPipeline(ref, map[string]string{
		"DEPLOY_SENTINELS": "true",
		"SENTINEL_DATA":    string(dataJSON),
	})
	if err != nil {
		slog.Error("failed to trigger GitLab pipeline", "error", err)
		writeError(w, http.StatusBadGateway, "failed to trigger deployment pipeline")
		return
	}

	s.audit(r, "deploy_sentinels", "", fmt.Sprintf("pipeline_id=%d sentinels=%d", pipeline.ID, len(deployData)))

	writeJSON(w, http.StatusOK, map[string]any{
		"pipeline_id":  pipeline.ID,
		"pipeline_url": pipeline.WebURL,
		"sentinels":    len(deployData),
	})
}

// ---------------------------------------------------------------------------
// Sentinel internal API (used by sentinel binary)
// ---------------------------------------------------------------------------

// GetSentinelConfig returns the list of active checks for a sentinel.
// The sentinel identifies itself via Bearer token (username) + ?name=xxx.
func (s *Server) GetSentinelConfig(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())
	name := r.URL.Query().Get("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name query parameter is required")
		return
	}

	sent, err := s.dataStore().GetSentinelByName(name)
	if err != nil {
		slog.Error("failed to get sentinel by name", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if sent == nil {
		writeError(w, http.StatusNotFound, "sentinel not found")
		return
	}
	if sent.Username != username {
		writeError(w, http.StatusForbidden, "sentinel does not belong to this user")
		return
	}
	if !sent.Enabled {
		writeError(w, http.StatusForbidden, "sentinel is disabled")
		return
	}

	// Update last_seen
	go s.dataStore().UpdateSentinelLastSeen(sent.ID)

	checks, err := s.dataStore().ListActiveChecksForSentinel(sent.ID)
	if err != nil {
		slog.Error("failed to list active checks for sentinel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if checks == nil {
		checks = []db.ActiveCheck{}
	}

	// Decrypt configs before sending to sentinel
	encKey := ""
	if s.Config != nil {
		encKey = s.Config.EncryptionKey
	}
	for i := range checks {
		configJSON, err := crypto.DecryptIfNeeded(string(checks[i].Config), encKey)
		if err != nil {
			slog.Error("failed to decrypt config for sentinel", "check_id", checks[i].ID, "error", err)
			continue
		}
		checks[i].Config = json.RawMessage(configJSON)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sentinel": sent,
		"checks":   checks,
	})
}

// PostSentinelResults receives check results from a sentinel.
func (s *Server) PostSentinelResults(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	var body struct {
		SentinelName string `json:"sentinel_name"`
		HasIPv6      *bool  `json:"has_ipv6,omitempty"`
		Results      []struct {
			CheckID       int64           `json:"check_id"`
			Status        string          `json:"status"`
			LatencyMs     *int            `json:"latency_ms"`
			Message       string          `json:"message"`
			Details       json.RawMessage `json:"details"`
			ConditionsMet *bool           `json:"conditions_met"`
		} `json:"results"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if body.SentinelName == "" {
		writeError(w, http.StatusBadRequest, "sentinel_name is required")
		return
	}

	sent, err := s.dataStore().GetSentinelByName(body.SentinelName)
	if err != nil {
		slog.Error("failed to get sentinel for results", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if sent == nil {
		writeError(w, http.StatusNotFound, "sentinel not found")
		return
	}
	if sent.Username != username {
		writeError(w, http.StatusForbidden, "sentinel does not belong to this user")
		return
	}
	if !sent.Enabled {
		writeError(w, http.StatusForbidden, "sentinel is disabled")
		return
	}

	// Update last_seen and IPv6 status
	go s.dataStore().UpdateSentinelLastSeen(sent.ID)
	if body.HasIPv6 != nil {
		go s.dataStore().UpdateSentinelIPv6(sent.ID, *body.HasIPv6)
	}

	// Pre-load active checks for notification processing
	var checkMap map[int64]db.ActiveCheck
	if s.Notifier != nil {
		allChecks, err := s.dataStore().ListActiveChecks()
		if err == nil {
			checkMap = make(map[int64]db.ActiveCheck, len(allChecks))
			for _, ac := range allChecks {
				checkMap[ac.ID] = ac
			}
		}
		// Also build hostname map
		hosts, _ := s.dataStore().ListHosts("", "", "")
		hostMap := make(map[int64]string, len(hosts))
		for _, h := range hosts {
			hostMap[h.ID] = h.Hostname
		}
		for id, ac := range checkMap {
			ac.Hostname = hostMap[ac.HostID]
			checkMap[id] = ac
		}
	}

	validStatuses := map[string]bool{"up": true, "down": true, "degraded": true, "skipped": true}

	inserted := 0
	for _, res := range body.Results {
		// Validate status
		if !validStatuses[res.Status] {
			slog.Warn("sentinel: invalid status", "sentinel", sent.Name, "check_id", res.CheckID, "status", res.Status)
			continue
		}
		// Limit message length
		if len(res.Message) > 10000 {
			res.Message = res.Message[:10000]
		}
		// Limit details size
		if len(res.Details) > 100000 {
			slog.Warn("sentinel: details too large, skipping", "sentinel", sent.Name, "check_id", res.CheckID, "size", len(res.Details))
			continue
		}

		acr := &db.ActiveCheckResult{
			CheckID:       res.CheckID,
			SentinelID:    &sent.ID,
			Status:        res.Status,
			LatencyMs:     res.LatencyMs,
			Message:       res.Message,
			Details:       res.Details,
			ConditionsMet: res.ConditionsMet,
		}
		if err := s.dataStore().InsertActiveCheckResult(acr); err != nil {
			slog.Error("failed to insert sentinel result", "check_id", res.CheckID, "sentinel", sent.Name, "error", err)
			continue
		}
		inserted++

		// Notify on status transitions
		if s.Notifier != nil {
			if ac, ok := checkMap[res.CheckID]; ok {
				s.Notifier.Process(ac, *acr, ac.Hostname)
			}
		}
	}

	s.refreshMetrics()

	writeJSON(w, http.StatusOK, map[string]any{
		"inserted": inserted,
		"total":    len(body.Results),
	})
}

// ---------------------------------------------------------------------------
// Sentinel Exclusions
// ---------------------------------------------------------------------------

func (s *Server) ListSentinelExclusions(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	exclusions, err := s.dataStore().ListSentinelExclusions(id)
	if err != nil {
		slog.Error("failed to list sentinel exclusions", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if exclusions == nil {
		exclusions = []int64{}
	}
	writeJSON(w, http.StatusOK, exclusions)
}

func (s *Server) CreateSentinelExclusion(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var body struct {
		CheckID int64 `json:"check_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if body.CheckID == 0 {
		writeError(w, http.StatusBadRequest, "check_id is required")
		return
	}

	if err := s.dataStore().CreateSentinelExclusion(id, body.CheckID); err != nil {
		slog.Error("failed to create sentinel exclusion", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "create_sentinel_exclusion", "", fmt.Sprintf("sentinel_id=%d check_id=%d", id, body.CheckID))
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) DeleteSentinelExclusion(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid sentinel id")
		return
	}
	checkID, err := parseID(r, "check_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid check_id")
		return
	}

	if err := s.dataStore().DeleteSentinelExclusion(id, checkID); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "exclusion not found")
			return
		}
		slog.Error("failed to delete sentinel exclusion", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_sentinel_exclusion", "", fmt.Sprintf("sentinel_id=%d check_id=%d", id, checkID))
	w.WriteHeader(http.StatusNoContent)
}
