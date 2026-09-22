package notifications

import (
	"strings"
	"time"
)

func (c ExchangeMonitorConfig) collectorConfirmations(status string) int {
	if status == "ok" {
		if c.CollectorRecoveryConfirmations > 0 {
			return c.CollectorRecoveryConfirmations
		}
		return 2
	}
	if c.CollectorFailureConfirmations > 0 {
		return c.CollectorFailureConfirmations
	}
	return 3
}

// Confirmation applies to explicit collection-health metrics, not the legacy
// exchange_health aggregate, database failure states, or low disk space.
func confirmExchangeCollectors(state map[string]*exchangeObservation, active map[string]bool, freshness map[string]time.Duration, fallback time.Duration, cfg ExchangeMonitorConfig, now time.Time) map[string]bool {
	ready := map[string]bool{}
	for key, e := range state {
		if e == nil {
			continue
		}
		filtered := strings.HasSuffix(e.MetricName, "_collector_health")
		if e.MetricName == "exchange_peer_collector_health" && completePeerSummary(e) {
			// A completed ping batch is a successful collection even if a peer failed.
			// Never add those link failures to a collection-error streak.
			filtered = e.Status == "ok" && e.PeerCollectorErrorOpen
			if e.Status != "ok" {
				e.PeerCollectorErrorOpen = false
			}
		}
		// Missing inventory/copy information emitted by a failed DB snapshot must
		// not bypass collector confirmation. Only the explicit unknown code (0)
		// qualifies: Failed/Suspended and valid disk values still alert immediately.
		if e.MetricName == "exchange_db_copy_state" || e.MetricName == "exchange_db_inventory_count" || e.MetricName == "exchange_disk_inventory_count" {
			failedSnapshot := false
			marker := "exchange_db_collector_health"
			if e.MetricName == "exchange_disk_inventory_count" {
				marker = "exchange_disk_collector_health"
			}
			for markerKey, m := range state {
				if m != nil && m.MetricName == marker && m.Scope == e.Scope && m.LastSeen.Equal(e.LastSeen) && active[markerKey] && (m.Status == "critical" || m.Status == "warning") {
					failedSnapshot = true
					break
				}
			}
			unknown := e.MetricName != "exchange_db_copy_state" || (e.Context != nil && e.Context.Value == 0)
			failedCollectionValue := failedSnapshot && unknown && (e.Status == "critical" || e.Status == "warning")
			if failedCollectionValue {
				e.DerivedCollectorErrorOpen = true
			} else if e.Status != "ok" && !unknown {
				// A real resource failure replaces the unknown collection result.
				e.DerivedCollectorErrorOpen = false
			}
			filtered = failedCollectionValue || (e.DerivedCollectorErrorOpen && e.Status == "ok")
		}
		if !filtered {
			e.CollectorCandidate = nil
			continue
		}
		if e.Status != "critical" && e.Status != "warning" && e.Status != "ok" {
			e.CollectorCandidate = nil
			continue
		}
		limit, ok := freshness[e.MetricName]
		if !ok {
			limit = fallback
		}
		if !active[key] || e.LastSeen.IsZero() || e.LastSeen.After(now) || now.Sub(e.LastSeen) > limit {
			e.CollectorCandidate = nil
			ready[key] = false
			continue
		}
		required := cfg.collectorConfirmations(e.Status)
		candidate := e.CollectorCandidate
		if candidate == nil || candidate.LastSeen.IsZero() || candidate.Status != e.Status || e.LastSeen.Sub(candidate.LastSeen) > limit {
			candidate = &exchangePeerCandidate{Status: e.Status, Count: 1, LastSeen: e.LastSeen}
			e.CollectorCandidate = candidate
		} else if e.LastSeen.After(candidate.LastSeen) {
			if candidate.Count < required {
				candidate.Count++
			}
			candidate.LastSeen = e.LastSeen
		}
		ready[key] = candidate.Count >= required
		if e.Context != nil {
			e.Context.ConfirmationCount = candidate.Count
		}
		// Keep error provenance across missing/stale observations, but release it
		// after confirmed recovery, including when an isolated error sent no alert.
		if e.Status == "ok" && ready[key] {
			e.DerivedCollectorErrorOpen = false
			if e.MetricName == "exchange_peer_collector_health" {
				e.PeerCollectorErrorOpen = false
			}
		}
	}
	return ready
}
