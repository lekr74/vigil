# Storage Migration Phase 4

Date: `2026-04-07`

## Objective

Phase 4 delivers the cutover tooling and procedure required to move an existing
SQLite deployment onto:

- PostgreSQL for relational data
- InfluxDB for active check history

This phase is the operational bridge between the earlier runtime refactors and
the real production migration.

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
- `codex/storage-migration-cutover`
  - migration tool
  - cutover documentation

## Delivered In Phase 4

- Added the cutover CLI:
  - `cmd/vigil-migrate/main.go`
- Added migration logic under:
  - `internal/migration/migrate.go`
- Added an opt-in end-to-end migration integration test:
  - `internal/migration/migrate_integration_test.go`
- Added deployment support so the migration binary is shipped to the VM:
  - `.gitlab-ci.yml`
  - `deploy/playbook.yml`
- Hardened InfluxDB history writes so result rows remain unique even when
  multiple rows share the same timestamp:
  - `internal/store/influx_active_checks.go`

## Migration Tool Behavior

`vigil-migrate` works as follows:

- reads the source SQLite database in read-only mode
- requires `database.driver=postgres` in the target config
- supports:
  - `timeseries.driver=sqlite`
  - `timeseries.driver=influxdb`
- copies relational tables into PostgreSQL with original IDs preserved
- copies `active_check_results` into:
  - PostgreSQL when `timeseries.driver=sqlite`
  - InfluxDB when `timeseries.driver=influxdb`
- skips relational `active_check_results` on an InfluxDB target by design

Important:

- the migration is not cross-database atomic between PostgreSQL and InfluxDB
- reruns must therefore start from empty targets or use `-truncate-target`
- `host_metrics` remains relational on purpose in this phase
- production fallback is `timeseries.driver=sqlite` when the target InfluxDB
  instance is not able to sustain write/query load during cutover

## Validation Performed

Compile and package validation:

```bash
GOCACHE=/tmp/go-build-vigil go test ./internal/migration ./internal/store ./cmd/vigil-migrate
GOCACHE=/tmp/go-build-vigil go test ./... -run '^$'
```

End-to-end cutover validation was executed against:

- PostgreSQL test database: `vigil_codex_test`
- InfluxDB test bucket: `vigil-codex-test`

Manual validation command:

```bash
GOCACHE=/tmp/go-build-vigil \
go run ./cmd/vigil-migrate \
  -config /tmp/vigil-migrate-target.yaml \
  -source-sqlite /tmp/vigil-migrate-source.db \
  -truncate-target
```

Opt-in integration test:

```bash
ssh -o StrictHostKeyChecking=accept-new -N -L 55432:127.0.0.1:5432 root@vigil.support123.fr
ssh -o StrictHostKeyChecking=accept-new -N -L 58086:127.0.0.1:8086 root@vigil.support123.fr
GOCACHE=/tmp/go-build-vigil \
VIGIL_RUN_POSTGRES_INTEGRATION=1 \
VIGIL_RUN_INFLUX_INTEGRATION=1 \
VIGIL_POSTGRES_PASSWORD='***' \
VIGIL_POSTGRES_HOST=127.0.0.1 \
VIGIL_POSTGRES_PORT=55432 \
VIGIL_POSTGRES_DB=vigil_codex_test \
VIGIL_POSTGRES_USER=vigil \
VIGIL_POSTGRES_SSLMODE=disable \
VIGIL_INFLUX_URL=http://127.0.0.1:58086 \
VIGIL_INFLUX_TOKEN='***' \
VIGIL_INFLUX_ORG=support123 \
VIGIL_INFLUX_BUCKET=vigil-codex-test \
go test ./internal/migration -run TestRunMigratesSQLiteToPostgresAndInflux -v
```

This validates:

- source SQLite reading in real conditions
- PostgreSQL target truncation and copy
- InfluxDB bucket cleanup and history backfill
- final runtime readability through the composite store

During the real production cutover on `2026-04-07`, PostgreSQL migration
completed successfully, but the target VM InfluxDB instance initially timed out
even on unitary active-check history writes and queries.

The root cause was a corrupt historical bucket (`vigil`) whose TSM shard kept
retrying a failing compaction plan in a tight loop. The temporary rollback path
was exercised first:

- production was switched to `database.driver=postgres`
- production was temporarily switched to `timeseries.driver=sqlite`

Once the corrupt bucket data and WAL were quarantined outside the InfluxDB
engine path, the service recovered. A fresh bucket was created and the SQLite
history backfill was relaunched.

However, the production runtime then exposed a second issue: the current
application read path executed too many heavy InfluxDB queries for dashboard
and metrics workloads. Under real production traffic, those queries caused
repeated read timeouts even after the corrupt bucket had been removed.

The final remediation on `2026-04-07` was:

- add a dedicated `active_check_latest` measurement for hot-path reads
- keep full history in `active_check_results`
- route per-source metrics reads to the lightweight measurement
- keep detailed last-result pages on the historical query path
- clean the transitional `active_check_latest` data from the production bucket
  before re-enabling InfluxDB

The final production state on `2026-04-07` is therefore:

- `database.driver=postgres`
- `timeseries.driver=influxdb`

This means:

- PostgreSQL migration is complete and active in production
- InfluxDB is installed, repaired, and active in production
- active check history remains in InfluxDB
- hot-path metrics reads no longer scan the full historical measurement

## Exit Criteria

Phase 4 is considered complete when:

- `vigil-migrate` can move a SQLite deployment into PostgreSQL + InfluxDB
- the binary is shipped by CI/CD and deployed onto the VM
- the cutover procedure is documented and reproducible
