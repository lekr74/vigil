# Alertes Exchange multisites

Le moniteur Exchange utilise un canal SMTP dédié et conserve les états notifiés
dans PostgreSQL ou SQLite. Il fonctionne indépendamment d’Alertmanager et des
associations de canaux aux hôtes. Il est désactivé tant que sa configuration
n’est pas activée explicitement.

## Ce qui est surveillé

- Les métriques poussées : les ressources `warning` ou `critical` produisent une
  alerte. Les pings entre pairs et les erreurs de collecte sont confirmés sur plusieurs
  observations comme décrit ci-dessous ; les pannes DB avérées et les seuils
  disque restent immédiats au passage du
  moniteur. L’email identifie l’hôte et la ressource concernée.
- Les collecteurs attendus : une remontée absente ou trop ancienne produit une
  alerte distincte. Le dernier contact reste conservé après la purge des métriques.
- Les contrôles actifs `exchange`, `exchange4`, `exchange6` : OWA est suivi par
  source (serveur Vigil ou sentinelle), y compris quand une source cesse de remonter.

Le moniteur scanne toutes les 60 secondes. Les changements sont regroupés dans
un email, sans répétition tant que l’état ne change pas. Un envoi SMTP échoué est
retenté au passage suivant. Un rétablissement exige une nouvelle observation saine.
Les incidents puis rétablissements observés pendant une panne SMTP sont conservés
et envoyés à sa reprise, avec un maximum de 32 transitions par ressource. Au-delà,
le premier incident et le dernier état restent présents et le nombre de transitions
intermédiaires condensées est indiqué dans l’email.
L’acceptation SMTP ne garantit pas la livraison finale en boîte de réception.
Une interruption entre acceptation SMTP et persistance peut produire un doublon.

Les alertes de ce moniteur ne créent pas d’incident dans la table des incidents
des contrôles actifs. Les métriques restent visibles sur la fiche de l’hôte.

## Canal et configuration

### Premier lot : joindre les pairs

Le script léger `Test-ExchangePeers.ps1` du dépôt `exchange-mgmt-scripts` vérifie
les pairs depuis chaque serveur, sans cmdlets Exchange. Pour cinq hôtes, une
exécution représente quatre requêtes ICMP par hôte, soit vingt directions.
Fournir la liste explicite des cinq FQDN au déployeur avec `-PeerHosts`.
La tâche DAG plus complète est activée séparément avec `-IncludeDagMonitoring`.

Après validation des premières remontées, le lot ICMP peut utiliser cette valeur
de configuration (identifiant de canal et FQDN à adapter) :

```json
{
  "enabled": true,
  "channel_id": 123,
  "monitor_owa": false,
  "peer_failure_confirmations": 3,
  "peer_recovery_confirmations": 2,
  "collector_failure_confirmations": 3,
  "collector_recovery_confirmations": 2,
  "metric_hosts": ["ex1.example.test", "ex2.example.test", "ex3.example.test", "ex4.example.test", "ex5.example.test"],
  "metric_names": ["exchange_peer_collector_health", "exchange_peer_reachable"],
  "collectors": [{
    "name": "peers",
    "metric_name": "exchange_peer_collector_health",
    "stale_after_seconds": 180,
    "metric_names": ["exchange_peer_reachable"]
  }]
}
```

`monitor_owa: false` permet de valider uniquement les liaisons entre pairs ; absent
ou vrai, ce paramètre active aussi la surveillance des contrôles OWA existants.
Un échec ICMP indique une absence de réponse au ping, qui peut aussi provenir
d’un filtrage. Ce premier lot ne valide pas la santé des copies de bases ni les
protocoles de réplication.

### Tolérance aux pertes ICMP isolées

Les collectes restent à une minute. Par défaut, une liaison
`exchange_peer_reachable` doit présenter **trois observations successives en
échec** avant un email, puis **deux observations réussies** avant le mail de
rétablissement. Une mesure saine interrompt une série d'échecs et inversement.
Une perte isolée suivie de succès ne produit ni alerte ni faux rétablissement.
Avec une collecte et une évaluation chaque minute, une coupure persistante est
habituellement signalée en environ deux à trois minutes.

`peer_failure_confirmations` et `peer_recovery_confirmations` acceptent de 1 à 10.
Une valeur absente ou zéro choisit respectivement 3 et 2 ; `1` restaure la
notification dès la première mesure pour la transition concernée.

Le compteur est propre à chaque liaison et conservé dans l'état du moniteur.
Relire le même horodatage ou redémarrer Vigil n'ajoute pas une confirmation.
Un résultat absent/périmé, ou un intervalle entre observations dépassant le délai
de fraîcheur du collecteur, réinitialise le candidat. Le stockage consulté garde
la dernière mesure : les confirmations portent sur les observations reçues par
le moniteur, pas sur des collectes intermédiaires qu'il n'aurait pas vues.

