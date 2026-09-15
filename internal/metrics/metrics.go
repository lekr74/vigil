package metrics

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/asrinfopro/vigil/internal/store"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Metrics struct {
	store    store.Store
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
	ActiveCheckStatus        *prometheus.GaugeVec
	ActiveCheckPluginLatency *prometheus.GaugeVec
	ActiveCheckLastRun       *prometheus.GaugeVec

	// Check execution metrics
	CheckDuration    *prometheus.GaugeVec
	CheckLastRun     *prometheus.GaugeVec
	CheckErrorsTotal *prometheus.CounterVec

	// Sentinel metrics
	SentinelLastSeen    *prometheus.GaugeVec
	SentinelChecksTotal *prometheus.GaugeVec

	// Host metrics (pushed by sentinels/scripts)
	HostMetricValue  *prometheus.GaugeVec
	HostMetricStatus *prometheus.GaugeVec

	// Resource-aware metrics use the persisted row ID, keeping private labels out of /metrics.
	HostMetricResourceValue     *prometheus.GaugeVec
	HostMetricResourceStatus    *prometheus.GaugeVec
	HostMetricResourceUpdatedAt *prometheus.GaugeVec
}

func New(st store.Store) *Metrics {
	reg := prometheus.NewRegistry()

	m := &Metrics{
		store:    st,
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
		HostMetricResourceValue: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_host_metric_resource",
			Help: "Host metric value per persisted resource",
		}, []string{"hostname", "metric", "unit", "resource_id"}),
		HostMetricResourceStatus: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_host_metric_resource_status",
			Help: "Host metric resource status (1=active for given status)",
		}, []string{"hostname", "metric", "resource_id", "status"}),
		HostMetricResourceUpdatedAt: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "vigil_host_metric_resource_updated_timestamp",
			Help: "Unix timestamp of the last received update for a host metric resource",
		}, []string{"hostname", "metric", "resource_id"}),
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
		m.HostMetricResourceValue,
		m.HostMetricResourceStatus,
		m.HostMetricResourceUpdatedAt,
	)

	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// Refresh updates all gauges from the configured store.
func (m *Metrics) Refresh() {
	if m.store == nil {
		slog.Warn("metrics: store not configured")
		return
	}
	m.refreshGlobalCounts()
	m.refreshPerServiceCounts()
	m.refreshPerGroupGaps()
	m.refreshPerHostServiceStatus()
	m.refreshActiveChecks()
	m.refreshHostMetrics()
}

func (m *Metrics) refreshGlobalCounts() {
	summary, err := m.store.GetDashboardSummary()
	if err != nil {
		slog.Error("metrics: failed to get dashboard summary", "error", err)
		return
	}

	m.HostsTotal.Set(float64(summary.TotalHosts))
	m.ServicesTotal.Set(float64(summary.TotalServices))
	m.ServiceGroupsTotal.Set(float64(summary.TotalGroups))
	m.ExpectationsTotal.Set(float64(summary.TotalExpectations))
	m.GapsTotal.Set(float64(summary.TotalGaps))
	m.DiscoveredTotal.Set(float64(summary.TotalDiscovered))
	m.SentinelsTotal.Set(float64(summary.TotalSentinels))
}

func (m *Metrics) refreshPerServiceCounts() {
	m.ServiceHostsExpected.Reset()
	m.ServiceHostsPresent.Reset()

	services, err := m.store.ListServiceDefinitions("", nil)
	if err != nil {
		slog.Error("metrics: failed to list services", "error", err)
		return
	}

	hosts, err := m.store.ListHosts("", "", "")
	if err != nil {
		slog.Error("metrics: failed to list hosts", "error", err)
		return
	}

	expectedByService := make(map[int64]map[int64]struct{})
	for _, host := range hosts {
		expectations, err := m.store.GetHostExpectations(host.ID)
		if err != nil {
			slog.Error("metrics: failed to load host expectations", "host_id", host.ID, "error", err)
			continue
		}
		for _, exp := range expectations {
			if !exp.Expected {
				continue
			}
			if expectedByService[exp.ServiceID] == nil {
				expectedByService[exp.ServiceID] = make(map[int64]struct{})
			}
			expectedByService[exp.ServiceID][host.ID] = struct{}{}
		}
	}

	checks, err := m.store.GetAllCheckLatest()
	if err != nil {
		slog.Error("metrics: failed to list latest checks", "error", err)
		return
	}
	presentByService := make(map[int64]map[int64]struct{})
	for _, check := range checks {
		if !check.Present {
			continue
		}
		if presentByService[check.ServiceID] == nil {
			presentByService[check.ServiceID] = make(map[int64]struct{})
		}
		presentByService[check.ServiceID][check.HostID] = struct{}{}
	}

	for _, svc := range services {
		m.ServiceHostsExpected.WithLabelValues(svc.Name).Set(float64(len(expectedByService[svc.ID])))
		m.ServiceHostsPresent.WithLabelValues(svc.Name).Set(float64(len(presentByService[svc.ID])))
	}
}

