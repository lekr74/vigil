# Vigil — Rapport de statut vs Plan original

**Date** : 1er mars 2026 (mis à jour après fusion Phase 3)

---

## Vue d'ensemble

Le plan original (`plan.md`) définit 5 phases. Les phases 1, 2 et 3 sont terminées et fusionnées sur `main`. Des fonctionnalités hors plan ont été ajoutées en cours de route (chiffrement, UI avancée, assignation directe des hosts aux groupes, flag mandatory sur les services, systeme de conditions expr-lang).

---

## Phase 1 — Fondations : COMPLETE

Tous les critères d'acceptation sont remplis :

| Composant | Statut | Notes |
|-----------|--------|-------|
| Schema SQLite + migrations | OK | Toutes les tables, index, WAL mode, FK |
| API REST (chi) | OK | CRUD hosts, services, groups, sentinels, expectations, aliases, checks, discovered, audit, dashboard |
| Auth middleware (Authentik headers) | OK | dev_mode supporté |
| Prometheus `/metrics` | OK | Métriques globales + per-host/service |
| Housekeeping (pruner) | OK | Purge audit log + discovered hosts |
| Web UI (Pico CSS) | OK | Dashboard, hosts, host_detail, groups, group_detail, services, sentinels, discovered |
| Config YAML | OK | Tous les paramètres supportés |
| Fichiers de déploiement | OK | Caddyfile, systemd units, prometheus scrape/alerts, Ansible playbook |
| Tests | OK | DB + API + crypto |
| Binaire vigil-sentinel | OK | Placeholder (comme prévu) |

**Ajouts hors plan Phase 1 :**
- Formulaires web complets (CRUD via l'UI, pas seulement l'API)
- Thème dark moderne avec Pico CSS
- Tabs sur la page host_detail (Info, Expectations, Checks, Active Checks)
- Navigation compacte + tri des colonnes + filtres
- Page services dédiée (pas prévue dans le plan, les services étaient gérés sous les groups)
- Audit log dans l'UI

---

## Phase 2 — Providers (checks passifs) : COMPLETE

| Composant | Statut | Notes |
|-----------|--------|-------|
| Interface Provider | OK | `internal/providers/provider.go` avec Factory + registry |
| Provider LibreNMS | OK | Avec device_id, lien externe sur host_detail |
| Provider ZeroTier | OK | Avec network members |
| Provider Prometheus | OK | Via `/api/v1/targets` |
| Provider SSHManager | OK | **Hors plan** — ajouté pour SSH Manager integration |
| Corrélation | OK | hostname exact → alias → discovered_hosts (`internal/checker/correlate.go`) |
| Checker/Scheduler | OK | 30s tick, respect du check_interval par service |
| Métriques per-host/service | OK | `vigil_host_service_present`, `vigil_host_service_gap` |
| API trigger | OK | `POST /api/v1/checks/trigger` |
| Tests providers | OK | Mock HTTP pour chaque provider |
| Tests corrélation | OK | Match exact, alias, pas de match |

**Prévu mais non implémenté :**
- Provider **Grafana** — reporté (voir `docs/TODO-providers.md`)
- Provider **Bastion** — reporté (voir `docs/TODO-providers.md`)

---

## Phase 3 — Active Checks (plugins) : COMPLETE

Branche `feat/phase3-active-checks` fusionnee sur `main`. 48 nouveaux tests (total > 95).

| Composant | Statut | Notes |
|-----------|--------|-------|
| Interface Plugin | OK | `internal/activechecks/plugin.go` avec CheckResult, CheckStatus (up/down/degraded) |
| Registre plugins | OK | `internal/activechecks/registry.go` + `plugins/register.go` (init auto) |
| Plugin HTTP | OK | GET/POST, headers custom, follow_redirects, insecure_skip_verify, status par defaut 2xx=up/5xx=down |
| Plugin TCP | OK | Connexion TCP, banner_check, send_data |
| Plugin Ping | OK | ICMP via pro-bing, count/interval configurables, privileged/unprivileged |
| Plugin DNS | OK | A/AAAA/MX/CNAME/TXT/NS/SOA/PTR, resolver custom, expected_value |
| Plugin TLS | OK | Expiration certificat, warning/critical_days, check_chain, expected_issuer |
| Systeme de conditions | OK | `internal/activechecks/conditions/eval.go` via `expr-lang/expr`, fonction jsonpath() |
| Tables DB | OK | `active_checks` (avec next_run_at) + `active_check_results` |
| Fonctions DB (12 nouvelles) | OK | CRUD + ListDueActiveChecks, UpdateNextRunAt, PurgeOldActiveCheckResults (batch) |
| Integration scheduler | OK | `runActiveChecks()` dans checker.go, respect du next_run_at |
| API REST CRUD | OK | GET/POST/PUT/DELETE `/api/v1/active-checks`, results, trigger, plugins |
| Metriques Prometheus | OK | `vigil_active_check_success`, `vigil_active_check_latency_ms`, `vigil_active_check_status`, `vigil_active_check_plugin_latency_ms`, `vigil_active_check_last_run_timestamp` |
| WebUI page liste | OK | `/active-checks` avec filtres, tableau, boutons actions |
| WebUI page detail | OK | `/active-checks/:id` avec historique resultats, graphique latence |
| Integration host detail | OK | Section active checks dans `/hosts/:id` |
| Purge automatique | OK | `PurgeOldActiveCheckResults` par batch (evite lock SQLite) |
| Tests conditions | OK | 16 tests (expressions simples, composees, jsonpath, validation, edge cases) |
| Tests plugins | OK | 32 tests (HTTP 8, TCP 6, Ping 5, DNS 7, TLS 6) |

