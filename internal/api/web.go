package api

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/version"
	"github.com/go-chi/chi/v5"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static/*
var staticFS embed.FS

var tmplMap map[string]*template.Template

// iconSVGs maps icon names to their SVG inner content (no outer <svg> tag).
var iconSVGs = map[string]string{
	"vi-hosts":           `<rect x="3" y="4" width="18" height="12" rx="2"/><line x1="8" y1="20" x2="16" y2="20"/><line x1="12" y1="16" x2="12" y2="20"/><circle cx="12" cy="10" r="1.5" fill="currentColor" stroke="none"/>`,
	"vi-services":        `<circle cx="12" cy="12" r="3"/><circle cx="12" cy="12" r="7.5" stroke-dasharray="3 4.7"/><circle cx="12" cy="3.5" r="1" fill="currentColor" stroke="none"/><circle cx="12" cy="20.5" r="1" fill="currentColor" stroke="none"/><circle cx="4.2" cy="7.5" r="1" fill="currentColor" stroke="none"/><circle cx="19.8" cy="7.5" r="1" fill="currentColor" stroke="none"/><circle cx="4.2" cy="16.5" r="1" fill="currentColor" stroke="none"/><circle cx="19.8" cy="16.5" r="1" fill="currentColor" stroke="none"/>`,
	"vi-gaps":            `<path d="M12 3L2 20h20L12 3z"/><line x1="12" y1="10" x2="12" y2="14"/><circle cx="12" cy="17" r="0.75" fill="currentColor" stroke="none"/>`,
	"vi-sentinels":       `<circle cx="12" cy="14" r="2"/><line x1="12" y1="16" x2="12" y2="21"/><line x1="8" y1="21" x2="16" y2="21"/><path d="M7.5 9.5a6.5 6.5 0 0 1 9 0"/><path d="M4.5 6.5a11 11 0 0 1 15 0"/>`,
	"vi-active-checks":   `<polyline points="2 13 6 13 8.5 8 11 18 13.5 6 16 13 18 13 22 13"/>`,
	"vi-groups":          `<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`,
	"vi-discovered":      `<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="5"/><circle cx="12" cy="12" r="1"/><line x1="12" y1="12" x2="18" y2="6"/><circle cx="15.5" cy="8.5" r="1.5" fill="currentColor" stroke="none" opacity="0.6"/>`,
	"vi-tokens":          `<circle cx="9" cy="12" r="5"/><circle cx="9" cy="12" r="2"/><line x1="14" y1="12" x2="21" y2="12"/><line x1="18" y1="9.5" x2="18" y2="12"/><line x1="20" y1="10" x2="20" y2="12"/>`,
	"vi-settings":        `<line x1="4" y1="7" x2="20" y2="7"/><line x1="4" y1="12" x2="20" y2="12"/><line x1="4" y1="17" x2="20" y2="17"/><circle cx="8" cy="7" r="2" fill="currentColor" stroke="currentColor"/><circle cx="15" cy="12" r="2" fill="currentColor" stroke="currentColor"/><circle cx="10" cy="17" r="2" fill="currentColor" stroke="currentColor"/>`,
	"vi-dashboard":       `<rect x="3" y="3" width="7" height="9" rx="1.5"/><rect x="14" y="3" width="7" height="5" rx="1.5"/><rect x="3" y="16" width="7" height="5" rx="1.5"/><rect x="14" y="12" width="7" height="9" rx="1.5"/>`,
	"vi-http":            `<circle cx="12" cy="12" r="9"/><ellipse cx="12" cy="12" rx="4" ry="9"/><line x1="3" y1="12" x2="21" y2="12"/><path d="M4.5 7.5h15"/><path d="M4.5 16.5h15"/>`,
	"vi-tcp":             `<rect x="6" y="8" width="12" height="8" rx="1.5"/><line x1="9" y1="11" x2="9" y2="13"/><line x1="12" y1="11" x2="12" y2="13"/><line x1="15" y1="11" x2="15" y2="13"/><line x1="6" y1="12" x2="2" y2="12"/><line x1="18" y1="12" x2="22" y2="12"/>`,
	"vi-ping":            `<circle cx="12" cy="18" r="2" fill="currentColor" stroke="none"/><path d="M8.5 14a5 5 0 0 1 7 0"/><path d="M5.5 11a9 9 0 0 1 13 0"/><path d="M2.5 8a13 13 0 0 1 19 0"/>`,
	"vi-dns":             `<rect x="5" y="3" width="14" height="18" rx="2"/><line x1="9" y1="7" x2="15" y2="7"/><line x1="9" y1="10" x2="15" y2="10"/><line x1="9" y1="13" x2="13" y2="13"/><circle cx="12" cy="17.5" r="1" fill="currentColor" stroke="none"/>`,
	"vi-tls":             `<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/><circle cx="12" cy="16" r="1.5" fill="currentColor" stroke="none"/>`,
	"vi-status-up":       `<circle cx="12" cy="12" r="9"/><polyline points="8 12 11 15 16 9"/>`,
	"vi-status-down":     `<circle cx="12" cy="12" r="9"/><line x1="9" y1="9" x2="15" y2="15"/><line x1="15" y1="9" x2="9" y2="15"/>`,
	"vi-status-degraded": `<circle cx="12" cy="12" r="9"/><line x1="8" y1="12" x2="16" y2="12"/>`,
	"vi-trigger":         `<polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/>`,
	"vi-edit":            `<path d="M15.5 4.5l4 4L8 20H4v-4L15.5 4.5z"/>`,
	"vi-delete":          `<polyline points="3 6 5 6 21 6"/><path d="M19 6l-1 14a2 2 0 0 1-2 2H8a2 2 0 0 1-2-2L5 6"/><line x1="10" y1="10" x2="10" y2="17"/><line x1="14" y1="10" x2="14" y2="17"/><path d="M9 6V4a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2"/>`,
	"vi-sun":             `<circle cx="12" cy="12" r="4"/><line x1="12" y1="2" x2="12" y2="5"/><line x1="12" y1="19" x2="12" y2="22"/><line x1="4.22" y1="4.22" x2="6.34" y2="6.34"/><line x1="17.66" y1="17.66" x2="19.78" y2="19.78"/><line x1="2" y1="12" x2="5" y2="12"/><line x1="19" y1="12" x2="22" y2="12"/><line x1="4.22" y1="19.78" x2="6.34" y2="17.66"/><line x1="17.66" y1="6.34" x2="19.78" y2="4.22"/>`,
	"vi-moon":            `<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/>`,
	"vi-add":             `<circle cx="12" cy="12" r="9"/><line x1="12" y1="8" x2="12" y2="16"/><line x1="8" y1="12" x2="16" y2="12"/>`,
	"vi-notifications":   `<path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.73 21a2 2 0 0 1-3.46 0"/>`,
	"vi-search":          `<circle cx="11" cy="11" r="7"/><line x1="16" y1="16" x2="21" y2="21"/>`,
	"vi-status":          `<circle cx="12" cy="12" r="9"/><polyline points="8 12 11 15 16 9"/>`,
	"vi-logout":          `<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><polyline points="16 17 21 12 16 7"/><line x1="21" y1="12" x2="9" y2="12"/>`,
	"vi-incidents":       `<circle cx="12" cy="12" r="9"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/>`,
	"vi-uptime":          `<polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/>`,
	"vi-details":         `<circle cx="12" cy="12" r="9"/><line x1="12" y1="16" x2="12" y2="12"/><line x1="12" y1="8" x2="12.01" y2="8"/>`,
	"vi-adopt":           `<polyline points="20 6 9 17 4 12"/>`,
	"vi-dismiss":         `<line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/>`,
	"vi-test":            `<polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/>`,
	"vi-external-link":   `<path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><polyline points="15 3 21 3 21 9"/><line x1="10" y1="14" x2="21" y2="3"/>`,
	"vi-menu":            `<line x1="3" y1="6" x2="21" y2="6"/><line x1="3" y1="12" x2="21" y2="12"/><line x1="3" y1="18" x2="21" y2="18"/>`,
	"vi-close":           `<line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/>`,
	"vi-chevron-down":    `<polyline points="6 9 12 15 18 9"/>`,
	"vi-palette":         `<circle cx="12" cy="12" r="9"/><circle cx="8" cy="9" r="1.2" fill="currentColor" stroke="none"/><circle cx="12" cy="7" r="1.2" fill="currentColor" stroke="none"/><circle cx="16" cy="9" r="1.2" fill="currentColor" stroke="none"/><circle cx="17" cy="13.5" r="1.2" fill="currentColor" stroke="none"/><path d="M12 21a3 3 0 0 1-3-3c0-2 3-2 3-4s-1.5-3-1-3"/>`,
}

var funcMap = template.FuncMap{
	"sub":       func(a, b int) int { return a - b },
	"hasPrefix": strings.HasPrefix,
	"split":     strings.Split,
	"upper":     strings.ToUpper,
	"initial": func(s string) string {
		if s == "" {
			return "?"
		}
		return strings.ToUpper(string([]rune(s)[0]))
	},
	"timeAgo": func(t time.Time) string {
		if t.IsZero() {
			return "—"
		}
		d := time.Since(t)
		switch {
		case d < 0:
			return t.Format("15:04")
		case d < time.Minute:
			return fmt.Sprintf("%ds ago", int(d.Seconds()))
		case d < time.Hour:
			return fmt.Sprintf("%dm ago", int(d.Minutes()))
		case d < 24*time.Hour:
			return fmt.Sprintf("%dh ago", int(d.Hours()))
		default:
			return fmt.Sprintf("%dd ago", int(d.Hours()/24))
		}
	},
	"deref": func(p *int64) int64 {
		if p != nil {
			return *p
		}
		return 0
	},
	"deref_int": func(p *int) int {
		if p != nil {
			return *p
		}
		return 0
	},
	"deref_bool": func(p *bool) bool {
		if p != nil {
			return *p
		}
		return false
	},
	"icon": func(name string) template.HTML {
		inner, ok := iconSVGs[name]
		if !ok {
			return template.HTML(`<!-- unknown icon: ` + name + ` -->`)
		}
		return template.HTML(`<svg class="vi ` + name + `" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">` + inner + `</svg>`)
	},
	"brand": func(name string) template.HTML {
		// Inline a brand SVG asset from static/ so currentColor inherits the surrounding text color.
		path := "static/" + name + ".svg"
		raw, err := staticFS.ReadFile(path)
		if err != nil {
			return template.HTML(`<!-- unknown brand asset: ` + name + ` -->`)
		}
		return template.HTML(raw)
	},
	"pct": func(num, denom int) float64 {
		if denom == 0 {
			return 0
		}
		return math.Round(float64(num)*1000/float64(denom)) / 10
	},
	"divf": func(num, denom float64) float64 {
		if denom == 0 {
			return 0
		}
		return num / denom
	},
	"json": func(v any) string {
		b, _ := json.Marshal(v)
		return string(b)
	},
	"sentinelOnline": func(lastSeen *time.Time) bool {
		if lastSeen == nil {
			return false
		}
		return time.Since(*lastSeen) < 3*time.Minute
	},
	"sparkline": func(points []db.ActiveCheckHistoryPoint, width, height int) template.HTML {
		if len(points) == 0 {
			return template.HTML(fmt.Sprintf(`<svg width="%d" height="%d" class="sparkline"></svg>`, width, height))
		}
		var coords []string
		maxLatency := 1
		for _, p := range points {
			if p.LatencyMs != nil && *p.LatencyMs > maxLatency {
				maxLatency = *p.LatencyMs
			}
		}
		for i, p := range points {
			x := float64(i) / float64(len(points)-1) * float64(width)
			val := 0
			if p.LatencyMs != nil {
				val = *p.LatencyMs
			}
			y := float64(height) - (float64(val)/float64(maxLatency))*float64(height-2) - 1
			coords = append(coords, fmt.Sprintf("%.1f,%.1f", x, y))
		}
		// Determine color based on last status
		color := "var(--color-up)"
		if last := points[len(points)-1]; last.Status == "down" {
			color = "var(--color-down)"
		} else if last.Status == "degraded" {
			color = "var(--color-degraded)"
		}
		return template.HTML(fmt.Sprintf(
			`<svg width="%d" height="%d" class="sparkline"><polyline fill="none" stroke="%s" stroke-width="1.5" points="%s"/></svg>`,
			width, height, color, strings.Join(coords, " "),
		))
	},
	"incidentDuration": func(inc db.Incident) string {
		end := time.Now()
		if inc.ResolvedAt != nil {
			end = *inc.ResolvedAt
		}
		d := end.Sub(inc.StartedAt)
		if d < time.Minute {
			return fmt.Sprintf("%ds", int(d.Seconds()))
		}
		if d < time.Hour {
			return fmt.Sprintf("%dm", int(d.Minutes()))
		}
		if d < 24*time.Hour {
			h := int(d.Hours())
			m := int(d.Minutes()) % 60
			return fmt.Sprintf("%dh %dm", h, m)
		}
		days := int(d.Hours()) / 24
		h := int(d.Hours()) % 24
		return fmt.Sprintf("%dd %dh", days, h)
	},
}

func init() {
	tmplMap = make(map[string]*template.Template)
	pages := []string{
		"dashboard.html",
		"hosts.html",
		"host_detail.html",
		"groups.html",
		"group_detail.html",
		"services.html",
		"sentinels.html",
		"discovered.html",
		"active_checks.html",
		"active_check_detail.html",
		"settings.html",
		"status.html",
	}
	for _, page := range pages {
		tmplMap[page] = template.Must(
			template.New("").Funcs(funcMap).ParseFS(templatesFS,
				"templates/layout.html",
				"templates/"+page,
			),
		)
	}

	// Standalone pages (no layout)
	tmplMap["login.html"] = template.Must(
		template.New("").Funcs(funcMap).ParseFS(templatesFS, "templates/login.html"),
	)
}

func renderTemplate(w http.ResponseWriter, name string, data any) {
	t, ok := tmplMap[name]
	if !ok {
		slog.Error("web: unknown template", "name", name)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		slog.Error("web: template error", "template", name, "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	buf.WriteTo(w)
}

// RegisterAdminWebRoutes registers web routes that require admin role.
// The / and /status routes are registered separately in router.go (accessible to all authenticated users).
func RegisterAdminWebRoutes(r chi.Router, s *Server) {
	r.Get("/hosts", s.webHosts)
	r.Get("/hosts/{id}", s.webHostDetail)
	r.Get("/groups", s.webGroups)
	r.Get("/groups/{id}", s.webGroupDetail)
	r.Get("/services", s.webServices)
	r.Get("/sentinels", s.webSentinels)
	r.Get("/discovered", s.webDiscovered)
	r.Get("/active-checks", s.webActiveChecks)
	r.Get("/active-checks/{id}", s.webActiveCheckDetail)
	r.Get("/settings", s.webSettings)
}

type pageData struct {
	Title       string
	Username    string
	IsAdmin     bool
	Version     string
	CurrentPath string
	Config      interface{}
	Data        interface{}
	CSRFToken   string
}

func (s *Server) newPageData(r *http.Request, title string, data interface{}) pageData {
	csrfToken := ""
	if cookie, err := r.Cookie("vigil_session"); err == nil && cookie.Value != "" {
		secret := ""
		if s.Config != nil {
			secret = s.Config.Auth.OIDC.CookieSecret
		}
		if secret != "" {
			csrfToken = auth.GenerateCSRFToken(cookie.Value, secret)
		}
	}
	return pageData{
		Title:       title,
		Username:    auth.Username(r.Context()),
		IsAdmin:     auth.IsAdmin(r.Context()),
		Version:     version.Version,
		CurrentPath: r.URL.Path,
		Config:      s.Config,
		Data:        data,
		CSRFToken:   csrfToken,
	}
}

// buildSentinelMap returns a map of sentinel ID → name for use in templates.
func (s *Server) buildSentinelMap() map[int64]string {
	sentinels, _ := s.dataStore().ListSentinels()
	m := make(map[int64]string, len(sentinels))
	for _, sent := range sentinels {
		name := sent.DisplayName
		if name == "" {
			name = sent.Name
		}
		m[sent.ID] = name
	}
	return m
}

func (s *Server) webLogin(w http.ResponseWriter, r *http.Request) {
	data := struct {
		Version string
	}{
		Version: version.Version,
	}

	t := tmplMap["login.html"]
	if err := t.ExecuteTemplate(w, "login.html", data); err != nil {
		slog.Error("web: login template error", "error", err)
		http.Error(w, "Internal Server Error", 500)
	}
}

func (s *Server) webDashboard(w http.ResponseWriter, r *http.Request) {
	summary, err := s.dataStore().GetDashboardSummary()
	if err != nil {
		slog.Error("web: failed to get dashboard", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	gaps, _ := s.dataStore().GetGaps()
	failingActive, _ := s.dataStore().GetFailingActiveChecks()

	// Incidents
	openIncidents, _ := s.dataStore().GetOpenIncidents()
	recentIncidents, _ := s.dataStore().ListIncidents(time.Now().Add(-7*24*time.Hour), "")

	// Availability (24h)
	availability24h, _ := s.dataStore().GetServiceAvailability(time.Now().Add(-24 * time.Hour))

	// Compute average uptime
	avgUptime := 0.0
	if len(availability24h) > 0 {
		total := 0.0
		for _, a := range availability24h {
			total += a.UptimePct
		}
		avgUptime = math.Round(total/float64(len(availability24h))*10) / 10
	}

	// Active checks with 24h sparkline history
	type CheckWithHistory struct {
		Check   db.ActiveCheck
		Host    string
		Last    *db.ActiveCheckResult
		History []db.ActiveCheckHistoryPoint
	}
	allChecks, _ := s.dataStore().ListActiveChecks()
	hosts, _ := s.dataStore().ListHosts("", "", "")
	hostMap := make(map[int64]string)
	for _, h := range hosts {
		name := h.DisplayName
		if name == "" {
			name = h.Hostname
		}
		hostMap[h.ID] = name
	}

	var checksWithHistory []CheckWithHistory
	since24h := time.Now().Add(-24 * time.Hour)
	for _, ac := range allChecks {
		if !ac.Enabled {
			continue
		}
		last, _ := s.dataStore().GetLastActiveCheckResult(ac.ID)
		history, _ := s.dataStore().GetActiveCheckHistory(ac.ID, since24h)
		checksWithHistory = append(checksWithHistory, CheckWithHistory{
			Check:   ac,
			Host:    hostMap[ac.HostID],
			Last:    last,
			History: history,
		})
	}

	// Metric alerts (warning/critical)
	metricAlerts, _ := s.dataStore().ListMetricAlerts()

	// Client filter values for dropdown
	clientValues, _ := s.dataStore().ListTagValues("client")

	// Sentinels (for the dashboard strip + online count KPI).
	sentinels, _ := s.dataStore().ListSentinels()
	sentinelsOnline := 0
	for _, sent := range sentinels {
		if sent.LastSeen != nil && time.Since(*sent.LastSeen) < 3*time.Minute {
			sentinelsOnline++
		}
	}

	enabledChecks := len(checksWithHistory)

	data := map[string]any{
		"Summary":           summary,
		"Gaps":              gaps,
		"FailingActive":     failingActive,
		"OpenIncidents":     openIncidents,
		"RecentIncidents":   recentIncidents,
		"Availability":      availability24h,
		"AvgUptime":         avgUptime,
		"ChecksWithHistory": checksWithHistory,
		"HostMap":           hostMap,
		"MetricAlerts":      metricAlerts,
		"ClientValues":      clientValues,
		"Sentinels":         sentinels,
		"SentinelsOnline":   sentinelsOnline,
		"EnabledChecks":     enabledChecks,
	}

	renderTemplate(w, "dashboard.html", s.newPageData(r, "Dashboard", data))
}

func (s *Server) webHosts(w http.ResponseWriter, r *http.Request) {
	tag := r.URL.Query().Get("tag")
	search := r.URL.Query().Get("search")
	group := r.URL.Query().Get("group")

	hosts, err := s.dataStore().ListHosts(tag, search, group)
	if err != nil {
		slog.Error("web: failed to list hosts", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	services, _ := s.dataStore().ListServiceDefinitions("", nil)
	groups, _ := s.dataStore().ListServiceGroups()
	checkSummaries, _ := s.dataStore().GetHostCheckSummaries()

	// Build groupID → display name map for the template
	groupMap := make(map[int64]string)
	for _, g := range groups {
		name := g.DisplayName
		if name == "" {
			name = g.Name
		}
		groupMap[g.ID] = name
	}

	// Client values for filter dropdown
	clientValues, _ := s.dataStore().ListTagValues("client")

	data := map[string]any{
		"Hosts":          hosts,
		"Services":       services,
		"Groups":         groups,
		"GroupMap":       groupMap,
		"CheckSummaries": checkSummaries,
		"ClientValues":   clientValues,
		"Filter": map[string]string{
			"tag":    tag,
			"search": search,
			"group":  group,
		},
	}

	renderTemplate(w, "hosts.html", s.newPageData(r, "Hosts", data))
}

func (s *Server) webHostDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "Invalid ID", 400)
		return
	}

	host, err := s.dataStore().GetHost(id)
	if err != nil || host == nil {
		http.Error(w, "Host not found", 404)
		return
	}

	checks, _ := s.dataStore().GetCheckLatestForHost(id)
	activeChecks, _ := s.dataStore().GetActiveCheckLatestForHost(id)
	aliases, _ := s.dataStore().ListHostAliases(id)
	expectations, _ := s.dataStore().GetHostExpectations(id)
	services, _ := s.dataStore().ListServiceDefinitions("", nil)
	groups, _ := s.dataStore().ListServiceGroups()

	// Build a map of serviceID → true for checked expectations
	expMap := make(map[int64]bool)
	for _, e := range expectations {
		if e.Expected {
			expMap[e.ServiceID] = true
		}
	}

	// Build serviceID → name map and extract provider links from check metadata
	svcMap := make(map[int64]string)
	for _, svc := range services {
		name := svc.DisplayName
		if name == "" {
			name = svc.Name
		}
		svcMap[svc.ID] = name
	}

	// Build groupID → name map
	groupMap := make(map[int64]string)
	for _, g := range groups {
		name := g.DisplayName
		if name == "" {
			name = g.Name
		}
		groupMap[g.ID] = name
	}

	type ProviderLink struct {
		ServiceName string
		URL         string
	}
	var providerLinks []ProviderLink
	for _, c := range checks {
		if c.Metadata == "" {
			continue
		}
		var meta map[string]any
		if err := json.Unmarshal([]byte(c.Metadata), &meta); err != nil {
			continue
		}
		if deviceURL, ok := meta["device_url"].(string); ok && deviceURL != "" {
			providerLinks = append(providerLinks, ProviderLink{
				ServiceName: svcMap[c.ServiceID],
				URL:         deviceURL,
			})
		}
	}

	// Phase 3: plugin-based active checks for this host
	pluginChecksDefs, _ := s.dataStore().ListActiveChecksByHost(id)
	type PluginCheckWithResult struct {
		Check         db.ActiveCheck
		Results       []db.ActiveCheckResult // one per source (server + sentinels)
		WorstStatus   string                 // worst status across all sources
		UpCount       int
		DownCount     int
		DegradedCount int
	}
	var pluginChecks []PluginCheckWithResult
	for _, ac := range pluginChecksDefs {
		results, _ := s.dataStore().GetLastActiveCheckResultPerSource(ac.ID)
		worst := "pending"
		up, down, degraded := 0, 0, 0
		for _, r := range results {
			switch r.Status {
			case "down":
				worst = "down"
				down++
			case "degraded":
				if worst != "down" {
					worst = "degraded"
				}
				degraded++
			case "skipped":
				if worst == "pending" || worst == "up" {
					worst = "skipped"
				}
			case "up":
				if worst == "pending" {
					worst = "up"
				}
				up++
			}
		}
		pluginChecks = append(pluginChecks, PluginCheckWithResult{Check: ac, Results: results, WorstStatus: worst, UpCount: up, DownCount: down, DegradedCount: degraded})
	}

	sentinelMap := s.buildSentinelMap()

	channels, _ := s.dataStore().ListNotificationChannels(auth.Username(r.Context()))
	hostChannelIDs, _ := s.dataStore().ListHostChannelIDs(id)

	hostChannelSet := make(map[int64]bool)
	for _, cid := range hostChannelIDs {
		hostChannelSet[cid] = true
	}

	// Host tags (key:value)
	hostTags, _ := s.dataStore().GetHostTags(id)
	tagKeys, _ := s.dataStore().ListTagKeys()

	// Host metrics — categorize into Exchange Health, Mail Queue, Mailboxes, Other
	hostMetrics, _ := s.dataStore().GetHostMetrics(id)

	// Metric category definitions
	healthMetrics := map[string]bool{
		"exchange_health": true, "dag_healthy": true,
		"dag_copy_queue_length": true, "dag_replay_queue_length": true,
		"disk_free_percent": true, "cert_days_remaining": true,
	}
	queueMetrics := map[string]bool{
		"mail_queue_total": true, "mail_queue_messages": true,
		"mail_queue_problem_count": true,
	}
	mailboxMetrics := map[string]bool{
		"mailbox_size_bytes": true, "mailbox_usage_percent": true,
	}

	type MailboxRow struct {
		User    string
		Domain  string
		Size    float64
		Percent float64
		Status  string
		Message string
	}
	type MailboxDomain struct {
		Domain string
		Rows   []*MailboxRow
	}
	mailboxMap := make(map[string]*MailboxRow)
	mailboxSeverity := map[string]int{"ok": 0, "warning": 1, "critical": 2}
	var mailboxUpdatedAt time.Time

	// Exchange Health — structured data for stat cards
	type DAGCopy struct {
		Database     string
		Status       string
		CopyQueue    float64
		CopyStatus   string
		ReplayQueue  float64
		ReplayStatus string
	}
	type DiskInfo struct {
		Drive   string
		FreePct float64
		Status  string
		Message string
	}
	type CertInfo struct {
		Subject  string
		DaysLeft float64
		Status   string
		Message  string
	}
	var healthOverall *db.HostMetric
	dagMap := make(map[string]*DAGCopy) // keyed by database label
	var diskList []DiskInfo
	var certList []CertInfo
	var healthUpdatedAt time.Time
	hasHealthMetrics := false

	// Mail Queue
	type QueueInfo struct {
		Queue        string
		DeliveryType string
		NextHop      string
		MessageCount float64
		Status       string
	}
	var queueTotal *db.HostMetric
	var queueProblemCount *db.HostMetric
	var queueList []QueueInfo
	var queueUpdatedAt time.Time
	hasQueueMetrics := false

	var otherMetrics []db.HostMetric

	for _, m := range hostMetrics {
		switch {
		case mailboxMetrics[m.MetricName]:
			user := m.Labels["user"]
			if user == "" {
				otherMetrics = append(otherMetrics, m)
				continue
			}
			row, ok := mailboxMap[user]
			if !ok {
				domain := user
				if idx := strings.LastIndex(user, "@"); idx >= 0 {
					domain = user[idx+1:]
				}
				row = &MailboxRow{User: user, Domain: domain}
				mailboxMap[user] = row
			}
			if m.MetricName == "mailbox_size_bytes" {
				row.Size = m.MetricValue
			} else {
				row.Percent = m.MetricValue
			}
			// Size and quota usage can report different severities. Show the
			// worst status and its explanation, regardless of metric order.
			if row.Status == "" || mailboxSeverity[m.Status] > mailboxSeverity[row.Status] {
				row.Status = m.Status
				row.Message = m.Message
			} else if m.Status == row.Status && row.Message == "" {
				row.Message = m.Message
			}
			if m.UpdatedAt.After(mailboxUpdatedAt) {
				mailboxUpdatedAt = m.UpdatedAt
			}
		case healthMetrics[m.MetricName]:
			hasHealthMetrics = true
			if m.UpdatedAt.After(healthUpdatedAt) {
				healthUpdatedAt = m.UpdatedAt
			}
			switch m.MetricName {
			case "exchange_health":
				mc := m
				healthOverall = &mc
			case "dag_healthy":
				db := m.Labels["database"]
				d, ok := dagMap[db]
				if !ok {
					d = &DAGCopy{Database: db}
					dagMap[db] = d
				}
				d.Status = m.Status
			case "dag_copy_queue_length":
				db := m.Labels["database"]
				d, ok := dagMap[db]
				if !ok {
					d = &DAGCopy{Database: db}
					dagMap[db] = d
				}
				d.CopyQueue = m.MetricValue
				d.CopyStatus = m.Status
			case "dag_replay_queue_length":
				db := m.Labels["database"]
				d, ok := dagMap[db]
				if !ok {
					d = &DAGCopy{Database: db}
					dagMap[db] = d
				}
				d.ReplayQueue = m.MetricValue
				d.ReplayStatus = m.Status
			case "disk_free_percent":
				diskList = append(diskList, DiskInfo{
					Drive:   m.Labels["drive"],
					FreePct: m.MetricValue,
					Status:  m.Status,
					Message: m.Message,
				})
			case "cert_days_remaining":
				certList = append(certList, CertInfo{
					Subject:  m.Labels["subject"],
					DaysLeft: m.MetricValue,
					Status:   m.Status,
					Message:  m.Message,
				})
			}
		case queueMetrics[m.MetricName]:
			hasQueueMetrics = true
			if m.UpdatedAt.After(queueUpdatedAt) {
				queueUpdatedAt = m.UpdatedAt
			}
			switch m.MetricName {
			case "mail_queue_total":
				mc := m
				queueTotal = &mc
			case "mail_queue_problem_count":
				mc := m
				queueProblemCount = &mc
			case "mail_queue_messages":
				queueList = append(queueList, QueueInfo{
					Queue:        m.Labels["queue"],
					DeliveryType: m.Labels["delivery_type"],
					NextHop:      m.Labels["next_hop"],
					MessageCount: m.MetricValue,
					Status:       m.Status,
				})
			}
		default:
			otherMetrics = append(otherMetrics, m)
		}
	}

	// Build DAG list sorted by database name
	var dagList []DAGCopy
	for _, d := range dagMap {
		dagList = append(dagList, *d)
	}
	sort.Slice(dagList, func(i, j int) bool {
		return dagList[i].Database < dagList[j].Database
	})
	// Sort disks by drive letter
	sort.Slice(diskList, func(i, j int) bool {
		return diskList[i].Drive < diskList[j].Drive
	})
	// Sort certs by days left (ascending = most urgent first)
	sort.Slice(certList, func(i, j int) bool {
		return certList[i].DaysLeft < certList[j].DaysLeft
	})

	// Group mailboxes by domain
	domainMap := make(map[string]*MailboxDomain)
	for _, row := range mailboxMap {
		d, ok := domainMap[row.Domain]
		if !ok {
			d = &MailboxDomain{Domain: row.Domain}
			domainMap[row.Domain] = d
		}
		d.Rows = append(d.Rows, row)
	}
	var mailboxDomains []*MailboxDomain
	for _, d := range domainMap {
		sort.Slice(d.Rows, func(i, j int) bool {
			statusOrder := map[string]int{"critical": 0, "warning": 1, "ok": 2}
			si, sj := statusOrder[d.Rows[i].Status], statusOrder[d.Rows[j].Status]
			if si != sj {
				return si < sj
			}
			return d.Rows[i].Percent > d.Rows[j].Percent
		})
		mailboxDomains = append(mailboxDomains, d)
	}
	sort.Slice(mailboxDomains, func(i, j int) bool {
		return mailboxDomains[i].Domain < mailboxDomains[j].Domain
	})

	// Hero KPIs: per-host check summary + most recent activity timestamp.
	hostSummaries, _ := s.dataStore().GetHostCheckSummaries()
	checkSummary, _ := hostSummaries[host.ID]
	hasCheckSummary := checkSummary.Expected > 0 || checkSummary.Present > 0
	var lastCheckedAt time.Time
	for _, c := range checks {
		if c.CheckedAt.After(lastCheckedAt) {
			lastCheckedAt = c.CheckedAt
		}
	}
	for _, ac := range activeChecks {
		if ac.CheckedAt.After(lastCheckedAt) {
			lastCheckedAt = ac.CheckedAt
		}
	}

	data := map[string]any{
		"Host":              host,
		"CheckSummary":      nil,
		"LastCheckedAt":     lastCheckedAt,
		"Checks":            checks,
		"ActiveChecks":      activeChecks,
		"Aliases":           aliases,
		"Expectations":      expectations,
		"Services":          services,
		"Groups":            groups,
		"ExpMap":            expMap,
		"ServiceMap":        svcMap,
		"GroupMap":          groupMap,
		"ProviderLinks":     providerLinks,
		"PluginChecks":      pluginChecks,
		"SentinelMap":       sentinelMap,
		"Channels":          channels,
		"HostChannelIDs":    hostChannelIDs,
		"HostChannelSet":    hostChannelSet,
		"HostTags":          hostTags,
		"TagKeys":           tagKeys,
		"HostMetrics":       otherMetrics,
		"HasHealth":         hasHealthMetrics,
		"HealthOverall":     healthOverall,
		"DAGList":           dagList,
		"DiskList":          diskList,
		"CertList":          certList,
		"HealthUpdatedAt":   healthUpdatedAt,
		"HasQueue":          hasQueueMetrics,
		"QueueTotal":        queueTotal,
		"QueueProblemCount": queueProblemCount,
		"QueueList":         queueList,
		"QueueUpdatedAt":    queueUpdatedAt,
		"MailboxDomains":    mailboxDomains,
		"MailboxUpdatedAt":  mailboxUpdatedAt,
	}
	if hasCheckSummary {
		data["CheckSummary"] = checkSummary
	}

	renderTemplate(w, "host_detail.html", s.newPageData(r, host.Hostname, data))
}

func (s *Server) webGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.dataStore().ListServiceGroups()
	if err != nil {
		slog.Error("web: failed to list groups", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	summary, _ := s.dataStore().GetDashboardSummary()

	data := map[string]any{
		"Groups":  groups,
		"Summary": summary,
	}

	renderTemplate(w, "groups.html", s.newPageData(r, "Groups", data))
}

func (s *Server) webGroupDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "Invalid ID", 400)
		return
	}

	group, err := s.dataStore().GetServiceGroup(id)
	if err != nil || group == nil {
		http.Error(w, "Group not found", 404)
		return
	}

	services, _ := s.dataStore().ListServiceDefinitions("", &id)
	observedAt := time.Now().UTC()
	groupHosts, peerMatrix, databaseMatrix, monitoringErr := loadGroupMonitoringWithDatabases(s.dataStore(), *group, observedAt)
	monitoringError := ""
	if monitoringErr != nil {
		slog.Error("web: failed to load group monitoring", "group_id", id, "error", monitoringErr)
		monitoringError = "Group hosts and monitoring data could not be loaded."
	}

	data := map[string]any{
		"Group":                     group,
		"Services":                  services,
		"GroupHosts":                groupHosts,
		"PeerMatrix":                peerMatrix,
		"DatabaseMatrix":            databaseMatrix,
		"GroupMonitoringError":      monitoringError,
		"GroupMonitoringObservedAt": observedAt,
	}

	renderTemplate(w, "group_detail.html", s.newPageData(r, group.Name, data))
}

func (s *Server) webSentinels(w http.ResponseWriter, r *http.Request) {
	sentinels, err := s.dataStore().ListSentinels()
	if err != nil {
		slog.Error("web: failed to list sentinels", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	checks, _ := s.dataStore().ListActiveChecks()
	hosts, _ := s.dataStore().ListHosts("", "", "")
	hostMap := make(map[int64]string, len(hosts))
	for _, h := range hosts {
		hostMap[h.ID] = h.Hostname
	}

	triggerToken, _ := s.dataStore().GetSetting("gitlab_trigger_token")
	deployConfigured := s.Config != nil && s.Config.GitLab.URL != "" && triggerToken != ""

	data := map[string]any{
		"Sentinels":        sentinels,
		"ActiveChecks":     checks,
		"HostMap":          hostMap,
		"DeployConfigured": deployConfigured,
	}

	renderTemplate(w, "sentinels.html", s.newPageData(r, "Sentinels", data))
}

func (s *Server) webServices(w http.ResponseWriter, r *http.Request) {
	category := r.URL.Query().Get("category")
	groupIDStr := r.URL.Query().Get("group_id")

	var groupID *int64
	if groupIDStr != "" {
		if gid, err := strconv.ParseInt(groupIDStr, 10, 64); err == nil {
			groupID = &gid
		}
	}

	services, err := s.dataStore().ListServiceDefinitions(category, groupID)
	if err != nil {
		slog.Error("web: failed to list services", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	// Mask sensitive config values for display
	for i := range services {
		plain, err := crypto.DecryptIfNeeded(services[i].Config, s.Config.EncryptionKey)
		if err != nil {
			slog.Error("web: failed to decrypt service config", "service", services[i].Name, "error", err)
			services[i].Config = "{}"
			continue
		}
		services[i].Config = crypto.MaskSensitiveJSON(plain)
	}

	groups, _ := s.dataStore().ListServiceGroups()
	groupMap := make(map[int64]string, len(groups))
	for _, g := range groups {
		name := g.DisplayName
		if name == "" {
			name = g.Name
		}
		groupMap[g.ID] = name
	}

	data := map[string]any{
		"Services": services,
		"Groups":   groups,
		"GroupMap": groupMap,
		"Filter": map[string]string{
			"category": category,
			"group_id": groupIDStr,
		},
	}

	renderTemplate(w, "services.html", s.newPageData(r, "Services", data))
}

func (s *Server) webDiscovered(w http.ResponseWriter, r *http.Request) {
	hosts, err := s.dataStore().ListDiscoveredHosts()
	if err != nil {
		slog.Error("web: failed to list discovered", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	services, _ := s.dataStore().ListServiceDefinitions("", nil)
	svcMap := make(map[int64]string, len(services))
	for _, svc := range services {
		name := svc.DisplayName
		if name == "" {
			name = svc.Name
		}
		svcMap[svc.ID] = name
	}

	data := map[string]any{
		"Hosts":      hosts,
		"ServiceMap": svcMap,
	}

	renderTemplate(w, "discovered.html", s.newPageData(r, "Discovered Hosts", data))
}

func (s *Server) webActiveChecks(w http.ResponseWriter, r *http.Request) {
	pluginType := r.URL.Query().Get("plugin_type")
	statusFilter := r.URL.Query().Get("status")

	checks, err := s.dataStore().ListActiveChecks()
	if err != nil {
		slog.Error("web: failed to list active checks", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	// Filter by plugin type
	if pluginType != "" {
		var filtered []db.ActiveCheck
		for _, c := range checks {
			if c.PluginType == pluginType {
				filtered = append(filtered, c)
			}
		}
		checks = filtered
	}

	// Get last result for each check + filter by status
	lastResults := make(map[int64]*db.ActiveCheckResult)
	var filteredChecks []db.ActiveCheck
	for _, c := range checks {
		result, _ := s.dataStore().GetLastActiveCheckResult(c.ID)
		if result != nil {
			lastResults[c.ID] = result
		}
		if statusFilter != "" {
			if result == nil || result.Status != statusFilter {
				continue
			}
		}
		filteredChecks = append(filteredChecks, c)
	}
	if statusFilter != "" {
		checks = filteredChecks
	}

	hosts, _ := s.dataStore().ListHosts("", "", "")

	hostMap := make(map[int64]string)
	for _, h := range hosts {
		name := h.DisplayName
		if name == "" {
			name = h.Hostname
		}
		hostMap[h.ID] = name
	}

	data := map[string]any{
		"Checks":      checks,
		"LastResults": lastResults,
		"Hosts":       hosts,
		"HostMap":     hostMap,
		"Filter": map[string]string{
			"plugin_type": pluginType,
			"status":      statusFilter,
		},
	}

	renderTemplate(w, "active_checks.html", s.newPageData(r, "Active Checks", data))
}

func (s *Server) webActiveCheckDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "Invalid ID", 400)
		return
	}

	check, err := s.dataStore().GetActiveCheck(id)
	if err != nil || check == nil {
		http.Error(w, "Active check not found", 404)
		return
	}

	lastResult, _ := s.dataStore().GetLastActiveCheckResult(id)
	results, _ := s.dataStore().ListActiveCheckResults(id, 100)

	hosts, _ := s.dataStore().ListHosts("", "", "")

	hostMap := make(map[int64]string)
	for _, h := range hosts {
		name := h.DisplayName
		if name == "" {
			name = h.Hostname
		}
		hostMap[h.ID] = name
	}

	sentinelMap := s.buildSentinelMap()

	// Decrypt config and notify_urls for edit form
	plainConfig := string(check.Config)
	if s.Config.EncryptionKey != "" {
		if dec, err := crypto.DecryptIfNeeded(plainConfig, s.Config.EncryptionKey); err == nil {
			plainConfig = dec
		}
	}
	// Resolve host channels for display
	hostChannelIDs, _ := s.dataStore().ListHostChannelIDs(check.HostID)
	channels, _ := s.dataStore().ListNotificationChannels(auth.Username(r.Context()))
	channelMap := make(map[int64]string)
	for _, ch := range channels {
		channelMap[ch.ID] = ch.Name
	}

	data := map[string]any{
		"Check":          check,
		"LastResult":     lastResult,
		"Results":        results,
		"HostMap":        hostMap,
		"SentinelMap":    sentinelMap,
		"PlainConfig":    plainConfig,
		"HostChannelIDs": hostChannelIDs,
		"ChannelMap":     channelMap,
	}

	renderTemplate(w, "active_check_detail.html", s.newPageData(r, "Active Check", data))
}

func (s *Server) webSettings(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	channels, err := s.dataStore().ListNotificationChannels(username)
	if err != nil {
		slog.Error("web: failed to list channels", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	if channels == nil {
		channels = []db.NotificationChannel{}
	}

	tokens, err := s.dataStore().ListAPITokens(username)
	if err != nil {
		slog.Error("web: failed to list tokens", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	if tokens == nil {
		tokens = []db.APIToken{}
	}

	groups, _ := s.dataStore().ListServiceGroups()
	if groups == nil {
		groups = []db.ServiceGroup{}
	}
	services, _ := s.dataStore().ListServiceDefinitions("", nil)
	if services == nil {
		services = []db.ServiceDefinition{}
	}

	// GitLab integration status
	gitlabURL := ""
	gitlabProject := ""
	if s.Config != nil {
		gitlabURL = s.Config.GitLab.URL
		gitlabProject = s.Config.GitLab.ProjectID
	}
	triggerToken, _ := s.dataStore().GetSetting("gitlab_trigger_token")
	gitlabTriggerConfigured := triggerToken != ""
	deployConfigured := gitlabURL != "" && gitlabProject != "" && gitlabTriggerConfigured

	data := map[string]any{
		"Channels":                channels,
		"Tokens":                  tokens,
		"Groups":                  groups,
		"Services":                services,
		"GitLabURL":               gitlabURL,
		"GitLabProject":           gitlabProject,
		"GitLabTriggerConfigured": gitlabTriggerConfigured,
		"DeployConfigured":        deployConfigured,
	}

	renderTemplate(w, "settings.html", s.newPageData(r, "Settings", data))
}

func (s *Server) webStatus(w http.ResponseWriter, r *http.Request) {
	// Services & groups marked as public
	publicGroups, _ := s.dataStore().ListPublicGroups()

	// Build group ID → public services map
	type ServiceStatus struct {
		Service db.ServiceDefinition
		Checks  []db.ActiveCheck
		Last    map[int64]*db.ActiveCheckResult // checkID → last result
	}
	type GroupWithServices struct {
		Group    db.ServiceGroup
		Services []ServiceStatus
	}

	var groups []GroupWithServices
	for _, g := range publicGroups {
		services, _ := s.dataStore().ListServiceDefinitions("", &g.ID)
		var svcStatuses []ServiceStatus
		for _, svc := range services {
			if !svc.Public {
				continue
			}
			checks, _ := s.dataStore().ListActiveChecksByService(svc.ID)
			lastMap := make(map[int64]*db.ActiveCheckResult)
			for _, c := range checks {
				result, _ := s.dataStore().GetLastActiveCheckResult(c.ID)
				if result != nil {
					lastMap[c.ID] = result
				}
			}
			svcStatuses = append(svcStatuses, ServiceStatus{
				Service: svc,
				Checks:  checks,
				Last:    lastMap,
			})
		}
		if len(svcStatuses) > 0 {
			groups = append(groups, GroupWithServices{Group: g, Services: svcStatuses})
		}
	}

	// Availability (24h, 7d, 30d)
	avail24h, _ := s.dataStore().GetServiceAvailability(time.Now().Add(-24 * time.Hour))
	avail7d, _ := s.dataStore().GetServiceAvailability(time.Now().Add(-7 * 24 * time.Hour))
	avail30d, _ := s.dataStore().GetServiceAvailability(time.Now().Add(-30 * 24 * time.Hour))

	// Open incidents
	openIncidents, _ := s.dataStore().GetOpenIncidents()
	recentIncidents, _ := s.dataStore().ListIncidents(time.Now().Add(-7*24*time.Hour), "resolved")

	// Overall status
	overallStatus := "operational"
	if len(openIncidents) > 0 {
		overallStatus = "degraded"
		for _, inc := range openIncidents {
			if strings.Contains(strings.ToLower(inc.Title), "down") {
				overallStatus = "down"
				break
			}
		}
	}

	data := map[string]any{
		"Groups":          groups,
		"Avail24h":        avail24h,
		"Avail7d":         avail7d,
		"Avail30d":        avail30d,
		"OpenIncidents":   openIncidents,
		"RecentIncidents": recentIncidents,
		"OverallStatus":   overallStatus,
	}

	renderTemplate(w, "status.html", s.newPageData(r, "Status", data))
}
