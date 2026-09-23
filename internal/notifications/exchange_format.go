package notifications

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Context is captured with each transition, so retries never describe an old
// incident using the current inventory (which may have recovered or disappeared).
type exchangeEventContext struct {
	Host              string            `json:"host,omitempty"`
	Metric            string            `json:"metric,omitempty"`
	Labels            map[string]string `json:"labels,omitempty"`
	Value             float64           `json:"value,omitempty"`
	Unit              string            `json:"unit,omitempty"`
	Message           string            `json:"message,omitempty"`
	Collector         string            `json:"collector,omitempty"`
	ConfirmationCount int               `json:"confirmation_count,omitempty"`
	CheckStage        string            `json:"check_stage,omitempty"`
	HTTPStatus        int               `json:"http_status,omitempty"`
}

var legacyMetricLabel = regexp.MustCompile(`^(.+) / ([a-zA-Z0-9_]+) #[0-9]+ (\{.*\})$`)
var legacyValue = regexp.MustCompile(`^Valeur : ([^ ]+)(?: +(.*))?$`)
var peerSummary = regexp.MustCompile(`^([0-9]+) configured peers checked; ([0-9]+) failed; ICMP reachability only$`)
var peerAddress = regexp.MustCompile(`\bto ([0-9a-fA-F:.]+);`)
var legacyOWALabel = regexp.MustCompile(`^(OWA|Autodiscover) (.+) / (exchange[46]?|autodiscover[46]?) #[0-9]+(?: / (.*))?$`)
var diskThreshold = regexp.MustCompile(`alert below ([0-9.]+)%`)

func eventContext(e exchangePendingEvent) exchangeEventContext {
	if e.Context != nil {
		return *e.Context
	}
	// Old persisted pending events remain renderable after deployment/restart.
	var c exchangeEventContext
	if m := legacyMetricLabel.FindStringSubmatch(e.Label); m != nil {
		c.Host, c.Metric = m[1], m[2]
		_ = json.Unmarshal([]byte(m[3]), &c.Labels)
		c.Value = math.NaN() // Missing historical data must never become zero.
		valuePart, message, _ := strings.Cut(e.Detail, " — ")
		c.Message = message
		if m := legacyValue.FindStringSubmatch(strings.TrimSpace(valuePart)); m != nil {
			if value, err := strconv.ParseFloat(m[1], 64); err == nil {
				c.Value = value
			}
			c.Unit = m[2]
		}
		if math.IsNaN(c.Value) || math.IsInf(c.Value, 0) {
			c.Message = e.Detail
		}
	} else if parts := strings.SplitN(e.Label, " / collecte ", 2); len(parts) == 2 {
		c.Host, c.Collector = parts[0], parts[1]
	}
	return c
}

func briefHost(host string) string {
	return strings.ToUpper(strings.SplitN(exchangeMetricMessage(host), ".", 2)[0])
}
func collectorName(name string) string {
	switch name {
	case "peer", "peers":
		return "connectivité entre serveurs"
	case "databases", "database", "db":
		return "bases Exchange"
	case "disks":
		return "espace disque"
	default:
		return name
	}
}
func alertStatus(status string) string {
	switch status {
	case "critical":
		return "ALERTE"
	case "warning":
		return "ATTENTION"
	case "ok":
		return "RÉTABLI"
	case "stale":
		return "COLLECTE ANCIENNE"
	default:
		return "ÉTAT INCONNU"
	}
}
func readableTime(t time.Time) string { return t.UTC().Format("02/01/2006 à 15:04:05 UTC") }

