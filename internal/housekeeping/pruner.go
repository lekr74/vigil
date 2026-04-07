package housekeeping

import (
	"context"
	"log/slog"
	"time"

	"github.com/asrinfopro/vigil/internal/store"
)

type Pruner struct {
	store              store.HousekeepingStore
	auditRetentionDays int
	pruneInterval      time.Duration
}

func NewPruner(st store.HousekeepingStore, auditRetentionDays int, pruneIntervalSecs int) *Pruner {
	return &Pruner{
		store:              st,
		auditRetentionDays: auditRetentionDays,
		pruneInterval:      time.Duration(pruneIntervalSecs) * time.Second,
	}
}

func (p *Pruner) Start(ctx context.Context) {
	slog.Info("housekeeping: pruner started", "audit_retention_days", p.auditRetentionDays, "interval", p.pruneInterval)

	// Run once immediately
	p.prune()

	ticker := time.NewTicker(p.pruneInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("housekeeping: pruner stopped")
			return
		case <-ticker.C:
			p.prune()
		}
	}
}

func (p *Pruner) prune() {
	p.pruneAuditLog()
	p.pruneDiscoveredHosts()
	p.pruneActiveCheckResults()
	p.pruneStaleHostMetrics()
}

func (p *Pruner) pruneAuditLog() {
	rows, err := p.store.PruneAuditLog(p.auditRetentionDays)
	if err != nil {
		slog.Error("housekeeping: failed to prune audit_log", "error", err)
		return
	}
	if rows > 0 {
		slog.Info("housekeeping: pruned audit_log", "rows_deleted", rows)
	}
}

func (p *Pruner) pruneDiscoveredHosts() {
	rows, err := p.store.PruneDismissedDiscoveredHosts(7)
	if err != nil {
		slog.Error("housekeeping: failed to prune discovered_hosts", "error", err)
		return
	}
	if rows > 0 {
		slog.Info("housekeeping: pruned discovered_hosts", "rows_deleted", rows)
	}
}

func (p *Pruner) pruneStaleHostMetrics() {
	rows, err := p.store.DeleteStaleMetrics(24 * time.Hour)
	if err != nil {
		slog.Error("housekeeping: failed to prune stale host_metrics", "error", err)
		return
	}
	if rows > 0 {
		slog.Info("housekeeping: pruned stale host_metrics", "rows_deleted", rows)
	}
}

func (p *Pruner) pruneActiveCheckResults() {
	var totalDeleted int64
	for {
		rows, err := p.store.PurgeOldActiveCheckResults(30, 1000)
		if err != nil {
			slog.Error("housekeeping: failed to prune active_check_results", "error", err)
			return
		}
		totalDeleted += rows
		if rows < 1000 {
			break
		}
	}
	if totalDeleted > 0 {
		slog.Info("housekeeping: pruned active_check_results", "rows_deleted", totalDeleted)
	}
}
