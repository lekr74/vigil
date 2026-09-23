package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
)

type autodiscoverMonitoringStore interface {
	ListActiveChecks() ([]db.ActiveCheck, error)
	ListSentinels() ([]db.Sentinel, error)
	ListSentinelExclusions(int64) ([]int64, error)
	GetLastActiveCheckResultPerSource(int64) ([]db.ActiveCheckResult, error)
}
type AutodiscoverSource struct {
	ID   int64
	Name string
}
type AutodiscoverCell struct {
	PeerMetricState
	LatencyText string
}
type AutodiscoverRow struct {
	Host              db.Host
	CheckID           int64
	PluginLabel       string
	Enabled           bool
	Cells             []AutodiscoverCell
	Healthy, Expected int
}
type AutodiscoverMonitoring struct {
	Sources           []AutodiscoverSource
	Rows              []AutodiscoverRow
	Healthy, Expected int
}

// Bound time-series reads across dashboard and group viewers. Never fetch full
// history, credentials or response bodies for these views.
var autodiscoverReadSlots = make(chan struct{}, 4)

func loadAutodiscoverMonitoring(ctx context.Context, st autodiscoverMonitoringStore, hosts []db.Host, now time.Time) (*AutodiscoverMonitoring, error) {
	view := &AutodiscoverMonitoring{Sources: []AutodiscoverSource{{ID: 0, Name: "Vigil"}}}
	members := map[int64]db.Host{}
	for _, h := range hosts {
		members[h.ID] = h
	}
	if len(members) == 0 {
		return view, nil
	}
	checks, err := st.ListActiveChecks()
	if err != nil {
		return nil, err
	}
	selected := []db.ActiveCheck{}
	for _, c := range checks {
		if _, ok := members[c.HostID]; !ok {
			continue
		}
		switch c.PluginType {
		case "autodiscover", "autodiscover4", "autodiscover6":
			selected = append(selected, c)
		}
	}
	if len(selected) == 0 {
		return view, nil
	}
	sort.Slice(selected, func(i, j int) bool {
		a, b := members[selected[i].HostID].Hostname, members[selected[j].HostID].Hostname
		if a != b {
			return a < b
		}
		return selected[i].ID < selected[j].ID
	})
	sentinels, err := st.ListSentinels()
	if err != nil {
		return nil, err
	}
	sort.Slice(sentinels, func(i, j int) bool { return sentinels[i].ID < sentinels[j].ID })
	excluded := map[int64]map[int64]bool{}
	for _, s := range sentinels {
		if !s.Enabled {
			continue
		}
		ids, e := st.ListSentinelExclusions(s.ID)
		if e != nil {
			return nil, e
		}
		excluded[s.ID] = map[int64]bool{}
		for _, id := range ids {
			excluded[s.ID][id] = true
		}
		name := s.DisplayName
		if name == "" {
			name = s.Name
		}
		view.Sources = append(view.Sources, AutodiscoverSource{ID: s.ID, Name: name})
	}
	view.Rows = make([]AutodiscoverRow, len(selected))
	var wg sync.WaitGroup
	defer wg.Wait()
	for i, c := range selected {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		label := "IP"
		if c.PluginType == "autodiscover4" {
			label = "IPv4"
		}
		if c.PluginType == "autodiscover6" {
			label = "IPv6"
		}
		view.Rows[i] = AutodiscoverRow{Host: members[c.HostID], CheckID: c.ID, PluginLabel: label, Enabled: c.Enabled, Cells: make([]AutodiscoverCell, len(view.Sources))}
		if !c.Enabled {
			for j := range view.Sources {
				view.Rows[i].Cells[j].PeerMetricState = PeerMetricState{Status: "disabled", Label: "Désactivé"}
			}
			continue
		}
		select {
		case autodiscoverReadSlots <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		wg.Add(1)
		go func(i int, c db.ActiveCheck) {
			defer wg.Done()
			defer func() { <-autodiscoverReadSlots }()
			results, readErr := st.GetLastActiveCheckResultPerSource(c.ID)
			bySource := map[int64]db.ActiveCheckResult{}
			for _, r := range results {
				id := int64(0)
				if r.SentinelID != nil {
					id = *r.SentinelID
				}
				old, ok := bySource[id]
				if !ok || r.Timestamp.After(old.Timestamp) || (r.Timestamp.Equal(old.Timestamp) && r.Status != "up") {
					bySource[id] = r
				}
			}
			row := &view.Rows[i]
			for j, source := range view.Sources {
				if excluded[source.ID][c.ID] {
					row.Cells[j].PeerMetricState = PeerMetricState{Status: "excluded", Label: "Exclu", Message: "Ce contrôle n’est pas attribué à cette sentinelle."}
					continue
				}
				row.Expected++
				cell := AutodiscoverCell{PeerMetricState: PeerMetricState{Status: "missing", Label: "En attente", Message: "Aucun résultat reçu de cette source."}}
				if readErr != nil {
					cell.PeerMetricState = PeerMetricState{Status: "error", Label: "Indisponible", Message: "Les résultats ne peuvent pas être chargés."}
				} else if r, ok := bySource[source.ID]; ok {
					cell = autodiscoverCell(c, r, now)
				}
				row.Cells[j] = cell
				if cell.Status == "ok" {
					row.Healthy++
				}
			}
		}(i, c)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	for _, row := range view.Rows {
		view.Expected += row.Expected
		view.Healthy += row.Healthy
	}
	return view, nil
}

func autodiscoverCell(c db.ActiveCheck, r db.ActiveCheckResult, now time.Time) AutodiscoverCell {
	cell := AutodiscoverCell{PeerMetricState: PeerMetricState{UpdatedAt: r.Timestamp.UTC(), Status: "unknown", Label: "Inconnu"}}
	freshness := 3 * time.Duration(c.CheckInterval) * time.Second
	if freshness < 3*time.Minute {
		freshness = 3 * time.Minute
	}
	switch {
	case r.Timestamp.IsZero():
		cell.Status, cell.Label = "missing", "En attente"
		return cell
	case r.Timestamp.After(now):
		cell.Message = "Horodatage futur : fraîcheur impossible à confirmer."
		return cell
	case now.Sub(r.Timestamp) > freshness:
		cell.Status, cell.Label = "stale", "Ancien"
		cell.Message = "Le dernier résultat est trop ancien pour confirmer l’état actuel."
		return cell
	}
	var detail struct {
		AutodiscoverValid bool
		Status            int
		Stage             string
	}
	detailErr := json.Unmarshal(r.Details, &detail)
	// The Influx latest-per-source projection intentionally omits Details.
	// Autodiscover emits "up" only after authenticating and validating the XML,
	// so that status is authoritative for these compact results. When details
	// are supplied, still reject malformed or contradictory success evidence.
	validated := len(r.Details) == 0 || (detailErr == nil && detail.AutodiscoverValid && detail.Status == 200)
	switch {
	case r.Status == "down" || (r.ConditionsMet != nil && !*r.ConditionsMet):
		cell.Status, cell.Label = "critical", "Échec"
	case r.Status == "degraded":
		cell.Status, cell.Label = "warning", "Dégradé"
	case r.Status == "up" && validated:
		cell.Status, cell.Label = "ok", "OK"
		cell.Message = "Authentification et réponse Autodiscover validées."
	default:
		cell.Message = "Aucun succès Autodiscover valide confirmé."
	}
	if cell.Status == "critical" || cell.Status == "warning" {
		switch detail.Stage {
		case "transport":
			cell.Message = "Accès HTTPS impossible."
		case "authentication":
			cell.Message = "Authentification refusée."
		case "autodiscover":
			cell.Message = "Réponse Autodiscover invalide."
		default:
			cell.Message = "Le contrôle a échoué."
		}
		if detail.Status >= 100 && detail.Status <= 599 {
			cell.Message += fmt.Sprintf(" HTTP %d.", detail.Status)
		}
	}
	if r.LatencyMs != nil && *r.LatencyMs >= 0 {
		cell.LatencyText = fmt.Sprintf("%d ms", *r.LatencyMs)
	}
	return cell
}
