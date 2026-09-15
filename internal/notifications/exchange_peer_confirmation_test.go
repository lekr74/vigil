package notifications

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/store"
)

func peerConfirmationFixture(t *testing.T, failure, recovery int) *exchangeFixture {
	t.Helper()
	f := newExchangeFixture(t)
	f.configure(func(c *ExchangeMonitorConfig) {
		noOWA := false
		c.MonitorOWA = &noOWA
		c.PeerFailureConfirmations = failure
		c.PeerRecoveryConfirmations = recovery
		c.StaleAfterSeconds = 180
		c.MetricNames = []string{"exchange_peer_collector_health", "exchange_peer_reachable"}
		c.Collectors = []ExchangeCollectorConfig{{Name: "peers", MetricName: "exchange_peer_collector_health", StaleAfterSeconds: 180, MetricNames: []string{"exchange_peer_reachable"}}}
	})
	return f
}

// Unlike the legacy fixture helper, update only this resource's timestamp.
// A new sample for peer A must never make peer B appear newly measured.
func putPeerConfirmationMetric(f *exchangeFixture, name, status string, value float64, labels map[string]string, message string) {
	f.t.Helper()
	f.must(f.st.UpsertHostMetric(f.host.ID, &store.HostMetric{MetricName: name, Status: status, MetricValue: value, Labels: labels, Message: message}))
	raw, err := json.Marshal(labels)
	f.must(err)
	result, err := f.db.Exec("UPDATE host_metrics SET updated_at=? WHERE host_id=? AND metric_name=? AND labels=?", f.now, f.host.ID, name, string(raw))
	f.must(err)
	rows, err := result.RowsAffected()
	f.must(err)
	if rows != 1 {
		f.t.Fatalf("expected one timestamp update, got %d", rows)
	}
}
func putPeerConfirmationBatch(f *exchangeFixture, statuses map[string]string) {
	f.t.Helper()
	failed := 0
	for peer, status := range statuses {
		value := float64(1)
		message := "ICMP reply to 192.0.2.4; Success"
		if status != "ok" {
			failed++
			value = 0
			message = "ICMP probe to 192.0.2.4; TimedOut"
		}
		putPeerConfirmationMetric(f, "exchange_peer_reachable", status, value, map[string]string{"peer": peer}, message)
	}
	status := "ok"
	value := float64(1)
	if failed > 0 {
		status = "critical"
		value = 0
	}
	putPeerConfirmationMetric(f, "exchange_peer_collector_health", status, value, nil, fmt.Sprintf("%d configured peers checked; %d failed; ICMP reachability only", len(statuses), failed))
}
func requirePeerMessages(t *testing.T, f *exchangeFixture, count int) {
	t.Helper()
	if len(f.sender.messages) != count {
		t.Fatalf("got %d messages, want %d: %v", len(f.sender.messages), count, f.sender.messages)
	}
}

func TestExchangePeerConfirmationDefaultFiltersIsolatedFailure(t *testing.T) {
	f := peerConfirmationFixture(t, 0, 0)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	requirePeerMessages(t, f, 0)
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
	f.scan()
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
	f.scan()
	requirePeerMessages(t, f, 0)
}

func TestExchangePeerConfirmationDistinctSamplesRestartAndRecovery(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	for i := 0; i < 4; i++ {
		f.scan()
	}
	f.restart()
	f.scan()
	requirePeerMessages(t, f, 0)
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	requirePeerMessages(t, f, 0)
	f.restart()
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	requirePeerMessages(t, f, 1)
	if !strings.Contains(f.last(), "[ALERTE]") || !strings.Contains(f.last(), "ex4.test") {
		t.Fatalf("missing confirmed peer: %s", f.last())
	}
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
	f.scan()
	f.scan()
	f.restart()
	f.scan()
	requirePeerMessages(t, f, 1)
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
	f.scan()
	requirePeerMessages(t, f, 2)
	if !strings.Contains(f.last(), "[RÉTABLI]") {
		t.Fatalf("missing confirmed recovery: %s", f.last())
	}
	f.scan()
	f.restart()
	f.scan()
	requirePeerMessages(t, f, 2)
}

func TestExchangePeerConfirmationSuccessInterruptsFailureCandidate(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	for _, status := range []string{"critical", "critical", "ok", "critical", "critical"} {
		putPeerConfirmationBatch(f, map[string]string{"ex4.test": status})
		f.scan()
		requirePeerMessages(t, f, 0)
		f.now = f.now.Add(time.Minute)
	}
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	requirePeerMessages(t, f, 1)
}

