package notifications

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/store"
)

type exchangeTestSender struct {
	messages []string
	urls     []string
	fail     bool
}

func (s *exchangeTestSender) Send(urls []string, message string) []error {
	s.messages = append(s.messages, message)
	s.urls = urls
	if s.fail {
		return []error{errors.New("SMTP unavailable")}
	}
	return nil
}

type exchangeFixture struct {
	t      *testing.T
	db     *sql.DB
	st     *store.SQLiteStore
	m      *ExchangeMonitor
	sender *exchangeTestSender
	host   store.Host
	now    time.Time
}

func newExchangeFixture(t *testing.T) *exchangeFixture {
	t.Helper()
	database := db.OpenMemoryForTest(t)
	f := &exchangeFixture{t: t, db: database, st: store.NewSQLite(database), now: time.Now().UTC().Truncate(time.Second), sender: &exchangeTestSender{}}
	f.host = store.Host{Hostname: "exchange.test"}
	f.must(f.st.CreateHost(&f.host))
	channel := store.NotificationChannel{Name: "Exchange only", Type: "smtp", URL: "smtp://relay.test:26/?from=vigil@example.test&to=operator@example.test", Enabled: true, Username: "admin"}
	f.must(f.st.CreateNotificationChannel(&channel))
	cfg, err := json.Marshal(ExchangeMonitorConfig{Enabled: true, ChannelID: channel.ID, MetricHosts: []string{f.host.Hostname}, PeerFailureConfirmations: 1, PeerRecoveryConfirmations: 1, CollectorFailureConfirmations: 1, CollectorRecoveryConfirmations: 1})
	f.must(err)
	f.must(f.st.SetSetting(exchangeMonitorConfigKey, string(cfg)))
	f.restart()
	for _, name := range []string{"exchange_health", "mail_queue_total", "mailbox_size_bytes"} {
		f.metric(name, "ok", nil)
	}
	return f
}

func (f *exchangeFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}
func (f *exchangeFixture) scan() { f.t.Helper(); f.must(f.m.scan()) }
func (f *exchangeFixture) restart() {
	f.m = NewExchangeMonitor(f.st, "")
	f.m.sender = f.sender
	f.m.now = func() time.Time { return f.now }
}
func (f *exchangeFixture) metric(name, status string, labels map[string]string) {
	f.t.Helper()
	f.must(f.st.UpsertHostMetric(f.host.ID, &store.HostMetric{MetricName: name, Status: status, Labels: labels, MetricValue: 12, Unit: "count"}))
	_, err := f.db.Exec("UPDATE host_metrics SET updated_at = ? WHERE host_id = ? AND metric_name = ?", f.now, f.host.ID, name)
	f.must(err)
}
func (f *exchangeFixture) check(plugin string, interval int) store.ActiveCheck {
	c := store.ActiveCheck{HostID: f.host.ID, PluginType: plugin, Target: "owa.test", Config: json.RawMessage(`{}`), CheckInterval: interval, Enabled: true}
	f.must(f.st.CreateActiveCheck(&c))
	return c
}
func (f *exchangeFixture) result(check store.ActiveCheck, source *int64, status string) {
	r := store.ActiveCheckResult{CheckID: check.ID, SentinelID: source, Status: status, Message: "secret response body must not be emailed"}
	f.must(f.st.InsertActiveCheckResult(&r))
	_, err := f.db.Exec("UPDATE active_check_results SET timestamp = ? WHERE id = ?", f.now, r.ID)
	f.must(err)
}
func (f *exchangeFixture) last() string {
	message := f.sender.messages[len(f.sender.messages)-1]
	if strings.HasPrefix(message, "Sujet : ") {
		_, body, _ := strings.Cut(message, "\n\n")
		return body
	}
	return message
}

func TestExchangeMonitorPeerOnlyRollout(t *testing.T) {
	f := newExchangeFixture(t)
	owa := f.check("exchange4", 300)
	f.result(owa, nil, "down")
	f.configure(func(cfg *ExchangeMonitorConfig) {
		includeOWA := false
		cfg.MonitorOWA = &includeOWA
		cfg.MetricNames = []string{"exchange_peer_collector_health", "exchange_peer_reachable"}
		cfg.Collectors = []ExchangeCollectorConfig{{Name: "peers", MetricName: "exchange_peer_collector_health", StaleAfterSeconds: 180, MetricNames: []string{"exchange_peer_reachable"}}}
	})
	f.metric("exchange_peer_collector_health", "ok", nil)
	f.metric("exchange_peer_reachable", "critical", map[string]string{"peer": "ex4.example.test"})
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "ex4.example.test") || strings.Contains(f.last(), "OWA") {
		t.Fatalf("peer-only rollout included unrelated checks: %v", f.sender.messages)
	}
}