func eventPresentation(e exchangePendingEvent) (string, []string) {
	c := eventContext(e)
	h := briefHost(c.Host)
	var lines []string
	if m := legacyOWALabel.FindStringSubmatch(e.Label); m != nil {
		family := "IP"
		if strings.HasSuffix(m[3], "4") {
			family = "IPv4"
		}
		if strings.HasSuffix(m[3], "6") {
			family = "IPv6"
		}
		name := m[1] + " " + exchangeMetricMessage(m[2])
		result := "connexion en échec"
		if m[1] == "Autodiscover" {
			result = "configuration de messagerie indisponible"
		}
		if e.Status == "ok" {
			result = "connexion rétablie"
			if m[1] == "Autodiscover" {
				result = "configuration de messagerie reçue à nouveau"
			}
		}
		title := name + " (" + family + ") : " + result
		if e.Status == "stale" {
			title = name + " : résultats trop anciens"
		}
		if m[1] == "Autodiscover" && e.Status != "stale" {
			if e.Status != "ok" {
				diagnostic := ""
				switch c.CheckStage {
				case "transport":
					diagnostic = "Accès HTTPS impossible"
				case "authentication":
					diagnostic = "Authentification refusée"
				case "autodiscover":
					diagnostic = "Réponse Autodiscover invalide"
				}
				if diagnostic != "" {
					if c.HTTPStatus >= 100 && c.HTTPStatus <= 599 {
						diagnostic += fmt.Sprintf(" (HTTP %d)", c.HTTPStatus)
					}
					lines = append(lines, "Diagnostic : "+diagnostic)
				}
			}
			if c.ConfirmationCount > 1 {
				result := "en échec"
				if e.Status == "ok" {
					result = "réussies"
				}
				lines = append(lines, fmt.Sprintf("Confirmation : %d observations distinctes %s.", c.ConfirmationCount, result))
			}
		}
		if m[4] != "" && m[4] != "collecte" {
			lines = append(lines, "Depuis : "+exchangeMetricMessage(m[4]))
		}
		return title, lines
	}
	if c.Host != "" {
		lines = append(lines, "Serveur : "+exchangeMetricMessage(c.Host))
	}
	if c.Collector != "" {
		title := h + " — collecte " + collectorName(c.Collector)
		if e.Status == "stale" {
			title += " : résultats trop anciens"
			lines = append(lines, "La surveillance ne dispose plus de mesures récentes ; l'état actuel est inconnu.")
		} else if e.Status == "ok" {
			title += " : mesures reçues à nouveau"
		}
		return title, lines
	}
	if c.ConfirmationCount > 1 {
		outcome := "en échec"
		if e.Status == "ok" {
			outcome = "réussies"
		}
		lines = append(lines, fmt.Sprintf("Confirmation : %d mesures successives %s.", c.ConfirmationCount, outcome))
	}
	switch c.Metric {
	case "exchange_peer_reachable":
		peer := exchangeMetricMessage(c.Labels["peer"])
		title := h + " → " + briefHost(peer) + " : aucune réponse au ping"
		if e.Status == "ok" {
			title = h + " → " + briefHost(peer) + " : le ping répond à nouveau"
		}
		lines = append(lines, "Destination : "+peer)
		if m := peerAddress.FindStringSubmatch(c.Message); m != nil {
			lines = append(lines, "Adresse testée : "+m[1])
		}
		switch {
		case e.Status != "ok" && strings.Contains(c.Message, "DNS resolution"):
			title = h + " → " + briefHost(peer) + " : test impossible"
			lines = append(lines, "Cause : échec de résolution DNS ou de démarrage du ping.")
		case e.Status != "ok" && strings.Contains(c.Message, "TimedOut"):
			lines = append(lines, "Cause : délai de réponse dépassé.")
		case e.Status != "ok" && (strings.Contains(c.Message, "TtlExpired") || strings.Contains(c.Message, "TimeExceeded")):
			lines = append(lines, "Cause : limite de sauts réseau dépassée (routage à vérifier).")
		case e.Status != "ok":
			lines = append(lines, "Résultat : aucun écho ICMP reçu ; vérifier la liaison et le filtrage réseau.")
		}
		lines = append(lines, "Portée : un ping dans ce sens uniquement ; ce résultat ne décrit pas l'état des bases.")
		return title, lines
	case "exchange_disk_free_percent":
		location := exchangeMetricMessage(c.Labels["volume"])
		if p := strings.Split(c.Message, ";"); len(p) >= 3 && strings.Contains(p[0], "% free") {
			location = strings.TrimSpace(p[2])
		}
		if math.IsNaN(c.Value) || math.IsInf(c.Value, 0) {
			return h + " — disque " + location + " : valeur indisponible", append(lines, "Diagnostic conservé : "+exchangeMetricMessage(e.Detail))
		}
		value := strconv.FormatFloat(math.Floor(c.Value*10000)/10000, 'f', 4, 64)
		value = strings.TrimRight(strings.TrimRight(value, "0"), ".")
		title := h + " — disque " + location + " : " + value + " % libres"
		if e.Status == "ok" {
			lines = append(lines, "L'espace libre est revenu au-dessus du seuil d'alerte ou à sa valeur.")
		} else {
			lines = append(lines, "Espace libre insuffisant : libérer de l'espace ou augmenter la capacité.")
		}
		if m := diskThreshold.FindStringSubmatch(c.Message); m != nil {
			lines = append(lines, "Seuil d'alerte : moins de "+m[1]+" % libres.")
		}
		if c.Message != "" {
			lines = append(lines, "Détail du volume : "+exchangeMetricMessage(c.Message))
		}
		return title, lines
	case "exchange_db_copy_state":
		db := exchangeMetricMessage(c.Labels["database"])
		names := map[int]string{0: "état inconnu", 1: "active et montée", 2: "copie passive saine", 3: "en échec", 4: "suspendue", 5: "en échec et suspendue", 6: "déconnectée", 7: "déconnectée et en resynchronisation", 8: "initialisation de la copie", 9: "source d'initialisation", 10: "en initialisation", 11: "en resynchronisation", 12: "démontée", 13: "service arrêté", 14: "réplication non Exchange", 15: "mal configurée"}
		state, ok := names[int(c.Value)]
		if !ok {
			state = "état inconnu"
		}
		if c.Message != "" {
			lines = append(lines, "Diagnostic Exchange : "+exchangeMetricMessage(c.Message))
		}
		return h + " — " + db + " : " + state, lines
	case "exchange_db_copy_queue_length", "exchange_db_replay_queue_length":
		name := "copie"
		if c.Metric == "exchange_db_replay_queue_length" {
			name = "relecture"
		}
		return fmt.Sprintf("%s — %s : file de %s, %g journaux", h, exchangeMetricMessage(c.Labels["database"]), name, c.Value), append(lines, "Diagnostic : "+exchangeMetricMessage(c.Message))
	case "exchange_peer_collector_health", "exchange_db_collector_health", "exchange_disk_collector_health":
		name := map[string]string{"exchange_peer_collector_health": "connectivité entre serveurs", "exchange_db_collector_health": "bases Exchange", "exchange_disk_collector_health": "espace disque"}[c.Metric]
		if m := peerSummary.FindStringSubmatch(c.Message); m != nil {
			return h + " — bilan des pings : " + m[2] + " échec(s) sur " + m[1], lines
		}
		title := h + " — collecte " + name + " en erreur"
		if e.Status == "ok" {
			title = h + " — collecte " + name + " rétablie"
		}
		return title, append(lines, "Diagnostic : "+exchangeMetricMessage(c.Message))
	}
	// Preserve unknown legacy resources instead of silently dropping an alert.
	title := exchangeMetricMessage(e.Label)
	if c.Metric != "" {
		title = h + " — " + c.Metric
		keys := make([]string, 0, len(c.Labels))
		for k := range c.Labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			lines = append(lines, exchangeMetricMessage(k)+" : "+exchangeMetricMessage(c.Labels[k]))
		}
	}
	if e.Detail != "" {
		lines = append(lines, exchangeMetricMessage(e.Detail))
	}
	return title, lines
}

