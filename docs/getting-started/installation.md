# Installation

## Prerequisites

- **Go 1.25+** (for building from source)
- **fping** — required for the Ping active check plugin (`apt install fping` or `yum install fping`)
- No external database required — Vigil uses embedded SQLite

## Build from Source

```bash
git clone ssh://git@git.support123.fr/lekr/vigil.git
cd vigil
make build
```

This produces two binaries in `bin/`:

| Binary | Description |
|--------|-------------|
| `bin/vigil` | Main server (API + Web UI + metrics) |
| `bin/vigil-sentinel` | Sentinel agent for active checks |

## Run

```bash
# Copy and edit the config
cp config.example.yaml config.yaml

# Start the server
./bin/vigil -config config.yaml
```

The server listens on:

- `:8080` — Web UI and REST API
- `:9101` — Prometheus metrics

## Deploy with systemd

Service files are provided in `deploy/`:

```bash
sudo cp deploy/vigil.service /etc/systemd/system/
sudo systemctl enable --now vigil
```

See `deploy/Caddyfile` for a reverse-proxy example with Authentik forward auth.
