# Vigil — Plan d'implémentation pour Claude Code

## Contexte

Vigil est un outil de **source of truth** pour tracker tous les services/hosts déployés sur notre infrastructure. L'outil centralise la connaissance de chaque host et vérifie automatiquement sa présence dans différents systèmes (monitoring, VPN, bastion, etc.).

**C'est Vigil qui fait autorité** : on y déclare les hosts et ce qu'on attend pour chacun, puis Vigil va vérifier automatiquement si la réalité correspond.

Au-delà de l'inventaire, Vigil peut aussi **tester activement les services** via un système de plugins (checks DNS, HTTP, TCP, TLS...) exécutés depuis des **Sentinelles** — des sondes distribuées déployées à différents endroits du réseau.

### Vocabulaire

- **Vigie** : l'instance centrale de Vigil (cerveau, API, dashboard)
- **Sentinelle** : agent léger déployé à un point du réseau, exécute les active checks et remonte les résultats à la Vigie
- **Provider** : module qui interroge un système externe pour vérifier qu'un host y est enregistré (check passif)
- **Plugin** : module qui teste activement un service sur un host (check actif : dig, curl, tcp connect...)

## Stack technique

- **Langage** : Go (binaire unique, performant, facile à déployer)
- **Base de données** : SQLite pour les données relationnelles (source of truth)
- **Métriques temporelles** : Endpoint `/metrics` Prometheus (scrapé par un Prometheus existant)
- **Graphes historiques** : Panels Grafana embarqués en iframe (Public Dashboards) dans la WebUI
- **API** : REST avec chi
- **Frontend** : HTML/CSS/JS simple servi par le binaire Go (templates `html/template`), style avec Pico CSS
- **Config** : YAML
- **Auth** : Forward auth via Authentik (derrière Caddy en reverse proxy)
- **Déploiement** : binaire unique + systemd unit + Caddyfile
tiens, 
## Philosophie de stockage

**SQLite** = source of truth et état courant. Contient les données relationnelles (hosts, services, groups, expectations, aliases, audit) et le dernier état connu de chaque check (`check_latest`).

**Prometheus** = historique temporel. Vigil expose un `/metrics` que Prometheus scrape. Toute l'historisation (évolution des gaps, transitions de statut, durée des checks, latence des active checks) est déléguée à Prometheus. Pas de table d'historique dans SQLite, pas de rétention à gérer.

**Grafana** = visualisation historique. Les graphes dans la WebUI de Vigil sont des panels Grafana embarqués en iframe via **Public Dashboards**. Zéro code de graphing à écrire, on profite de toute la puissance de Grafana. L'utilisation de Public Dashboards évite les problèmes d'authentification et de cookies tiers dans les iframes.

## Architecture globale

```
Internet
   │
   ▼
┌─────────┐     forward_auth      ┌───────────┐
│  Caddy  │ ◄──────────────────► │  Authentik │
│  :443   │                       └───────────┘
└────┬────┘
     │ proxy_pass (+ X-authentik-username headers)
     ▼
┌──────────────────┐
│   Vigil (Vigie)  │
│      :8080       │
│                  │──── /metrics ────► Prometheus ────► Grafana
│   ┌────────┐     │                                      │
│   │ SQLite │     │     checks passifs (providers)       │
│   └────────┘     │──────────────────────────┐           │
│                  │                          ▼           │
│                  │    ┌─────────────────────────────┐   │
│                  │    │ LibreNMS │ ZeroTier │ Prom. │   │
│                  │    │ Bastion  │ Grafana  │       │   │
│                  │    └─────────────────────────────┘   │
│                  │                                      │
│                  │◄── public dashboard iframes ─────────┘
│                  │
│                  │     checks actifs (sentinelles)
│                  │◄─────────────────────────────────┐
└──────────────────┘                                  │
                         ┌────────────┬───────────────┤
                         │            │               │
                  ┌──────▼───┐ ┌─────▼──────┐ ┌──────▼─────┐
                  │Sentinelle│ │ Sentinelle │ │ Sentinelle │
                  │ Paris DC │ │  Home Lab  │ │  Cloud EU  │
                  └──────────┘ └────────────┘ └────────────┘
```

