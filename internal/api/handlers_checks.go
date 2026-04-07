package api

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/db"
)

func (s *Server) GetChecksLatest(w http.ResponseWriter, r *http.Request) {
	checks, err := s.dataStore().GetAllCheckLatest()
	if err != nil {
		slog.Error("failed to get check latest", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if checks == nil {
		checks = []db.CheckLatest{}
	}
	writeJSON(w, http.StatusOK, checks)
}

func (s *Server) GetChecksGaps(w http.ResponseWriter, r *http.Request) {
	gaps, err := s.dataStore().GetGaps()
	if err != nil {
		slog.Error("failed to get gaps", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if gaps == nil {
		gaps = []db.GapEntry{}
	}
	writeJSON(w, http.StatusOK, gaps)
}

func (s *Server) GetActiveLatest(w http.ResponseWriter, r *http.Request) {
	checks, err := s.dataStore().GetAllActiveCheckLatest()
	if err != nil {
		slog.Error("failed to get active latest", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if checks == nil {
		checks = []db.ActiveCheckLatest{}
	}
	writeJSON(w, http.StatusOK, checks)
}

func (s *Server) GetActiveFailing(w http.ResponseWriter, r *http.Request) {
	checks, err := s.dataStore().GetFailingActiveChecks()
	if err != nil {
		slog.Error("failed to get failing active checks", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if checks == nil {
		checks = []db.ActiveCheckLatest{}
	}
	writeJSON(w, http.StatusOK, checks)
}

func (s *Server) TriggerChecks(w http.ResponseWriter, r *http.Request) {
	if s.Checker == nil {
		writeError(w, http.StatusServiceUnavailable, "checker not available")
		return
	}

	username := auth.Username(r.Context())

	serviceIDStr := r.URL.Query().Get("service_id")
	if serviceIDStr != "" {
		serviceID, err := strconv.ParseInt(serviceIDStr, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid service_id")
			return
		}
		if err := s.Checker.RunService(r.Context(), serviceID); err != nil {
			slog.Error("trigger check failed", "service_id", serviceID, "error", err)
			writeError(w, http.StatusInternalServerError, "check failed")
			return
		}
		s.dataStore().CreateAuditLog(&db.AuditLogEntry{
			Username: username, Action: "trigger_check", Target: serviceIDStr,
		})
	} else {
		s.Checker.RunAll(r.Context())
		s.dataStore().CreateAuditLog(&db.AuditLogEntry{
			Username: username, Action: "trigger_check_all",
		})
	}

	s.Metrics.Refresh()
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