func TestExchangePeerConfirmationGapResetsCandidate(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	// Fresh arrivals resume after a gap longer than the collector freshness limit.
	f.now = f.now.Add(181 * time.Second)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	f.restart()
	requirePeerMessages(t, f, 0)
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	requirePeerMessages(t, f, 0)
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	requirePeerMessages(t, f, 1)
}

func TestExchangePeerConfirmationDoesNotDelayCollectorSilence(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	requirePeerMessages(t, f, 0)
	f.now = f.now.Add(181 * time.Second)
	f.scan()
	requirePeerMessages(t, f, 1)
	if !strings.Contains(f.last(), "[COLLECTE ANCIENNE]") || strings.Contains(f.last(), "[ALERTE]") {
		t.Fatalf("silence must alert without confirming an old ping: %s", f.last())
	}
	f.restart()
	f.scan()
	requirePeerMessages(t, f, 1)
}

func TestExchangePeerConfirmationDoesNotDelayTrueCollectorErrors(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	putPeerConfirmationMetric(f, "exchange_peer_collector_health", "critical", 0, nil, "Peer inventory unavailable: collection incomplete")
	f.scan()
	requirePeerMessages(t, f, 1)
	if !strings.Contains(f.last(), "[ALERTE]") || !strings.Contains(f.last(), "collection incomplete") {
		t.Fatalf("collector failure was hidden: %s", f.last())
	}
}

func TestExchangePeerConfirmationAlternatingPeersCannotConfirmSummary(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	for i := 0; i < 8; i++ {
		a, b := "critical", "ok"
		if i%2 == 1 {
			a, b = b, a
		}
		putPeerConfirmationBatch(f, map[string]string{"ex3.test": a, "ex4.test": b})
		f.scan()
		requirePeerMessages(t, f, 0)
		f.now = f.now.Add(time.Minute)
	}
}

func TestExchangePeerConfirmationOtherPeerArrivalDoesNotCount(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	putPeerConfirmationBatch(f, map[string]string{"ex3.test": "critical", "ex4.test": "ok"})
	f.scan()
	for i := 0; i < 2; i++ {
		f.now = f.now.Add(time.Minute)
		putPeerConfirmationMetric(f, "exchange_peer_reachable", "ok", 1, map[string]string{"peer": "ex4.test"}, "ICMP reply to 192.0.2.4; Success")
		putPeerConfirmationMetric(f, "exchange_peer_collector_health", "critical", 0, nil, "2 configured peers checked; 1 failed; ICMP reachability only")
		f.scan()
		requirePeerMessages(t, f, 0)
	}
}

func TestExchangePeerConfirmationSMTPHistorySurvivesRecoveryAndRestart(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	f.sender.fail = true
	for i := 0; i < 2; i++ {
		putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
		f.scan()
		f.now = f.now.Add(time.Minute)
	}
	requirePeerMessages(t, f, 0)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	if f.m.scan() == nil {
		t.Fatal("expected SMTP failure on confirmed incident")
	}
	f.restart()
	for i := 0; i < 2; i++ {
		f.now = f.now.Add(time.Minute)
		putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
		if f.m.scan() == nil {
			t.Fatal("expected retry of unacknowledged incident")
		}
	}
	f.restart()
	f.sender.fail = false
	f.scan()
	body := f.last()
	incident, recovery := strings.Index(body, "[ALERTE]"), strings.Index(body, "[RÉTABLI]")
	if incident < 0 || recovery < incident {
		t.Fatalf("lost or reordered confirmed SMTP history: %s", body)
	}
	count := len(f.sender.messages)
	f.scan()
	f.restart()
	f.scan()
	requirePeerMessages(t, f, count)
}

func TestExchangePeerConfirmationLeavesDatabaseAndDiskImmediate(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	f.configure(func(c *ExchangeMonitorConfig) {
		c.MetricNames = append(c.MetricNames, "exchange_db_copy_state", "exchange_disk_free_percent")
	})
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
	putPeerConfirmationMetric(f, "exchange_db_copy_state", "critical", 3, map[string]string{"database": "DB1"}, "Failed")
	putPeerConfirmationMetric(f, "exchange_disk_free_percent", "critical", 9, map[string]string{"volume": "C:"}, "9% free; alert below 10%; C:")
	f.scan()
	requirePeerMessages(t, f, 1)
	if strings.Count(f.last(), "[ALERTE]") != 2 || !strings.Contains(f.last(), "DB1") || !strings.Contains(f.last(), "9 % libres") {
		t.Fatalf("non-peer alerts were delayed: %s", f.last())
	}
}