// Coalesce only a proven complete peer summary whose corresponding transitions
// are in this same email and measurement batch. Never suppress collector errors,
// partial inventories, missing peer transitions, or historical SMTP backlogs.
func redundantPeerSummary(e exchangePendingEvent, all []exchangePendingEvent) bool {
	c := eventContext(e)
	if c.Metric != "exchange_peer_collector_health" {
		return false
	}
	m := peerSummary.FindStringSubmatch(c.Message)
	if m == nil {
		return false
	}
	failures, _ := strconv.Atoi(m[2])
	total, _ := strconv.Atoi(m[1])
	if total < 1 || failures > total || (e.Status == "ok" && failures != 0) || (e.Status == "critical" && failures == 0) {
		return false
	}
	if e.Status != "ok" && e.Status != "critical" {
		return false
	}
	peers := map[string]bool{}
	for _, other := range all {
		oc := eventContext(other)
		if oc.Metric == "exchange_peer_reachable" && oc.Host == c.Host && oc.Labels["peer"] != "" && other.Status == e.Status && other.LastSeen.Equal(e.LastSeen) && other.ObservedAt.Equal(e.ObservedAt) {
			peers[oc.Labels["peer"]] = true
		}
	}
	return (e.Status == "critical" && len(peers) == failures) || (e.Status == "ok" && len(peers) > 0)
}

