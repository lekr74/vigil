package notifications

import (
	"encoding/json"
	"time"
)

// Confirm each source independently using distinct observations. The latest-value
// store does not prove what happened between scans. A freshness gap starts over.
func confirmAutodiscoverObservation(e *exchangeObservation, down, up int, freshness time.Duration, now time.Time) bool {
	if e.Status == "stale" {
		e.CheckCandidate = nil
		return true // Missing observations use the explicit silence deadline.
	}
	if e.LastSeen.IsZero() || e.LastSeen.After(now) || now.Sub(e.LastSeen) > freshness {
		e.CheckCandidate = nil
		return false
	}
	required := down
	if required <= 0 {
		required = 3
	}
	if e.Status == "ok" {
		required = up
		if required <= 0 {
			required = 2
		}
	}
	c := e.CheckCandidate
	if c == nil || c.Status != e.Status || e.LastSeen.Sub(c.LastSeen) > freshness {
		c = &exchangePeerCandidate{Status: e.Status, Count: 1, LastSeen: e.LastSeen}
		e.CheckCandidate = c
	} else if e.LastSeen.After(c.LastSeen) {
		if c.Count < required {
			c.Count++
		}
		c.LastSeen = e.LastSeen
	}
	if e.Context != nil {
		e.Context.ConfirmationCount = c.Count
	}
	return c.Count >= required
}

// Persist only allowlisted machine diagnostics, never messages or response XML.
func autodiscoverResultContext(raw json.RawMessage) *exchangeEventContext {
	var safe struct {
		Stage  string
		Status int
	}
	context := &exchangeEventContext{}
	if json.Unmarshal(raw, &safe) != nil {
		return context
	}
	switch safe.Stage {
	case "transport", "authentication", "autodiscover":
		context.CheckStage = safe.Stage
	}
	if safe.Status >= 100 && safe.Status <= 599 {
		context.HTTPStatus = safe.Status
	}
	return context
}