func (m *Metrics) refreshPerGroupGaps() {
	m.GroupGapsTotal.Reset()

	gaps, err := m.store.GetGaps()
	if err != nil {
		slog.Error("metrics: failed to load gaps", "error", err)
		return
	}

	counts := make(map[string]float64)
	for _, gap := range gaps {
		groupName := gap.GroupName
		if groupName == "" {
			groupName = "ungrouped"
		}
		counts[groupName]++
	}

	groups, err := m.store.ListServiceGroups()
	if err == nil {
		for _, group := range groups {
			if _, ok := counts[group.Name]; !ok {
				m.GroupGapsTotal.WithLabelValues(group.Name).Set(0)
			}
		}
	}

	for groupName, count := range counts {
		m.GroupGapsTotal.WithLabelValues(groupName).Set(count)
	}
}

func (m *Metrics) refreshPerHostServiceStatus() {
	// Reset to avoid stale series from deleted hosts/services
	m.HostServicePresent.Reset()
	m.HostServiceGap.Reset()

	hosts, services, serviceGroupNames, err := m.loadTopology()
	if err != nil {
		slog.Error("metrics: failed to load topology", "error", err)
		return
	}

	for _, check := range mustLatestChecks(m.store) {
		hostname, ok := hosts[check.HostID]
		if !ok {
			continue
		}
		svc, ok := services[check.ServiceID]
		if !ok {
			continue
		}
		group := serviceGroupNames[check.ServiceID]
		val := 0.0
		if check.Present {
			val = 1.0
		}
		m.HostServicePresent.WithLabelValues(hostname, svc.Name, group).Set(val)
	}

	gaps, err := m.store.GetGaps()
	if err != nil {
		slog.Error("metrics: failed to load host service gaps", "error", err)
		return
	}
	for _, gap := range gaps {
		group := gap.GroupName
		if group == "" {
			group = "ungrouped"
		}
		m.HostServiceGap.WithLabelValues(gap.Hostname, gap.ServiceName, group).Set(1)
	}
}

func (m *Metrics) refreshHostMetrics() {
	m.HostMetricValue.Reset()
	m.HostMetricStatus.Reset()
	m.HostMetricResourceValue.Reset()
	m.HostMetricResourceStatus.Reset()
	m.HostMetricResourceUpdatedAt.Reset()

	hosts, err := m.store.ListHosts("", "", "")
	if err != nil {
		slog.Error("metrics: failed to list hosts for host metrics", "error", err)
		return
	}

	for _, host := range hosts {
		metrics, err := m.store.GetHostMetrics(host.ID)
		if err != nil {
			slog.Error("metrics: failed to load host metrics", "host_id", host.ID, "error", err)
			continue
		}
		for _, metric := range metrics {
			m.HostMetricValue.WithLabelValues(host.Hostname, metric.MetricName, metric.Unit).Set(metric.MetricValue)
			m.HostMetricStatus.WithLabelValues(host.Hostname, metric.MetricName, metric.Status).Set(1)
			resourceID := strconv.FormatInt(metric.ID, 10)
			m.HostMetricResourceValue.WithLabelValues(host.Hostname, metric.MetricName, metric.Unit, resourceID).Set(metric.MetricValue)
			m.HostMetricResourceStatus.WithLabelValues(host.Hostname, metric.MetricName, resourceID, metric.Status).Set(1)
			m.HostMetricResourceUpdatedAt.WithLabelValues(host.Hostname, metric.MetricName, resourceID).Set(float64(metric.UpdatedAt.Unix()))
		}
	}
}

