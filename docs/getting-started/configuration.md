# Configuration

Vigil is configured via a YAML file passed with `-config`.

## Example

```yaml
server:
  listen: "0.0.0.0:8080"
  metrics_listen: "0.0.0.0:9101"

database:
  driver: "sqlite"
  path: "/var/lib/vigil/vigil.db"
  dual_write: false
  postgres:
    host: "127.0.0.1"
    port: 5432
    database: "vigil"
    username: "vigil"
    password: ""
    sslmode: "prefer"
    max_open_conns: 25
    max_idle_conns: 10

timeseries:
  driver: "sqlite"
  influxdb:
    url: "http://127.0.0.1:8086"
    token: ""
    org: "support123"
    bucket: "vigil"
    retention: "30d"

auth:
  dev_mode: true   # Set false in production
  # oidc:
  #   issuer_url: "https://auth.example.com/application/o/vigil/"
  #   client_id: "vigil"
  #   client_secret: "secret"
  #   redirect_url: "https://vigil.example.com/auth/callback"
  #   cookie_secret: "64-hex-chars-here"

encryption_key: "32-hex-chars-here"

grafana:
  base_url: "https://grafana.example.com"
  org_id: 1

gitlab:
  url: "https://gitlab.example.com"
  project_id: "group/vigil"

housekeeping:
  prune_interval: 3600
  audit_retention_days: 90
```

## Reference

### `server`

| Key | Default | Description |
|-----|---------|-------------|
| `listen` | `0.0.0.0:8080` | Address for Web UI and API |
| `metrics_listen` | `0.0.0.0:9101` | Address for Prometheus metrics endpoint |

### `database`

| Key | Default | Description |
|-----|---------|-------------|
| `driver` | `sqlite` | Relational backend. Use `sqlite` or `postgres`. |
| `path` | `/var/lib/vigil/vigil.db` | SQLite database file path for legacy mode |
| `dual_write` | `false` | Reserved flag for future migration mode. Not active on this branch. |

When `driver=sqlite`, the database is created automatically on first run with WAL mode, foreign keys, and a 5-second busy timeout.

#### `database.postgres`

| Key | Default | Description |
|-----|---------|-------------|
| `host` | `127.0.0.1` | PostgreSQL host |
| `port` | `5432` | PostgreSQL port |
| `database` | `vigil` | Database name |
| `username` | `vigil` | Database user |
| `password` | — | Database password |
| `sslmode` | `prefer` | SSL mode for PostgreSQL connections |
| `max_open_conns` | `25` | Maximum open connections |
| `max_idle_conns` | `10` | Maximum idle connections |

### `timeseries`

| Key | Default | Description |
|-----|---------|-------------|
| `driver` | `sqlite` | Time-series backend. Use `sqlite` or `influxdb`. |

#### `timeseries.influxdb`

| Key | Default | Description |
|-----|---------|-------------|
| `url` | `http://127.0.0.1:8086` | InfluxDB base URL |
| `token` | — | InfluxDB API token |
| `org` | `support123` | InfluxDB organization |
| `bucket` | `vigil` | InfluxDB bucket |
| `retention` | `30d` | Target retention policy |

!!! info
    When `timeseries.driver=influxdb`, active check history is stored in InfluxDB. Current-state `host_metrics` remains in the relational backend on this branch so existing alert and dashboard queries keep working unchanged.

### `auth`

| Key | Default | Description |
|-----|---------|-------------|
| `dev_mode` | `false` | When `true`, bypasses auth and uses `dev` as username |

!!! warning
    Never enable `dev_mode` in production. It disables all authentication.

#### `auth.oidc`

OIDC authentication (Authentik, Authelia, Keycloak, etc.). When configured, `dev_mode` should be `false`.

See the [Authentication & Roles](authentication.md) guide for a full walkthrough with Authentik.

| Key | Default | Description |
|-----|---------|-------------|
| `issuer_url` | — | OIDC provider issuer URL |
| `client_id` | — | OAuth2 client ID |
| `client_secret` | — | OAuth2 client secret |
| `redirect_url` | — | Callback URL (e.g. `https://vigil.example.com/auth/callback`) |
| `cookie_secret` | — | 64 hex characters (32 bytes) for session cookie encryption |
| `admin_group` | — | OIDC group name for admin access. Users in this group get full access. Users not in this group can only view the status page (viewer role). If empty, all users are admins. |

### `encryption_key`

| Key | Default | Description |
|-----|---------|-------------|
| `encryption_key` | — | AES-256 key for encrypting sensitive data at rest (notification URLs). 32-byte hex string. |

When set, notification channel URLs are encrypted in the database using AES-256-GCM. If unset, URLs are stored in plaintext.

Generate a key:

```bash
openssl rand -hex 32
```

### `grafana`

Optional Grafana integration — embeds dashboard panels in the Web UI.

| Key | Default | Description |
|-----|---------|-------------|
| `base_url` | — | Grafana base URL (e.g. `https://grafana.example.com`) |
| `org_id` | `1` | Grafana organization ID |
| `dashboard_uid` | — | Dashboard UID for active checks panels |
| `public_dashboard_url` | — | Public dashboard URL (alternative to base_url) |

### `gitlab`

Optional GitLab CI/CD integration — enables automated sentinel deployment from the Web UI.

| Key | Default | Description |
|-----|---------|-------------|
| `url` | — | GitLab instance URL (e.g. `https://gitlab.example.com`) |
| `project_id` | — | Project path (e.g. `group/vigil`) or numeric ID |
| `ref` | `main` | Git ref for triggered pipelines |

The **trigger token** is stored securely in the database (encrypted with `encryption_key`) and configured via **Settings > Integrations** in the Web UI.

See [Sentinels — Automated Deployment](../sentinels/overview.md#automated-deployment) for the full setup guide.

### `housekeeping`

| Key | Default | Description |
|-----|---------|-------------|
| `prune_interval` | `3600` | How often the pruner runs (seconds) |
| `audit_retention_days` | `90` | Audit log entries older than this are deleted |
