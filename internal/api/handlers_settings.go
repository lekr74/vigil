package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/notifications"
	"github.com/go-chi/chi/v5"
)

// GetSettingStatus returns whether a setting is configured (never exposes the value).
func (s *Server) GetSettingStatus(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	value, err := s.dataStore().GetSetting(key)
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
	if key == "exchange_monitor_state_v1" {
		writeError(w, http.StatusForbidden, "exchange monitor state is managed internally")
		return
	}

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
	if key == "exchange_monitor_config" {
		var cfg notifications.ExchangeMonitorConfig
		decoder := json.NewDecoder(strings.NewReader(body.Value))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&cfg); err != nil {
			writeError(w, http.StatusBadRequest, "invalid Exchange monitor configuration")
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeError(w, http.StatusBadRequest, "invalid Exchange monitor configuration")
			return
		}
		if err := cfg.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if cfg.Enabled {
			channel, err := s.dataStore().GetNotificationChannel(cfg.ChannelID)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "internal server error")
				return
			}
			if channel == nil || !channel.Enabled {
				writeError(w, http.StatusBadRequest, "Exchange notification channel must exist and be enabled")
				return
			}
			channelURL, err := crypto.DecryptIfNeeded(channel.URL, encKey)
			if err != nil {
				writeError(w, http.StatusBadRequest, "Exchange notification channel cannot be decrypted")
				return
			}
			if err := notifications.ValidateExchangeSMTPURL(channelURL); err != nil {
				writeError(w, http.StatusBadRequest, "Exchange notification channel must use a valid SMTP configuration")
				return
			}
			for _, identifier := range cfg.MetricHosts {
				host, err := s.dataStore().FindHostByIdentifier(identifier)
				if err != nil {
					writeError(w, http.StatusInternalServerError, "internal server error")
					return
				}
				if host == nil {
					writeError(w, http.StatusBadRequest, "Exchange metric host does not exist")
					return
				}
			}
		}
	}

	stored, err := crypto.EncryptIfKey(body.Value, encKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encryption failed")
		return
	}

	if err := s.dataStore().SetSetting(key, stored); err != nil {
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "update_setting", key, "")
	w.WriteHeader(http.StatusNoContent)
}
