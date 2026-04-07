# Storage Migration Phase 1

Date: `2026-04-07`

## Objective

Phase 1 isolates the application runtime from direct `*sql.DB` usage so the storage backend can be swapped later without rewriting the business logic again.

This phase does **not** introduce PostgreSQL or InfluxDB yet.
It creates the abstraction layer required for:

- Phase 2: relational backend on PostgreSQL
- Phase 3: time-series backend on InfluxDB
- Phase 4: migration, dual-write, rollout

## Branches

- `codex/storage-migration-prep`
  - VM/bootstrap preparation
  - target config shape for PostgreSQL + InfluxDB
  - deployment notes
- `codex/store-interfaces`
  - Phase 1 application refactor
  - `internal/store` abstraction layer

## Delivered In Phase 1

- Added `internal/store` with:
  - shared model aliases
  - `RelationalStore`
  - `TimeSeriesStore`
  - `Store`
  - `OpenedStore`
  - narrow interfaces for auth, correlation, notifications, housekeeping
- Added SQLite adapter in `internal/store/sqlite.go`
- Rewired runtime entrypoint to instantiate and pass a store
- Rewired these components to use store interfaces instead of raw SQL:
  - `internal/auth`
  - `internal/checker`
  - `internal/notifications`
  - `internal/housekeeping`
  - `internal/api`
  - `internal/metrics`

## Transitional Compatibility

One temporary compatibility hook remains:

- `internal/api.Server` still exposes `DB *sql.DB`

Reason:

- API tests still seed data directly with the legacy `internal/db` helpers and, in a few cases, direct SQL.
- Runtime handlers and web pages now use `Store`.

This means:

- production code is now routed through `Store`
- tests still have an escape hatch during the migration window

## Validation Performed

Commands validated during this phase:

```bash
GOCACHE=/tmp/go-build-vigil go test ./internal/store
GOCACHE=/tmp/go-build-vigil go test ./internal/metrics ./internal/store ./internal/notifications ./internal/auth ./internal/housekeeping ./cmd/vigil
GOCACHE=/tmp/go-build-vigil go test ./internal/api -run '^$'
GOCACHE=/tmp/go-build-vigil go test ./internal/checker -run '^$'
GOCACHE=/tmp/go-build-vigil go test ./internal/checker -run TestCorrelate
```

Sandbox limitation observed here:

- tests using `httptest.NewServer(...)` fail in this environment because local TCP bind on `[::1]` is blocked

## Residual Work Before Phase 2

- remove the transitional `Server.DB` escape hatch once API tests no longer need it
- narrow some broad `store.Store` dependencies into smaller interfaces where useful
- add PostgreSQL implementation under `internal/store`
- split time-series persistence into InfluxDB-backed implementation

## Exit Criteria For Phase 1

Phase 1 is considered complete when:

- runtime code outside `internal/db` no longer depends on `*sql.DB`
- the SQLite backend is reachable only through `internal/store`
- the app remains buildable and testable with the existing SQLite path
