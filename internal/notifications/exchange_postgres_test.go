package notifications

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/store"
)

// This test owns a separate disposable database, never the database used by
// store integration tests (which truncate their tables).
func TestExchangeMonitorPostgresPersistence(t *testing.T) {
	portText := os.Getenv("VIGIL_EXCHANGE_TEST_POSTGRES_PORT")
	if portText == "" {
		t.Skip("set VIGIL_EXCHANGE_TEST_POSTGRES_PORT for disposable PostgreSQL integration")
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	hostname := os.Getenv("VIGIL_EXCHANGE_TEST_POSTGRES_HOST")
	if hostname == "" {
		hostname = "127.0.0.1"
	}
	st, err := store.OpenPostgres(store.PostgresOptions{Host: hostname, Port: port,
		Database: "vigil_exchange_test", Username: "vigil", Password: os.Getenv("VIGIL_POSTGRES_PASSWORD"), SSLMode: "disable", MaxOpenConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	host := store.Host{Hostname: "exchange-persistence.test"}
	if old, err := st.FindHostByIdentifier(host.Hostname); err != nil {
		t.Fatal(err)
	} else if old != nil {
		if err := st.DeleteHost(old.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CreateHost(&host); err != nil {
		t.Fatal(err)
	}
	defer st.DeleteHost(host.ID)
	channels, err := st.ListNotificationChannels("exchange-integration")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range channels {
		if err := st.DeleteNotificationChannel(c.ID, c.Username); err != nil {
			t.Fatal(err)
		}
	}
	channel := store.NotificationChannel{Name: "Exchange integration", Username: "exchange-integration", Enabled: true,
		URL: "smtp://relay.test:26/?from=vigil@example.test&to=operator@example.test"}
	if err := st.CreateNotificationChannel(&channel); err != nil {
		t.Fatal(err)
	}
	defer st.DeleteNotificationChannel(channel.ID, channel.Username)
	cfg, err := json.Marshal(ExchangeMonitorConfig{Enabled: true, ChannelID: channel.ID, MetricHosts: []string{host.Hostname},
		MetricNames: []string{"exchange_dag_network_health", "exchange_dag_copy_healthy"},
		Collectors: []ExchangeCollectorConfig{{Name: "dag_network", MetricName: "exchange_dag_network_health", StaleAfterSeconds: 180,
			MetricNames: []string{"exchange_dag_copy_healthy"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(exchangeMonitorConfigKey, string(cfg)); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(exchangeMonitorStateKey, "{}"); err != nil {
		t.Fatal(err)
	}
	defer st.SetSetting(exchangeMonitorConfigKey, `{"enabled":false}`)
	defer st.SetSetting(exchangeMonitorStateKey, "{}")
	write := func(status string) {
		t.Helper()
		if err := st.UpsertHostMetrics(host.ID, []store.HostMetric{
			{MetricName: "exchange_dag_network_health", MetricValue: 1, Status: "ok"},
			{MetricName: "exchange_dag_copy_healthy", MetricValue: 0, Status: status, Labels: map[string]string{"database": "DB1\\EX1"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	sender := &exchangeTestSender{fail: true}
	write("critical")
	monitor := NewExchangeMonitor(st, "")
	monitor.sender = sender
	if err := monitor.scan(); err == nil {
		t.Fatal("expected simulated SMTP failure")
	}
	// A new process must retry the unacknowledged alert from PostgreSQL.
	monitor = NewExchangeMonitor(st, "")
	monitor.sender = sender
	sender.fail = false
	if err := monitor.scan(); err != nil {
		t.Fatal(err)
	}
	if len(sender.messages) != 2 || !strings.Contains(sender.messages[1], "CRITICAL") {
		t.Fatal("missing retried critical alert")
	}
	if err := monitor.scan(); err != nil {
		t.Fatal(err)
	}
	if len(sender.messages) != 2 {
		t.Fatal("duplicate alert after success")
	}
	write("ok")
	if err := monitor.scan(); err != nil {
		t.Fatal(err)
	}
	if len(sender.messages) != 3 || !strings.Contains(sender.messages[2], "RÉTABLI") {
		t.Fatal("missing explicit recovery")
	}
	monitor.now = func() time.Time { return time.Now().Add(4 * time.Minute) }
	if err := monitor.scan(); err != nil {
		t.Fatal(err)
	}
	if len(sender.messages) != 4 || !strings.Contains(sender.messages[3], "COLLECTE ANCIENNE") {
		t.Fatal("missing stopped collector alert")
	}
}
