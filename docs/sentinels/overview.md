# Sentinels

Sentinels are lightweight remote agents that execute active checks from distributed locations. They pull their configuration from the Vigil server, run checks locally, and push results back.

## Architecture

```
                        ┌──────────────────┐
                        │   Vigil Server   │
                        │  (central hub)   │
                        └──────┬───────────┘
                               │ HTTPS API
              ┌────────────────┼────────────────┐
              │                │                │
       ┌──────▼──────┐ ┌──────▼──────┐ ┌──────▼──────┐
       │ Sentinel EU │ │ Sentinel US │ │ Sentinel AP │
       │  (Paris)    │ │  (Virginia) │ │  (Tokyo)    │
       └─────────────┘ └─────────────┘ └─────────────┘
```

- The **server** continues executing all active checks in parallel
- Each **sentinel** also executes all enabled active checks (by default)
- Results from all sources are stored in the same `active_check_results` table with a `sentinel_id` field
- You can exclude specific checks per sentinel using **exclusions**

## Setup

### 1. Build the sentinel binary

```bash
make build
# Produces: bin/vigil-sentinel
```

### 2. Create a sentinel on the server

In the Web UI, go to **Sentinels** and click **+ Add Sentinel**. Provide:

| Field | Description |
|-------|-------------|
| Name | Unique identifier (e.g. `sentinel-eu-west`) |
| Display Name | Human-friendly name |
| Location | Geographic or logical location |
| IP | (optional) IP address for push-registration |

A dedicated API token is automatically created (named `sentinel:<name>`). Copy the token — it's only shown once.

!!! tip "Push registration"
    If you provide the sentinel's IP address, Vigil will attempt to push the configuration directly to `http://<ip>:8080/setup`. The sentinel binary starts in setup mode when it has no token configured.

### 3. Configure the sentinel

Create a config file (e.g. `/etc/vigil-sentinel/config.yaml`):

```yaml
vigil:
  url: "https://vigil.example.com"
  token: "vigil_abc123..."

sentinel:
  name: "sentinel-eu-west"
  poll_interval: 60  # seconds (minimum: 10)
```

| Key | Default | Description |
|-----|---------|-------------|
| `vigil.url` | — | URL of the Vigil server (required) |
| `vigil.token` | — | API token for authentication (required) |
| `sentinel.name` | — | Must match the name registered on the server (required) |
| `sentinel.poll_interval` | `60` | How often to pull config and run checks (seconds, min: 10) |

### 4. Run the sentinel

```bash
./vigil-sentinel -config /etc/vigil-sentinel/config.yaml
```

Or deploy as a systemd service:

```ini
[Unit]
Description=Vigil Sentinel
After=network.target

[Service]
ExecStart=/usr/local/bin/vigil-sentinel -config /etc/vigil-sentinel/config.yaml
Restart=always
User=vigil-sentinel

[Install]
WantedBy=multi-user.target
```

## How sentinels work

### Pull loop

Every `poll_interval` seconds, the sentinel:

1. **Fetches config** — `GET /api/v1/sentinel/config?name=<name>` returns all enabled active checks (minus exclusions)
2. **Executes checks** — Runs each check using the same plugin system as the server (HTTP, TCP, Ping, DNS, TLS)
3. **Pushes results** — `POST /api/v1/sentinel/results` sends all results in a single batch
4. **Updates last_seen** — The server records when each sentinel last communicated

### Authentication

Sentinels authenticate using standard API tokens (Bearer authentication). The token is created automatically when you add a sentinel in the UI.

```
Authorization: Bearer vigil_abc123...
```

### Security

- Sentinels only receive active check configurations they need — no access to other data
- Check configs with encrypted fields are decrypted server-side before being sent
- Each sentinel validates it belongs to the token's user before accepting requests

## Exclusions

By default, every sentinel runs every enabled active check. You can exclude specific checks from a sentinel:

### Via API

```bash
# List exclusions
curl -H "Authorization: Bearer $TOKEN" \
  https://vigil.example.com/api/v1/sentinels/1/exclusions

# Add exclusion
curl -X POST -H "Authorization: Bearer $TOKEN" \
  -d '{"check_id": 42}' \
  https://vigil.example.com/api/v1/sentinels/1/exclusions

# Remove exclusion
curl -X DELETE -H "Authorization: Bearer $TOKEN" \
  https://vigil.example.com/api/v1/sentinels/1/exclusions/42
```

## Monitoring sentinels

- The **Sentinels** page in the Web UI shows all sentinels with their last seen time and status
- Check results from sentinels appear alongside server results in the active check detail view, labeled with the sentinel name
- The `last_seen` timestamp helps detect unresponsive sentinels

## Deployment with Ansible

An Ansible playbook is provided at `deploy/playbook-sentinel.yml` for automated deployment to remote hosts. See [Deployment](../deployment.md) for details.
