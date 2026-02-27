# TODO — Providers à implémenter

## Grafana

**Question :** Quel est l'objectif exact du provider Grafana ?

Options possibles :
- Vérifier que chaque host a un dashboard associé ?
- Vérifier que chaque host apparaît comme datasource ?
- Vérifier que Grafana a des panels/alertes configurées pour chaque host ?
- Autre chose ?

L'API Grafana (`/api/datasources`, `/api/search`, `/api/dashboards/uid/...`) permet d'interroger ces éléments, mais il faut clarifier ce que "présent dans Grafana" signifie pour un host.

**Config probable :** `{"url": "...", "api_token": "..."}`

## Bastion

**Question :** Quel est le format source du bastion ?

Options possibles :
- Fichier `~/.ssh/config` (parsé pour extraire les hosts) ?
- Fichier JSON/YAML custom avec la liste des hosts autorisés ?
- API d'un outil de bastion spécifique (Teleport, Boundary, etc.) ?
- Base de données ou fichier `authorized_keys` ?

Il faut aussi clarifier :
- Est-ce que "présent dans le bastion" = le host est accessible via le bastion ?
- Comment identifier un host (hostname, IP, alias SSH) ?

**Config probable :** dépend du format choisi.
