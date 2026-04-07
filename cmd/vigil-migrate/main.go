package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"time"

	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/migration"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to target config file")
	sourceSQLite := flag.String("source-sqlite", "", "path to source sqlite database")
	truncateTarget := flag.Bool("truncate-target", false, "clear target PostgreSQL and InfluxDB before migration")
	allowNonEmptyTimeSeries := flag.Bool("allow-nonempty-timeseries", false, "allow active check history writes into a non-empty InfluxDB bucket")
	skipRelational := flag.Bool("skip-relational", false, "skip relational table copy")
	skipActiveHistory := flag.Bool("skip-active-check-history", false, "skip active check history migration")
	flag.Parse()

	if *sourceSQLite == "" {
		slog.Error("missing required flag", "flag", "source-sqlite")
		os.Exit(2)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load target config", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()

	report, err := migration.Run(ctx, migration.Options{
		SourceSQLitePath:        *sourceSQLite,
		TargetConfig:            cfg,
		TruncateTarget:          *truncateTarget,
		AllowNonEmptyTimeSeries: *allowNonEmptyTimeSeries,
		SkipRelational:          *skipRelational,
		SkipActiveCheckHistory:  *skipActiveHistory,
	})
	if err != nil {
		slog.Error("migration failed", "error", err)
		os.Exit(1)
	}

	printReport(report)
}

func printReport(report *migration.Report) {
	fmt.Printf("Migration completed\n")
	fmt.Printf("Source SQLite: %s\n", report.SourceSQLitePath)
	fmt.Printf("Relational driver: %s\n", report.RelationalDriver)
	fmt.Printf("Time-series driver: %s\n", report.TimeSeriesDriver)
	fmt.Printf("Started at: %s\n", report.StartedAt.Format(time.RFC3339))
	fmt.Printf("Finished at: %s\n", report.FinishedAt.Format(time.RFC3339))
	fmt.Printf("Duration: %s\n", report.FinishedAt.Sub(report.StartedAt).Round(time.Millisecond))

	if len(report.RelationalCounts) > 0 {
		fmt.Printf("\nRelational tables:\n")
		names := make([]string, 0, len(report.RelationalCounts))
		for name := range report.RelationalCounts {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Printf("- %s: %d\n", name, report.RelationalCounts[name])
		}
	}

	if report.ActiveCheckHistoryRows > 0 {
		fmt.Printf("\nActive check history rows: %d\n", report.ActiveCheckHistoryRows)
	}
}
