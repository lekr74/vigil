# Storage Migration Phase 3

Date: `2026-04-07`

## Objective

Phase 3 moves active check history from the relational backend to InfluxDB while
keeping the relational runtime on `internal/store`.

This phase intentionally keeps:

- host, service, expectation, token, notification, and incident data in the
  relational backend
- active check definitions in the relational backend
- current-state host metrics in the relational backend

The goal is to split historical active check data first, without regressing the
dashboard, alerts, or existing joins.

## Branches

- `codex/storage-migration-prep`
  - VM preparation
  - target config shape
  - deployment notes
- `codex/store-interfaces`
  - storage abstraction layer
- `codex/postgres-backend`
  - PostgreSQL relational backend
- `codex/influxdb-backend`
  - InfluxDB-backed active check history

## Delivered In Phase 3

- Added a composite storage runtime under:
  - `internal/store/composite.go`
- Added an InfluxDB-backed active check history implementation under:
  - `internal/store/influx_active_checks.go`
- Added opt-in InfluxDB integration tests under:
  - `internal/store/influx_active_checks_integration_test.go`
- Updated `cmd/vigil` to support:
  - `database.driver=sqlite|postgres`
  - `timeseries.driver=sqlite|influxdb`

## Runtime Behavior

- `timeseries.driver=sqlite`
  - legacy behavior
  - active check history stays in the relational backend
- `timeseries.driver=influxdb`
  - active check history is written to and queried from InfluxDB
  - active check definitions still live in the relational backend
  - service availability is computed from InfluxDB history and mapped back onto
    the current relational topology
  - housekeeping no longer deletes old active check history rows when InfluxDB
    retention is in charge

Important:

- `host_metrics` remains relational in this phase by design
- this preserves current metric alert queries and dashboard joins
- migration of historical host metrics can be handled later without blocking the
  PostgreSQL + Influx cutover

## Validation Performed

Compile and package validation:

```bash
GOCACHE=/tmp/go-build-vigil go test ./internal/store ./cmd/vigil
GOCACHE=/tmp/go-build-vigil go test ./... -run '^$'
```

InfluxDB integration validation was run against `vigil.support123.fr` through a
local SSH tunnel and a dedicated test bucket `vigil-codex-test`:

```bash
ssh -o StrictHostKeyChecking=accept-new -N -L 58086:127.0.0.1:8086 root@vigil.support123.fr
GOCACHE=/tmp/go-build-vigil \
VIGIL_RUN_INFLUX_INTEGRATION=1 \
VIGIL_INFLUX_URL=http://127.0.0.1:58086 \
VIGIL_INFLUX_TOKEN='***' \
VIGIL_INFLUX_ORG=support123 \
VIGIL_INFLUX_BUCKET=vigil-codex-test \
go test ./internal/store -run TestCompositeStoreInfluxActiveChecksIntegration -v
```

This validates:

- composite store routing between relational and InfluxDB backends
- active check result writes to InfluxDB
- latest result reads, history reads, and per-source reads from InfluxDB
- service availability aggregation from InfluxDB against the current relational topology

## Residual Work Before Final Cutover

- implement the migration tool from legacy SQLite into:
  - PostgreSQL for relational data
  - InfluxDB for active check history
- decide whether host metric history also needs an InfluxDB backfill
- add deployment documentation for the final production config switch

## Exit Criteria For Phase 3

Phase 3 is considered complete when:

- `timeseries.driver=influxdb` works with the existing runtime
- active check history no longer depends on relational `active_check_results`
- a real InfluxDB instance has been exercised through the integration test suite
