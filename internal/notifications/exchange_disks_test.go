package notifications

import (
	"strings"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/store"
)

func TestExchangeDiskAlertRecoveryAndCollectorSilence(t *testing.T) {
	f := newExchangeFixture(t)
	f.configure(func(c *ExchangeMonitorConfig) {
		noOWA := false
		c.MonitorOWA = &noOWA
		c.MetricNames = []string{"exchange_disk_collector_health", "exchange_disk_free_percent"}
		c.Collectors = []ExchangeCollectorConfig{{Name: "disks", MetricName: "exchange_disk_collector_health", StaleAfterSeconds: 180, MetricNames: []string{"exchange_disk_free_percent"}}}
	})
	put := func(percent float64, status string) {
		f.metric("exchange_disk_collector_health", "ok", nil)
		f.must(f.st.UpsertHostMetric(f.host.ID, &store.HostMetric{MetricName: "exchange_disk_free_percent", Labels: map[string]string{"volume": "volume-guid"}, MetricValue: percent, Status: status, Message: "C:\\ExchangeData — disk free space"}))
		_, err := f.db.Exec("UPDATE host_metrics SET updated_at = ? WHERE host_id = ? AND metric_name = ?", f.now, f.host.ID, "exchange_disk_free_percent")
		f.must(err)
	}
	put(25, "ok")
	f.scan()
	if len(f.sender.messages) != 0 {
		t.Fatal("healthy baseline must not alert")
	}
	f.now = f.now.Add(time.Minute)
	put(19.99, "critical")
	f.scan()
	if len(f.sender.messages) != 1 || !strings.Contains(f.last(), "ALERTE") || !strings.Contains(f.last(), "volume-guid") || !strings.Contains(f.last(), "ExchangeData") {
		t.Fatalf("disk identity and diagnostic missing: %v", f.sender.messages)
	}
	f.restart()
	f.scan()
	if len(f.sender.messages) != 1 {
		t.Fatal("restart duplicated disk alert")
	}
	f.now = f.now.Add(time.Minute)
	put(20, "ok")
	f.scan()
	if len(f.sender.messages) != 2 || !strings.Contains(f.last(), "RÉTABLI") {
		t.Fatal("disk recovery was not delivered")
	}
	f.now = f.now.Add(181 * time.Second)
	f.scan()
	if len(f.sender.messages) != 3 || !strings.Contains(f.last(), "COLLECTE ANCIENNE") || !strings.Contains(f.last(), "collecte espace disque") {
		t.Fatalf("missing disk collector silence: %v", f.sender.messages)
	}
}
