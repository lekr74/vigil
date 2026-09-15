package notifications

import (
	"strconv"
	"time"
)

// Counts distinct, successive fresh observations, never repeated reads of one
// sample. Persisting this candidate preserves confirmation across restarts.
// The latest-value store cannot prove what happened in an unobserved interval.
type exchangePeerCandidate struct {
	Status   string    `json:"status"`
	Count    int       `json:"count"`
	LastSeen time.Time `json:"last_seen"`
}

func (c ExchangeMonitorConfig) peerConfirmations(status string) int {
	if status == "ok" {
		if c.PeerRecoveryConfirmations > 0 {
			return c.PeerRecoveryConfirmations
		}
		return 2
	}
	if c.PeerFailureConfirmations > 0 {
		return c.PeerFailureConfirmations
	}
	return 3
}

func completePeerSummary(e *exchangeObservation) bool {
	if e.MetricName != "exchange_peer_collector_health" {
		return false
	}
	context := eventContext(exchangePendingEvent{Context: e.Context, Label: e.Label, Detail: e.Detail})
	match := peerSummary.FindStringSubmatch(context.Message)
	if match == nil {
		return false
	}
	total, err := strconv.Atoi(match[1])
	if err != nil || total < 1 {
		return false
	}
	failed, err := strconv.Atoi(match[2])
	if err != nil || failed < 0 || failed > total {
		return false
	}
	return (e.Status == "critical" && failed > 0) || (e.Status == "ok" && failed == 0)
}

func confirmExchangePeers(state map[string]*exchangeObservation, active map[string]bool, freshness map[string]time.Duration, fallback time.Duration, cfg ExchangeMonitorConfig, now time.Time) map[string]bool {
	ready := map[string]bool{}
	individualPeersEnabled := len(cfg.MetricNames) == 0
	for _, name := range cfg.MetricNames {
		if name == "exchange_peer_reachable" {
			individualPeersEnabled = true
		}
	}
	// First compute all individual confirmations; map traversal order must not
	// decide whether a host-wide summary bypasses confirmation on a failed link.
	for key, e := range state {
		if e == nil {
			continue
		}
		complete := completePeerSummary(e)
		if e.MetricName == "exchange_peer_collector_health" && active[key] && !complete && e.Status == "critical" {
			e.PeerCollectorErrorOpen = true
		}
		if e.MetricName != "exchange_peer_reachable" && (!complete || (e.Status == "ok" && e.PeerCollectorErrorOpen)) {
			e.PeerCandidate = nil
			continue
		}
		if e.Status != "critical" && e.Status != "ok" {
			e.PeerCandidate = nil
			continue
		}
		limit, ok := freshness[e.MetricName]
		if !ok {
			limit = fallback
		}
		if !active[key] || e.LastSeen.IsZero() || e.LastSeen.After(now) || now.Sub(e.LastSeen) > limit {
			e.PeerCandidate = nil
			ready[key] = false
			continue
		}
		required := cfg.peerConfirmations(e.Status)
		candidate := e.PeerCandidate
		if candidate == nil || candidate.LastSeen.IsZero() || candidate.Status != e.Status || e.LastSeen.Sub(candidate.LastSeen) > limit {
			candidate = &exchangePeerCandidate{Status: e.Status, Count: 1, LastSeen: e.LastSeen}
			e.PeerCandidate = candidate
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
	}
	for key, e := range state {
		if e == nil || !completePeerSummary(e) || e.Status != "critical" || cfg.peerConfirmations(e.Status) == 1 || !individualPeersEnabled {
			continue
		}
		// Rotating isolated failures on different links are not a confirmed outage.
		confirmedLink := false
		for peerKey, peer := range state {
			if peer != nil && peer.MetricName == "exchange_peer_reachable" && peer.Scope == e.Scope && peer.Status == "critical" && peer.LastSeen.Equal(e.LastSeen) && active[peerKey] && ready[peerKey] {
				confirmedLink = true
				break
			}
		}
		ready[key] = ready[key] && confirmedLink
	}
	return ready
}
