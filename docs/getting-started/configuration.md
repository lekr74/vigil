# Configuration

Vigil is configured via a YAML file passed with `-config`.

## Example

```yaml
server:
  listen: ":8080"

database:
  path: "vigil.db"

metrics:
  listen: ":9101"

auth:
  header_username: "X-Authentik-Username"
  dev_mode: true   # Set false in production

housekeeping:
  interval: "1h"
  audit_retention_days: 90
```

## Reference

### `server`

| Key | Default | Description |
|-----|---------|-------------|
| `listen` | `:8080` | Address for Web UI and API |

### `database`

| Key | Default | Description |
|-----|---------|-------------|
| `path` | `vigil.db` | SQLite database file path |

The database is created automatically on first run with WAL mode, foreign keys, and a 5-second busy timeout.

### `metrics`

| Key | Default | Description |
|-----|---------|-------------|
| `listen` | `:9101` | Address for Prometheus metrics endpoint |

### `auth`

| Key | Default | Description |
|-----|---------|-------------|
| `header_username` | `X-Authentik-Username` | HTTP header containing the authenticated username |
| `dev_mode` | `false` | When `true`, bypasses auth and uses `dev` as username |

!!! warning
    Never enable `dev_mode` in production. It disables all authentication.

### `housekeeping`

| Key | Default | Description |
|-----|---------|-------------|
| `interval` | `1h` | How often the pruner runs |
| `audit_retention_days` | `90` | Audit log entries older than this are deleted |