func TestExchangeMonitorFirstFailureRecoveryAndRestart(t *testing.T) {
	f := newExchangeFixture(t)
	f.metric("database_mounted", "critical", map[string]string{"database": "DB01"})
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "ALERTE") || !strings.Contains(f.last(), "DB01") {
		t.Fatalf("missing initial critical: %v", f.sender.messages)
	}
	f.scan()
	f.restart()
	f.scan()
	if len(f.sender.messages) != 1 {
		t.Fatal("duplicate unchanged/restart alert")
	}
	f.now = f.now.Add(time.Second)
	f.metric("database_mounted", "ok", map[string]string{"database": "DB01"})
	f.scan()
	if len(f.sender.messages) != 2 || !strings.Contains(f.last(), "RÉTABLI") {
		t.Fatal("missing explicit recovery")
	}
	f.scan()
	if len(f.sender.messages) != 2 {
		t.Fatal("duplicate recovery")
	}
}

func TestExchangeMonitorRetriesFailedSMTPAfterRestart(t *testing.T) {
	f := newExchangeFixture(t)
	f.metric("database_mounted", "critical", nil)
	f.sender.fail = true
	if err := f.m.scan(); err == nil {
		t.Fatal("expected SMTP failure")
	}
	f.restart()
	f.sender.fail = false
	f.scan()
	f.scan()
	if len(f.sender.messages) != 2 {
		t.Fatalf("want failed attempt + retry, got %d", len(f.sender.messages))
	}
}

func TestExchangeMonitorPurgeKeepsCollectorsStaleWithoutMailboxNoise(t *testing.T) {
	f := newExchangeFixture(t)
	f.metric("mailbox_usage_percent", "critical", map[string]string{"user": "retired@example.test"})
	f.scan()
	f.now = f.now.Add(25 * time.Hour)
	_, err := f.db.Exec("DELETE FROM host_metrics")
	f.must(err)
	f.scan()
	if len(f.sender.messages) != 2 || strings.Count(f.last(), "COLLECTE ANCIENNE") != 3 {
		t.Fatalf("expected three collector changes: %s", f.last())
	}
	if strings.Contains(f.last(), "retired") || strings.Contains(f.last(), "RÉTABLI") {
		t.Fatal("invented mailbox transition")
	}
	f.restart()
	f.scan()
	if len(f.sender.messages) != 2 {
		t.Fatal("purged collectors forgotten on restart")
	}
	f.metric("exchange_health", "ok", nil)
	f.scan()
	if strings.Count(f.last(), "RÉTABLI") != 1 || !strings.Contains(f.last(), "health") {
		t.Fatal("expected health-only recovery")
	}
}

func TestExchangeMonitorIgnoresOldInitialResourcesAndOtherHosts(t *testing.T) {
	f := newExchangeFixture(t)
	f.metric("certificate_days_remaining", "critical", nil)
	_, err := f.db.Exec("UPDATE host_metrics SET updated_at = ? WHERE metric_name = ?", f.now.Add(-25*time.Hour), "certificate_days_remaining")
	f.must(err)
	other := store.Host{Hostname: "proxy.test"}
	f.must(f.st.CreateHost(&other))
	f.must(f.st.UpsertHostMetric(other.ID, &store.HostMetric{MetricName: "exchange_health", Status: "critical"}))
	proxy := f.check("socks5", 60)
	f.result(proxy, nil, "down")
	f.scan()
	if len(f.sender.messages) != 0 {
		t.Fatalf("unexpected irrelevant alert: %v", f.sender.messages)
	}
}

