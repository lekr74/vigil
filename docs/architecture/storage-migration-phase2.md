# Storage Migration Phase 2

Date: `2026-04-07`

## Objective

Phase 2 moves Vigil from the legacy SQLite-only runtime to a PostgreSQL-backed runtime through `internal/store`.

This phase does **not** enable InfluxDB yet.

## Branches

- `codex/storage-migration-prep`
  - VM preparation
  - target config shape
  - deployment notes
- `codex/store-interfaces`
  - storage abstraction layer
- `codex/postgres-backend`
  - PostgreSQL backend implementation

## Delivered In Phase 2

- Added PostgreSQL store implementation under:
  - `internal/store/postgres_base.go`
  - `internal/store/postgres_relational.go`
  - `internal/store/postgres_runtime.go`
- Added PostgreSQL driver configuration in `internal/config`
- Added `database.driver=postgres`
- Added PostgreSQL connection settings under `database.postgres`
- Switched `cmd/vigil` to open the configured relational backend at startup

## Current Runtime Behavior

- `database.driver=sqlite`
  - legacy mode
  - full runtime stays on SQLite
- `database.driver=postgres`
  - full runtime uses PostgreSQL on this branch
  - this includes current historical data tables as well

Important:

- `timeseries.driver=influxdb` is still unsupported on this branch
- the `timeseries` block remains in config for Phase 3
- until Phase 3 lands, PostgreSQL stores both relational data and the current history tables

## Validation Performed

Commands validated during this phase:

```bash
GOCACHE=/tmp/go-build-vigil go test ./internal/store ./internal/config ./cmd/vigil
GOCACHE=/tmp/go-build-vigil go test ./... -run '^$'
```

This validates:

- package compilation
- store interface satisfaction
- runtime wiring for `cmd/vigil`

## Residual Work Before Phase 3

- add integration tests against a real PostgreSQL instance
- validate data migration from legacy SQLite into PostgreSQL
- move historical active check data and host metrics to InfluxDB
- stop treating PostgreSQL as the temporary store for historical data

## Exit Criteria For Phase 2

Phase 2 is considered complete when:

- the app can open and use PostgreSQL via `database.driver=postgres`
- runtime code uses the PostgreSQL store through `internal/store`
- SQLite is no longer required for the relational runtime path
