package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/asrinfopro/vigil/internal/db"
)

func (s *Server) ListHosts(w http.ResponseWriter, r *http.Request) {
	tag := r.URL.Query().Get("tag")
	search := r.URL.Query().Get("search")
	group := r.URL.Query().Get("group")

	hosts, err := db.ListHosts(s.DB, tag, search, group)
	if err != nil {
		slog.Error("failed to list hosts", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if hosts == nil {
		hosts = []db.Host{}
	}
	writeJSON(w, http.StatusOK, hosts)
}

func (s *Server) CreateHost(w http.ResponseWriter, r *http.Request) {
	var h db.Host
	if err := json.NewDecoder(r.Body).Decode(&h); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if err := db.ValidateHostname(h.Hostname); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := db.ValidateTags(h.Tags); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := db.ValidateTextField(h.DisplayName, 1000); err != nil {
		writeError(w, http.StatusBadRequest, "display_name: "+err.Error())
		return
	}
	if err := db.ValidateTextField(h.Description, 1000); err != nil {
		writeError(w, http.StatusBadRequest, "description: "+err.Error())
		return
	}

	if err := db.CreateHost(s.DB, &h); err != nil {
		if err.Error() == "conflict: hostname already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to create host", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	// Auto-expect all provider services for this new host
	if err := db.EnsureDefaultExpectations(s.DB, h.ID); err != nil {
		slog.Error("failed to set default expectations", "host", h.Hostname, "error", err)
	}

	// Auto-create default ping4+ping6 checks for this new host
	if err := db.EnsureDefaultPingChecks(s.DB, h.ID, h.Hostname); err != nil {
		slog.Error("failed to create default ping checks", "host", h.Hostname, "error", err)
	}

	s.audit(r, "create_host", h.Hostname, fmt.Sprintf("id=%d", h.ID))
	s.refreshMetrics()
	writeJSON(w, http.StatusCreated, h)
}

func (s *Server) GetHost(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	h, err := db.GetHost(s.DB, id)
	if err != nil {
		slog.Error("failed to get host", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if h == nil {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}

	checks, _ := db.GetCheckLatestForHost(s.DB, id)
	activeChecks, _ := db.GetActiveCheckLatestForHost(s.DB, id)
	aliases, _ := db.ListHostAliases(s.DB, id)
	expectations, _ := db.GetHostExpectations(s.DB, id)

	writeJSON(w, http.StatusOK, map[string]any{
		"host":          h,
		"checks":        checks,
		"active_checks": activeChecks,
		"aliases":       aliases,
		"expectations":  expectations,
	})
}

func (s *Server) UpdateHost(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var h db.Host
	if err := json.NewDecoder(r.Body).Decode(&h); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	h.ID = id

	if err := db.ValidateHostname(h.Hostname); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := db.ValidateTags(h.Tags); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := db.ValidateTextField(h.DisplayName, 1000); err != nil {
		writeError(w, http.StatusBadRequest, "display_name: "+err.Error())
		return
	}
	if err := db.ValidateTextField(h.Description, 1000); err != nil {
		writeError(w, http.StatusBadRequest, "description: "+err.Error())
		return
	}

	if err := db.UpdateHost(s.DB, &h); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "host not found")
			return
		}
		if err.Error() == "conflict: hostname already exists" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to update host", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "update_host", h.Hostname, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) DeleteHost(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	h, err := db.GetHost(s.DB, id)
	if err != nil {
		slog.Error("failed to get host for delete", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if h == nil {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}

	if err := db.DeleteHost(s.DB, id); err != nil {
		slog.Error("failed to delete host", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_host", h.Hostname, fmt.Sprintf("id=%d", id))
	s.refreshMetrics()
	w.WriteHeader(http.StatusNoContent)
}

// Aliases

func (s *Server) ListHostAliases(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	aliases, err := db.ListHostAliases(s.DB, id)
	if err != nil {
		slog.Error("failed to list aliases", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if aliases == nil {
		aliases = []db.HostAlias{}
	}
	writeJSON(w, http.StatusOK, aliases)
}

func (s *Server) CreateHostAlias(w http.ResponseWriter, r *http.Request) {
	hostID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var a db.HostAlias
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	a.HostID = hostID

	if a.Alias == "" {
		writeError(w, http.StatusBadRequest, "alias is required")
		return
	}

	if err := db.CreateHostAlias(s.DB, &a); err != nil {
		if err.Error() == "conflict: alias already exists for this source" {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		slog.Error("failed to create alias", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "create_alias", a.Alias, fmt.Sprintf("host_id=%d", hostID))
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) DeleteHostAlias(w http.ResponseWriter, r *http.Request) {
	hostID, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid host id")
		return
	}
	aliasID, err := parseID(r, "aid")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid alias id")
		return
	}

	if err := db.DeleteHostAlias(s.DB, hostID, aliasID); err != nil {
		if err.Error() == "not found" {
			writeError(w, http.StatusNotFound, "alias not found")
			return
		}
		slog.Error("failed to delete alias", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "delete_alias", fmt.Sprintf("alias_id=%d", aliasID), fmt.Sprintf("host_id=%d", hostID))
	w.WriteHeader(http.StatusNoContent)
}

// Expectations

func (s *Server) GetHostExpectations(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	exps, err := db.GetHostExpectations(s.DB, id)
	if err != nil {
		slog.Error("failed to get expectations", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if exps == nil {
		exps = []db.HostExpectation{}
	}
	writeJSON(w, http.StatusOK, exps)
}

func (s *Server) SetHostExpectations(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	// Check host exists
	h, err := db.GetHost(s.DB, id)
	if err != nil {
		slog.Error("failed to get host for expectations", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if h == nil {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}

	var exps []db.HostExpectation
	if err := json.NewDecoder(r.Body).Decode(&exps); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: expected array of expectations")
		return
	}

	// Override host_id
	for i := range exps {
		exps[i].HostID = id
	}

	if err := db.SetHostExpectations(s.DB, id, exps); err != nil {
		slog.Error("failed to set expectations", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.audit(r, "update_expectations", h.Hostname, fmt.Sprintf("host_id=%d count=%d", id, len(exps)))
	s.refreshMetrics()
	writeJSON(w, http.StatusOK, exps)
}
