package checker

import (
	"encoding/json"
	"log/slog"

	"github.com/asrinfopro/vigil/internal/providers"
	"github.com/asrinfopro/vigil/internal/store"
)

// CorrelationResult tracks what happened during correlation.
type CorrelationResult struct {
	Matched    int
	Discovered int
}

// Correlate matches provider results against known hosts and updates the database.
// It returns the list of matched host IDs (for use by MarkHostsAbsentForService).
func Correlate(st store.CorrelationStore, serviceID int64, results []providers.HostResult) (CorrelationResult, []int64) {
	var cr CorrelationResult
	var matchedIDs []int64

	for _, r := range results {
		meta := ""
		if r.Metadata != nil {
			if b, err := json.Marshal(r.Metadata); err == nil {
				meta = string(b)
			}
		}

		host, err := st.FindHostByIdentifier(r.Identifier)
		if err != nil {
			slog.Error("correlate: find host failed", "identifier", r.Identifier, "error", err)
			continue
		}

		if host != nil {
			// Known host — upsert check result
			if err := st.UpsertCheckLatest(host.ID, serviceID, r.Present, meta); err != nil {
				slog.Error("correlate: upsert check failed", "host_id", host.ID, "error", err)
				continue
			}
			matchedIDs = append(matchedIDs, host.ID)
			cr.Matched++
		} else {
			// Unknown host — add to discovered
			if err := st.UpsertDiscoveredHost(r.Identifier, serviceID, meta); err != nil {
				slog.Error("correlate: upsert discovered failed", "identifier", r.Identifier, "error", err)
				continue
			}
			cr.Discovered++
		}
	}

	return cr, matchedIDs
}
