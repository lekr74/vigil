package api

import (
	"encoding/json"
	"net/http"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/go-chi/chi/v5"
)

// GetSettingStatus returns whether a setting is configured (never exposes the value).
func (s *Server) GetSettingStatus(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	value, err := db.GetSetting(s.DB, key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key":        key,
		"configured": value != "",
	})
}

// UpdateSetting stores a setting value (encrypted if encryption_key is configured).
func (s *Server) UpdateSetting(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")

	var body struct {
		Value string `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if body.Value == "" {
		writeError(w, http.StatusBadRequest, "value is required")
		return
	}

	encKey := ""
	if s.Config != nil {
		encKey = s.Config.EncryptionKey
	}

	stored, err := crypto.EncryptIfKey(body.Value, encKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encryption failed")
		return
	}

	if err := db.SetSetting(s.DB, key, stored); err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "update_setting", key, "")
	w.WriteHeader(http.StatusNoContent)
}