**Dependances ajoutees :**
- `github.com/expr-lang/expr` — evaluation d'expressions de conditions
- `github.com/tidwall/gjson` — JSONPath pour HTTP body
- `github.com/miekg/dns` — DNS resolver
- `github.com/prometheus-community/pro-bing` — ICMP ping

---

## Phase 4 — Sentinelles (sondes distribuées) : NON COMMENCEE

Le binaire `cmd/vigil-sentinel/main.go` est un placeholder. Rien d'autre n'existe :
- Pas de `internal/sentinel/` (agent logic)
- Pas d'API interne sentinelle (`/api/v1/sentinel/my-checks`, `/api/v1/sentinel/results`)
- Les tables et CRUD sentinels existent en base (Phase 1), mais pas la logique d'exécution

**Dossier `internal/sentinel/` inexistant.**

---

## Phase 5 — Alerting, Grafana dashboard, polish : PARTIEL

| Composant | Statut | Notes |
|-----------|--------|-------|
| Alertes Prometheus | PARTIEL | `deploy/prometheus-alerts.yaml` existe, contient quelques règles |
| Dashboard Grafana JSON | NON | `deploy/grafana-dashboard.json` absent |
| Iframes Grafana dans l'UI | NON | Config Grafana dans config.yaml existe mais pas utilisée dans les templates |
| Bulk adopt/dismiss | NON | |
| Import CSV/JSON | NON | |
| Policies par tags | NON | |

---

## Fonctionnalités ajoutées hors plan

Ces features n'étaient pas dans le plan original mais ont été implémentées :

| Feature | Description |
|---------|-------------|
| **Chiffrement des configs** | AES-256-GCM pour les configs service en base (`internal/crypto/`). Masquage des valeurs sensibles dans l'API. Clé optionnelle dans config.yaml. |
| **Assignation directe host→group** | Colonne `group_id` sur `hosts`, dropdown dans l'UI. Les hosts appartiennent directement à un groupe (au lieu de passer par expectations→services→groups). |
| **Flag mandatory sur services** | Les services marqués `mandatory` sont auto-expected sur tous les hosts. Les non-mandatory doivent être activés manuellement par host. |
| **UI avancée** | Thème dark, tabs, tri colonnes, filtres, bouton trigger scan, navigation compacte, page discovered hosts améliorée |
| **Provider SSHManager** | Provider supplémentaire pour l'intégration SSH Manager |
| **Versioning** | `internal/version/version.go` avec numéro de version dans le footer |
| **Documentation mkdocs** | Skeleton mkdocs-material dans `docs/` |
| **Ansible playbook** | `deploy/playbook.yml` + `deploy/inventory.yml` |
| **Systeme de conditions expr** | Evaluation d'expressions via `expr-lang/expr` pour les active checks. Supporte jsonpath, operateurs composes, variables typees par plugin. Non prevu dans le plan original (qui ne detaillait pas de systeme de conditions). |

---

## Tests

```
internal/db              — tests DB (migrations, CRUD, contraintes)
internal/api             — tests API (handlers HTTP)
internal/crypto          — tests chiffrement/déchiffrement
internal/checker         — tests scheduler + corrélation
internal/providers       — tests providers (LibreNMS, ZeroTier, Prometheus, SSHManager)
internal/activechecks/conditions — tests conditions (expr-lang/expr, jsonpath)
internal/activechecks/plugins    — tests plugins (HTTP, TCP, Ping, DNS, TLS)
```

Tous les tests passent (`go test ./...`). Total : ~95+ tests.

---

## Résumé

```
Phase 1 (Fondations)        ████████████████████ 100%
Phase 2 (Providers)         ██████████████████░░  90%  (Grafana + Bastion reportés)
Phase 3 (Active Checks)     ████████████████████ 100%
Phase 4 (Sentinelles)       ░░░░░░░░░░░░░░░░░░░░   0%
Phase 5 (Polish/Alerting)   ████░░░░░░░░░░░░░░░░  20%  (alerts partielles)
Hors plan                   ████████████████████  Bonus (crypto, UI, mandatory, conditions expr, etc.)
```

**Prochaines étapes naturelles** : Phase 4 (sentinelles distribuées) ou Phase 5 (alerting, Grafana dashboard, polish).
