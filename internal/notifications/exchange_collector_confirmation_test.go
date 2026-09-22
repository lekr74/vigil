package notifications

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func collectorConfirmationFixture(t *testing.T, collector string, failure, recovery int) (*exchangeFixture, string) {
	t.Helper()
	f := peerConfirmationFixture(t, 1, 1)
	marker := map[string]string{"databases": "exchange_db_collector_health", "disks": "exchange_disk_collector_health", "peers": "exchange_peer_collector_health"}[collector]
	if marker == "" {
		t.Fatalf("unknown fixture collector %q", collector)
	}
	f.configure(func(c *ExchangeMonitorConfig) {
		c.CollectorFailureConfirmations = failure
		c.CollectorRecoveryConfirmations = recovery
		resources := map[string][]string{
			"databases": {"exchange_db_inventory_count", "exchange_db_copy_expected", "exchange_db_copy_state", "exchange_db_copy_queue_length", "exchange_db_replay_queue_length"},
			"disks":     {"exchange_disk_inventory_count", "exchange_disk_free_percent", "exchange_disk_free_bytes", "exchange_disk_capacity_bytes"},
			"peers":     {"exchange_peer_reachable"},
		}[collector]
		c.MetricNames = append([]string{marker}, resources...)
		c.Collectors = []ExchangeCollectorConfig{{Name: collector, MetricName: marker, StaleAfterSeconds: 180, MetricNames: resources}}
	})
	return f, marker
}

func putCollectorConfirmationSample(f *exchangeFixture, marker, status string) {
	f.t.Helper()
	value, message := float64(0), "Inventory unavailable: collection incomplete"
	if status == "ok" {
		value, message = 1, "Inventory complete"
		if marker == "exchange_peer_collector_health" {
			message = "1 configured peers checked; 0 failed; ICMP reachability only"
		}
	}
	putPeerConfirmationMetric(f, marker, status, value, nil, message)
}

func TestExchangeCollectorConfirmationDefaultFiltersIsolatedFailure(t *testing.T) {
	for _, collector := range []string{"databases", "disks", "peers"} {
		t.Run(collector, func(t *testing.T) {
			f, marker := collectorConfirmationFixture(t, collector, 0, 0)
			for _, status := range []string{"critical", "ok", "ok"} {
				putCollectorConfirmationSample(f, marker, status)
				f.scan()
				requirePeerMessages(t, f, 0)
				f.now = f.now.Add(time.Minute)
			}
		})
	}
}

func TestExchangeCollectorConfirmationDistinctSamplesRestartAndRecovery(t *testing.T) {
	for _, collector := range []string{"databases", "disks", "peers"} {
		for _, defaults := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/defaults_%t", collector, defaults), func(t *testing.T) {
				failure, recovery := 3, 2
				if defaults {
					failure, recovery = 0, 0
				}
				f, marker := collectorConfirmationFixture(t, collector, failure, recovery)
				for i := 0; i < 3; i++ {
					putCollectorConfirmationSample(f, marker, "critical")
					f.scan()
					expected := 0
					if i == 2 {
						expected = 1
					}
					requirePeerMessages(t, f, expected)
					// Neither repeated polling nor a process restart supplies another sample.
					f.scan()
					f.restart()
					f.scan()
					requirePeerMessages(t, f, expected)
					f.now = f.now.Add(time.Minute)
				}
				if !strings.Contains(f.last(), "[ALERTE]") || !strings.Contains(f.last(), "collection incomplete") {
					t.Fatalf("missing confirmed collection error: %s", f.last())
				}
				for i := 0; i < 2; i++ {
					putCollectorConfirmationSample(f, marker, "ok")
					f.scan()
					f.restart()
					f.scan()
					requirePeerMessages(t, f, 1+i)
					f.now = f.now.Add(time.Minute)
				}
				if !strings.Contains(f.last(), "[RÉTABLI]") {
					t.Fatalf("missing confirmed recovery: %s", f.last())
				}
				f.scan()
				f.restart()
				f.scan()
				requirePeerMessages(t, f, 2)
			})
		}
	}
}

