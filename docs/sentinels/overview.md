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
- Results from all sources are stored together with a `sentinel_id` source marker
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

## Automated Deployment

Vigil integrates with GitLab CI/CD to fully automate sentinel deployment. The workflow:

1. Add a sentinel in the Web UI with its IP, SSH user, and architecture
2. Click **Deploy** — Vigil triggers a GitLab CI pipeline
3. The pipeline compiles the sentinel binary (amd64 + arm64), generates an Ansible inventory, and deploys via SSH

### Prerequisites

- A Linux machine reachable via SSH (e.g. connected to your ZeroTier network)
- The CI/CD SSH public key authorized on the target machine
- GitLab CI/CD configured with a **Trigger Token** (see below)

### Setup

#### 1. Configure GitLab in Vigil

In your `config.yaml`:

```yaml
gitlab:
  url: "https://gitlab.example.com"
  project_id: "group/vigil"  # or numeric ID
```

Then go to **Settings > Integrations** in the Web UI and configure the **Trigger Token**.

!!! tip "Creating a GitLab Trigger Token"
    In your GitLab project, go to **Settings > CI/CD > Pipeline trigger tokens > Add new token**. This token can only trigger pipelines — it has no access to code or project settings.

#### 2. Create the sentinel

In **Sentinels > + Add**, fill in:

| Field | Description |
|-------|-------------|
| Name | Unique identifier (e.g. `sentinel-paris`) |
| Display Name | Human-friendly name |
| Location | Geographic or logical location |
| IP Address | SSH-reachable IP (e.g. ZeroTier IP) |
| SSH User | User for SSH deployment (default: `root`) |
| Architecture | `amd64` or `arm64` |

A dedicated API token is automatically created and encrypted for deployment.

#### 3. Deploy

- **Single sentinel** — Click the deploy button (⚡) next to the sentinel
- **All sentinels** — Click **Deploy All** in the page header

Vigil triggers a GitLab pipeline that:

1. Compiles `vigil-sentinel` for both amd64 and arm64
2. Generates a dynamic Ansible inventory from sentinel data
3. Runs the Ansible playbook to install the binary, config, and systemd service

The pipeline URL is shown in a dialog so you can monitor progress.

### Manual Ansible deployment

If you prefer manual deployment, an Ansible playbook is provided at `deploy/playbook-sentinel.yml`. See [Deployment](../deployment.md) for details.

Variables per host:

| Variable | Description |
|----------|-------------|
| `sentinel_token` | API token for the sentinel |
| `sentinel_arch` | Architecture: `amd64` or `arm64` |
| `ansible_host` | SSH-reachable IP |
| `ansible_user` | SSH user |

## CI deployment through Vigil

For sentinels on networks reachable through the Vigil host, configure protected
GitLab variables `SENTINEL_SSH_VIA_VIGIL=true` and
`SENTINEL_SSH_KNOWN_HOSTS` containing verified SSH host keys for the sentinel
addresses and `DEPLOY_HOST`. The deployment uses `DEPLOY_USER@DEPLOY_HOST` as
an SSH jump host, with the existing `SSH_PRIVATE_KEY`. Host key verification is
strict on both connections; an unknown or changed key stops deployment.

`SENTINEL_DATA` still selects the names, hosts, SSH users, architectures and
optional deployment tokens. An empty token is only suitable for an installed
sentinel: its existing configuration and service options are retained while its
binary is upgraded. A new installation requires a token.
