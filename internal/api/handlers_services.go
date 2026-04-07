package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
)

func (s *Server) ListServices(w http.ResponseWriter, r *http.Request) {
	category := r.URL.Query().Get("category")
	var groupID *int64
	if gid := r.URL.Query().Get("group_id"); gid != "" {
		id, err := strconv.ParseInt(gid, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid group_id")
			return
		}
		groupID = &id
	}

	services, err := s.dataStore().ListServiceDefinitions(category, groupID)
	if err != nil {
		slog.Error("failed to list services", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if services == nil {
		services = []db.ServiceDefinition{}
	}
	// Decrypt configs for internal use, then mask sensitive values for API response
	for i := range services {
		plain, err := crypto.DecryptIfNeeded(services[i].Config, s.Config.EncryptionKey)
		if err != nil {
			slog.Error("failed to decrypt service config", "service", services[i].Name, "error", err)
			continue
		}
		services[i].Config = crypto.MaskSensitiveJSON(plain)
	}
	writeJSON(w, http.StatusOK, services)
}

func (s *Server) CreateService(w http.ResponseWriter, r *http.Request) {
	var svc db.ServiceDefinition
	if err := json.NewDecoder(r.Body).Decode(&svc); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if svc.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if svc.Type == "" {
		writeError(w, http.StatusBadRequest, "type is required")
		return
	}
	if svc.Category == "" {
		svc.Category = "passive"
	}
	if svc.Category != "passive" && svc.Category != "active" && svc.Category != "provider" {
		writeError(w, http.StatusBadRequest, "category must be 'passive', 'active', or 'provider'")
		return
	}
	if err := db.ValidateTextField(svc.Name, 253); err != nil {
		writeError(w, http.StatusBadRequest, "name: "+err.Error())
		return
	}
	if err := db.ValidateJSONObject(svc.Config); err != nil {
		writeError(w, http.StatusBadRequest, "config: "+err.Error())
		return
	}
	if svc.CheckInterval <= 0 {
		svc.CheckInterval = 300
	}

	// Encrypt config before storing
	encrypted, err := crypto.EncryptIfKey(svc.Config, s.Config.EncryptionKey)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encrypt config")
		return
	}
	svc.Config = encrypted

	if err := s.dataStore().CreateServiceDefinition(&svc); err != nil {
		if err.Error() == "conflict: service name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to create service", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	// Auto-expect this provider service on all existing hosts
	if svc.Category == "provider" {
		if err := s.dataStore().EnsureDefaultExpectationsForService(svc.ID); err != nil {
			slog.Error("failed to set default expectations for service", "service", svc.Name, "error", err)
		}
	}

	s.audit(r, "create_service", svc.Name, fmt.Sprintf("id=%d type=%s", svc.ID, svc.Type))
	s.refreshMetrics()
	// Return masked config in response
	plain, _ := crypto.DecryptIfNeeded(svc.Config, s.Config.EncryptionKey)
	svc.Config = crypto.MaskSensitiveJSON(plain)
	writeJSON(w, http.StatusCreated, svc)
}

func (s *Server) UpdateService(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var svc db.ServiceDefinition
	if err := json.NewDecoder(r.Body).Decode(&svc); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	svc.ID = id

	if svc.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if svc.Type == "" {
		writeError(w, http.StatusBadRequest, "type is required")
		return
	}
	if svc.Category != "passive" && svc.Category != "active" && svc.Category != "provider" {
		writeError(w, http.StatusBadRequest, "category must be 'passive', 'active', or 'provider'")
		return
	}
	// If config is empty, keep the existing config (user didn't provide a new one)
	if svc.Config == "" {
		existing, err := s.dataStore().GetServiceDefinition(id)
		if err != nil || existing == nil {
			writeError(w, http.StatusNotFound, "service not found")
			return
		}
		svc.Config = existing.Config
	} else {
		if err := db.ValidateJSONObject(svc.Config); err != nil {
			writeError(w, http.StatusBadRequest, "config: "+err.Error())
			return
		}
		encrypted, err := crypto.EncryptIfKey(svc.Config, s.Config.EncryptionKey)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encrypt config")
			return
		}
		svc.Config = encrypted
	}

	if err := s.dataStore().UpdateServiceDefinition(&svc); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "service not found")
			return
		}
		if err.Error() == "conflict: service name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to update service", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "update_service", svc.Name, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	// Return masked config in response
	plain, _ := crypto.DecryptIfNeeded(svc.Config, s.Config.EncryptionKey)
	svc.Config = crypto.MaskSensitiveJSON(plain)
	writeJSON(w, http.StatusOK, svc)
}

func (s *Server) DeleteService(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	svc, err := s.dataStore().GetServiceDefinition(id)
	if err != nil {
		slog.Error("failed to get service for delete", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if svc == nil {
		writeError(w, http.StatusNotFound, "service not found")
		return
	}

	if err := s.dataStore().DeleteServiceDefinition(id); err != nil {
		slog.Error("failed to delete service", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_service", svc.Name, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	w.WriteHeader(http.StatusNoContent)
}
