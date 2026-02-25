package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/asrinfopro/vigil/internal/db"
)

func (s *Server) ListSentinels(w http.ResponseWriter, r *http.Request) {
	sentinels, err := db.ListSentinels(s.DB)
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

func generateToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Server) CreateSentinel(w http.ResponseWriter, r *http.Request) {
	var sent db.Sentinel
	if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if sent.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	// Generate auth token if not provided
	if sent.AuthToken == "" {
		sent.AuthToken = generateToken()
	}

	if err := db.CreateSentinel(s.DB, &sent); err != nil {
		if err.Error() == "conflict: sentinel name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to create sentinel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "create_sentinel", sent.Name, fmt.Sprintf("id=%d", sent.ID))
	s.refreshMetrics()

	// Return with auth token visible (only on create)
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":           sent.ID,
		"name":         sent.Name,
		"display_name": sent.DisplayName,
		"location":     sent.Location,
		"auth_token":   sent.AuthToken,
		"enabled":      sent.Enabled,
	})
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

	if err := db.UpdateSentinel(s.DB, &sent); err != nil {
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

	sent, err := db.GetSentinel(s.DB, id)
	if err != nil {
		slog.Error("failed to get sentinel for delete", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if sent == nil {
		writeError(w, http.StatusNotFound, "sentinel not found")
		return
	}

	if err := db.DeleteSentinel(s.DB, id); err != nil {
		slog.Error("failed to delete sentinel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_sentinel", sent.Name, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	w.WriteHeader(http.StatusNoContent)
}
