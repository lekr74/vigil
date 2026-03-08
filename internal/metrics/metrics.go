package metrics

import (
	"database/sql"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	db       *sql.DB
	registry *prometheus.Registry

	// Gauges updated from DB
	HostsTotal         prometheus.Gauge
	ServicesTotal      prometheus.Gauge
	ServiceGroupsTotal prometheus.Gauge
	ExpectationsTotal  prometheus.Gauge
	GapsTotal          prometheus.Gauge
	DiscoveredTotal    prometheus.Gauge
	SentinelsTotal     prometheus.Gauge

	// Per-service gauges
	HostServicePresent *prometheus.GaugeVec
	HostServiceGap     *prometheus.GaugeVec

	ServiceHostsPresent  *prometheus.GaugeVec
	ServiceHostsExpected *prometheus.GaugeVec

	GroupGapsTotal *prometheus.GaugeVec

	// Active check gauges (Phase 1 - sentinel-based)
	ActiveCheckSuccess   *prometheus.GaugeVec
	ActiveCheckLatencyMs *prometheus.GaugeVec

	// Active check gauges (Phase 3 - plugin-based)
	ActiveCheckStatus      *prometheus.GaugeVec
	ActiveCheckPluginLatency *prometheus.GaugeVec
	ActiveCheckLastRun     *prometheus.GaugeVec

	// Check execution metrics
	CheckDuration      *prometheus.GaugeVec
	CheckLastRun       *prometheus.GaugeVec
	CheckErrorsTotal   *prometheus.CounterVec

	// Sentinel metrics
	SentinelLastSeen   *prometheus.GaugeVec
	SentinelChecksTotal *prometheus.GaugeVec

	// Host metrics (pushed by sentinels/scripts)
	HostMetricValue  *prometheus.GaugeVec
	HostMetricStatus *prometheus.GaugeVec
}

