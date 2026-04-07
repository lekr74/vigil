package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/asrinfopro/vigil/internal/db"
	"github.com/go-chi/chi/v5"
)

func (s *Server) GetHostTags(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	tags, err := s.dataStore().GetHostTags(id)
	if err != nil {
		slog.Error("failed to get host tags", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if tags == nil {
		tags = []db.Tag{}
	}
	writeJSON(w, http.StatusOK, tags)
}

func (s *Server) SetHostTags(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var tags []db.Tag
	if err := json.NewDecoder(r.Body).Decode(&tags); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	// Validate tags
	for _, t := range tags {
		if t.Key == "" {
			writeError(w, http.StatusBadRequest, "tag key cannot be empty")
			return
		}
		if len(t.Key) > 100 {
			writeError(w, http.StatusBadRequest, "tag key too long (max 100)")
			return
		}
		if len(t.Value) > 100 {
			writeError(w, http.StatusBadRequest, "tag value too long (max 100)")
			return
		}
	}

	if err := s.dataStore().SetHostTags(id, tags); err != nil {
		slog.Error("failed to set host tags", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "set_host_tags", fmt.Sprintf("host_id=%d", id), fmt.Sprintf("tags=%d", len(tags)))
	s.refreshMetrics()

	writeJSON(w, http.StatusOK, tags)
}

func (s *Server) ListTagKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.dataStore().ListTagKeys()
	if err != nil {
		slog.Error("failed to list tag keys", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if keys == nil {
		keys = []string{}
	}
	writeJSON(w, http.StatusOK, keys)
}

func (s *Server) ListTagValues(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	if key == "" {
		writeError(w, http.StatusBadRequest, "key is required")
		return
	}

	values, err := s.dataStore().ListTagValues(key)
	if err != nil {
		slog.Error("failed to list tag values", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if values == nil {
		values = []string{}
	}
	writeJSON(w, http.StatusOK, values)
}