func TestExchangeCollectorConfirmationGapAndFreshnessBoundary(t *testing.T) {
	for _, gap := range []time.Duration{180 * time.Second, 181 * time.Second} {
		t.Run(gap.String(), func(t *testing.T) {
			f, marker := collectorConfirmationFixture(t, "databases", 3, 2)
			for i := 0; i < 2; i++ {
				putCollectorConfirmationSample(f, marker, "critical")
				f.scan()
				requirePeerMessages(t, f, 0)
				if i == 0 {
					f.now = f.now.Add(time.Minute)
				}
			}
			f.now = f.now.Add(gap)
			putCollectorConfirmationSample(f, marker, "critical")
			f.scan()
			if gap == 180*time.Second {
				requirePeerMessages(t, f, 1)
				return
			}
			requirePeerMessages(t, f, 0)
			f.restart()
			for i := 0; i < 2; i++ {
				f.now = f.now.Add(time.Minute)
				putCollectorConfirmationSample(f, marker, "critical")
				f.scan()
				requirePeerMessages(t, f, i)
			}
		})
	}
}

func TestExchangeCollectorConfirmationDoesNotDelaySilence(t *testing.T) {
	f, marker := collectorConfirmationFixture(t, "disks", 3, 2)
	putCollectorConfirmationSample(f, marker, "critical")
	f.scan()
	f.now = f.now.Add(180 * time.Second)
	f.scan()
	requirePeerMessages(t, f, 0)
	f.now = f.now.Add(time.Second)
	f.scan()
	requirePeerMessages(t, f, 1)
	if !strings.Contains(f.last(), "[COLLECTE ANCIENNE]") || strings.Contains(f.last(), "[ALERTE]") {
		t.Fatalf("silence delayed or stale sample counted: %s", f.last())
	}
	f.restart()
	f.scan()
	requirePeerMessages(t, f, 1)
}

func TestExchangeCollectorConfirmationSMTPBacklogRetainsIncidentAndRecovery(t *testing.T) {
	f, marker := collectorConfirmationFixture(t, "databases", 3, 2)
	f.sender.fail = true
	for i := 0; i < 3; i++ {
		putCollectorConfirmationSample(f, marker, "critical")
		err := f.m.scan()
		if (err != nil) != (i == 2) {
			t.Fatalf("unexpected SMTP result for failure sample %d: %v", i+1, err)
		}
		f.now = f.now.Add(time.Minute)
	}
	f.restart()
	for i := 0; i < 2; i++ {
		putCollectorConfirmationSample(f, marker, "ok")
		if f.m.scan() == nil {
			t.Fatal("expected retry of undelivered incident")
		}
		f.now = f.now.Add(time.Minute)
	}
	f.restart()
	f.sender.fail = false
	f.scan()
	body := f.last()
	incident, recovery := strings.Index(body, "[ALERTE]"), strings.Index(body, "[RÉTABLI]")
	if incident < 0 || recovery < incident || !strings.Contains(body, "collection incomplete") {
		t.Fatalf("lost or reordered SMTP history: %s", body)
	}
	count := len(f.sender.messages)
	f.scan()
	f.restart()
	f.scan()
	requirePeerMessages(t, f, count)
}

func TestExchangeCollectorConfirmationLeavesKnownResourceFailuresImmediate(t *testing.T) {
	for _, collector := range []string{"databases", "disks"} {
		t.Run(collector, func(t *testing.T) {
			f, marker := collectorConfirmationFixture(t, collector, 3, 2)
			putCollectorConfirmationSample(f, marker, "critical")
			if collector == "databases" {
				putPeerConfirmationMetric(f, "exchange_db_copy_state", "critical", 3, map[string]string{"database": "DB1"}, "Failed")
			} else {
				putPeerConfirmationMetric(f, "exchange_disk_free_percent", "critical", 9, map[string]string{"volume": "volume-guid"}, "9% free; alert below 10%")
			}
			f.scan()
			requirePeerMessages(t, f, 1)
			body := f.last()
			if strings.Count(body, "[ALERTE]") != 1 || strings.Contains(body, "collection incomplete") {
				t.Fatalf("collector bypassed confirmation or resource was delayed: %s", body)
			}
			if collector == "databases" && !strings.Contains(body, "DB1") {
				t.Fatalf("missing failed database: %s", body)
			}
			if collector == "disks" && !strings.Contains(body, "9 % libres") {
				t.Fatalf("missing disk alert: %s", body)
			}
		})
	}
}

