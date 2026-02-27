package checker

import (
	"database/sql"
	"encoding/json"
	"log/slog"

	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/providers"
)

// CorrelationResult tracks what happened during correlation.
type CorrelationResult struct {
	Matched    int
	Discovered int
}

// Correlate matches provider results against known hosts and updates the database.
// It returns the list of matched host IDs (for use by MarkHostsAbsentForService).
func Correlate(database *sql.DB, serviceID int64, results []providers.HostResult) (CorrelationResult, []int64) {
	var cr CorrelationResult
	var matchedIDs []int64

	for _, r := range results {
		if r.Identifier == "" {
			slog.Warn("correlate: skipping result with empty identifier")
			continue
		}

		meta := ""
		if r.Metadata != nil {
			if b, err := json.Marshal(r.Metadata); err == nil {
				meta = string(b)
			}
		}

		host, err := db.FindHostByIdentifier(database, r.Identifier)
		if err != nil {
			slog.Error("correlate: find host failed", "identifier", r.Identifier, "error", err)
			continue
		}

		if host != nil {
			// Known host — upsert check result
			if err := db.UpsertCheckLatest(database, host.ID, serviceID, r.Present, meta); err != nil {
				slog.Error("correlate: upsert check failed", "host_id", host.ID, "error", err)
				continue
			}
			matchedIDs = append(matchedIDs, host.ID)
			cr.Matched++
		} else {
			// Unknown host — add to discovered
			if err := db.UpsertDiscoveredHost(database, r.Identifier, serviceID, meta); err != nil {
				slog.Error("correlate: upsert discovered failed", "identifier", r.Identifier, "error", err)
				continue
			}
			cr.Discovered++
		}
	}

	return cr, matchedIDs
}
