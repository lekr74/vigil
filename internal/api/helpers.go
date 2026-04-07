package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/store"
	"github.com/go-chi/chi/v5"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func parseID(r *http.Request, param string) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, param), 10, 64)
}

func (s *Server) dataStore() store.Store {
	if s.Store != nil {
		return s.Store
	}
	if s.DB != nil {
		s.Store = store.NewSQLite(s.DB)
	}
	return s.Store
}

func (s *Server) audit(r *http.Request, action, target, details string) {
	username := auth.Username(r.Context())
	if err := s.dataStore().CreateAuditLog(&db.AuditLogEntry{
		Username: username,
		Action:   action,
		Target:   target,
		Details:  details,
	}); err != nil {
		slog.Error("failed to create audit log", "error", err)
	}
}

func (s *Server) refreshMetrics() {
	if s.Metrics != nil {
		s.Metrics.Refresh()
	}
}
