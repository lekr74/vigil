package notifications

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/store"
)

const exchangeMonitorConfigKey = "exchange_monitor_config"
const exchangeMonitorStateKey = "exchange_monitor_state_v1"
const exchangeMaxPendingPerResource = 32

// ExchangeMonitorConfig selects the dedicated channel and explicitly allowed
// metric hosts. Active Exchange checks are selected independently by plugin.
type ExchangeMonitorConfig struct {
	Enabled           bool     `json:"enabled"`
	ChannelID         int64    `json:"channel_id"`
	MetricHosts       []string `json:"metric_hosts"`
	MetricNames       []string `json:"metric_names,omitempty"`
	StaleAfterSeconds int      `json:"stale_after_seconds"`
	// Nil preserves OWA monitoring; false allows a dedicated peer-only rollout.
	MonitorOWA *bool `json:"monitor_owa,omitempty"`
	// Autodiscover is independent from the legacy OWA switch; nil enables it.
	MonitorAutodiscover *bool `json:"monitor_autodiscover,omitempty"`
	// Nil uses the built-in schedules, filtered by MetricNames. An explicit
	// empty array disables collector monitoring while retaining metric alerts.
	Collectors []ExchangeCollectorConfig `json:"collectors"`
	// Zero selects three failed observations / two successful observations.
	// These settings affect peer reachability only, not DB/disk or collection errors.
	PeerFailureConfirmations  int `json:"peer_failure_confirmations,omitempty"`
	PeerRecoveryConfirmations int `json:"peer_recovery_confirmations,omitempty"`
	// Collection errors use their own confirmation policy; silence keeps its timeout.
	CollectorFailureConfirmations  int `json:"collector_failure_confirmations,omitempty"`
	CollectorRecoveryConfirmations int `json:"collector_recovery_confirmations,omitempty"`
}

// ExchangeCollectorConfig ties a heartbeat metric and related resource metrics
// to the actual collector schedule. MetricNames controls freshness, not which
// resources are selected for alerts (ExchangeMonitorConfig.MetricNames does).
type ExchangeCollectorConfig struct {
	Name              string   `json:"name"`
	MetricName        string   `json:"metric_name"`
	StaleAfterSeconds int      `json:"stale_after_seconds"`
	MetricNames       []string `json:"metric_names,omitempty"`
}

func exchangeDefaultCollectors() []ExchangeCollectorConfig {
	return []ExchangeCollectorConfig{
		{Name: "health", MetricName: "exchange_health", StaleAfterSeconds: 1800, MetricNames: []string{"dag_healthy", "dag_copy_queue_length", "dag_replay_queue_length", "disk_free_percent", "cert_days_remaining"}},
		{Name: "queues", MetricName: "mail_queue_total", StaleAfterSeconds: 1200, MetricNames: []string{"mail_queue_messages", "mail_queue_problem_count"}},
		{Name: "mailboxes", MetricName: "mailbox_size_bytes", StaleAfterSeconds: 43200, MetricNames: []string{"mailbox_usage_percent"}},
	}
}

func (c ExchangeCollectorConfig) associatedMetrics() []string {
	names := c.MetricNames
	if names == nil {
		for _, builtin := range exchangeDefaultCollectors() {
			if builtin.Name == c.Name {
				names = builtin.MetricNames
				break
			}
		}
	}
	return append(append([]string{}, names...), c.MetricName)
}

func (c ExchangeMonitorConfig) effectiveCollectors() []ExchangeCollectorConfig {
	if c.Collectors != nil {
		return c.Collectors
	}
	defaults := exchangeDefaultCollectors()
	if len(c.MetricNames) == 0 {
		return defaults
	}
	selected := map[string]bool{}
	for _, name := range c.MetricNames {
		selected[name] = true
	}
	var result []ExchangeCollectorConfig
	for _, collector := range defaults {
		for _, name := range collector.associatedMetrics() {
			if selected[name] {
				result = append(result, collector)
				break
			}
		}
	}
	return result
}

