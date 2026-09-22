package notifications

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/store"
)

func TestExchangeEmailUserExample(t *testing.T) {
	now := time.Date(2026, 9, 15, 11, 29, 24, 0, time.UTC)
	peer := exchangePendingEvent{Status: "critical", Label: `ex5.monmailpro.lu / exchange_peer_reachable #2276425 {"peer":"ex4.monmailpro.lu"}`, Detail: "Valeur : 0  — ICMP TimedOut to 10.121.15.130; one request, no retry; ICMP only", ObservedAt: now, LastSeen: now.Add(-55 * time.Second)}
	marker := peer
	marker.Label = `ex5.monmailpro.lu / exchange_peer_collector_health #2276426 {}`
	marker.Detail = "Valeur : 0  — 4 configured peers checked; 1 failed; ICMP reachability only"
	state := map[string]*exchangeObservation{"peer": {Pending: []exchangePendingEvent{peer}}, "marker": {Pending: []exchangePendingEvent{marker}}}
	message := formatExchangeNotification(state, []string{"peer", "marker"}, now)
	for _, want := range []string{"Sujet : [Vigil] Exchange — ALERTE : EX5 → EX4", "1 alerte", "Adresse testée : 10.121.15.130", "Cause : délai de réponse dépassé.", "15/09/2026 à 11:28:29 UTC"} {
		if !strings.Contains(message, want) {
			t.Fatalf("missing %q: %s", want, message)
		}
	}
	for _, unwanted := range []string{"2276425", "2276426", "exchange_peer_", "{\"peer\"", "2 alertes", "collecte connectivité"} {
		if strings.Contains(message, unwanted) {
			t.Fatalf("technical noise or duplicate %q: %s", unwanted, message)
		}
	}
	t.Log("EXAMPLE_START\n" + message + "EXAMPLE_END")
	// Collector failures and mismatched batches must remain separate.
	marker.Detail = "Valeur : 0 — Peer collection failed: incomplete results"
	state["marker"].Pending = []exchangePendingEvent{marker}
	if got := formatExchangeNotification(state, []string{"peer", "marker"}, now); !strings.Contains(got, "collecte connectivité entre serveurs en erreur") {
		t.Fatal("real collector failure suppressed")
	}
	marker.Detail = "Valeur : 0 — 4 configured peers checked; 1 failed; ICMP reachability only"
	marker.LastSeen = marker.LastSeen.Add(-time.Minute)
	state["marker"].Pending = []exchangePendingEvent{marker}
	if got := formatExchangeNotification(state, []string{"peer", "marker"}, now); !strings.Contains(got, "2 alertes") {
		t.Fatal("different collection batch coalesced")
	}
}

func TestExchangeEmailHistoricalValuesWithoutMessage(t *testing.T) {
	for _, tc := range []struct{ label, detail, want string }{
		{`ex3.example / exchange_disk_free_percent #12 {"volume":"C:"}`, "Valeur : 9 %", "C: : 9 % libres"},
		{`ex3.example / exchange_db_copy_state #13 {"database":"DB1"}`, "Valeur : 2", "DB1 : copie passive saine"},
		{`ex3.example / exchange_disk_free_percent #12 {"volume":"C:"}`, "Valeur illisible", "valeur indisponible"},
	} {
		e := exchangePendingEvent{Status: "critical", Label: tc.label, Detail: tc.detail}
		title, _ := eventPresentation(e)
		if !strings.Contains(title, tc.want) {
			t.Fatalf("%q: %s", tc.detail, title)
		}
	}
}

