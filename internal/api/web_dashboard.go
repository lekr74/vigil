package api

import (
	"bytes"
	"context"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
	"github.com/go-chi/chi/v5"
)

const dashboardCheckPreviewLimit = 20

// This limit is shared across dashboard requests, including retries and viewers.
var dashboardCheckSlots = make(chan struct{}, 4)
var dashboardHeavySections = map[string]chan struct{}{"checks": make(chan struct{}, 1), "availability": make(chan struct{}, 1), "autodiscover": make(chan struct{}, 1)}

func (s *Server) webDashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	renderTemplate(w, "dashboard.html", s.newPageData(r, "Dashboard", nil))
}

func (s *Server) webDashboardSection(w http.ResponseWriter, r *http.Request) {
	section := chi.URLParam(r, "section")
	if gate := dashboardHeavySections[section]; gate != nil {
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		default:
			http.Error(w, "Dashboard section already loading", http.StatusServiceUnavailable)
			return
		}
	}

	var data any
	var err error
	st := s.dataStore()
	switch section {
	case "overview":
		data, err = s.dashboardOverview()
	case "autodiscover":
		var hosts []db.Host
		hosts, err = st.ListHosts("", "", "")
		if err == nil {
			var monitoring *AutodiscoverMonitoring
			monitoring, err = loadAutodiscoverMonitoring(r.Context(), st, hosts, time.Now())
			data = map[string]any{"Monitoring": monitoring}
		}
	case "sentinels":
		var sentinels []db.Sentinel
		sentinels, err = st.ListSentinels()
		online, enabled := 0, 0
		views := make([]dashboardSentinel, 0, len(sentinels))
		now := time.Now()
		for _, sent := range sentinels {
			current := sent.LastSeen != nil && !sent.LastSeen.After(now) && now.Sub(*sent.LastSeen) < 3*time.Minute
			views = append(views, dashboardSentinel{Sentinel: sent, Online: sent.Enabled && current})
			if !sent.Enabled {
				continue
			}
			enabled++
			if sent.LastSeen != nil && !sent.LastSeen.After(now) && now.Sub(*sent.LastSeen) < 3*time.Minute {
				online++
			}
		}
		data = map[string]any{"Sentinels": views, "SentinelsOnline": online, "SentinelsEnabled": enabled}
	case "incidents":
		var open, recent []db.Incident
		open, err = st.GetOpenIncidents()
		if err == nil {
			recent, err = st.ListIncidents(time.Now().Add(-7*24*time.Hour), "")
		}
		data = map[string]any{"OpenIncidents": open, "RecentIncidents": recent}
	case "checks":
		data, err = s.dashboardChecks(r.Context())
	case "alerts":
		var alerts []db.HostMetric
		alerts, err = st.ListMetricAlerts()
		data = map[string]any{"MetricAlerts": alerts}
	case "gaps":
		var gaps []db.GapEntry
		gaps, err = st.GetGaps()
		data = map[string]any{"Gaps": gaps}
	case "availability":
		var availability []db.ServiceAvailability
		availability, err = st.GetServiceAvailability(time.Now().Add(-24 * time.Hour))
		average := 0.0
		for _, value := range availability {
			average += value.UptimePct
		}
		if len(availability) > 0 {
			average = math.Round(average/float64(len(availability))*10) / 10
		}
		data = map[string]any{"Availability": availability, "AvgUptime": average}
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		slog.Error("web: dashboard section unavailable", "section", section, "error", err)
		http.Error(w, "Dashboard section unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	var buf bytes.Buffer
	if err = tmplMap["dashboard-sections"].ExecuteTemplate(&buf, "dashboard-"+section, data); err != nil {
		slog.Error("web: dashboard section template", "section", section, "error", err)
		http.Error(w, "Dashboard section unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Vigil-Dashboard-Section", section)
	_, _ = buf.WriteTo(w)
}

// Use reads that report errors: the legacy dashboard summary ignores count and
// group query failures and can turn an unavailable database into healthy zeros.
func (s *Server) dashboardOverview() (any, error) {
	st := s.dataStore()
	groups, err := st.ListServiceGroups()
	if err != nil {
		return nil, err
	}
	hosts, err := st.ListHosts("", "", "")
	if err != nil {
		return nil, err
	}
	services, err := st.ListServiceDefinitions("", nil)
	if err != nil {
		return nil, err
	}
	gaps, err := st.GetGaps()
	if err != nil {
		return nil, err
	}
	summary := db.DashboardSummary{TotalHosts: len(hosts), TotalGroups: len(groups), TotalServices: len(services), TotalGaps: len(gaps)}
	hostCount, serviceCount := make(map[int64]int), make(map[int64]int)
	gapCount := make(map[string]int)
	for _, host := range hosts {
		if host.GroupID != nil {
			hostCount[*host.GroupID]++
		}
	}
	for _, service := range services {
		if service.GroupID != nil {
			serviceCount[*service.GroupID]++
		}
	}
	for _, gap := range gaps {
		gapCount[gap.GroupName]++
	}
	for _, group := range groups {
		summary.Groups = append(summary.Groups, db.GroupSummary{ID: group.ID, Name: group.Name, DisplayName: group.DisplayName, Icon: group.Icon, HostCount: hostCount[group.ID], ServiceCount: serviceCount[group.ID], GapCount: gapCount[group.Name]})
	}
	return map[string]any{"Summary": summary}, nil
}

type dashboardSentinel struct {
	db.Sentinel
	Online bool
}

type dashboardCheckRow struct {
	Check   db.ActiveCheck
	Host    string
	Status  string
	Label   string
	Message string
	Last    *db.ActiveCheckResult
	Sources int
}
type dashboardChecksData struct {
	Checks  []dashboardCheckRow
	Enabled int
	Limit   int
}

func (s *Server) dashboardChecks(ctx context.Context) (any, error) {
	st := s.dataStore()
	checks, err := st.ListActiveChecks()
	if err != nil {
		return nil, err
	}
	incidents, err := st.GetOpenIncidents()
	if err != nil {
		return nil, err
	}
	hosts, err := st.ListHosts("", "", "")
	if err != nil {
		return nil, err
	}
	hostNames := make(map[int64]string)
	for _, host := range hosts {
		name := host.DisplayName
		if name == "" {
			name = host.Hostname
		}
		hostNames[host.ID] = name
	}
	incidentChecks := make(map[int64]bool)
	for _, incident := range incidents {
		if incident.CheckID != nil {
			incidentChecks[*incident.CheckID] = true
		}
	}
	priority := func(check db.ActiveCheck) int {
		if incidentChecks[check.ID] {
			return 0
		}
		return 1
	}
	enabled := make([]db.ActiveCheck, 0, len(checks))
	for _, check := range checks {
		if check.Enabled {
			enabled = append(enabled, check)
		}
	}
	sort.SliceStable(enabled, func(i, j int) bool {
		a, b := priority(enabled[i]), priority(enabled[j])
		if a != b {
			return a < b
		}
		return enabled[i].ID < enabled[j].ID
	})
	data := dashboardChecksData{Enabled: len(enabled), Limit: dashboardCheckPreviewLimit}
	if len(enabled) > dashboardCheckPreviewLimit {
		enabled = enabled[:dashboardCheckPreviewLimit]
	}
	data.Checks = make([]dashboardCheckRow, len(enabled))
	var wg sync.WaitGroup
	for i, check := range enabled {
		if ctx.Err() != nil {
			break
		}
		select {
		case dashboardCheckSlots <- struct{}{}:
		case <-ctx.Done():
			wg.Wait() // Keep the heavy-section gate until already running reads finish.
			return nil, ctx.Err()
		}
		wg.Add(1)
		go func(i int, check db.ActiveCheck) {
			defer wg.Done()
			defer func() { <-dashboardCheckSlots }()
			row := dashboardCheckRow{Check: check, Host: hostNames[check.HostID], Status: "unknown", Label: "Unavailable", Message: "Latest observations could not be loaded"}
			if ctx.Err() == nil {
				results, loadErr := st.GetLastActiveCheckResultPerSource(check.ID)
				if loadErr == nil {
					row = dashboardCheckState(check, hostNames[check.HostID], results, time.Now())
				}
			}
			data.Checks[i] = row
		}(i, check)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return data, nil
}

func dashboardCheckState(check db.ActiveCheck, host string, results []db.ActiveCheckResult, now time.Time) dashboardCheckRow {
	row := dashboardCheckRow{Check: check, Host: host, Status: "unknown", Label: "Pending", Sources: len(results), Message: "No observation received"}
	if len(results) == 0 {
		return row
	}
	freshness := 3 * time.Duration(check.CheckInterval) * time.Second
	if freshness < 3*time.Minute {
		freshness = 3 * time.Minute
	}
	unknown, down, degraded := false, false, false
	for i := range results {
		result := &results[i]
		if row.Last == nil || result.Timestamp.After(row.Last.Timestamp) {
			row.Last = result
		}
		if result.Timestamp.IsZero() || result.Timestamp.After(now) || now.Sub(result.Timestamp) > freshness {
			unknown = true
			continue
		}
		switch result.Status {
		case "down":
			down = true
		case "degraded":
			degraded = true
		case "up":
		default:
			unknown = true
		}
		if result.ConditionsMet != nil && !*result.ConditionsMet {
			down = true
		}
	}
	switch {
	case down:
		row.Status, row.Label = "down", "DOWN"
	case unknown:
		row.Status, row.Label = "unknown", "Stale / unknown"
	case degraded:
		row.Status, row.Label = "degraded", "DEGRADED"
	default:
		row.Status, row.Label = "up", "UP"
	}
	row.Message = "Latest result from each reporting source; stale or unknown observations cannot confirm success"
	return row
}