func TestExchangeCollectorConfirmationPeerSummaryDoesNotCountAsCollectionError(t *testing.T) {
	f, marker := collectorConfirmationFixture(t, "peers", 3, 2)
	f.configure(func(c *ExchangeMonitorConfig) { c.PeerFailureConfirmations = 3; c.PeerRecoveryConfirmations = 2 })
	putCollectorConfirmationSample(f, marker, "critical")
	f.scan()
	requirePeerMessages(t, f, 0)
	// A complete collection with a failed ping is a different kind of evidence.
	// It must not count as a second/third incomplete collection or inherit that candidate.
	for i := 0; i < 3; i++ {
		f.now = f.now.Add(time.Minute)
		putPeerConfirmationBatch(f, map[string]string{"ex4.test": "critical"})
		f.scan()
		if i < 2 {
			requirePeerMessages(t, f, 0)
		}
	}
	requirePeerMessages(t, f, 1)
	if strings.Contains(f.last(), "collection incomplete") || !strings.Contains(f.last(), "ex4.test") {
		t.Fatalf("collection error leaked into confirmed ping incident: %s", f.last())
	}
}

func TestExchangeCollectorConfirmationSuccessInterruptsCandidate(t *testing.T) {
	f, marker := collectorConfirmationFixture(t, "databases", 3, 2)
	for _, status := range []string{"critical", "critical", "ok", "critical", "critical"} {
		putCollectorConfirmationSample(f, marker, status)
		f.scan()
		requirePeerMessages(t, f, 0)
		f.now = f.now.Add(time.Minute)
	}
	putCollectorConfirmationSample(f, marker, "critical")
	f.scan()
	requirePeerMessages(t, f, 1)
}

func TestExchangeCollectorConfirmationConfigurationLimits(t *testing.T) {
	for _, value := range []int{-1, 0, 1, 10, 11} {
		for _, failure := range []bool{false, true} {
			c := ExchangeMonitorConfig{}
			if failure {
				c.CollectorFailureConfirmations = value
			} else {
				c.CollectorRecoveryConfirmations = value
			}
			if (c.Validate() == nil) != (value >= 0 && value <= 10) {
				t.Errorf("unexpected validation for value %d, failure field %t", value, failure)
			}
		}
	}
}

func TestExchangeCollectorConfirmationFailureInterruptsRecoveryCandidate(t *testing.T) {
	f, marker := collectorConfirmationFixture(t, "disks", 3, 2)
	for i := 0; i < 3; i++ {
		putCollectorConfirmationSample(f, marker, "critical")
		f.scan()
		f.now = f.now.Add(time.Minute)
	}
	requirePeerMessages(t, f, 1)
	for _, status := range []string{"ok", "critical", "ok"} {
		putCollectorConfirmationSample(f, marker, status)
		f.scan()
		requirePeerMessages(t, f, 1)
		f.now = f.now.Add(time.Minute)
	}
	putCollectorConfirmationSample(f, marker, "ok")
	f.scan()
	requirePeerMessages(t, f, 2)
	if !strings.Contains(f.last(), "[RÉTABLI]") {
		t.Fatalf("missing consecutive recovery: %s", f.last())
	}
}