func TestExchangeEmailDiskDatabaseAndStale(t *testing.T) {
	disk := exchangePendingEvent{Status: "critical", Context: &exchangeEventContext{Host: "ex3.monmailpro.lu", Metric: "exchange_disk_free_percent", Labels: map[string]string{"volume": "volume-guid"}, Value: 19.999999, Message: "19.999999% free (20 GiB / 100 GiB); alert below 20%; C:; boot, NTFS"}}
	title, lines := eventPresentation(disk)
	if !strings.Contains(title, "disque C: : 19.9999 % libres") || !strings.Contains(strings.Join(lines, "\n"), "moins de 20 %") {
		t.Fatalf("wrong disk identity/threshold: %s %v", title, lines)
	}
	db := exchangePendingEvent{Status: "critical", Context: &exchangeEventContext{Host: "ex2.monmailpro.lu", Metric: "exchange_db_copy_state", Labels: map[string]string{"database": "DB3"}, Value: 5}}
	title, _ = eventPresentation(db)
	if title != "EX2 — DB3 : en échec et suspendue" {
		t.Fatal(title)
	}
	stale := exchangePendingEvent{Status: "stale", Context: &exchangeEventContext{Host: "ex5.monmailpro.lu", Collector: "peer"}}
	title, lines = eventPresentation(stale)
	if !strings.Contains(title, "résultats trop anciens") || !strings.Contains(strings.Join(lines, " "), "état actuel est inconnu") {
		t.Fatal(title, lines)
	}
}

func TestExchangeEmailCoalescedPeerHistorySurvivesRestart(t *testing.T) {
	f := newExchangeFixture(t)
	f.configure(func(c *ExchangeMonitorConfig) {
		off := false
		c.MonitorOWA = &off
		c.MetricNames = []string{"exchange_peer_reachable", "exchange_peer_collector_health"}
		c.Collectors = []ExchangeCollectorConfig{{Name: "peer", MetricName: "exchange_peer_collector_health", StaleAfterSeconds: 180}}
	})
	put := func(status string, value float64, message string) {
		f.must(f.st.UpsertHostMetric(f.host.ID, &store.HostMetric{MetricName: "exchange_peer_reachable", Labels: map[string]string{"peer": "ex4.monmailpro.lu"}, Status: status, MetricValue: value, Message: "ICMP TimedOut to 10.121.15.130; one request, no retry; ICMP only"}))
		f.must(f.st.UpsertHostMetric(f.host.ID, &store.HostMetric{MetricName: "exchange_peer_collector_health", Status: status, MetricValue: value, Message: message}))
		_, err := f.db.Exec("UPDATE host_metrics SET updated_at=? WHERE host_id=?", f.now, f.host.ID)
		f.must(err)
	}
	put("critical", 0, "4 configured peers checked; 1 failed; ICMP reachability only")
	f.sender.fail = true
	if f.m.scan() == nil {
		t.Fatal("expected SMTP failure")
	}
	f.now = f.now.Add(time.Minute)
	put("ok", 1, "4 configured peers checked; 0 failed; ICMP reachability only")
	f.restart()
	f.sender.fail = false
	f.scan()
	body := f.last()
	if !strings.Contains(body, "1 alerte · 1 rétablissement") || strings.Count(body, "[ALERTE]") != 1 || strings.Count(body, "[RÉTABLI]") != 1 {
		t.Fatal(body)
	}
	if strings.Index(body, "[ALERTE]") > strings.Index(body, "[RÉTABLI]") {
		t.Fatal("historical order lost")
	}
	var state map[string]*exchangeObservation
	raw, err := f.st.GetSetting(exchangeMonitorStateKey)
	f.must(err)
	f.must(json.Unmarshal([]byte(raw), &state))
	for _, entry := range state {
		if len(entry.Pending) != 0 {
			t.Fatal("coalesced event not acknowledged")
		}
	}
	count := len(f.sender.messages)
	f.restart()
	f.scan()
	if len(f.sender.messages) != count {
		t.Fatal("duplicate after restart")
	}
}

func TestExchangeEmailCollectorConfirmation(t *testing.T) {
	for _, metric := range []string{"exchange_db_collector_health", "exchange_disk_collector_health", "exchange_peer_collector_health", "exchange_db_copy_state"} {
		for _, tc := range []struct {
			status string
			count  int
			want   string
		}{{"critical", 3, "3 mesures successives en échec."}, {"ok", 2, "2 mesures successives réussies."}} {
			e := exchangePendingEvent{Status: tc.status, Context: &exchangeEventContext{Host: "ex1.example", Metric: metric, ConfirmationCount: tc.count}}
			_, lines := eventPresentation(e)
			if !strings.Contains(strings.Join(lines, "\n"), tc.want) {
				t.Fatalf("%s %s: missing confirmation: %v", metric, tc.status, lines)
			}
		}
	}
}