func TestExchangeMonitorOWASourcesIndependentAndRespectInterval(t *testing.T) {
	f := newExchangeFixture(t)
	check := f.check("exchange4", 600)
	sentinel := store.Sentinel{Name: "fenrir", Enabled: true}
	f.must(f.st.CreateSentinel(&sentinel))
	f.result(check, nil, "down")
	f.result(check, &sentinel.ID, "up")
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "serveur") || strings.Contains(f.last(), "secret response") {
		t.Fatalf("bad source alert: %s", f.last())
	}
	f.now = f.now.Add(time.Second)
	f.result(check, &sentinel.ID, "up")
	f.scan()
	if len(f.sender.messages) != 1 {
		t.Fatal("other source falsely recovered server")
	}
	f.now = f.now.Add(16 * time.Minute)
	for _, name := range []string{"exchange_health", "mail_queue_total", "mailbox_size_bytes"} {
		f.metric(name, "ok", nil)
	}
	f.scan()
	if len(f.sender.messages) != 1 {
		t.Fatal("ignored long check interval")
	}
	f.now = f.now.Add(15 * time.Minute)
	f.result(check, &sentinel.ID, "up")
	for _, name := range []string{"exchange_health", "mail_queue_total", "mailbox_size_bytes"} {
		f.metric(name, "ok", nil)
	}
	f.scan()
	if len(f.sender.messages) != 2 || !strings.Contains(f.last(), "COLLECTE ANCIENNE") || strings.Contains(f.last(), "sentinelle") {
		t.Fatalf("wrong stale source: %s", f.last())
	}
	f.now = f.now.Add(time.Second)
	f.result(check, nil, "up")
	f.scan()
	if len(f.sender.messages) != 3 || !strings.Contains(f.last(), "RÉTABLI") || !strings.Contains(f.last(), "serveur") {
		t.Fatal("missing server recovery")
	}
}

func TestExchangeMonitorResourceIDsDoNotCollide(t *testing.T) {
	f := newExchangeFixture(t)
	f.metric("mailbox_usage_percent", "warning", map[string]string{"user": "a@example.test"})
	f.metric("mailbox_usage_percent", "warning", map[string]string{"user": "b@example.test"})
	f.scan()
	if strings.Count(f.last(), "[ATTENTION]") != 2 || len(f.sender.messages) != 1 {
		t.Fatalf("resources not aggregated independently: %s", f.last())
	}
	f.now = f.now.Add(time.Second)
	f.metric("mailbox_usage_percent", "ok", map[string]string{"user": "a@example.test"})
	f.scan()
	if strings.Count(f.last(), "RÉTABLI") != 1 || strings.Contains(f.last(), "b@example.test") {
		t.Fatal("resources recovered together")
	}
}

func TestExchangeMonitorDecryptsConfigAndDedicatedChannel(t *testing.T) {
	f := newExchangeFixture(t)
	key := strings.Repeat("ab", 32)
	raw, err := f.st.GetSetting(exchangeMonitorConfigKey)
	f.must(err)
	encrypted, err := crypto.Encrypt(raw, key)
	f.must(err)
	f.must(f.st.SetSetting(exchangeMonitorConfigKey, encrypted))
	channels, err := f.st.ListNotificationChannels("admin")
	f.must(err)
	want := channels[0].URL
	channels[0].URL, err = crypto.Encrypt(want, key)
	f.must(err)
	f.must(f.st.UpdateNotificationChannel(&channels[0]))
	f.metric("database_mounted", "critical", nil)
	if err := f.m.scan(); err == nil {
		t.Fatal("encrypted config accepted without key")
	}
	f.m.encryptionKey = key
	f.scan()
	if fmt.Sprint(f.sender.urls) != fmt.Sprint([]string{want}) {
		t.Fatal("did not decrypt dedicated URL")
	}
}

func TestExchangeMonitorConfigValidation(t *testing.T) {
	for _, cfg := range []ExchangeMonitorConfig{
		{Enabled: true}, {StaleAfterSeconds: -1}, {StaleAfterSeconds: 59}, {StaleAfterSeconds: 86401},
		{MetricHosts: []string{" "}}, {MetricNames: []string{""}},
	} {
		if cfg.Validate() == nil {
			t.Errorf("accepted invalid config %+v", cfg)
		}
	}
	if err := (ExchangeMonitorConfig{Enabled: true, ChannelID: 1}).Validate(); err != nil {
		t.Fatal("OWA-only config rejected", err)
	}
}