func TestExchangePeerConfirmationExplicitSingleSampleCompatibility(t *testing.T) {
	f := peerConfirmationFixture(t, 1, 1)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
	f.scan()
	requirePeerMessages(t, f, 1)
	f.now = f.now.Add(time.Minute)
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
	f.scan()
	requirePeerMessages(t, f, 2)
}

func TestExchangePeerConfirmationFailureInterruptsRecoveryCandidate(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	for i := 0; i < 3; i++ {
		putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
		f.scan()
		f.now = f.now.Add(time.Minute)
	}
	requirePeerMessages(t, f, 1)
	for _, status := range []string{"ok", "critical", "ok"} {
		putPeerConfirmationBatch(f, map[string]string{"ex4.test": status})
		f.scan()
		requirePeerMessages(t, f, 1)
		f.now = f.now.Add(time.Minute)
	}
	putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
	f.scan()
	requirePeerMessages(t, f, 2)
}

func TestExchangePeerConfirmationFreshnessBoundaryAllowsDistinctSamples(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	// The allowed gap is inclusive: each independently observed sample is fresh
	// and exactly one configured freshness window follows its predecessor.
	for i := 0; i < 3; i++ {
		putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
		f.scan()
		if i < 2 {
			requirePeerMessages(t, f, 0)
		}
		f.now = f.now.Add(180 * time.Second)
	}
	requirePeerMessages(t, f, 1)
}

func TestExchangePeerConfirmationCollectorErrorRecoveryIsImmediate(t *testing.T) {
	for _, smtpUnavailable := range []bool{false, true} {
		t.Run(fmt.Sprintf("SMTP_unavailable_%t", smtpUnavailable), func(t *testing.T) {
			f := peerConfirmationFixture(t, 3, 2)
			f.sender.fail = smtpUnavailable
			putPeerConfirmationMetric(f, "exchange_peer_collector_health", "critical", 0, nil, "Peer inventory unavailable: collection incomplete")
			err := f.m.scan()
			if (err != nil) != smtpUnavailable {
				t.Fatalf("unexpected initial SMTP result: %v", err)
			}
			requirePeerMessages(t, f, 1)
			f.restart()
			f.sender.fail = false
			f.now = f.now.Add(time.Minute)
			putPeerConfirmationBatch(f, map[string]string{"ex4.test": "ok"})
			f.scan()
			requirePeerMessages(t, f, 2)
			if !strings.Contains(f.last(), "[RÉTABLI]") {
				t.Fatalf("true collection error recovery was delayed: %s", f.last())
			}
			if smtpUnavailable && !strings.Contains(f.last(), "collection incomplete") {
				t.Fatalf("SMTP outage lost original collection error: %s", f.last())
			}
			f.scan()
			requirePeerMessages(t, f, 2)
		})
	}
}

func TestExchangePeerConfirmationMarkerOnlyScopeStillAlerts(t *testing.T) {
	f := peerConfirmationFixture(t, 3, 2)
	f.configure(func(c *ExchangeMonitorConfig) { c.MetricNames = []string{"exchange_peer_collector_health"} })
	for i := 0; i < 3; i++ {
		putPeerConfirmationMetric(f, "exchange_peer_collector_health", "critical", 0, nil, "4 configured peers checked; 1 failed; ICMP reachability only")
		f.scan()
		if i < 2 {
			requirePeerMessages(t, f, 0)
		}
		f.now = f.now.Add(time.Minute)
	}
	requirePeerMessages(t, f, 1)
	if !strings.Contains(f.last(), "[ALERTE]") {
		t.Fatalf("marker-only configured scope lost alert: %s", f.last())
	}
	for i := 0; i < 2; i++ {
		putPeerConfirmationMetric(f, "exchange_peer_collector_health", "ok", 1, nil, "4 configured peers checked; 0 failed; ICMP reachability only")
		f.scan()
		if i == 0 {
			requirePeerMessages(t, f, 1)
		}
		f.now = f.now.Add(time.Minute)
	}
	requirePeerMessages(t, f, 2)
}

func TestExchangePeerConfirmationConfigurationLimits(t *testing.T) {
	for _, value := range []int{-1, 0, 1, 10, 11} {
		for _, failure := range []bool{false, true} {
			c := ExchangeMonitorConfig{}
			if failure {
				c.PeerFailureConfirmations = value
			} else {
				c.PeerRecoveryConfirmations = value
			}
			valid := value >= 0 && value <= 10
			if (c.Validate() == nil) != valid {
				t.Errorf("unexpected validation for value %d, failure field %t", value, failure)
			}
		}
	}
}