```
vigil/
├── cmd/
│   ├── vigil/
│   │   └── main.go                 # Entry point Vigie
│   └── vigil-sentinel/
│       └── main.go                 # Entry point Sentinelle
├── internal/
│   ├── config/
│   │   └── config.go               # Parsing config YAML
│   ├── db/
│   │   ├── db.go                   # Init SQLite, migrations, WAL mode
│   │   └── models.go               # Structs Go ↔ DB
│   ├── auth/
│   │   └── middleware.go           # Lecture headers Authentik
│   ├── metrics/
│   │   └── metrics.go              # Métriques Prometheus (providers + active checks)
│   ├── api/
│   │   ├── router.go               # Routes API REST
│   │   ├── handlers_hosts.go       # CRUD hosts
│   │   ├── handlers_services.go    # CRUD service definitions
│   │   ├── handlers_groups.go      # CRUD service groups
│   │   ├── handlers_checks.go      # Résultats des checks
│   │   ├── handlers_active.go      # Config et résultats des active checks
│   │   ├── handlers_sentinels.go   # Gestion des sentinelles
│   │   └── handlers_dashboard.go   # Données pour le dashboard
│   ├── checker/
│   │   ├── checker.go              # Orchestrateur des checks passifs (providers)
│   │   └── scheduler.go            # Planification périodique
│   ├── providers/
│   │   ├── provider.go             # Interface commune
│   │   ├── librenms.go
│   │   ├── zerotier.go
│   │   ├── prometheus.go
│   │   ├── grafana.go
│   │   └── bastion.go
│   ├── plugins/
│   │   ├── plugin.go               # Interface commune des active checks
│   │   ├── dns_check.go
│   │   ├── http_check.go
│   │   ├── tcp_check.go
│   │   ├── tls_check.go
│   │   └── ping_check.go
│   ├── sentinel/
│   │   ├── agent.go                # Logique de la sentinelle (poll, exécute, remonte)
│   │   └── api.go                  # Endpoints pour recevoir les résultats
│   ├── housekeeping/
│   │   └── pruner.go               # Nettoyage périodique (audit log, discovered hosts)
│   └── web/
│       ├── templates/
│       │   ├── layout.html
│       │   ├── dashboard.html
│       │   ├── hosts.html
│       │   ├── host_detail.html    # Inclut les iframes Grafana Public Dashboard
│       │   ├── groups.html
│       │   └── sentinels.html
│       └── static/
│           ├── style.css
│           └── app.js
├── deploy/
│   ├── Caddyfile
│   ├── vigil.service
│   ├── vigil-sentinel.service
│   ├── prometheus-scrape.yaml
│   ├── prometheus-alerts.yaml
│   └── grafana-dashboard.json
├── config.example.yaml
├── sentinel-config.example.yaml
├── go.mod
├── go.sum
├── Makefile
└── README.md
```

---

## Conventions de code et d'ingénierie

### Go

- Go 1.22+
- `chi` pour le routeur HTTP
- SQLite via `modernc.org/sqlite` (pure Go, pas de CGO)
- Métriques via `github.com/prometheus/client_golang/prometheus`
- Config YAML via `gopkg.in/yaml.v3`
- Logs via `log/slog`
- Pas de ORM, SQL direct avec `database/sql`
- CSS : Pico CSS
- Makefile : `build`, `run`, `test`, `lint`, `clean`

### Sécurité SQL

**OBLIGATOIRE** : toujours utiliser des **prepared statements** (`db.Query("SELECT ... WHERE id = ?", id)`) et ne **jamais** construire de requêtes SQL par concaténation de strings (`fmt.Sprintf("... WHERE id = %d", id)`). Ceci s'applique à tous les handlers, pas d'exception.

Les entrées utilisateur (hostname, tags, descriptions, configs JSON) doivent être validées côté handler avant insertion :
- `hostname` : alphanumérique + tirets + points, max 253 caractères
- `tags` : JSON array valide
- `config` : JSON objet valide
- Les champs texte libres (description, display_name) : max 1000 caractères

### Gestion des erreurs

Pattern standard Go. Les erreurs sont wrappées avec du contexte et remontées :

```go
// Dans les couches basses (db, providers) :
if err != nil {
    return fmt.Errorf("librenms: failed to fetch devices: %w", err)
}

// Dans les handlers API : logger l'erreur complète, retourner un JSON propre au client
slog.Error("failed to list hosts", "error", err, "handler", "ListHosts")
http.Error(w, `{"error": "internal server error"}`, http.StatusInternalServerError)
```

Codes HTTP cohérents :
- `200` : succès
- `201` : création réussie
- `400` : requête invalide (validation échouée, JSON malformé)
- `404` : ressource non trouvée
- `409` : conflit (hostname déjà existant)
- `500` : erreur interne

Toutes les réponses d'erreur API sont en JSON : `{"error": "message lisible"}`.

Logs structurés via `slog` avec niveaux : `Info` pour les opérations normales, `Warn` pour les situations récupérables, `Error` pour les erreurs.

### Tests

Tests unitaires avec le package `testing` standard de Go. Pas de framework de test externe.