func TestExchangeMonitorMetricFilterAndMissingOWAResults(t *testing.T) {
	f := newExchangeFixture(t)
	raw, err := f.st.GetSetting(exchangeMonitorConfigKey)
	f.must(err)
	var cfg ExchangeMonitorConfig
	f.must(json.Unmarshal([]byte(raw), &cfg))
	cfg.MetricNames = []string{"dag_healthy"}
	encoded, err := json.Marshal(cfg)
	f.must(err)
	f.must(f.st.SetSetting(exchangeMonitorConfigKey, string(encoded)))
	f.metric("mailbox_usage_percent", "critical", nil)
	f.metric("dag_healthy", "critical", map[string]string{"database": "DAG01"})
	check := f.check("exchange6", 60)
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "dag_healthy") || strings.Contains(f.last(), "mailbox_usage") || !strings.Contains(f.last(), "Aucun résultat") {
		t.Fatalf("bad selected metrics or missing check result: %s", f.last())
	}
	f.result(check, nil, "up")
	f.scan()
	if len(f.sender.messages) != 2 || !strings.Contains(f.last(), "RÉTABLI") {
		t.Fatal("missing OWA collection recovery")
	}
}

func (f *exchangeFixture) configure(change func(*ExchangeMonitorConfig)) {
	f.t.Helper()
	raw, err := f.st.GetSetting(exchangeMonitorConfigKey)
	f.must(err)
	var cfg ExchangeMonitorConfig
	f.must(json.Unmarshal([]byte(raw), &cfg))
	change(&cfg)
	rawBytes, err := json.Marshal(cfg)
	f.must(err)
	f.must(f.st.SetSetting(exchangeMonitorConfigKey, string(rawBytes)))
}

func TestExchangeMonitorDefaultCollectorSchedules(t *testing.T) {
	f := newExchangeFixture(t)
	start := f.now
	f.scan()
	f.now = start.Add(16 * time.Minute)
	f.scan()
	if len(f.sender.messages) != 0 {
		t.Fatalf("premature collector alert: %v", f.sender.messages)
	}
	f.now = start.Add(21 * time.Minute)
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "queues") || strings.Contains(f.last(), "health") || strings.Contains(f.last(), "mailboxes") {
		t.Fatalf("expected queues only at21min: %s", f.last())
	}
	f.now = start.Add(31 * time.Minute)
	f.scan()
	if len(f.sender.messages) != 2 || !strings.Contains(f.last(), "health") || strings.Contains(f.last(), "mailboxes") {
		t.Fatalf("expected health only at31min: %s", f.last())
	}
	f.now = start.Add(11 * time.Hour)
	f.scan()
	if len(f.sender.messages) != 2 {
		t.Fatal("mailboxes stale before12h")
	}
	f.now = start.Add(12*time.Hour + time.Second)
	f.scan()
	if len(f.sender.messages) != 3 || !strings.Contains(f.last(), "mailboxes") {
		t.Fatal("mailboxes not stale after12h")
	}
}

func TestExchangeMonitorMetricFreshnessFollowsCollectorSchedule(t *testing.T) {
	f := newExchangeFixture(t)
	f.metric("dag_healthy", "critical", map[string]string{"database": "DB01"})
	f.metric("mailbox_usage_percent", "warning", map[string]string{"user": "mail@example.test"})
	_, err := f.db.Exec("UPDATE host_metrics SET updated_at = ? WHERE metric_name = 'dag_healthy'", f.now.Add(-25*time.Minute))
	f.must(err)
	_, err = f.db.Exec("UPDATE host_metrics SET updated_at = ? WHERE metric_name = 'mailbox_usage_percent'", f.now.Add(-7*time.Hour))
	f.must(err)
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "[ALERTE]") || !strings.Contains(f.last(), "[ATTENTION]") || strings.Contains(f.last(), "COLLECTE ANCIENNE") {
		t.Fatalf("collector-specific resource freshness ignored: %s", f.last())
	}
}

func TestExchangeMonitorExplicitUrgentCollectorAndResourceFreshness(t *testing.T) {
	f := newExchangeFixture(t)
	f.configure(func(c *ExchangeMonitorConfig) {
		c.MetricNames = []string{"exchange_dag_network_health", "exchange_dag_peer_replication_tcp"}
		c.Collectors = []ExchangeCollectorConfig{{Name: "dag_network", MetricName: "exchange_dag_network_health", StaleAfterSeconds: 180, MetricNames: []string{"exchange_dag_peer_replication_tcp"}}}
	})
	f.metric("exchange_dag_network_health", "ok", nil)
	f.metric("exchange_dag_peer_replication_tcp", "critical", map[string]string{"peer": "exchange2.test"})
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "ALERTE") {
		t.Fatal("missing first TCP failure")
	}
	f.now = f.now.Add(181 * time.Second)
	f.scan()
	if len(f.sender.messages) != 2 || strings.Count(f.last(), "COLLECTE ANCIENNE") != 1 || !strings.Contains(f.last(), "collecte dag_network") || strings.Contains(f.last(), "mailboxes") || strings.Contains(f.last(), "replication_tcp") {
		t.Fatalf("unexpected urgent collector transition: %s", f.last())
	}
	f.restart()
	f.scan()
	if len(f.sender.messages) != 2 {
		t.Fatal("duplicate afterrestart")
	}
	f.metric("exchange_dag_network_health", "ok", nil)
	f.metric("exchange_dag_peer_replication_tcp", "ok", map[string]string{"peer": "exchange2.test"})
	f.scan()
	if len(f.sender.messages) != 3 || strings.Count(f.last(), "RÉTABLI") != 2 {
		t.Fatalf("expected collector and TCP recovery: %s", f.last())
	}
}

