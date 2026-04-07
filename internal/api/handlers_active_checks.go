package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/asrinfopro/vigil/internal/activechecks"
	"github.com/asrinfopro/vigil/internal/activechecks/conditions"
	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
)

func (s *Server) ListActiveChecks(w http.ResponseWriter, r *http.Request) {
	checks, err := s.dataStore().ListActiveChecks()
	if err != nil {
		slog.Error("failed to list active checks", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if checks == nil {
		checks = []db.ActiveCheck{}
	}
	for i := range checks {
		checks[i].Config = s.maskActiveCheckConfig(checks[i].Config)
	}
	writeJSON(w, http.StatusOK, checks)
}

func (s *Server) GetActiveCheckByID(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	check, err := s.dataStore().GetActiveCheck(id)
	if err != nil {
		slog.Error("failed to get active check", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if check == nil {
		writeError(w, http.StatusNotFound, "active check not found")
		return
	}
	check.Config = s.maskActiveCheckConfig(check.Config)
	writeJSON(w, http.StatusOK, check)
}

func (s *Server) CreateActiveCheck(w http.ResponseWriter, r *http.Request) {
	var ac db.ActiveCheck
	if err := json.NewDecoder(r.Body).Decode(&ac); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if ac.HostID == 0 {
		writeError(w, http.StatusBadRequest, "host_id is required")
		return
	}
	if ac.PluginType == "" {
		writeError(w, http.StatusBadRequest, "plugin_type is required")
		return
	}
	if ac.Target == "" {
		writeError(w, http.StatusBadRequest, "target is required")
		return
	}
	if err := validateTarget(ac.PluginType, ac.Target); err != nil {
		writeError(w, http.StatusBadRequest, "target: "+err.Error())
		return
	}

	// Validate plugin type exists
	if _, ok := activechecks.Get(ac.PluginType); !ok {
		writeError(w, http.StatusBadRequest, "unknown plugin type: "+ac.PluginType)
		return
	}

	// Validate plugin config
	if plugin, ok := activechecks.Get(ac.PluginType); ok {
		if err := plugin.Validate(ac.Config); err != nil {
			writeError(w, http.StatusBadRequest, "config: "+err.Error())
			return
		}
	}

	// Validate conditions expression
	if ac.Conditions != "" {
		if err := conditions.Validate(ac.Conditions); err != nil {
			writeError(w, http.StatusBadRequest, "conditions: "+err.Error())
			return
		}
	}

	if ac.CheckInterval <= 0 {
		ac.CheckInterval = 300
	}
	if ac.Timeout <= 0 {
		ac.Timeout = 10
	}
	if ac.Config == nil {
		ac.Config = json.RawMessage("{}")
	}

	// Notification defaults
	if ac.NotifyDownThreshold <= 0 {
		ac.NotifyDownThreshold = 3
	}
	if ac.NotifyUpThreshold <= 0 {
		ac.NotifyUpThreshold = 1
	}

	// Encrypt config before storing
	if encrypted, err := crypto.EncryptIfKey(string(ac.Config), s.Config.EncryptionKey); err == nil {
		ac.Config = json.RawMessage(encrypted)
	}

	// Encrypt notification URLs
	if ac.NotifyURLs != "" {
		if encrypted, err := crypto.EncryptIfKey(ac.NotifyURLs, s.Config.EncryptionKey); err == nil {
			ac.NotifyURLs = encrypted
		}
	}

	if err := s.dataStore().CreateActiveCheck(&ac); err != nil {
		if err.Error() == "conflict: active check already exists for this host/plugin/target combination" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to create active check", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "create_active_check", ac.Target, fmt.Sprintf("id=%d plugin=%s host_id=%d", ac.ID, ac.PluginType, ac.HostID))
	s.refreshMetrics()

	// Trigger the check immediately in the background so the user sees a result right away
	if s.Checker != nil {
		go s.Checker.RunActiveCheck(context.Background(), ac.ID)
	}

	ac.Config = s.maskActiveCheckConfig(ac.Config)
	writeJSON(w, http.StatusCreated, ac)
}

func (s *Server) UpdateActiveCheck(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var ac db.ActiveCheck
	if err := json.NewDecoder(r.Body).Decode(&ac); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ac.ID = id

	if ac.HostID == 0 {
		writeError(w, http.StatusBadRequest, "host_id is required")
		return
	}
	if ac.PluginType == "" {
		writeError(w, http.StatusBadRequest, "plugin_type is required")
		return
	}
	if ac.Target == "" {
		writeError(w, http.StatusBadRequest, "target is required")
		return
	}
	if err := validateTarget(ac.PluginType, ac.Target); err != nil {
		writeError(w, http.StatusBadRequest, "target: "+err.Error())
		return
	}

	// Validate plugin type
	if _, ok := activechecks.Get(ac.PluginType); !ok {
		writeError(w, http.StatusBadRequest, "unknown plugin type: "+ac.PluginType)
		return
	}

	// Validate config
	if plugin, ok := activechecks.Get(ac.PluginType); ok {
		if err := plugin.Validate(ac.Config); err != nil {
			writeError(w, http.StatusBadRequest, "config: "+err.Error())
			return
		}
	}

	// Validate conditions
	if ac.Conditions != "" {
		if err := conditions.Validate(ac.Conditions); err != nil {
			writeError(w, http.StatusBadRequest, "conditions: "+err.Error())
			return
		}
	}

	if ac.CheckInterval <= 0 {
		ac.CheckInterval = 300
	}
	if ac.Timeout <= 0 {
		ac.Timeout = 10
	}

	// Notification defaults
	if ac.NotifyDownThreshold <= 0 {
		ac.NotifyDownThreshold = 3
	}
	if ac.NotifyUpThreshold <= 0 {
		ac.NotifyUpThreshold = 1
	}

	// Encrypt config before storing
	if ac.Config != nil {
		if encrypted, err := crypto.EncryptIfKey(string(ac.Config), s.Config.EncryptionKey); err == nil {
			ac.Config = json.RawMessage(encrypted)
		}
	}

	// Encrypt notification URLs
	if ac.NotifyURLs != "" {
		if encrypted, err := crypto.EncryptIfKey(ac.NotifyURLs, s.Config.EncryptionKey); err == nil {
			ac.NotifyURLs = encrypted
		}
	}

	if err := s.dataStore().UpdateActiveCheck(&ac); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "active check not found")
			return
		}
		slog.Error("failed to update active check", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	// Reset notifier state when config changes
	if s.Notifier != nil {
		s.Notifier.Reset(ac.ID)
	}

	s.audit(r, "update_active_check", ac.Target, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	ac.Config = s.maskActiveCheckConfig(ac.Config)
	writeJSON(w, http.StatusOK, ac)
}

func (s *Server) DeleteActiveCheck(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	check, err := s.dataStore().GetActiveCheck(id)
	if err != nil {
		slog.Error("failed to get active check for delete", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if check == nil {
		writeError(w, http.StatusNotFound, "active check not found")
		return
	}

	if err := s.dataStore().DeleteActiveCheck(id); err != nil {
		slog.Error("failed to delete active check", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_active_check", check.Target, fmt.Sprintf("id=%d plugin=%s", id, check.PluginType))
	s.refreshMetrics()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) ListActiveChecksByHostAPI(w http.ResponseWriter, r *http.Request) {
	hostID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	checks, err := s.dataStore().ListActiveChecksByHost(hostID)
	if err != nil {
		slog.Error("failed to list active checks for host", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if checks == nil {
		checks = []db.ActiveCheck{}
	}
	for i := range checks {
		checks[i].Config = s.maskActiveCheckConfig(checks[i].Config)
	}
	writeJSON(w, http.StatusOK, checks)
}

func (s *Server) ListActiveCheckResults(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 && n <= 1000 {
			limit = n
		}
	}

	results, err := s.dataStore().ListActiveCheckResults(id, limit)
	if err != nil {
		slog.Error("failed to list active check results", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if results == nil {
		results = []db.ActiveCheckResult{}
	}
	writeJSON(w, http.StatusOK, results)
}

func (s *Server) TriggerActiveCheck(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	if s.Checker == nil {
		writeError(w, http.StatusInternalServerError, "checker not available")
		return
	}

	if err := s.Checker.RunActiveCheck(r.Context(), id); err != nil {
		slog.Error("failed to trigger active check", "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.audit(r, "trigger_active_check", "", fmt.Sprintf("id=%d", id))
	writeJSON(w, http.StatusOK, map[string]string{"status": "triggered"})
}

func (s *Server) ListPlugins(w http.ResponseWriter, r *http.Request) {
	pluginTypes := activechecks.List()
	result := make([]map[string]any, 0, len(pluginTypes))
	for _, pt := range pluginTypes {
		p, _ := activechecks.Get(pt)
		entry := map[string]any{
			"type":           pt,
			"default_config": json.RawMessage(p.DefaultConfig()),
			"display_name":   pt,
			"placeholder":    "",
			"condition_hint": "",
		}
		if metaProvider, ok := p.(activechecks.PluginWithMeta); ok {
			meta := metaProvider.Meta()
			if meta.DisplayName != "" {
				entry["display_name"] = meta.DisplayName
			}
			entry["placeholder"] = meta.Placeholder
			entry["condition_hint"] = meta.ConditionHint
		}
		result = append(result, entry)
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) maskActiveCheckConfig(config json.RawMessage) json.RawMessage {
	plain, err := crypto.DecryptIfNeeded(string(config), s.Config.EncryptionKey)
	if err != nil {
		slog.Warn("failed to decrypt active check config", "error", err)
		return config
	}
	return json.RawMessage(crypto.MaskSensitiveJSON(plain))
}

// validateTarget checks that the target format is valid for the given plugin type.
func validateTarget(pluginType, target string) error {
	if len(target) > 255 {
		return fmt.Errorf("target too long (max 255 characters)")
	}
	// Normalize: "http4"/"http6" validate same as "http", etc.
	baseType := strings.TrimRight(pluginType, "46")
	switch baseType {
	case "http":
		if _, err := url.ParseRequestURI(target); err != nil {
			return fmt.Errorf("invalid URL: %w", err)
		}
	case "tcp", "tls", "socks5":
		if _, _, err := net.SplitHostPort(target); err != nil {
			return fmt.Errorf("must be host:port format: %w", err)
		}
	}
	return nil
}