func formatExchangeNotification(state map[string]*exchangeObservation, changed []string, now time.Time) string {
	var all, events []exchangePendingEvent
	overflow := 0
	for _, key := range changed {
		all = append(all, state[key].Pending...)
		overflow += state[key].Overflow
	}
	for _, e := range all {
		if !redundantPeerSummary(e, all) {
			events = append(events, e)
		}
	}
	// Stable chronological order preserves incident→recovery during SMTP outages.
	sort.SliceStable(events, func(i, j int) bool { return events[i].ObservedAt.Before(events[j].ObservedAt) })
	alerts, recoveries, stale := 0, 0, 0
	for _, e := range events {
		switch e.Status {
		case "ok":
			recoveries++
		case "stale":
			stale++
		default:
			alerts++
		}
	}
	var counts []string
	for _, item := range []struct {
		n    int
		name string
	}{{alerts, "alerte"}, {recoveries, "rétablissement"}, {stale, "collecte en retard"}} {
		if item.n == 0 {
			continue
		}
		name := item.name
		if item.n > 1 {
			if name == "collecte en retard" {
				name = "collectes en retard"
			} else {
				name += "s"
			}
		}
		counts = append(counts, fmt.Sprintf("%d %s", item.n, name))
	}
	summary := strings.Join(counts, " · ")
	subject := "[Vigil] Exchange — " + summary
	if len(events) == 1 {
		title, _ := eventPresentation(events[0])
		subject = "[Vigil] Exchange — " + alertStatus(events[0].Status) + " : " + title
	}
	subject = exchangeMetricMessage(subject)
	if r := []rune(subject); len(r) > 170 {
		subject = string(r[:169]) + "…"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Sujet : %s\n\nVigil — surveillance Exchange\n%s\nEnvoyé le : %s\n", subject, summary, readableTime(now))
	for _, e := range events {
		title, lines := eventPresentation(e)
		fmt.Fprintf(&b, "\n[%s] %s\n", alertStatus(e.Status), title)
		for _, line := range lines {
			fmt.Fprintln(&b, line)
		}
		fmt.Fprintf(&b, "Détecté le : %s\n", readableTime(e.ObservedAt))
		if e.LastSeen.IsZero() {
			b.WriteString("Aucun résultat reçu.\n")
		} else {
			fmt.Fprintf(&b, "Mesure du : %s\n", readableTime(e.LastSeen))
		}
	}
	if overflow > 0 {
		fmt.Fprintf(&b, "\n%d transitions intermédiaires condensées pendant l'indisponibilité SMTP (limite %d par ressource).\n", overflow, exchangeMaxPendingPerResource)
	}
	return b.String()
}