func (m *Metrics) refreshActiveChecks() {
	m.ActiveCheckStatus.Reset()
	m.ActiveCheckPluginLatency.Reset()
	m.ActiveCheckLastRun.Reset()

	hosts, services, _, err := m.loadTopology()
	if err != nil {
		slog.Error("metrics: failed to load topology for active checks", "error", err)
		return
	}

	checks, err := m.store.ListActiveChecks()
	if err != nil {
		slog.Error("metrics: failed to list active checks", "error", err)
		return
	}

	sentinels, err := m.store.ListSentinels()
	if err != nil {
		slog.Error("metrics: failed to list sentinels", "error", err)
		return
	}
	sentinelNames := make(map[int64]string, len(sentinels))
	for _, sent := range sentinels {
		name := sent.DisplayName
		if name == "" {
			name = sent.Name
		}
		sentinelNames[sent.ID] = name
	}

	for _, check := range checks {
		if !check.Enabled {
			continue
		}

		hostname, ok := hosts[check.HostID]
		if !ok {
			continue
		}
		serviceName := ""
		if check.ServiceID != nil {
			if svc, ok := services[*check.ServiceID]; ok {
				serviceName = svc.Name
			}
		}

		results, err := m.store.GetLastActiveCheckResultPerSource(check.ID)
		if err != nil {
			slog.Error("metrics: failed to load active check results", "check_id", check.ID, "error", err)
			continue
		}
		for _, result := range results {
			if result.Status == "skipped" {
				continue
			}

			source := "server"
			if result.SentinelID != nil {
				if name, ok := sentinelNames[*result.SentinelID]; ok {
					source = name
				} else {
					source = fmt.Sprintf("sentinel-%d", *result.SentinelID)
				}
			}

			var val float64
			switch result.Status {
			case "up":
				val = 1.0
			case "degraded":
				val = 0.5
			default:
				val = 0.0
			}
			m.ActiveCheckStatus.WithLabelValues(hostname, serviceName, check.PluginType, check.Target, source).Set(val)
			if result.LatencyMs != nil {
				m.ActiveCheckPluginLatency.WithLabelValues(hostname, serviceName, check.PluginType, check.Target, source).Set(float64(*result.LatencyMs))
			}
			m.ActiveCheckLastRun.WithLabelValues(hostname, serviceName, check.PluginType, check.Target, source).Set(float64(result.Timestamp.Unix()))
		}
	}
}

func (m *Metrics) loadTopology() (map[int64]string, map[int64]store.ServiceDefinition, map[int64]string, error) {
	hosts, err := m.store.ListHosts("", "", "")
	if err != nil {
		return nil, nil, nil, err
	}
	services, err := m.store.ListServiceDefinitions("", nil)
	if err != nil {
		return nil, nil, nil, err
	}
	groups, err := m.store.ListServiceGroups()
	if err != nil {
		return nil, nil, nil, err
	}

	hostNames := make(map[int64]string, len(hosts))
	for _, host := range hosts {
		hostNames[host.ID] = host.Hostname
	}

	serviceMap := make(map[int64]store.ServiceDefinition, len(services))
	for _, svc := range services {
		serviceMap[svc.ID] = svc
	}

	groupNames := make(map[int64]string, len(groups))
	for _, group := range groups {
		groupNames[group.ID] = group.Name
	}

	serviceGroupNames := make(map[int64]string, len(services))
	for _, svc := range services {
		groupName := "ungrouped"
		if svc.GroupID != nil {
			if name, ok := groupNames[*svc.GroupID]; ok && name != "" {
				groupName = name
			}
		}
		serviceGroupNames[svc.ID] = groupName
	}

	return hostNames, serviceMap, serviceGroupNames, nil
}

func mustLatestChecks(st store.Store) []store.CheckLatest {
	checks, err := st.GetAllCheckLatest()
	if err != nil {
		slog.Error("metrics: failed to list latest checks", "error", err)
		return nil
	}
	return checks
}
