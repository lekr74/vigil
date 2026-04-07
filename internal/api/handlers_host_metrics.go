package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/db"
)

var metricNameRegex = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,99}$`)

// PostSentinelMetrics handles metric pushes from sentinel scripts (e.g. Exchange monitoring).
// Auth: Bearer token (sentinel token).
func (s *Server) PostSentinelMetrics(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	var body struct {
		Host    string `json:"host"`
		Metrics []struct {
			Name    string            `json:"name"`
			Value   float64           `json:"value"`
			Unit    string            `json:"unit"`
			Labels  map[string]string `json:"labels"`
			Status  string            `json:"status"`
			Message string            `json:"message"`
		} `json:"metrics"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if body.Host == "" {
		writeError(w, http.StatusBadRequest, "host is required")
		return
	}
	if len(body.Metrics) == 0 {
		writeError(w, http.StatusBadRequest, "metrics array is required and must not be empty")
		return
	}

	// Resolve host by hostname
	host, err := s.dataStore().FindHostByIdentifier(body.Host)
	if err != nil {
		slog.Error("sentinel metrics: failed to find host", "host", body.Host, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if host == nil {
		// Auto-create host if not found
		host = &db.Host{
			Hostname: body.Host,
			Tags:     "[]",
		}
		if err := s.dataStore().CreateHost(host); err != nil {
			if strings.Contains(err.Error(), "conflict") {
				// Race condition: host was created between check and create
				host, err = s.dataStore().FindHostByIdentifier(body.Host)
				if err != nil {
					slog.Error("sentinel metrics: failed to find auto-created host", "host", body.Host, "error", err)
					writeError(w, http.StatusInternalServerError, "internal server error")
					return
				}
			} else {
				slog.Error("sentinel metrics: failed to auto-create host", "host", body.Host, "error", err)
				writeError(w, http.StatusInternalServerError, "internal server error")
				return
			}
		} else {
			// Tag auto-created host
			_ = s.dataStore().SetHostTags(host.ID, []db.Tag{{Key: "source", Value: "sentinel"}})
			slog.Info("sentinel metrics: auto-created host", "hostname", body.Host, "id", host.ID)
		}
	}

	// Validate and build metrics
	validUnits := map[string]bool{"": true, "bytes": true, "percent": true, "count": true}
	validStatuses := map[string]bool{"ok": true, "warning": true, "critical": true}

	var metrics []db.HostMetric
	for i, m := range body.Metrics {
		if !metricNameRegex.MatchString(m.Name) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("metrics[%d].name: invalid format (alphanumeric+underscore, max 100)", i))
			return
		}
		if !validUnits[m.Unit] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("metrics[%d].unit: must be one of: bytes, percent, count, or empty", i))
			return
		}
		status := m.Status
		if status == "" {
			status = "ok"
		}
		if !validStatuses[status] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("metrics[%d].status: must be ok, warning, or critical", i))
			return
		}
		if len(m.Message) > 500 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("metrics[%d].message: max 500 characters", i))
			return
		}
		if m.Labels == nil {
			m.Labels = map[string]string{}
		}
		if len(m.Labels) > 10 {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("metrics[%d].labels: max 10 labels", i))
			return
		}
		for k, v := range m.Labels {
			if len(k) > 100 || len(v) > 100 {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("metrics[%d].labels: key and value max 100 chars", i))
				return
			}
		}

		metrics = append(metrics, db.HostMetric{
			MetricName:  m.Name,
			MetricValue: m.Value,
			Unit:        m.Unit,
			Labels:      m.Labels,
			Status:      status,
			Message:     m.Message,
		})
	}

	if err := s.dataStore().UpsertHostMetrics(host.ID, metrics); err != nil {
		slog.Error("sentinel metrics: failed to upsert", "host", body.Host, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	slog.Info("sentinel metrics: received", "host", body.Host, "count", len(metrics), "user", username, "ip", r.RemoteAddr)

	s.refreshMetrics()

	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "ok",
		"metrics_received": len(metrics),
	})
}

// GetHostMetrics returns all metrics for a host.
func (s *Server) GetHostMetrics(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	name := r.URL.Query().Get("name")

	var metrics []db.HostMetric
	if name != "" {
		metrics, err = s.dataStore().GetHostMetricsByName(id, name)
	} else {
		metrics, err = s.dataStore().GetHostMetrics(id)
	}
	if err != nil {
		slog.Error("failed to get host metrics", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if metrics == nil {
		metrics = []db.HostMetric{}
	}
	writeJSON(w, http.StatusOK, metrics)
}

// GetMetricAlerts returns all metrics in warning or critical status.
func (s *Server) GetMetricAlerts(w http.ResponseWriter, r *http.Request) {
	metrics, err := s.dataStore().ListMetricAlerts()
	if err != nil {
		slog.Error("failed to list metric alerts", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if metrics == nil {
		metrics = []db.HostMetric{}
	}
	writeJSON(w, http.StatusOK, metrics)
}

// GetMetricNames returns distinct metric names for UI autocompletion.
func (s *Server) GetMetricNames(w http.ResponseWriter, r *http.Request) {
	names, err := s.dataStore().ListMetricNames()
	if err != nil {
		slog.Error("failed to list metric names", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if names == nil {
		names = []string{}
	}
	writeJSON(w, http.StatusOK, names)
}