func TestExchangeMonitorDAGFilterSilencesOtherCollectorsIncludingOldState(t *testing.T) {
	f := newExchangeFixture(t)
	f.scan()
	f.configure(func(c *ExchangeMonitorConfig) { c.MetricNames = []string{"dag_healthy"} })
	f.now = f.now.Add(25 * time.Hour)
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "health") || strings.Contains(f.last(), "mailboxes") || strings.Contains(f.last(), "queues") {
		t.Fatalf("DAG filter retained unrelated collector alerts: %v", f.sender.messages)
	}
	f.configure(func(c *ExchangeMonitorConfig) { c.Collectors = []ExchangeCollectorConfig{} })
	f.scan()
	if len(f.sender.messages) != 1 {
		t.Fatal("explicit empty collectors fabricated recovery")
	}
}

func TestExchangeMonitorCollectorConfigValidation(t *testing.T) {
	valid := ExchangeCollectorConfig{Name: "dag_network", MetricName: "exchange_dag_network_health", StaleAfterSeconds: 180}
	if err := (ExchangeMonitorConfig{Collectors: []ExchangeCollectorConfig{valid}}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, collector := range []ExchangeCollectorConfig{
		{Name: "", MetricName: "marker", StaleAfterSeconds: 180},
		{Name: "bad:name", MetricName: "marker", StaleAfterSeconds: 180},
		{Name: "dag", MetricName: "", StaleAfterSeconds: 180},
		{Name: "dag", MetricName: "marker", StaleAfterSeconds: 0},
		{Name: "dag", MetricName: "marker", StaleAfterSeconds: 604801},
		{Name: "dag", MetricName: "marker", StaleAfterSeconds: 180, MetricNames: []string{""}},
	} {
		if (ExchangeMonitorConfig{Collectors: []ExchangeCollectorConfig{collector}}).Validate() == nil {
			t.Errorf("accepted invalid collector %+v", collector)
		}
	}
	if (ExchangeMonitorConfig{Collectors: []ExchangeCollectorConfig{valid, valid}}).Validate() == nil {
		t.Fatal("accepted duplicate collector")
	}
	other := valid
	other.Name = "other"
	if (ExchangeMonitorConfig{Collectors: []ExchangeCollectorConfig{valid, other}}).Validate() == nil {
		t.Fatal("accepted ambiguous metric schedule")
	}
}

func TestExchangeMonitorSMTPOutagePreservesIncidentAndRecovery(t *testing.T) {
	f := newExchangeFixture(t)
	f.metric("dag_healthy", "critical", nil)
	f.sender.fail = true
	if err := f.m.scan(); err == nil {
		t.Fatal("expected SMTP failure")
	}
	f.now = f.now.Add(time.Second)
	f.metric("dag_healthy", "ok", nil)
	if err := f.m.scan(); err == nil {
		t.Fatal("expected retry despite resource recovery")
	}
	f.restart()
	f.sender.fail = false
	f.scan()
	if !strings.Contains(f.last(), "[ALERTE]") || !strings.Contains(f.last(), "[RÉTABLI]") {
		t.Fatalf("lost historical incident/recovery: %s", f.last())
	}
	if strings.Index(f.last(), "[ALERTE]") > strings.Index(f.last(), "[RÉTABLI]") {
		t.Fatal("reordered resource transitions")
	}
	count := len(f.sender.messages)
	f.scan()
	if len(f.sender.messages) != count {
		t.Fatal("resent acknowledged history")
	}
}

func TestExchangeMonitorSMTPOutagePreservesDisappearedResource(t *testing.T) {
	f := newExchangeFixture(t)
	f.metric("dag_healthy", "critical", nil)
	f.sender.fail = true
	if err := f.m.scan(); err == nil {
		t.Fatal("expected SMTP failure")
	}
	_, err := f.db.Exec("DELETE FROM host_metrics WHERE metric_name='dag_healthy'")
	f.must(err)
	f.restart()
	f.sender.fail = false
	f.scan()
	if !strings.Contains(f.last(), "[ALERTE]") || strings.Contains(f.last(), "RÉTABLI") {
		t.Fatalf("lost evidence or invented recovery after disappearance: %s", f.last())
	}
}

func TestExchangeMonitorPendingQueueBoundedAndSummarizesOverflow(t *testing.T) {
	f := newExchangeFixture(t)
	f.sender.fail = true
	for i := 0; i < exchangeMaxPendingPerResource+5; i++ {
		status := "critical"
		if i%2 == 1 {
			status = "ok"
		}
		f.now = f.now.Add(time.Second)
		f.metric("dag_healthy", status, nil)
		if err := f.m.scan(); err == nil {
			t.Fatal("expected SMTP failure")
		}
	}
	raw, err := f.st.GetSetting(exchangeMonitorStateKey)
	f.must(err)
	var state map[string]*exchangeObservation
	f.must(json.Unmarshal([]byte(raw), &state))
	var entry *exchangeObservation
	for _, candidate := range state {
		if candidate.MetricName == "dag_healthy" {
			entry = candidate
		}
	}
	if entry == nil || len(entry.Pending) != exchangeMaxPendingPerResource || entry.Overflow != 5 {
		t.Fatalf("unbounded or silently discarded queue: %+v", entry)
	}
	if err := f.m.scan(); err == nil {
		t.Fatal("expected SMTP failure")
	}
	raw, err = f.st.GetSetting(exchangeMonitorStateKey)
	f.must(err)
	f.must(json.Unmarshal([]byte(raw), &state))
	for _, candidate := range state {
		if candidate.MetricName == "dag_healthy" && candidate.Overflow != 5 {
			t.Fatal("unchanged state duplicated in queue")
		}
	}
	f.restart()
	f.sender.fail = false
	f.scan()
	if !strings.Contains(f.last(), "5 transitions intermédiaires condensées") {
		t.Fatal("overflow not disclosed")
	}
}

func TestExchangeMonitorMissingConfiguredHostDoesNotMuteOtherHosts(t *testing.T) {
	f := newExchangeFixture(t)
	missing := store.Host{Hostname: "renamed-exchange.test"}
	f.must(f.st.CreateHost(&missing))
	f.configure(func(c *ExchangeMonitorConfig) { c.MetricHosts = []string{missing.Hostname, f.host.Hostname} })
	missing.Hostname = "new-exchange.test"
	f.must(f.st.UpdateHost(&missing))
	f.metric("dag_healthy", "critical", nil)
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "Hôte configuré introuvable") || !strings.Contains(f.last(), "dag_healthy") {
		t.Fatalf("missing host muted independent critical: %v", f.sender.messages)
	}
	f.scan()
	if len(f.sender.messages) != 1 {
		t.Fatal("duplicate missing-host alert")
	}
	f.now = f.now.Add(time.Second)
	missing.Hostname = "renamed-exchange.test"
	f.must(f.st.UpdateHost(&missing))
	f.scan()
	if !strings.Contains(f.last(), "Hôte configuré retrouvé") || !strings.Contains(f.last(), "RÉTABLI") {
		t.Fatal("missing config recovery")
	}
}

func TestExchangeMonitorIncludesSanitizedMetricExplanationOnly(t *testing.T) {
	f := newExchangeFixture(t)
	f.must(f.st.UpsertHostMetric(f.host.ID, &store.HostMetric{MetricName: "dag_healthy", Status: "critical", Message: "Missing configured copy\r\nDB01\x00\t" + strings.Repeat("é", 600)}))
	check := f.check("exchange4", 60)
	f.result(check, nil, "down")
	f.scan()
	if !strings.Contains(f.last(), "Missing configured copy DB01") || strings.Contains(f.last(), "secret response") || strings.ContainsAny(f.last(), "\r\x00\t") {
		t.Fatalf("unsafe/missing metric explanation: %s", f.last())
	}
	if got := exchangeMetricMessage(strings.Repeat("é", 600)); len([]rune(got)) != 500 {
		t.Fatalf("message cap counted bytes or not enforced: %d", len([]rune(got)))
	}
}