func TestExchangeCollectorConfirmationDerivedCollectionErrors(t *testing.T) {
	for _, tc := range []struct {
		name, collector, metric string
		labels                  map[string]string
		healthyValue            float64
	}{
		{"unknown_database_copy", "databases", "exchange_db_copy_state", map[string]string{"database": "DB1"}, 2},
		{"empty_disk_inventory", "disks", "exchange_disk_inventory_count", nil, 5},
	} {
		for _, isolated := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/isolated_%t", tc.name, isolated), func(t *testing.T) {
				f, marker := collectorConfirmationFixture(t, tc.collector, 3, 2)
				failures := 3
				if isolated {
					failures = 1
				}
				for i := 0; i < failures; i++ {
					putCollectorConfirmationSample(f, marker, "critical")
					putPeerConfirmationMetric(f, tc.metric, "critical", 0, tc.labels, "Inventory unavailable: collection incomplete")
					f.scan()
					expected := 0
					if i == 2 {
						expected = 1
					}
					requirePeerMessages(t, f, expected)
					f.restart()
					f.scan()
					requirePeerMessages(t, f, expected)
					f.now = f.now.Add(time.Minute)
				}
				if !isolated {
					if strings.Count(f.last(), "[ALERTE]") != 2 {
						t.Fatalf("missing confirmed marker or derived collection error: %s", f.last())
					}
				}
				for i := 0; i < 2; i++ {
					putCollectorConfirmationSample(f, marker, "ok")
					putPeerConfirmationMetric(f, tc.metric, "ok", tc.healthyValue, tc.labels, "Inventory complete")
					f.scan()
					expected := 0
					if !isolated {
						expected = 1 + i
					}
					requirePeerMessages(t, f, expected)
					f.now = f.now.Add(time.Minute)
				}
				if !isolated && strings.Count(f.last(), "[RÉTABLI]") != 2 {
					t.Fatalf("missing confirmed marker or resource recovery: %s", f.last())
				}
			})
		}
	}
}

func TestExchangeCollectorConfirmationDerivedRecoveryAfterSilence(t *testing.T) {
	for _, tc := range []struct {
		collector, metric string
		labels            map[string]string
		healthyValue      float64
	}{
		{"databases", "exchange_db_copy_state", map[string]string{"database": "DB1"}, 2},
		{"disks", "exchange_disk_inventory_count", nil, 5},
	} {
		t.Run(tc.collector, func(t *testing.T) {
			f, marker := collectorConfirmationFixture(t, tc.collector, 3, 2)
			assertDeliveredStatus := func(want string) {
				t.Helper()
				raw, err := f.st.GetSetting(exchangeMonitorStateKey)
				f.must(err)
				state := map[string]*exchangeObservation{}
				f.must(json.Unmarshal([]byte(raw), &state))
				for _, e := range state {
					if e.MetricName == tc.metric {
						if e.Notified != want {
							t.Fatalf("derived metric delivered status = %q, want %q", e.Notified, want)
						}
						return
					}
				}
				t.Fatal("derived metric missing from persisted notification state")
			}
			for i := 0; i < 3; i++ {
				putCollectorConfirmationSample(f, marker, "critical")
				putPeerConfirmationMetric(f, tc.metric, "critical", 0, tc.labels, "Inventory unavailable: collection incomplete")
				f.scan()
				if i < 2 {
					f.now = f.now.Add(time.Minute)
				}
			}
			requirePeerMessages(t, f, 1)
			assertDeliveredStatus("critical")
			f.now = f.now.Add(181 * time.Second)
			f.scan()
			if !strings.Contains(f.last(), "[COLLECTE ANCIENNE]") {
				t.Fatalf("expected independent silence notification: %s", f.last())
			}
			f.restart()
			// Heartbeat freshness may recover immediately, but the derived collection
			// error still needs two successful observations after losing its old streak.
			for i := 0; i < 2; i++ {
				putCollectorConfirmationSample(f, marker, "ok")
				putPeerConfirmationMetric(f, tc.metric, "ok", tc.healthyValue, tc.labels, "Inventory complete")
				f.scan()
				f.restart()
				f.scan()
				want := "critical"
				if i == 1 {
					want = "ok"
				}
				assertDeliveredStatus(want)
				f.now = f.now.Add(time.Minute)
			}
		})
	}
}