Couverture minimale attendue :
- **Couche DB** : tests avec une SQLite in-memory (`:memory:`) pour vérifier les migrations, CRUD, et contraintes (unicité, foreign keys)
- **Handlers API** : tests avec `httptest.NewServer` et des requêtes HTTP réelles contre l'API
- **Providers** (Phase 2+) : tests avec des réponses HTTP mockées (`httptest.NewServer` simulant l'API LibreNMS, etc.)
- **Plugins** (Phase 3+) : tests unitaires de la logique de parsing des résultats
- **Corrélation** (Phase 2+) : tests du matching hostname → alias → IP

Pattern de test :

```go
func TestCreateHost(t *testing.T) {
    db := setupTestDB(t)        // SQLite :memory: avec migrations
    defer db.Close()
    
    // ... test ...
}
```

`make test` doit passer à tout moment. `make lint` utilise `golangci-lint`.

---

## Phase 1 — Fondations (COMMENCER ICI)

### Objectif
Mettre en place le squelette : DB, modèle de données (y compris service groups), API CRUD, endpoint métriques Prometheus, auth via headers, housekeeping, et un dashboard basique. **Aucun provider ni plugin pour l'instant.**

### 1.1 — Modèle de données SQLite

```sql
-- ============================================================
-- SOURCE OF TRUTH
-- ============================================================

CREATE TABLE hosts (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    hostname        TEXT UNIQUE NOT NULL,
    display_name    TEXT,
    description     TEXT,
    tags            TEXT,           -- JSON array, ex: ["gpu", "compute", "prod"]
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE service_groups (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT UNIQUE NOT NULL,
    display_name    TEXT,
    description     TEXT,
    icon            TEXT,
    sort_order      INTEGER DEFAULT 0,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE service_definitions (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT UNIQUE NOT NULL,
    type            TEXT NOT NULL,
    category        TEXT NOT NULL DEFAULT 'provider',  -- "provider" ou "active"
    group_id        INTEGER REFERENCES service_groups(id) ON DELETE SET NULL,
    display_name    TEXT,
    config          TEXT,
    enabled         BOOLEAN DEFAULT true,
    check_interval  INTEGER DEFAULT 300,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE host_expectations (
    host_id         INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    expected        BOOLEAN DEFAULT true,
    PRIMARY KEY (host_id, service_id)
);

CREATE TABLE host_aliases (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id         INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
    alias           TEXT NOT NULL,
    source          TEXT,
    UNIQUE(alias, source)
);

-- ============================================================
-- ÉTAT COURANT
-- ============================================================

CREATE TABLE check_latest (
    host_id         INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    present         BOOLEAN NOT NULL,
    metadata        TEXT,
    checked_at      TIMESTAMP,
    PRIMARY KEY (host_id, service_id)
);

CREATE TABLE active_check_latest (
    host_id         INTEGER REFERENCES hosts(id) ON DELETE CASCADE,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    sentinel_id     INTEGER REFERENCES sentinels(id) ON DELETE CASCADE,
    success         BOOLEAN NOT NULL,
    latency_ms      REAL,
    message         TEXT,
    metadata        TEXT,
    checked_at      TIMESTAMP,
    PRIMARY KEY (host_id, service_id, sentinel_id)
);

-- ============================================================
-- SENTINELLES
-- ============================================================

CREATE TABLE sentinels (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT UNIQUE NOT NULL,
    display_name    TEXT,
    location        TEXT,
    auth_token      TEXT NOT NULL,
    last_seen       TIMESTAMP,
    enabled         BOOLEAN DEFAULT true,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE sentinel_assignments (
    sentinel_id     INTEGER REFERENCES sentinels(id) ON DELETE CASCADE,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    PRIMARY KEY (sentinel_id, service_id)
);

-- ============================================================
-- DISCOVERED
-- ============================================================

CREATE TABLE discovered_hosts (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    identifier      TEXT NOT NULL,
    service_id      INTEGER REFERENCES service_definitions(id) ON DELETE CASCADE,
    metadata        TEXT,
    first_seen      TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    dismissed       BOOLEAN DEFAULT false,
    UNIQUE(identifier, service_id)
);

-- ============================================================
-- AUDIT
-- ============================================================

CREATE TABLE audit_log (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    username        TEXT,
    action          TEXT NOT NULL,
    target          TEXT,
    details         TEXT,
    created_at      TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- ============================================================
-- INDEX
-- ============================================================

CREATE INDEX idx_hosts_tags ON hosts(tags);
CREATE INDEX idx_check_latest_present ON check_latest(present);
CREATE INDEX idx_check_latest_service ON check_latest(service_id);
CREATE INDEX idx_active_check_latest_service ON active_check_latest(service_id);
CREATE INDEX idx_active_check_latest_sentinel ON active_check_latest(sentinel_id);
CREATE INDEX idx_host_aliases_alias ON host_aliases(alias);
CREATE INDEX idx_host_expectations_service ON host_expectations(service_id);
CREATE INDEX idx_service_definitions_group ON service_definitions(group_id);
CREATE INDEX idx_service_definitions_category ON service_definitions(category);
CREATE INDEX idx_audit_log_created_at ON audit_log(created_at);
CREATE INDEX idx_audit_log_username ON audit_log(username);
CREATE INDEX idx_discovered_hosts_dismissed ON discovered_hosts(dismissed);
CREATE INDEX idx_sentinels_enabled ON sentinels(enabled);
```

### 1.2 — Configuration SQLite (CRITIQUE)

```go
// internal/db/db.go

// DSN OBLIGATOIRE avec ces pragmas :
dsn := "file:/var/lib/vigil/vigil.db?_journal_mode=wal&_busy_timeout=5000&_foreign_keys=on"

db, err := sql.Open("sqlite", dsn)
if err != nil {
    return fmt.Errorf("db: failed to open: %w", err)
}

// Pool configuré pour SQLite :
db.SetMaxOpenConns(1)        // UNE connexion écriture pour éviter "database is locked"
db.SetMaxIdleConns(1)
db.SetConnMaxLifetime(0)     // Pas de timeout

// Vérification au démarrage :
var journalMode string
db.QueryRow("PRAGMA journal_mode").Scan(&journalMode)
if journalMode != "wal" {
    return fmt.Errorf("db: WAL mode not active, got %s", journalMode)
}
slog.Info("database opened", "path", cfg.Database.Path, "journal_mode", journalMode)
```

### 1.3 — Housekeeping

```go
// internal/housekeeping/pruner.go
// Goroutine qui tourne périodiquement :
// 1. DELETE FROM audit_log WHERE created_at < datetime('now', '-{retention_days} days')
// 2. DELETE FROM discovered_hosts WHERE dismissed = true AND first_seen < datetime('now', '-7 days')
// Logge le nombre de lignes supprimées via slog.Info
```

```yaml
housekeeping:
  audit_retention_days: 90
  prune_interval: 3600
```

### 1.4 — Endpoint Prometheus `/metrics`

Utiliser `github.com/prometheus/client_golang/prometheus`.

```
# ============================================================
# MÉTRIQUES PROVIDERS (checks passifs)
# ============================================================

vigil_host_service_present{hostname="srv-gpu-04", service="librenms", group="compute"} 1
vigil_host_service_gap{hostname="srv-gpu-04", service="zerotier", group="network"} 1
vigil_host_service_last_check_timestamp{hostname="srv-gpu-04", service="librenms"} 1708905600

# ============================================================
# MÉTRIQUES ACTIVE CHECKS
# ============================================================

vigil_active_check_success{hostname="dns-01", check="dns", sentinel="paris-dc", group="dns"} 1
vigil_active_check_latency_ms{hostname="dns-01", check="dns", sentinel="paris-dc"} 12
vigil_active_check_tls_days_remaining{hostname="proxy-01", sentinel="paris-dc"} 45

# ============================================================
# MÉTRIQUES GLOBALES
# ============================================================

vigil_hosts_total 47
vigil_services_total 12
vigil_service_groups_total 4
vigil_expectations_total 189
vigil_gaps_total 3
vigil_discovered_hosts_total 5

vigil_service_hosts_present{service="librenms"} 45
vigil_service_hosts_expected{service="librenms"} 47

vigil_group_gaps_total{group="dns"} 0
vigil_group_gaps_total{group="proxies"} 2

vigil_check_duration_seconds{service="librenms"} 1.23
vigil_check_last_run_timestamp{service="librenms"} 1708905600
vigil_check_errors_total{service="librenms"} 0

# ============================================================
# MÉTRIQUES SENTINELLES
# ============================================================

vigil_sentinels_total 3
vigil_sentinel_last_seen_timestamp{sentinel="paris-dc"} 1708905600
vigil_sentinel_checks_total{sentinel="paris-dc"} 156
```

**Note cardinalité** : N hosts × M services × S sentinelles ≈ 1-2k séries pour 100 hosts, 10 services, 3 sentinelles. Confortable pour Prometheus. Si >500 hosts, envisager des recording rules.

```yaml
server:
  listen: "127.0.0.1:8080"
  metrics_listen: "0.0.0.0:9101"
```

### 1.5 — Config YAML

```yaml
# config.yaml
server:
  listen: "127.0.0.1:8080"
  metrics_listen: "0.0.0.0:9101"

database:
  path: "/var/lib/vigil/vigil.db"

auth:
  header_username: "X-authentik-username"
  header_email: "X-authentik-email"
  header_groups: "X-authentik-groups"
  dev_mode: false

grafana:
  public_dashboard_url: "https://grafana.example.com/public-dashboards/abc123def456"
  base_url: "https://grafana.example.com"
  dashboard_uid: "vigil-overview"
  org_id: 1

housekeeping:
  audit_retention_days: 90
  prune_interval: 3600

services: []
```

### 1.6 — Middleware Auth

```go
// internal/auth/middleware.go
// Lit les headers injectés par Authentik via Caddy forward_auth.
// Si dev_mode=true, injecte un user "dev" par défaut.
// Stocke le username dans le context pour l'audit log.
// Retourne 401 si pas de header et dev_mode=false.
```

### 1.7 — API REST

```
# ============================================================
# HOSTS
# ============================================================
GET    /api/v1/hosts                    # Liste (filtres: ?tag=gpu&search=srv&group=dns)
POST   /api/v1/hosts                    # Créer
GET    /api/v1/hosts/:id                # Détail + check_latest + active_check_latest
PUT    /api/v1/hosts/:id                # Modifier
DELETE /api/v1/hosts/:id                # Supprimer

GET    /api/v1/hosts/:id/aliases
POST   /api/v1/hosts/:id/aliases
DELETE /api/v1/hosts/:id/aliases/:aid

GET    /api/v1/hosts/:id/expectations
PUT    /api/v1/hosts/:id/expectations   # Bulk update

# ============================================================
# SERVICE GROUPS
# ============================================================
GET    /api/v1/groups
POST   /api/v1/groups
PUT    /api/v1/groups/:id
DELETE /api/v1/groups/:id
GET    /api/v1/groups/:id/services

# ============================================================
# SERVICE DEFINITIONS
# ============================================================
GET    /api/v1/services                 # Filtre: ?category=provider&group_id=2
POST   /api/v1/services
PUT    /api/v1/services/:id
DELETE /api/v1/services/:id

# ============================================================
# CHECKS (passifs)
# ============================================================
GET    /api/v1/checks/latest
GET    /api/v1/checks/gaps
POST   /api/v1/checks/trigger

# ============================================================
# ACTIVE CHECKS
# ============================================================
GET    /api/v1/active/latest
GET    /api/v1/active/failing

# ============================================================
# SENTINELLES
# ============================================================
GET    /api/v1/sentinels
POST   /api/v1/sentinels
PUT    /api/v1/sentinels/:id
DELETE /api/v1/sentinels/:id
GET    /api/v1/sentinels/:id/checks

# API interne sentinelles (auth par Bearer token)
GET    /api/v1/sentinel/my-checks
POST   /api/v1/sentinel/results

# ============================================================
# DISCOVERED HOSTS
# ============================================================
GET    /api/v1/discovered
POST   /api/v1/discovered/:id/adopt
POST   /api/v1/discovered/:id/dismiss

# ============================================================
# DASHBOARD & AUDIT
# ============================================================
GET    /api/v1/dashboard/summary
GET    /api/v1/audit                    # Filtres: ?username=&action=&since=&until=

# ============================================================
# WEB UI
# ============================================================
GET    /                                # Dashboard
GET    /hosts                           # Liste des hosts
GET    /hosts/:id                       # Détail host (avec iframes Grafana)
GET    /groups                          # Vue par groupes
GET    /groups/:id                      # Détail groupe
GET    /sentinels                       # État des sentinelles
GET    /discovered                      # Hosts découverts non trackés
```

### 1.8 — Dashboard Web

**Pico CSS** (classless, dark mode). Vanilla JS.

**Dashboard (`/`)** :
- Compteurs : total hosts, gaps, services, sentinelles actives
- Résumé par groupe : nom, icône, nb hosts, nb gaps, barre de couverture
- Liste gaps actifs
- Liste active checks en échec

**Hosts (`/hosts`)** :
- Tableau filtrable (tag, groupe, recherche)
- Colonnes dynamiques par service : ✅/❌/⚠️/⏳
- Onglets par groupe

**Détail Host (`/hosts/:id`)** :
- Infos, tags, description, aliases
- Tableau expectations + dernier état
- Tableau active checks par sentinelle
- Iframes Grafana Public Dashboard : `{public_dashboard_url}?var-hostname={hostname}`

**Groupes (`/groups`)** :
- Vue par groupe, stats couverture

**Sentinelles (`/sentinels`)** :
- Liste, last seen, nb checks, statut 🟢/🔴

**Discovered (`/discovered`)** :
- Hosts non trackés, Adopt/Dismiss

### 1.9 — Fichiers de déploiement

#### Caddyfile

```caddyfile
vigil.example.com {
    forward_auth /* {
        uri https://authentik.example.com/outpost.goauthentik.io/auth/caddy
        copy_headers X-authentik-username X-authentik-groups X-authentik-email X-authentik-name X-authentik-uid
    }
    reverse_proxy 127.0.0.1:8080
}
```

#### Systemd units

```ini
# deploy/vigil.service
[Unit]
Description=Vigil - Infrastructure Service Tracker (Vigie)
After=network.target

[Service]
Type=simple
User=vigil
Group=vigil
ExecStart=/usr/local/bin/vigil -config /etc/vigil/config.yaml
Restart=always
RestartSec=5
WorkingDirectory=/var/lib/vigil

[Install]
WantedBy=multi-user.target
```

```ini
# deploy/vigil-sentinel.service
[Unit]
Description=Vigil Sentinel
After=network.target

[Service]
Type=simple
User=vigil-sentinel
Group=vigil-sentinel
ExecStart=/usr/local/bin/vigil-sentinel -config /etc/vigil/sentinel.yaml
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

#### Config sentinelle

```yaml
# sentinel-config.example.yaml
vigie:
  url: "https://vigil.example.com"
  token: "sentinel-auth-token-here"

sentinel:
  name: "paris-dc"
  check_interval: 30

metrics:
  listen: "0.0.0.0:9102"
```

#### Prometheus scrape

```yaml
# deploy/prometheus-scrape.yaml
scrape_configs:
  - job_name: 'vigil'
    scrape_interval: 30s
    static_configs:
      - targets: ['vigil-host:9101']
  
  - job_name: 'vigil-sentinel'
    scrape_interval: 30s
    static_configs:
      - targets:
        - 'sentinel-paris:9102'
        - 'sentinel-home:9102'
```

### 1.10 — Critères d'acceptation Phase 1 (COMPLETE)

La Phase 1 est **terminée** — tous les critères sont vérifiés :

**Build & Run :**
- [x] `make build` produit deux binaires : `vigil` et `vigil-sentinel`
- [x] `make test` passe sans erreur
- [x] `make lint` passe sans erreur (golangci-lint)
- [x] `./vigil -config config.example.yaml` démarre sans erreur en `dev_mode: true`

**Base de données :**
- [x] La DB est créée automatiquement au premier lancement
- [x] `PRAGMA journal_mode` retourne `wal` (vérifié au démarrage, logué)
- [x] Toutes les tables et index sont créés
- [x] Les foreign keys sont actives (`PRAGMA foreign_keys` = 1)
- [x] La suppression d'un host cascade sur les tables liées (expectations, check_latest, aliases, etc.)

**API REST :**
- [x] `POST /api/v1/hosts` crée un host et retourne 201
- [x] `POST /api/v1/hosts` avec un hostname dupliqué retourne 409
- [x] `POST /api/v1/hosts` avec un hostname invalide retourne 400
- [x] `GET /api/v1/hosts` retourne la liste, filtrable par `?tag=`, `?search=`, `?group=`
- [x] `GET /api/v1/hosts/:id` retourne le détail avec les check_latest
- [x] CRUD complet fonctionne pour : hosts, groups, services, sentinels
- [x] `PUT /api/v1/hosts/:id/expectations` met à jour les attentes en bulk
- [x] `GET /api/v1/checks/gaps` retourne les hosts avec des services attendus non vérifiés
- [x] `GET /api/v1/dashboard/summary` retourne les stats globales
- [x] Toutes les réponses d'erreur sont en JSON `{"error": "..."}`

**Auth :**
- [x] En `dev_mode: true` : toutes les requêtes passent, username = "dev"
- [x] En `dev_mode: false` : les requêtes sans header `X-authentik-username` retournent 401
- [x] Le username est logué dans l'audit log pour chaque action

**Métriques :**
- [x] `curl localhost:9101/metrics` retourne du Prometheus valide
- [x] `vigil_hosts_total` se met à jour quand on crée/supprime des hosts
- [x] `vigil_gaps_total` reflète le nombre de gaps réels
- [x] `vigil_services_total`, `vigil_service_groups_total` sont corrects

**Housekeeping :**
- [x] Les entrées audit_log plus vieilles que `audit_retention_days` sont purgées
- [x] Les discovered_hosts dismissés depuis >7 jours sont purgés
- [x] Le pruner logge le nombre de lignes supprimées

**Web UI :**
- [x] La page `/` affiche le dashboard avec les compteurs
- [x] La page `/hosts` affiche le tableau des hosts
- [x] La page `/hosts/:id` affiche le détail avec les placeholders Grafana
- [x] Les pages `/groups`, `/sentinels`, `/discovered` sont fonctionnelles
- [x] Le header affiche le username connecté

**Tests :**
- [x] Tests DB : migrations, CRUD hosts, contraintes unicité, cascade delete
- [x] Tests API : au moins un test par endpoint principal (create, list, get, update, delete)
- [x] Tests avec SQLite `:memory:` (pas de fichier temporaire)

---

## Phase 2 — Providers (checks passifs)

### Objectif
Implémenter l'interface provider et les providers concrets.

### 2.1 — Interface Provider

```go
type HostResult struct {
    Identifier string
    Present    bool
    Metadata   map[string]any
}

type Provider interface {
    Name() string
    Collect(ctx context.Context) ([]HostResult, error)
    Validate() error
}
```

### 2.2 — Logique de corrélation

1. `Collect()` sur le provider
2. Pour chaque `HostResult` : match hostname exact → alias → IP
3. Match trouvé → update `check_latest` + métriques Prometheus
4. Pas de match → insert `discovered_hosts`
5. Update métriques durée/erreur

### 2.3 — Provider LibreNMS

```yaml
services:
  - name: "librenms"
    type: "librenms"
    category: "provider"
    display_name: "LibreNMS"
    config:
      url: "https://librenms.pseek.fr"
      api_token: "your-token-here"
      device_group: "vigil-monitored"
    check_interval: 300
```

- `GET /api/v0/devices` (header `X-Auth-Token`)
- Si `device_group` : `GET /api/v0/devicegroups/{name}`
- Metadata : `{"ip": "x.x.x.x", "os": "linux", "status": 1, "sysName": "...", "uptime": 123456}`

### 2.4 — Provider ZeroTier (ZTNET, controller local)

```yaml
services:
  - name: "zerotier-main"
    type: "zerotier"
    category: "provider"
    display_name: "ZeroTier (Main)"
    config:
      controller_url: "http://localhost:9993"
      auth_token: "contenu-de-authtoken.secret"
      network_id: "abcdef1234567890"
    check_interval: 300
```

- `GET /controller/network/{nwid}/member` → `GET .../member/{mid}`
- Header `X-ZT1-AUTH: {token}`
- Metadata : `{"zt_ip": "172.x.x.x", "node_id": "abcdef1234", "authorized": true}`

### 2.5 — Provider Prometheus

```yaml
services:
  - name: "prometheus-compute"
    type: "prometheus"
    category: "provider"
    display_name: "Prometheus (Compute)"
    config:
      url: "http://prometheus-compute:9090"
    check_interval: 300
```

- `GET /api/v1/targets`
- Metadata : `{"job": "node_exporter", "instance": "srv01:9100", "state": "up"}`

### 2.6 — Provider Grafana

- `GET /api/search?type=dash-db`

### 2.7 — Provider SSH Bastion

Parser de config ou mini API.

### 2.8 — Critères d'acceptation Phase 2 (COMPLETE)

- [x] L'interface `Provider` est implémentée
- [x] Le checker orchestre les providers selon leur `check_interval`
- [x] Le provider LibreNMS fonctionne contre une instance réelle
- [x] Les hosts trouvés sont corrélés par hostname, puis alias, puis IP
- [x] Les hosts non corrélés apparaissent dans `discovered_hosts`
- [x] `check_latest` est mis à jour après chaque run
- [x] Les métriques `vigil_host_service_present`, `vigil_check_duration_seconds` etc. sont mises à jour
- [x] Le dashboard affiche les résultats réels
- [x] Les tests unitaires de chaque provider passent (avec mock HTTP)
- [x] Le test de corrélation couvre : match exact, match alias, match IP, pas de match
- [ ] Provider Grafana (reporté, voir `docs/TODO-providers.md`)
- [ ] Provider Bastion (reporté, voir `docs/TODO-providers.md`)

---

## Phase 3 — Active Checks (plugins)

### Objectif
Système de plugins pour checks actifs. La Vigie exécute elle-même les checks.

### 3.1 — Interface Plugin

```go
type CheckResult struct {
    Success    bool
    LatencyMs  float64
    Message    string
    Metadata   map[string]any
}

type Plugin interface {
    Type() string
    Execute(ctx context.Context, host string, config map[string]any) (*CheckResult, error)
}
```

### 3.2 — Plugins

**DNS** : `dig @host query record_type`, vérifie réponse, port configurable, timeout
**HTTP** : requête HTTP(S), vérifie status code + body (regex ou string), redirections, timeout
**TCP** : connexion TCP, vérifie banner optionnelle, timeout
**TLS** : connexion TLS, vérifie validité certificat, jours restants, SAN
**Ping** : ICMP ping, count configurable, timeout

### 3.3 — Critères d'acceptation Phase 3 (COMPLETE)

- [x] L'interface `Plugin` est implémentée (`internal/activechecks/plugin.go`)
- [x] Les 5 plugins (DNS, HTTP, TCP, TLS, Ping) fonctionnent (`internal/activechecks/plugins/`)
- [x] La Vigie exécute les active checks selon leur `check_interval` (via `next_run_at` dans scheduler)
- [x] `active_check_results` est mis à jour (table `active_check_results` avec purge batch)
- [x] Les métriques `vigil_active_check_success`, `vigil_active_check_latency_ms` sont exposées (+ status, plugin_latency, last_run)
- [x] Le dashboard affiche les résultats des active checks (pages `/active-checks` et `/active-checks/:id`)
- [x] API CRUD complète `/api/v1/active-checks` avec trigger et results
- [x] Systeme de conditions via `expr-lang/expr` avec jsonpath (ajout hors plan)
- [x] 48 nouveaux tests (16 conditions + 32 plugins)

---

## Phase 4 — Sentinelles (sondes distribuées)

### Objectif
Externaliser les active checks vers des agents distribués.

### 4.1 — Agent Sentinelle

1. S'authentifie (Bearer token)
2. Poll `GET /api/v1/sentinel/my-checks`
3. Exécute les checks en parallèle
4. Pousse résultats : `POST /api/v1/sentinel/results`
5. Expose `/metrics` sur port séparé
6. Boucle avec `check_interval` + **jitter aléatoire de 0 à 10% de l'intervalle**

```go
// Jitter anti-thundering-herd
jitter := time.Duration(rand.Int63n(int64(checkInterval) / 10))
time.Sleep(jitter)
```

### 4.2 — Assignation

Table `sentinel_assignments`. Si aucune sentinelle assignée → la Vigie exécute.

### 4.3 — Critères d'acceptation Phase 4

- [ ] Le binaire `vigil-sentinel` fonctionne avec sa config
- [ ] La sentinelle s'authentifie et récupère ses checks
- [ ] Les résultats remontés apparaissent dans `active_check_latest` avec le bon `sentinel_id`
- [ ] Les métriques par sentinelle sont exposées
- [ ] La page `/sentinels` affiche l'état de chaque sentinelle
- [ ] Une sentinelle qui ne reporte plus est détectée (last_seen)
- [ ] Le jitter est implémenté

---

## Phase 5 — Alerting, Grafana dashboard, polish

### 5.1 — Dashboard Grafana

`deploy/grafana-dashboard.json` :
- Gaps over time, coverage by group, host timeline, active check latency, sentinel health

Configurer comme Public Dashboard. Grafana : `allow_embedding = true`.

### 5.2 — Alerting rules Prometheus

```yaml
# deploy/prometheus-alerts.yaml
groups:
  - name: vigil
    rules:
      - alert: VigilGapsDetected
        expr: vigil_gaps_total > 0
        for: 5m
        labels: { severity: warning }
      - alert: VigilSentinelDown
        expr: time() - vigil_sentinel_last_seen_timestamp > 300
        for: 2m
        labels: { severity: critical }
      - alert: VigilActiveCheckFailing
        expr: vigil_active_check_success == 0
        for: 3m
        labels: { severity: warning }
      - alert: VigilTLSExpiringSoon
        expr: vigil_active_check_tls_days_remaining < 30
        for: 1h
        labels: { severity: warning }
```

### 5.3 — Auto-discovery polish & bulk ops

- Bulk adopt/dismiss
- Import hosts CSV/JSON
- Policies par tags

---

## Instructions pour Claude Code

**Commence par la Phase 1 uniquement.** Ne passe à la phase suivante que quand je te le demande.

Réfère-toi aux **critères d'acceptation** de la phase pour savoir quand c'est terminé.

Pour la Phase 1 :
1. Initialise le module Go (`github.com/asrinfopro/vigil`) et toute la structure de fichiers
2. Implémente la couche DB avec toutes les migrations SQLite + index
3. **CRITIQUE** : SQLite en mode WAL avec busy_timeout et foreign_keys (voir section 1.2)
4. Implémente le middleware auth
5. Implémente le serveur métriques Prometheus sur port séparé
6. Implémente l'API REST complète avec validation des entrées et prepared statements
7. Implémente le dashboard web avec Pico CSS
8. Implémente le housekeeping (pruner)
9. Crée les fichiers de déploiement
10. Le binaire `vigil-sentinel` = placeholder
11. Écris les tests (DB + API au minimum)
12. Makefile et README
13. Vérifie tous les critères d'acceptation de la section 1.10