// Validate accepts an empty metric host list for deployments monitoring only
// active OWA checks. Zero stale_after_seconds selects the 15-minute default.
func (c ExchangeMonitorConfig) Validate() error {
	if c.CollectorFailureConfirmations < 0 || c.CollectorFailureConfirmations > 10 || c.CollectorRecoveryConfirmations < 0 || c.CollectorRecoveryConfirmations > 10 {
		return fmt.Errorf("collector confirmations must be zero (default) or between 1 and 10")
	}
	if c.PeerFailureConfirmations < 0 || c.PeerFailureConfirmations > 10 || c.PeerRecoveryConfirmations < 0 || c.PeerRecoveryConfirmations > 10 {
		return fmt.Errorf("peer confirmations must be zero (default) or between 1 and 10")
	}
	if c.Enabled && c.ChannelID <= 0 {
		return fmt.Errorf("channel_id must be positive when enabled")
	}
	if c.StaleAfterSeconds != 0 && (c.StaleAfterSeconds < 60 || c.StaleAfterSeconds > 86400) {
		return fmt.Errorf("stale_after_seconds must be zero or between 60 and 86400")
	}
	for _, host := range c.MetricHosts {
		if strings.TrimSpace(host) == "" {
			return fmt.Errorf("metric_hosts cannot contain an empty identifier")
		}
	}
	for _, name := range c.MetricNames {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("metric_names cannot contain an empty metric name")
		}
	}
	names := map[string]bool{}
	metrics := map[string]bool{}
	for _, collector := range c.Collectors {
		if strings.TrimSpace(collector.Name) == "" || strings.Contains(collector.Name, ":") || strings.TrimSpace(collector.MetricName) == "" {
			return fmt.Errorf("collectors require a name without colon and a metric_name")
		}
		if names[collector.Name] {
			return fmt.Errorf("duplicate collector name %q", collector.Name)
		}
		names[collector.Name] = true
		if collector.StaleAfterSeconds < 60 || collector.StaleAfterSeconds > 604800 {
			return fmt.Errorf("collector stale_after_seconds must be between 60 and 604800")
		}
		local := map[string]bool{}
		for _, name := range collector.associatedMetrics() {
			if strings.TrimSpace(name) == "" {
				return fmt.Errorf("collector metric_names cannot contain an empty name")
			}
			if local[name] {
				continue
			}
			local[name] = true
			if metrics[name] {
				return fmt.Errorf("metric %q belongs to multiple collectors", name)
			}
			metrics[name] = true
		}
	}
	return nil
}

type exchangeObservation struct {
	Scope                     string                 `json:"scope"`
	Label                     string                 `json:"label"`
	Status                    string                 `json:"status"`
	Detail                    string                 `json:"detail,omitempty"`
	LastSeen                  time.Time              `json:"last_seen"`
	Notified                  string                 `json:"notified,omitempty"`
	MetricName                string                 `json:"metric_name,omitempty"`
	Pending                   []exchangePendingEvent `json:"pending,omitempty"`
	Overflow                  int                    `json:"overflow,omitempty"`
	Context                   *exchangeEventContext  `json:"context,omitempty"`
	CheckCandidate            *exchangePeerCandidate `json:"check_candidate,omitempty"`
	PeerCandidate             *exchangePeerCandidate `json:"peer_candidate,omitempty"`
	PeerCollectorErrorOpen    bool                   `json:"peer_collector_error_open,omitempty"`
	CollectorCandidate        *exchangePeerCandidate `json:"collector_candidate,omitempty"`
	DerivedCollectorErrorOpen bool                   `json:"derived_collector_error_open,omitempty"`
}

type exchangePendingEvent struct {
	Status     string                `json:"status"`
	Label      string                `json:"label"`
	Detail     string                `json:"detail,omitempty"`
	LastSeen   time.Time             `json:"last_seen"`
	ObservedAt time.Time             `json:"observed_at"`
	Context    *exchangeEventContext `json:"context,omitempty"`
}

// ExchangeMonitor persists observations separately from successfully delivered
// statuses. A restart or failed delivery therefore cannot acknowledge an alert.
type ExchangeMonitor struct {
	store         store.Store
	encryptionKey string
	sender        Sender
	now           func() time.Time
	mu            sync.Mutex
}

func NewExchangeMonitor(st store.Store, encryptionKey string) *ExchangeMonitor {
	return &ExchangeMonitor{store: st, encryptionKey: encryptionKey, sender: &exchangeSender{}, now: time.Now}
}

