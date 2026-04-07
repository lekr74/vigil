package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/asrinfopro/vigil/internal/db"
)

func (s *Server) ListGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.dataStore().ListServiceGroups()
	if err != nil {
		slog.Error("failed to list groups", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if groups == nil {
		groups = []db.ServiceGroup{}
	}
	writeJSON(w, http.StatusOK, groups)
}

func (s *Server) CreateGroup(w http.ResponseWriter, r *http.Request) {
	var g db.ServiceGroup
	if err := json.NewDecoder(r.Body).Decode(&g); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if g.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if err := db.ValidateTextField(g.Name, 253); err != nil {
		writeError(w, http.StatusBadRequest, "name: "+err.Error())
		return
	}
	if err := db.ValidateTextField(g.DisplayName, 1000); err != nil {
		writeError(w, http.StatusBadRequest, "display_name: "+err.Error())
		return
	}
	if err := db.ValidateTextField(g.Description, 1000); err != nil {
		writeError(w, http.StatusBadRequest, "description: "+err.Error())
		return
	}

	if err := s.dataStore().CreateServiceGroup(&g); err != nil {
		if err.Error() == "conflict: group name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to create group", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "create_group", g.Name, fmt.Sprintf("id=%d", g.ID))
	s.refreshMetrics()
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) UpdateGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var g db.ServiceGroup
	if err := json.NewDecoder(r.Body).Decode(&g); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	g.ID = id

	if g.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	if err := s.dataStore().UpdateServiceGroup(&g); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "group not found")
			return
		}
		if err.Error() == "conflict: group name already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to update group", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "update_group", g.Name, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) DeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	g, err := s.dataStore().GetServiceGroup(id)
	if err != nil {
		slog.Error("failed to get group for delete", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if g == nil {
		writeError(w, http.StatusNotFound, "group not found")
		return
	}

	if err := s.dataStore().DeleteServiceGroup(id); err != nil {
		slog.Error("failed to delete group", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_group", g.Name, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) ListGroupServices(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	services, err := s.dataStore().ListServiceDefinitions("", &id)
	if err != nil {
		slog.Error("failed to list group services", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if services == nil {
		services = []db.ServiceDefinition{}
	}
	writeJSON(w, http.StatusOK, services)
}