Le bilan complet `exchange_peer_collector_health` ne peut pas contourner cette
confirmation : lorsque les métriques de pairs sont sélectionnées, un bilan en
échec exige au moins une liaison confirmée du même lot. Des pertes isolées
alternant entre plusieurs pairs ne suffisent pas. Si seul le bilan est
sélectionné, ses observations sont confirmées directement.

Les erreurs de collecte suivent la confirmation distincte décrite ci-dessous.
Les transitions déjà confirmées en attente de SMTP sont toujours conservées et
envoyées dans l'ordre, même si l'état change pendant l'indisponibilité SMTP.

### Tolérance aux erreurs de collecte isolées

Les marqueurs `*_collector_health` exigent par défaut **trois observations en
échec**, puis **deux observations saines** pour notifier le rétablissement.
`collector_failure_confirmations` et `collector_recovery_confirmations` acceptent
1 à 10 ; une valeur absente ou zéro choisit respectivement 3 et 2. La valeur 1
rétablit une notification dès la première observation pour la transition concernée.
Les compteurs sont indépendants par hôte et métrique, persistent après redémarrage
et obéissent aux mêmes règles de fraîcheur et d'horodatage que les pings.
Le mail précise le nombre d'observations ayant confirmé la transition.

Un bilan de pings complet, même avec une liaison injoignable, représente une
collecte réussie : ses pertes restent soumises aux confirmations des liaisons,
sans alimenter une série d'erreurs de collecte.

Un état DB inconnu (`exchange_db_copy_state = 0`) ou un inventaire DB/disque en
erreur suit également cette confirmation lorsqu'un marqueur de collecte en erreur
est présent pour le même hôte et le même horodatage. Cela évite qu'un instantané
incomplet déclenche indirectement une alerte dès le premier échec. Un état Exchange
avéré (Failed, Suspended, etc.), une file de réplication excessive ou un disque sous
son seuil reste signalé sans cette temporisation. Les contrôles OWA et l'agrégat
historique `exchange_health` ne changent pas.

Une collecte qui cesse complètement de remonter conserve son délai de silence
(180 secondes dans la configuration du cluster) : aucune nouvelle mesure n'est
attendue pour confirmer cette absence. L'affichage continue de montrer le dernier
résultat brut ; cette confirmation concerne les notifications.

La fiche **Groups → groupe du cluster** affiche les hôtes affectés au groupe,
leur état de collecte et la matrice des directions source → destination.
Les mesures absentes sont signalées « No data » ; celles de plus de 180 secondes
sont « Stale » et ne comptent pas comme répondant actuellement. Les diagonales
ne représentent aucun test. Les données sont actualisées toutes les 30 secondes,
sans fermer les formulaires d'édition. Si la page ne peut plus être actualisée,
elle affiche « Unavailable » au lieu de conserver des indicateurs verts.
Ce seuil d'affichage est actuellement fixe à 180 secondes ; garder le seuil
d'alerte du lot peer aligné sur cette valeur.
La matrice affiche toujours la dernière mesure brute : un ping peut donc être
rouge avant qu'un email soit justifié par les confirmations requises.

### Création du canal dédié

Créer un canal avec l’API administrateur `POST /api/v1/channels` :

```json
{
  "name": "Exchange",
  "type": "smtp",
  "url": "smtp://relay.example.test:26/?from=vigil%40example.test&fromname=Vigil&to=operator%40example.test&auth=None&encryption=StartTLS"
}
```

Le transport Exchange prend en charge SMTP sans authentification. STARTTLS
vérifie le certificat et échoue si le serveur ne le propose pas ; il ne se replie
pas en clair. Les connexions sont bornées à 10 secondes, la transaction à 30.
Les URL d’autres canaux et les paramètres inconnus sont refusés à l’activation.
Le bouton générique « tester le canal » utilise le transport historique : il
ne constitue pas une recette du moniteur Exchange dédié.

Ne pas associer ce canal aux hôtes via `host_channels` pour un usage Exchange
seul : cela activerait aussi les notifications historiques de leurs autres contrôles.

Écrire ensuite `exchange_monitor_config` avec
`PUT /api/v1/settings/exchange_monitor_config`. Le corps de cette API est
`{"value":"<configuration JSON encodée comme chaîne>"}`. Exemple de valeur,
à adapter avec l’identifiant retourné lors de la création du canal :

```json
{
  "enabled": true,
  "channel_id": 123,
  "metric_hosts": ["ex1.example.test", "ex2.example.test"],
  "metric_names": [
    "exchange_dag_network_health",
    "exchange_dag_copy_healthy",
    "exchange_dag_copy_queue_length",
    "exchange_dag_replay_queue_length",
    "exchange_dag_peer_icmp",
    "exchange_dag_peer_replication_tcp"
  ],
  "stale_after_seconds": 900,
  "collectors": [{
    "name": "dag_network",
    "metric_name": "exchange_dag_network_health",
    "stale_after_seconds": 180,
    "metric_names": [
      "exchange_dag_copy_healthy",
      "exchange_dag_copy_queue_length",
      "exchange_dag_replay_queue_length",
      "exchange_dag_peer_icmp",
      "exchange_dag_peer_replication_tcp"
    ]
  }]
}
```