// Start runs until cancellation. The caller normally starts it in a goroutine.
func (m *ExchangeMonitor) Start(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := m.scan(); err != nil {
			slog.Error("exchange monitor: scan failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m *ExchangeMonitor) scan() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, err := m.store.GetSetting(exchangeMonitorConfigKey)
	if err != nil {
		return err
	}
	if raw == "" {
		return nil
	}
	raw, err = crypto.DecryptIfNeeded(raw, m.encryptionKey)
	if err != nil {
		return fmt.Errorf("decrypt exchange config: %w", err)
	}
	var cfg ExchangeMonitorConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return fmt.Errorf("decode exchange config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid exchange config: %w", err)
	}
	if !cfg.Enabled {
		return nil
	}
	if cfg.ChannelID <= 0 {
		return fmt.Errorf("exchange channel_id is required")
	}
	channel, err := m.store.GetNotificationChannel(cfg.ChannelID)
	if err != nil {
		return err
	}
	if channel == nil {
		return fmt.Errorf("exchange channel does not exist")
	}
	if !channel.Enabled {
		return nil
	}
	url, err := crypto.DecryptIfNeeded(channel.URL, m.encryptionKey)
	if err != nil {
		return fmt.Errorf("decrypt exchange channel: %w", err)
	}
	if strings.TrimSpace(url) == "" {
		return fmt.Errorf("exchange channel URL is empty")
	}
	if cfg.StaleAfterSeconds <= 0 {
		cfg.StaleAfterSeconds = 900
	}
	staleAfter := time.Duration(cfg.StaleAfterSeconds) * time.Second
	selectedMetrics := map[string]bool{}
	for _, name := range cfg.MetricNames {
		selectedMetrics[name] = true
	}
	collectors := cfg.effectiveCollectors()
	metricFreshness := map[string]time.Duration{}
	for _, collector := range collectors {
		for _, name := range collector.associatedMetrics() {
			metricFreshness[name] = time.Duration(collector.StaleAfterSeconds) * time.Second
		}
	}
	now := m.now().UTC()
	state := map[string]*exchangeObservation{}
	raw, err = m.store.GetSetting(exchangeMonitorStateKey)
	if err != nil {
		return err
	}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &state); err != nil {
			return fmt.Errorf("decode exchange state: %w", err)
		}
	}
	if state == nil {
		state = map[string]*exchangeObservation{}
	}
	for _, entry := range state {
		if entry != nil && entry.MetricName == "exchange_peer_collector_health" && entry.Notified == "critical" && !completePeerSummary(entry) {
			entry.PeerCollectorErrorOpen = true
		}
	}
	// Only active scopes are evaluated. Removing a host or disabling a check
	// silences it without fabricating a recovery or discarding its history.
	scopes := map[string]time.Duration{}
	activeMetrics := map[string]bool{}
	activeCollectors := map[string]bool{}
	observe := func(key, scope, label, status, detail string, at time.Time) {
		e := state[key]
		if e == nil {
			e = &exchangeObservation{Scope: scope}
			state[key] = e
		}
		// Old results cannot overwrite a newer observation, including after purge.
		if !at.Before(e.LastSeen) {
			e.Label, e.Status, e.Detail, e.LastSeen = label, status, detail, at
		}
	}
	for _, identifier := range cfg.MetricHosts {
		configScope := "configured-host:" + identifier
		scopes[configScope] = staleAfter
		host, err := m.store.FindHostByIdentifier(identifier)
		if err != nil {
			return fmt.Errorf("resolve exchange host %q: %w", identifier, err)
		}
		if host == nil {
			observe(configScope, configScope, "Configuration Exchange / "+identifier, "critical", "Hôte configuré introuvable : vérifier son nom ou sa suppression dans Vigil.", now)
			continue
		}
		if state[configScope] != nil {
			observe(configScope, configScope, "Configuration Exchange / "+identifier, "ok", "Hôte configuré retrouvé dans Vigil.", now)
		}
		scope := fmt.Sprintf("host:%d", host.ID)
		scopes[scope] = staleAfter
		metrics, err := m.store.GetHostMetrics(host.ID)
		if err != nil {
			return fmt.Errorf("read exchange metrics: %w", err)
		}
		for _, collector := range collectors {
			key := scope + ":collector:" + collector.Name
			activeCollectors[key] = true
			scopes[key] = time.Duration(collector.StaleAfterSeconds) * time.Second
			if state[key] == nil {
				observe(key, key, host.Hostname+" / collecte "+collector.Name, "ok", "", time.Time{})
			}
			// Migrate the initial monitor's host-wide collector scope in place.
			state[key].Scope = key
			state[key].Context = &exchangeEventContext{Host: host.Hostname, Collector: collector.Name}
		}
		for _, metric := range metrics {
			for _, collector := range collectors {
				if metric.MetricName == collector.MetricName {
					key := scope + ":collector:" + collector.Name
					observe(key, key, host.Hostname+" / collecte "+collector.Name, "ok", "", metric.UpdatedAt)
				}
			}
			key := fmt.Sprintf("%s:metric:%d", scope, metric.ID)
			if len(selectedMetrics) > 0 && !selectedMetrics[metric.MetricName] {
				continue
			}
			status := exchangeMetricStatus(metric.Status)
			// An old inventory row may describe a removed mailbox/certificate.
			// Collector silence is actionable; row disappearance is not recovery.
			freshFor := staleAfter
			if duration, ok := metricFreshness[metric.MetricName]; ok {
				freshFor = duration
			}
			if metric.UpdatedAt.IsZero() || now.Sub(metric.UpdatedAt) > freshFor || status == "unknown" {
				continue
			}
			activeMetrics[key] = true
			// Healthy mailbox inventories can be large. Track their collector,
			// and retain individual resources once they require attention.
			if status == "ok" && state[key] == nil {
				continue
			}
			labels, _ := json.Marshal(metric.Labels)
			label := fmt.Sprintf("%s / %s #%d %s", host.Hostname, metric.MetricName, metric.ID, labels)
			detail := fmt.Sprintf("Valeur : %g %s", metric.MetricValue, metric.Unit)
			if explanation := exchangeMetricMessage(metric.Message); explanation != "" {
				detail += " — " + explanation
			}
			observe(key, scope, label, status, detail, metric.UpdatedAt)
			state[key].MetricName = metric.MetricName
			if !metric.UpdatedAt.Before(state[key].LastSeen) {
				state[key].Context = &exchangeEventContext{Host: host.Hostname, Metric: metric.MetricName, Labels: metric.Labels, Value: metric.MetricValue, Unit: metric.Unit, Message: exchangeMetricMessage(metric.Message)}
			}
		}
	}
	var checks []store.ActiveCheck
	autodiscoverChecks := map[string]store.ActiveCheck{}
	if cfg.MonitorOWA == nil || *cfg.MonitorOWA || cfg.MonitorAutodiscover == nil || *cfg.MonitorAutodiscover {
		checks, err = m.store.ListActiveChecks()
		if err != nil {
			return err
		}
	}
	for _, check := range checks {
		kind := exchangeCheckKind(check.PluginType)
		if !check.Enabled || kind == "" || (kind == "OWA" && cfg.MonitorOWA != nil && !*cfg.MonitorOWA) || (kind == "Autodiscover" && cfg.MonitorAutodiscover != nil && !*cfg.MonitorAutodiscover) {
			continue
		}
		scope := fmt.Sprintf("check:%d", check.ID)
		if kind == "Autodiscover" {
			autodiscoverChecks[scope] = check
		}
		limit := staleAfter
		if interval := 3 * time.Duration(check.CheckInterval) * time.Second; interval > limit {
			limit = interval
		}
		scopes[scope] = limit
		results, err := m.store.GetLastActiveCheckResultPerSource(check.ID)
		if err != nil {
			return fmt.Errorf("read exchange check #%d: %w", check.ID, err)
		}
		label := fmt.Sprintf("%s %s / %s #%d", kind, check.Target, check.PluginType, check.ID)
		collectorKey := scope + ":collector"
		if state[collectorKey] == nil {
			observe(collectorKey, scope, label+" / collecte", "ok", "", time.Time{})
		}
		for _, result := range results {
			observe(collectorKey, scope, label+" / collecte", "ok", "", result.Timestamp)
			source := "serveur"
			if result.SentinelID != nil {
				source = fmt.Sprintf("sentinelle #%d", *result.SentinelID)
			}
			status := "unknown"
			switch result.Status {
			case "up":
				status = "ok"
			case "down":
				status = "critical"
			case "degraded":
				status = "warning"
			}
			sourceKey := scope + ":source:" + source
			observe(sourceKey, scope, label+" / "+source, status, "", result.Timestamp)
			if kind == "Autodiscover" && !result.Timestamp.Before(state[sourceKey].LastSeen) {
				state[sourceKey].Context = autodiscoverResultContext(result.Details)
			}
		}
	}
	peerReady := confirmExchangePeers(state, activeMetrics, metricFreshness, staleAfter, cfg, now)
	collectorReady := confirmExchangeCollectors(state, activeMetrics, metricFreshness, staleAfter, cfg, now)
	var changed []string
	for key, entry := range state {
		if entry == nil {
			return fmt.Errorf("invalid null exchange state entry")
		}
		limit, active := scopes[entry.Scope]
		if !active {
			continue
		}
		if strings.Contains(key, ":collector:") && !activeCollectors[key] {
			continue
		}
		isMetric := strings.Contains(key, ":metric:")
		if isMetric && len(selectedMetrics) > 0 && !selectedMetrics[entry.MetricName] {
			continue
		}
		if !isMetric && (entry.LastSeen.IsZero() || now.Sub(entry.LastSeen) > limit) {
			entry.Status = "stale"
		}
		previous := entry.Notified
		if len(entry.Pending) > 0 {
			previous = entry.Pending[len(entry.Pending)-1].Status
		}
		// Pending events are historical evidence. Retain and deliver them even
		// if a metric disappears or recovers while SMTP is unavailable.
		checkReady := true
		if check, autodiscover := autodiscoverChecks[entry.Scope]; autodiscover && strings.Contains(key, ":source:") {
			checkReady = confirmAutodiscoverObservation(entry, check.NotifyDownThreshold, check.NotifyUpThreshold, limit, now)
		}
		confirmed, filtered := peerReady[key]
		collectorConfirmed, collectorFiltered := collectorReady[key]
		if checkReady && (!filtered || confirmed) && (!collectorFiltered || collectorConfirmed) && (!isMetric || activeMetrics[key]) && entry.Status != previous && !(entry.Status == "ok" && previous == "") {
			event := exchangePendingEvent{Status: entry.Status, Label: entry.Label, Detail: entry.Detail, LastSeen: entry.LastSeen, ObservedAt: now, Context: entry.Context}
			if entry.MetricName == "exchange_peer_collector_health" && entry.Status == "ok" {
				entry.PeerCollectorErrorOpen = false
			}
			if len(entry.Pending) < exchangeMaxPendingPerResource {
				entry.Pending = append(entry.Pending, event)
			} else {
				// Preserve the initial incident and the latest state, explicitly
				// counting intermediate transitions condensed during long outages.
				entry.Pending[len(entry.Pending)-1] = event
				entry.Overflow++
			}
		}
		if len(entry.Pending) > 0 {
			changed = append(changed, key)
		}
	}
	// Save arrivals even when sending fails, so retention cannot erase evidence
	// that a collector or individual source has stopped reporting.
	if err := m.saveState(state); err != nil {
		return err
	}
	if len(changed) == 0 {
		return nil
	}
	sort.Strings(changed)
	message := formatExchangeNotification(state, changed, now)
	for _, err := range m.sender.Send([]string{url}, message) {
		if err != nil {
			return fmt.Errorf("exchange notification delivery failed: %w", err)
		}
	}
	for _, key := range changed {
		e := state[key]
		e.Notified = e.Pending[len(e.Pending)-1].Status
		e.Pending = nil
		e.Overflow = 0
	}
	return m.saveState(state)
}

func exchangeMetricMessage(message string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, message)
	runes := []rune(strings.Join(strings.Fields(clean), " "))
	if len(runes) > 500 {
		return string(runes[:499]) + "…"
	}
	return string(runes)
}

func (m *ExchangeMonitor) saveState(state map[string]*exchangeObservation) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return m.store.SetSetting(exchangeMonitorStateKey, string(data))
}

func exchangeMetricStatus(status string) string {
	switch strings.ToLower(status) {
	case "ok", "up":
		return "ok"
	case "warning":
		return "warning"
	case "critical":
		return "critical"
	default:
		return "unknown"
	}
}

// Only these authenticated Exchange checks belong to the dedicated monitor.
func exchangeCheckKind(plugin string) string {
	switch plugin {
	case "exchange", "exchange4", "exchange6":
		return "OWA"
	case "autodiscover", "autodiscover4", "autodiscover6":
		return "Autodiscover"
	default:
		return ""
	}
}
