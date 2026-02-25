package api

import (
	"log/slog"
	"net/http"

	"github.com/asrinfopro/vigil/internal/db"
)

func (s *Server) GetChecksLatest(w http.ResponseWriter, r *http.Request) {
	checks, err := db.GetAllCheckLatest(s.DB)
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
	gaps, err := db.GetGaps(s.DB)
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
	checks, err := db.GetAllActiveCheckLatest(s.DB)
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
	checks, err := db.GetFailingActiveChecks(s.DB)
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
