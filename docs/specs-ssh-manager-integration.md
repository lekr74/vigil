# SSH Manager — Spécifications Provider pour Vigil

## Contexte

**Vigil** est un outil de suivi d'infrastructure (source of truth). Il interroge périodiquement des systèmes externes (providers) pour vérifier que les hosts de son inventaire y sont bien présents.

**SSH Manager** est un wrapper autour de tmux pour gérer des sessions SSH vers des hosts. Il maintient une liste de hosts connus.

**Objectif** : Vigil doit pouvoir interroger le SSH Manager comme un **provider** (au même titre que LibreNMS) pour confirmer ou infirmer que chaque host Vigil est référencé dans le SSH Manager.

---

## Comment fonctionne un provider Vigil

Vigil appelle périodiquement chaque provider configuré. Le provider retourne une liste de hosts avec :

| Champ | Type | Description |
|---|---|---|
| `identifier` | `string` | Identifiant du host (hostname, FQDN, etc.) |
| `present` | `bool` | `true` si le host est trouvé dans le système |
| `metadata` | `map[string]any` | Données supplémentaires (optionnel) |

Vigil corrèle ensuite chaque `identifier` retourné avec ses hosts via :
1. Correspondance exacte sur `hostname`
2. Correspondance sur les `aliases` du host
3. Création d'un `discovered_host` si aucune correspondance

---

## Ce que le SSH Manager doit exposer

### Endpoint requis : Liste des hosts

```
GET /api/v1/hosts
```

**Réponse** : `200 OK`, `Content-Type: application/json`

```json
[
  {
    "hostname": "pve1-moji",
    "ip": "10.0.0.1",
    "user": "root",
    "group": "proxmox"
  },
  {
    "hostname": "web-01",
    "ip": "10.0.1.10",
    "user": "admin",
    "group": "web"
  }
]
```

**Champs** :

| Champ | Type | Requis | Description |
|---|---|---|---|
| `hostname` | `string` | **oui** | Identifiant unique du host. Vigil l'utilisera pour corréler avec son inventaire. Doit correspondre au `hostname` ou à un `alias` dans Vigil. |
| `ip` | `string` | non | Adresse IP du host. Stockée dans les metadata du check pour information. |
| `user` | `string` | non | Utilisateur SSH configuré. Stocké dans les metadata. |
| `group` | `string` | non | Groupe/catégorie du host dans le SSH Manager. Stocké dans les metadata. |

### Authentification

L'endpoint **doit** être protégé par un token API envoyé via header HTTP :

```
X-API-Token: <token>
```

Le SSH Manager doit vérifier ce header sur chaque requête et retourner `401 Unauthorized` si le token est absent ou invalide.

Le token est configuré des deux côtés :
- Côté SSH Manager : dans sa config (le token attendu)
- Côté Vigil : dans la config du service provider (le token à envoyer)

### Contraintes

- L'endpoint doit retourner **tous** les hosts connus du SSH Manager (pas de pagination nécessaire)
- Le `hostname` est le champ clé pour la corrélation — il doit correspondre soit au `hostname` Vigil, soit à un alias
- L'endpoint doit répondre en moins de 10 secondes (timeout Vigil par défaut)
- L'authentification par token API est **obligatoire**

### Endpoint optionnel : Version

```
GET /api/v1/version
```

```json
{
  "version": "1.0.0"
}
```

Utile pour que Vigil puisse vérifier la connectivité dans les logs.

---

## Ce que Vigil implémentera

### Nouveau provider : `sshmanager`

Un nouveau provider sera ajouté dans `internal/providers/sshmanager.go`, sur le modèle de `librenms.go`.

### Configuration côté Vigil

Dans `config.yaml`, le SSH Manager sera déclaré comme un service de type provider :

```yaml
services:
  - name: "SSH Manager"
    type: "sshmanager"
    category: "provider"
    config:
      url: "http://sshmanager.local:8080"
      api_token: "un-token-secret-partagé"
```

### Comportement du provider

1. Vigil appelle `GET <url>/api/v1/hosts` sur le SSH Manager
2. Pour chaque host retourné :
   - `identifier` = `hostname`
   - `present` = `true` (le host est dans la liste = il est présent)
   - `metadata` = `{ "ip": "...", "user": "...", "group": "..." }`
3. Vigil corrèle avec son inventaire :
   - Si le host Vigil est trouvé dans la réponse → **present**
   - Si le host Vigil n'est pas dans la réponse → **absent** (gap détecté)

### Ce que ça signifie dans Vigil

- **Host present dans SSH Manager** : le host est correctement configuré dans le SSH Manager, on peut s'y connecter en SSH
- **Host absent du SSH Manager** : le host existe dans Vigil mais n'est pas configuré dans le SSH Manager → action requise (ajouter le host au SSH Manager)
- **Host discovered (inconnu de Vigil)** : le SSH Manager connaît un host que Vigil ne connaît pas → à vérifier / adopter

---

## Corrélation des hostnames

Pour que la corrélation fonctionne, le `hostname` retourné par le SSH Manager doit correspondre à l'un de ces champs dans Vigil :

1. `hosts.hostname` (correspondance exacte)
2. `host_aliases.alias` (correspondance sur un alias)

**Recommandation** : utiliser le même hostname que celui défini dans Vigil. Si le SSH Manager utilise des IPs, les ajouter comme aliases dans Vigil.

### Exemples

| SSH Manager hostname | Host Vigil | Match ? |
|---|---|---|
| `pve1-moji` | hostname: `pve1-moji` | Oui (exact) |
| `10.0.0.1` | alias: `10.0.0.1` (source: manual) | Oui (alias) |
| `web-99` | aucun | Non → discovered_host créé |

---

## Notes

- Le SSH Manager n'a pas besoin de connaître Vigil. C'est Vigil qui interroge le SSH Manager.
- L'intervalle de check est configurable dans Vigil (par défaut : le `check_interval` du service, typiquement 5 minutes).
- Si le SSH Manager est injoignable, Vigil logguera une erreur mais ne changera pas le statut des checks précédents.
- Le format JSON doit être un tableau à la racine (`[...]`), pas enveloppé dans un objet.