func New(db *sql.DB) *Metrics {
	reg := prometheus.NewRegistry()

	m := &Metrics{
		db:       db,
		registry: reg,

		HostsTotal: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "vigil_hosts_total",
			Help: "Total number of tracked hosts",
		}),
		ServicesTotal: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "vigil_services_total",
			Help: "Total number of service definitions",
		}),
		ServiceGroupsTotal: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "vigil_service_groups_total",
			Help: "Total number of service groups",
		}),
		ExpectationsTotal: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "vigil_expectations_total",
			Help: "Total number of host expectations",
		}),
		GapsTotal: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "vigil_gaps_total",
			Help: "Total number of gaps (expected but not present)",
		}),
		DiscoveredTotal: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "vigil_discovered_hosts_total",
			Help: "Total number of undismissed discovered hosts",
		}),
		SentinelsTotal: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "vigil_sentinels_total",
			Help: "Total number of enabled sentinels",
		}),

		HostServicePresent: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_host_service_present",
			Help: "Whether a host is present in a service (1=present, 0=absent)",
		}, []string{"hostname", "service", "group"}),
		HostServiceGap: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_host_service_gap",
			Help: "Whether a host has a gap for a service (1=gap, 0=ok)",
		}, []string{"hostname", "service", "group"}),

		ServiceHostsPresent: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_service_hosts_present",
			Help: "Number of hosts present in a service",
		}, []string{"service"}),
		ServiceHostsExpected: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_service_hosts_expected",
			Help: "Number of hosts expected in a service",
		}, []string{"service"}),

		GroupGapsTotal: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_group_gaps_total",
			Help: "Total gaps per service group",
		}, []string{"group"}),

		ActiveCheckSuccess: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_active_check_success",
			Help: "Whether an active check succeeded (1=success, 0=failure)",
		}, []string{"hostname", "check", "sentinel", "group"}),
		ActiveCheckLatencyMs: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_active_check_latency_ms",
			Help: "Latency of active check in milliseconds",
		}, []string{"hostname", "check", "sentinel"}),

		CheckDuration: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_check_duration_seconds",
			Help: "Duration of last check run in seconds",
		}, []string{"service"}),
		CheckLastRun: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_check_last_run_timestamp",
			Help: "Timestamp of last check run",
		}, []string{"service"}),
		CheckErrorsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "vigil_check_errors_total",
			Help: "Total number of check errors",
		}, []string{"service"}),

		SentinelLastSeen: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_sentinel_last_seen_timestamp",
			Help: "Timestamp when sentinel was last seen",
		}, []string{"sentinel"}),
		SentinelChecksTotal: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_sentinel_checks_total",
			Help: "Total checks performed by sentinel",
		}, []string{"sentinel"}),

		// Phase 3 active check metrics
		ActiveCheckStatus: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_active_check_status",
			Help: "Status of active check (0=down, 0.5=degraded, 1=up)",
		}, []string{"host", "service", "plugin", "target", "source"}),
		ActiveCheckPluginLatency: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_active_check_plugin_latency_ms",
			Help: "Latency of active check plugin in milliseconds",
		}, []string{"host", "service", "plugin", "target", "source"}),
		ActiveCheckLastRun: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_active_check_last_run_timestamp",
			Help: "Timestamp of last active check run",
		}, []string{"host", "service", "plugin", "target", "source"}),

		HostMetricValue: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_host_metric",
			Help: "Host metric value pushed by sentinel/scripts",
		}, []string{"hostname", "metric", "unit"}),
		HostMetricStatus: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_host_metric_status",
			Help: "Host metric status (1=active for given status)",
		}, []string{"hostname", "metric", "status"}),
	}

	reg.MustRegister(
		m.HostsTotal,
		m.ServicesTotal,
		m.ServiceGroupsTotal,
		m.ExpectationsTotal,
		m.GapsTotal,
		m.DiscoveredTotal,
		m.SentinelsTotal,
		m.HostServicePresent,
		m.HostServiceGap,
		m.ServiceHostsPresent,
		m.ServiceHostsExpected,
		m.GroupGapsTotal,
		m.ActiveCheckSuccess,
		m.ActiveCheckLatencyMs,
		m.CheckDuration,
		m.CheckLastRun,
		m.CheckErrorsTotal,
		m.SentinelLastSeen,
		m.SentinelChecksTotal,
		m.ActiveCheckStatus,
		m.ActiveCheckPluginLatency,
		m.ActiveCheckLastRun,
		m.HostMetricValue,
		m.HostMetricStatus,
	)

	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// Refresh updates all gauges from the database.
func (m *Metrics) Refresh() {
	m.refreshGlobalCounts()
	m.refreshPerServiceCounts()
	m.refreshPerGroupGaps()
	m.refreshPerHostServiceStatus()
	m.refreshActiveChecks()
	m.refreshHostMetrics()
}

func (m *Metrics) refreshGlobalCounts() {
	var count float64

	if err := m.db.QueryRow("SELECT COUNT(*) FROM hosts").Scan(&count); err != nil {
		slog.Error("metrics: failed to count hosts", "error", err)
	} else {
		m.HostsTotal.Set(count)
	}

	if err := m.db.QueryRow("SELECT COUNT(*) FROM service_definitions").Scan(&count); err != nil {
		slog.Error("metrics: failed to count services", "error", err)
	} else {
		m.ServicesTotal.Set(count)
	}

	if err := m.db.QueryRow("SELECT COUNT(*) FROM service_groups").Scan(&count); err != nil {
		slog.Error("metrics: failed to count groups", "error", err)
	} else {
		m.ServiceGroupsTotal.Set(count)
	}

	if err := m.db.QueryRow("SELECT COUNT(*) FROM host_expectations WHERE expected = true").Scan(&count); err != nil {
		slog.Error("metrics: failed to count expectations", "error", err)
	} else {
		m.ExpectationsTotal.Set(count)
	}

	// Gaps = expected but not present (or no check at all)
	if err := m.db.QueryRow(`
		SELECT COUNT(*) FROM host_expectations he
		WHERE he.expected = true
		AND NOT EXISTS (
			SELECT 1 FROM check_latest cl
			WHERE cl.host_id = he.host_id AND cl.service_id = he.service_id AND cl.present = true
		)
	`).Scan(&count); err != nil {
		slog.Error("metrics: failed to count gaps", "error", err)
	} else {
		m.GapsTotal.Set(count)
	}

	if err := m.db.QueryRow("SELECT COUNT(*) FROM discovered_hosts WHERE dismissed = false").Scan(&count); err != nil {
		slog.Error("metrics: failed to count discovered", "error", err)
	} else {
		m.DiscoveredTotal.Set(count)
	}

	if err := m.db.QueryRow("SELECT COUNT(*) FROM sentinels WHERE enabled = true").Scan(&count); err != nil {
		slog.Error("metrics: failed to count sentinels", "error", err)
	} else {
		m.SentinelsTotal.Set(count)
	}
}