Le collecteur rapide correspondant est livré séparément dans
`exchange-mgmt-scripts`. Il doit être installé sur **chaque membre du DAG**.
Attendre sa première remontée et vérifier l’inventaire avant d’activer la
configuration ci-dessus. Lister explicitement tous les hôtes attendus : un serveur
entièrement silencieux doit rester attendu, même s’il ne peut plus découvrir ses pairs.

`metric_names` sélectionne les alertes de ressources ; une liste vide sélectionne
toutes les métriques des hôtes déclarés. Les `metric_names` internes à un collecteur
associent des ressources à son délai de fraîcheur. Inclure aussi le marqueur du
collecteur dans la sélection globale afin de notifier ses erreurs de collecte.

Sans `collectors`, les délais par défaut correspondent aux scripts historiques :

| Collecteur | Marqueur | Cadence du script | Alerte de silence après |
|---|---|---|---|
| Santé | `exchange_health` | 15 min | 30 min |
| Files | `mail_queue_total` | 10 min | 20 min |
| Boîtes | `mailbox_size_bytes` | 6 h | 12 h |

Ces collecteurs par défaut sont filtrés par la sélection globale : sélectionner
`dag_healthy` n’active pas la surveillance des boîtes. Une liste `collectors: []`
désactive la surveillance des collecteurs. Une liste explicite remplace les défauts.
Le silence OWA est détecté après le maximum de `stale_after_seconds` et de trois
intervalles du contrôle. Ce délai ne change pas la fréquence du contrôle OWA.

## Recette et livraison

1. Faire passer les tests, dont les suites PostgreSQL sur une base jetable.
2. Livrer Vigil par la CI GitLab. Configuration absente/désactivée : aucun email.
3. Installer le collecteur rapide sur chaque membre via le mécanisme de livraison
   du dépôt de scripts ; valider une exécution avec les véritables cmdlets Exchange.
4. Vérifier copies attendues, pairs, interfaces de réplication et cadence réelle.
5. Créer le canal dédié, activer la configuration, vérifier le premier email et
   une panne simulée sur une cible de recette, puis son rétablissement.
6. Vérifier qu’une collecte interrompue alerte après le délai configuré et qu’un
   redémarrage de Vigil ne masque pas un problème déjà constaté.

Pour suspendre les emails, écrire `{"enabled":false}` comme valeur de la
configuration. Ne pas effacer `exchange_monitor_state_v1`, qui conserve l’historique
des notifications ; l’API interdit sa modification. Une seule instance du moniteur
doit être active par base : l’état n’est pas protégé par un verrou distribué.

## Interprétation et limites

Une copie attendue n’est pas nécessairement présente sur tous les serveurs :
l’inventaire Exchange définit les copies configurées. Les connexions vers les pairs
doivent être testées depuis chaque nœud et depuis les interfaces pertinentes.
Une réussite OWA depuis une sentinelle ne prouve pas cette connectivité entre nœuds.
Une panne TCP ou une perte ICMP ne permet pas à elle seule d’identifier une cause
VPN/OSPF. Un contrôle TCP ne valide pas les communications UDP du cluster.

Avec une collecte chaque minute et un scan chaque minute, le délai nominal est
d’environ une à deux minutes, auquel s’ajoutent la durée de collecte et SMTP.
Le silence du collecteur rapide est détecté après 180 secondes, au scan suivant.
Une panne de Vigil ou du relais SMTP empêche l’alerte immédiate par ce chemin ;
une surveillance indépendante de Vigil reste nécessaire pour couvrir ce cas.

L’exporteur conserve les anciennes familles Prometheus et ajoute les familles
`vigil_host_metric_resource`, `vigil_host_metric_resource_status` et
`vigil_host_metric_resource_updated_timestamp`. Leur label `resource_id` est
l’identifiant SQL : deux bases ou boîtes ne s’écrasent plus dans ces nouvelles
familles, et les adresses des boîtes ne sont pas publiées dans les labels.


## Autodiscover authentifié

Les contrôles `autodiscover`, `autodiscover4`, `autodiscover6` sont suivis par
source indépendamment des anciens contrôles OWA. `monitor_autodiscover` vaut vrai
lorsqu’il est absent ; `monitor_owa: false` peut donc rester en place.

Les alertes utilisent `notify_down_threshold` et `notify_up_threshold` du contrôle.
Les nouveaux contrôles Autodiscover ont par défaut trois échecs observés pour
alerter et deux succès pour notifier le rétablissement. Chaque source possède son
compteur persistant ; une relecture du même résultat ne l’incrémente pas. Une
interruption dépassant le délai de fraîcheur recommence la confirmation.

Le silence reste signalé après le maximum entre `stale_after_seconds` et trois
intervalles du contrôle. Les alertes historiques en attente de SMTP sont conservées.
Désactiver les anciens contrôles `exchange*` arrête leurs exécutions ; le seul
paramètre `monitor_owa: false` arrête leurs alertes, pas leurs connexions.
