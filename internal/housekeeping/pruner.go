package housekeeping

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"
)

type Pruner struct {
	db                 *sql.DB
	auditRetentionDays int
	pruneInterval      time.Duration
}

func NewPruner(db *sql.DB, auditRetentionDays int, pruneIntervalSecs int) *Pruner {
	return &Pruner{
		db:                 db,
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
	query := fmt.Sprintf(
		"DELETE FROM audit_log WHERE created_at < datetime('now', '-%d days')",
		p.auditRetentionDays,
	)
	result, err := p.db.Exec(query)
	if err != nil {
		slog.Error("housekeeping: failed to prune audit_log", "error", err)
		return
	}
	rows, _ := result.RowsAffected()
	if rows > 0 {
		slog.Info("housekeeping: pruned audit_log", "rows_deleted", rows)
	}
}

func (p *Pruner) pruneDiscoveredHosts() {
	result, err := p.db.Exec(
		"DELETE FROM discovered_hosts WHERE dismissed = true AND first_seen < datetime('now', '-7 days')",
	)
	if err != nil {
		slog.Error("housekeeping: failed to prune discovered_hosts", "error", err)
		return
	}
	rows, _ := result.RowsAffected()
	if rows > 0 {
		slog.Info("housekeeping: pruned discovered_hosts", "rows_deleted", rows)
	}
}

func (p *Pruner) pruneStaleHostMetrics() {
	result, err := p.db.Exec(
		"DELETE FROM host_metrics WHERE updated_at < datetime('now', '-24 hours')",
	)
	if err != nil {
		slog.Error("housekeeping: failed to prune stale host_metrics", "error", err)
		return
	}
	rows, _ := result.RowsAffected()
	if rows > 0 {
		slog.Info("housekeeping: pruned stale host_metrics", "rows_deleted", rows)
	}
}

func (p *Pruner) pruneActiveCheckResults() {
	var totalDeleted int64
	for {
		result, err := p.db.Exec(`DELETE FROM active_check_results WHERE id IN (
			SELECT id FROM active_check_results WHERE timestamp < datetime('now', '-30 days') LIMIT 1000
		)`)
		if err != nil {
			slog.Error("housekeeping: failed to prune active_check_results", "error", err)
			return
		}
		rows, _ := result.RowsAffected()
		totalDeleted += rows
		if rows < 1000 {
			break
		}
	}
	if totalDeleted > 0 {
		slog.Info("housekeeping: pruned active_check_results", "rows_deleted", totalDeleted)
	}
}