func (m *Metrics) refreshPerServiceCounts() {
	rows, err := m.db.Query(`
		SELECT sd.name,
			COUNT(DISTINCT CASE WHEN he.expected = true THEN he.host_id END) as expected,
			COUNT(DISTINCT CASE WHEN cl.present = true THEN cl.host_id END) as present
		FROM service_definitions sd
		LEFT JOIN host_expectations he ON he.service_id = sd.id
		LEFT JOIN check_latest cl ON cl.service_id = sd.id AND cl.host_id = he.host_id
		GROUP BY sd.id, sd.name
	`)
	if err != nil {
		slog.Error("metrics: failed to query per-service counts", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var expected, present float64
		if err := rows.Scan(&name, &expected, &present); err != nil {
			slog.Error("metrics: failed to scan per-service row", "error", err)
			continue
		}
		m.ServiceHostsExpected.WithLabelValues(name).Set(expected)
		m.ServiceHostsPresent.WithLabelValues(name).Set(present)
	}
}

func (m *Metrics) refreshPerGroupGaps() {
	rows, err := m.db.Query(`
		SELECT COALESCE(sg.name, 'ungrouped') as group_name, COUNT(*) as gaps
		FROM host_expectations he
		JOIN service_definitions sd ON sd.id = he.service_id
		LEFT JOIN service_groups sg ON sg.id = sd.group_id
		WHERE he.expected = true
		AND NOT EXISTS (
			SELECT 1 FROM check_latest cl
			WHERE cl.host_id = he.host_id AND cl.service_id = he.service_id AND cl.present = true
		)
		GROUP BY sg.name
	`)
	if err != nil {
		slog.Error("metrics: failed to query per-group gaps", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var gaps float64
		if err := rows.Scan(&name, &gaps); err != nil {
			slog.Error("metrics: failed to scan per-group row", "error", err)
			continue
		}
		m.GroupGapsTotal.WithLabelValues(name).Set(gaps)
	}
}

func (m *Metrics) refreshPerHostServiceStatus() {
	// Reset to avoid stale series from deleted hosts/services
	m.HostServicePresent.Reset()
	m.HostServiceGap.Reset()

	// Per-host service presence from check_latest
	rows, err := m.db.Query(`
		SELECT h.hostname, sd.name, COALESCE(sg.name, 'ungrouped'), cl.present
		FROM check_latest cl
		JOIN hosts h ON h.id = cl.host_id
		JOIN service_definitions sd ON sd.id = cl.service_id
		LEFT JOIN service_groups sg ON sg.id = sd.group_id
	`)
	if err != nil {
		slog.Error("metrics: failed to query host_service_present", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var hostname, service, group string
		var present bool
		if err := rows.Scan(&hostname, &service, &group, &present); err != nil {
			slog.Error("metrics: failed to scan host_service_present", "error", err)
			continue
		}
		val := 0.0
		if present {
			val = 1.0
		}
		m.HostServicePresent.WithLabelValues(hostname, service, group).Set(val)
	}

	// Per-host service gaps
	gapRows, err := m.db.Query(`
		SELECT h.hostname, sd.name, COALESCE(sg.name, 'ungrouped')
		FROM host_expectations he
		JOIN hosts h ON h.id = he.host_id
		JOIN service_definitions sd ON sd.id = he.service_id
		LEFT JOIN service_groups sg ON sg.id = sd.group_id
		WHERE he.expected = true
		AND NOT EXISTS (
			SELECT 1 FROM check_latest cl
			WHERE cl.host_id = he.host_id AND cl.service_id = he.service_id AND cl.present = true
		)
	`)
	if err != nil {
		slog.Error("metrics: failed to query host_service_gap", "error", err)
		return
	}
	defer gapRows.Close()

	for gapRows.Next() {
		var hostname, service, group string
		if err := gapRows.Scan(&hostname, &service, &group); err != nil {
			slog.Error("metrics: failed to scan host_service_gap", "error", err)
			continue
		}
		m.HostServiceGap.WithLabelValues(hostname, service, group).Set(1)
	}
}

func (m *Metrics) refreshHostMetrics() {
	m.HostMetricValue.Reset()
	m.HostMetricStatus.Reset()

	rows, err := m.db.Query(`
		SELECT h.hostname, hm.metric_name, hm.metric_value, hm.unit, hm.status
		FROM host_metrics hm
		JOIN hosts h ON h.id = hm.host_id
	`)
	if err != nil {
		slog.Error("metrics: failed to query host_metrics", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var hostname, metric, unit, status string
		var value float64
		if err := rows.Scan(&hostname, &metric, &value, &unit, &status); err != nil {
			slog.Error("metrics: failed to scan host_metric row", "error", err)
			continue
		}
		m.HostMetricValue.WithLabelValues(hostname, metric, unit).Set(value)
		m.HostMetricStatus.WithLabelValues(hostname, metric, status).Set(1)
	}
}

func (m *Metrics) refreshActiveChecks() {
	m.ActiveCheckStatus.Reset()
	m.ActiveCheckPluginLatency.Reset()
	m.ActiveCheckLastRun.Reset()

	// Get latest result per check per source (server + each sentinel)
	rows, err := m.db.Query(`
		SELECT h.hostname, COALESCE(sd.name, ''), ac.plugin_type, ac.target,
			acr.status, acr.latency_ms, acr.timestamp,
			COALESCE(s.display_name, s.name, 'server') AS source
		FROM active_checks ac
		JOIN hosts h ON h.id = ac.host_id
		LEFT JOIN service_definitions sd ON sd.id = ac.service_id
		JOIN active_check_results acr ON acr.check_id = ac.id
		JOIN (
			SELECT check_id, COALESCE(sentinel_id, 0) AS src, MAX(id) AS max_id
			FROM active_check_results
			GROUP BY check_id, COALESCE(sentinel_id, 0)
		) latest ON acr.id = latest.max_id
		LEFT JOIN sentinels s ON acr.sentinel_id = s.id
		WHERE ac.enabled = true
	`)
	if err != nil {
		slog.Error("metrics: failed to query active checks", "error", err)
		return
	}
	defer rows.Close()

	for rows.Next() {
		var hostname, service, plugin, target, source string
		var status *string
		var latencyMs *int
		var ts *time.Time
		if err := rows.Scan(&hostname, &service, &plugin, &target, &status, &latencyMs, &ts, &source); err != nil {
			slog.Error("metrics: failed to scan active check row", "error", err)
			continue
		}

		if status != nil {
			if *status == "skipped" {
				// Don't emit a metric for skipped checks — they shouldn't
				// appear as down in dashboards
				continue
			}
			var val float64
			switch *status {
			case "up":
				val = 1.0
			case "degraded":
				val = 0.5
			default:
				val = 0.0
			}
			m.ActiveCheckStatus.WithLabelValues(hostname, service, plugin, target, source).Set(val)
		}
		if latencyMs != nil {
			m.ActiveCheckPluginLatency.WithLabelValues(hostname, service, plugin, target, source).Set(float64(*latencyMs))
		}
		if ts != nil {
			m.ActiveCheckLastRun.WithLabelValues(hostname, service, plugin, target, source).Set(float64(ts.Unix()))
		}
	}
}
