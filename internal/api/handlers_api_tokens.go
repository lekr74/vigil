package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/db"
)

// generateAPIToken creates a new API token in the DB and returns the plaintext token.
func (s *Server) generateAPIToken(name, username string, expiresAt *time.Time) (int64, string, error) {
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return 0, "", fmt.Errorf("generate random: %w", err)
	}
	token := "vigil_" + hex.EncodeToString(rawBytes)

	hash := sha256.Sum256([]byte(token))
	tokenHash := hex.EncodeToString(hash[:])

	id, err := s.dataStore().CreateAPIToken(name, tokenHash, username, expiresAt)
	if err != nil {
		return 0, "", err
	}
	return id, token, nil
}

func (s *Server) CreateToken(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	var body struct {
		Name      string  `json:"name"`
		ExpiresAt *string `json:"expires_at,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	var expiresAt *time.Time
	if body.ExpiresAt != nil && *body.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, *body.ExpiresAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "expires_at must be RFC3339 format")
			return
		}
		if t.Before(time.Now()) {
			writeError(w, http.StatusBadRequest, "expires_at must be in the future")
			return
		}
		expiresAt = &t
	}

	id, token, err := s.generateAPIToken(body.Name, username, expiresAt)
	if err != nil {
		slog.Error("failed to create API token", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "create_api_token", body.Name, fmt.Sprintf("id=%d", id))

	writeJSON(w, http.StatusCreated, map[string]any{
		"id":    id,
		"name":  body.Name,
		"token": token,
	})
}

func (s *Server) ListMyTokens(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	tokens, err := s.dataStore().ListAPITokens(username)
	if err != nil {
		slog.Error("failed to list API tokens", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if tokens == nil {
		tokens = []db.APIToken{}
	}

	writeJSON(w, http.StatusOK, tokens)
}

func (s *Server) DeleteToken(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	username := auth.Username(r.Context())

	if err := s.dataStore().DeleteAPIToken(id, username); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "token not found")
			return
		}
		slog.Error("failed to delete API token", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_api_token", "", fmt.Sprintf("id=%d", id))
	w.WriteHeader(http.StatusNoContent)
}
