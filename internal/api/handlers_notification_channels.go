package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
)

func (s *Server) ListMyNotificationChannels(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	channels, err := s.dataStore().ListNotificationChannels(username)
	if err != nil {
		slog.Error("failed to list notification channels", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if channels == nil {
		channels = []db.NotificationChannel{}
	}
	// Mask URLs — never expose Shoutrrr URLs to the frontend
	for i := range channels {
		channels[i].URL = "***"
	}
	writeJSON(w, http.StatusOK, channels)
}

func (s *Server) CreateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	var nc db.NotificationChannel
	if err := json.NewDecoder(r.Body).Decode(&nc); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if nc.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if nc.URL == "" {
		writeError(w, http.StatusBadRequest, "url is required")
		return
	}
	if nc.Type == "" {
		nc.Type = "generic"
	}

	nc.Username = username
	nc.Enabled = true

	// Encrypt URL before storing
	if encrypted, err := crypto.EncryptIfKey(nc.URL, s.Config.EncryptionKey); err == nil {
		nc.URL = encrypted
	}

	if err := s.dataStore().CreateNotificationChannel(&nc); err != nil {
		if err.Error() == "conflict: channel name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to create notification channel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "create_notification_channel", nc.Name, fmt.Sprintf("id=%d type=%s", nc.ID, nc.Type))

	nc.URL = "***"
	writeJSON(w, http.StatusCreated, nc)
}

func (s *Server) UpdateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	username := auth.Username(r.Context())

	var nc db.NotificationChannel
	if err := json.NewDecoder(r.Body).Decode(&nc); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	nc.ID = id
	nc.Username = username

	if nc.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	// If URL is "***" (unchanged from frontend), keep existing URL
	if nc.URL == "***" {
		existing, err := s.dataStore().GetNotificationChannel(id)
		if err != nil || existing == nil {
			writeError(w, http.StatusNotFound, "channel not found")
			return
		}
		nc.URL = existing.URL
	} else if nc.URL != "" {
		// Encrypt new URL
		if encrypted, err := crypto.EncryptIfKey(nc.URL, s.Config.EncryptionKey); err == nil {
			nc.URL = encrypted
		}
	}

	if err := s.dataStore().UpdateNotificationChannel(&nc); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "channel not found")
			return
		}
		if err.Error() == "conflict: channel name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to update notification channel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "update_notification_channel", nc.Name, fmt.Sprintf("id=%d", id))
	nc.URL = "***"
	writeJSON(w, http.StatusOK, nc)
}

func (s *Server) DeleteNotificationChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	username := auth.Username(r.Context())

	if err := s.dataStore().DeleteNotificationChannel(id, username); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "channel not found")
			return
		}
		slog.Error("failed to delete notification channel", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_notification_channel", "", fmt.Sprintf("id=%d", id))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) SetHostChannelsAPI(w http.ResponseWriter, r *http.Request) {
	hostID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var body struct {
		ChannelIDs []int64 `json:"channel_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if err := s.dataStore().SetHostChannels(hostID, body.ChannelIDs); err != nil {
		slog.Error("failed to set host channels", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "set_host_channels", "", fmt.Sprintf("host_id=%d channels=%v", hostID, body.ChannelIDs))
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) ListHostChannelsAPI(w http.ResponseWriter, r *http.Request) {
	hostID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	ids, err := s.dataStore().ListHostChannelIDs(hostID)
	if err != nil {
		slog.Error("failed to list host channels", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if ids == nil {
		ids = []int64{}
	}
	writeJSON(w, http.StatusOK, ids)
}

func (s *Server) TestNotificationChannel(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	username := auth.Username(r.Context())

	nc, err := s.dataStore().GetNotificationChannel(id)
	if err != nil || nc == nil {
		writeError(w, http.StatusNotFound, "channel not found")
		return
	}
	if nc.Username != username {
		writeError(w, http.StatusNotFound, "channel not found")
		return
	}

	if s.Notifier == nil {
		writeError(w, http.StatusInternalServerError, "notifier not available")
		return
	}

	if err := s.Notifier.TestSend(nc.URL, "Vigil test notification — channel \""+nc.Name+"\" is working!"); err != nil {
		slog.Error("test notification failed", "channel_id", id, "error", err)
		writeError(w, http.StatusBadGateway, "notification test failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}
