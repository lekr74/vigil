package api

import (
	"log/slog"
	"net/http"

	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/version"
)

func (s *Server) GetVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"version": version.Version,
		"commit":  version.Commit,
		"date":    version.Date,
	})
}

func (s *Server) GetDashboardSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := s.dataStore().GetDashboardSummary()
	if err != nil {
		slog.Error("failed to get dashboard summary", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) ListAudit(w http.ResponseWriter, r *http.Request) {
	username := r.URL.Query().Get("username")
	action := r.URL.Query().Get("action")
	since := r.URL.Query().Get("since")
	until := r.URL.Query().Get("until")

	entries, err := s.dataStore().ListAuditLog(username, action, since, until)
	if err != nil {
		slog.Error("failed to list audit log", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if entries == nil {
		entries = []db.AuditLogEntry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) ListDiscovered(w http.ResponseWriter, r *http.Request) {
	hosts, err := s.dataStore().ListDiscoveredHosts()
	if err != nil {
		slog.Error("failed to list discovered", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if hosts == nil {
		hosts = []db.DiscoveredHost{}
	}
	writeJSON(w, http.StatusOK, hosts)
}

func (s *Server) AdoptDiscovered(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	discovered, err := s.dataStore().GetDiscoveredHost(id)
	if err != nil {
		slog.Error("failed to get discovered host", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if discovered == nil {
		writeError(w, http.StatusNotFound, "discovered host not found")
		return
	}

	// Create the host
	host := &db.Host{
		Hostname: discovered.Identifier,
	}
	if err := s.dataStore().CreateHost(host); err != nil {
		if err.Error() == "conflict: hostname already exists" {
			writeError(w, http.StatusConflict, "host already exists with this name")
			return
		}
		slog.Error("failed to adopt discovered host", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	// Auto-expect all provider services for this new host
	if err := s.dataStore().EnsureDefaultExpectations(host.ID); err != nil {
		slog.Error("failed to set default expectations", "host", host.Hostname, "error", err)
	}

	// Auto-create default ping4+ping6 checks for this new host
	if err := s.dataStore().EnsureDefaultPingChecks(host.ID, host.Hostname); err != nil {
		slog.Error("failed to create default ping checks", "host", host.Hostname, "error", err)
	}

	// Dismiss the discovered entry
	s.dataStore().DismissDiscoveredHost(id)

	s.audit(r, "adopt_discovered", discovered.Identifier, "")
	s.refreshMetrics()
	writeJSON(w, http.StatusCreated, host)
}

func (s *Server) DismissDiscovered(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	if err := s.dataStore().DismissDiscoveredHost(id); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "discovered host not found")
			return
		}
		slog.Error("failed to dismiss discovered host", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "dismiss_discovered", "", "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "dismissed"})
}
