# TODO — Redesign UI (deferred items)

Items que l'on a explicitement reportés pendant la livraison du redesign UI
(branche `redesign/ui`, handoff bundle "Vigil Redesign.html"). À reprendre
plus tard, séparément des phases initiales.

## 1. Carte "Open incidents" (dashboard)

**Statut :** différé après les Phases 3a/3b.

**Contexte :** la table `incidents` existe déjà (modèle `db.Incident`,
fonctions `GetOpenIncidents` / `ListIncidents`). Le compte est exposé en
KPI sur le dashboard (Phase 3a). Ce qui reste à faire, c'est la **carte
détaillée** prévue par le design :

- liste des incidents ouverts avec rail de sévérité coloré (critical /
  warning / info), titre, host concerné, durée depuis `started_at`,
- bouton "ACK" qui mute l'incident (ne le résout pas, juste le silencie),
- ligne "Recent incidents (7d)" en dessous avec les incidents résolus.

**Décisions à prendre :**

- **Mécanisme d'acknowledgement.** Aujourd'hui un incident a juste
  `status` = open / resolved et `resolved_at`. Il faudrait probablement :
  - ajouter une colonne `acknowledged_at` (et/ou `acknowledged_by`) à
    `incidents`,
  - une route `POST /api/v1/incidents/{id}/ack`,
  - un comportement de notif : un incident ack'd ne re-notifie pas tant
    qu'il n'est pas résolu et ré-ouvert.
- **Sévérité.** Le modèle actuel n'a pas de champ `severity`. À ajouter
  (`critical` / `warning` / `info`) ou dériver du type d'incident.
- **Source des incidents.** Vérifier qui crée des lignes dans la table
  aujourd'hui : checker, providers, manuel ? Pour s'assurer que la liste
  affichée reflète bien la réalité opérationnelle.

**Effort estimé :** 0.5 à 1 journée (DB migration + API + UI + notifs).

---

## 2. Carte "Latency overview" (dashboard)

**Statut :** différé.

**Contexte :** le design prévoit un grand chart SVG animé "latence des 60
dernières minutes" en haut du dashboard à côté du compteur "checks/min".
La métrique exacte à afficher n'a pas de définition opérationnelle claire
aujourd'hui pour Vigil :

- p95 / p50 / moyenne des active checks ? (lesquels ? tous ? un sous-set ?)
- latence d'un check précis (HTTP frontal externe, p.ex.) ?
- temps de réponse d'un endpoint critique métier ?

**À réfléchir avant d'implémenter :**

- Quelle question opérationnelle ce chart doit-il répondre ? Une fois la
  question claire, le calcul devient évident.
- Faut-il un sélecteur de check / d'agrégation directement dans la carte ?
- Source des données : `active_check_results.latency_ms` agrégé côté SQL,
  ou via la time-series InfluxDB si déjà alimentée pour cet usage.

L'utilisateur veut prendre du recul là-dessus avant qu'on développe.

**Effort estimé :** 0.5 journée une fois la définition tranchée.

---

## 3. Découpage du host detail en 6 onglets

**Statut :** différé. Phase 4b a livré le hero card + restyle des onglets,
mais on a gardé les 3 onglets existants (Overview / Expectations /
Settings) parce que le contenu "Active checks" et "Coverage" est déjà
inline dans Overview, et "History" n'a pas encore de query dédiée.

**Le design propose 6 onglets :**

1. **Overview** — résumé, KPIs, sparkline d'uptime live.
2. **Expectations** — services attendus avec pass/fail (déjà OK).
3. **Active checks** — checks ciblant ce host avec bar chart des 10
   derniers résultats. Aujourd'hui inline dans Overview, à isoler.
4. **Coverage** — sentinels qui watchent ce host, avec pills régionales
   et latence par sentinel. Pas encore représenté dans Vigil.
5. **History** — timeline des transitions d'état (UP→DEGRADED→UP) avec
   durées. **Manque la query DB** : il faut soit dériver de
   `active_check_results` (lourd), soit utiliser la table `incidents`
   (déjà existante, ne capture que les transitions DOWN), soit
   ajouter une table `host_state_transitions`.
6. **Settings** — host config (déjà OK).

**Effort estimé :** 1 journée. Le gros morceau = History (décision sur
la source) + Coverage (query "which sentinels watch this host").

---

## 4. Search globale dans la topbar (`⌘K`)

**Statut :** placeholder visible, input désactivé.

**Contexte :** la topbar prévoit une search bar avec raccourci `⌘K`.
Aujourd'hui c'est juste cosmétique (`<input disabled>`). À implémenter :

- endpoint `GET /api/v1/search?q=...` qui matche hosts, services,
  groups, sentinels, active checks (par hostname / display_name / target),
- popover avec résultats groupés par type, navigation clavier,
- raccourci global `⌘K` / `Ctrl+K` qui focus la barre (ou ouvre une
  modale dédiée selon préférence UX).

**Effort estimé :** 1 journée pour faire ça bien.
