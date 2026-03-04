package api

import (
	"embed"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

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

var funcMap = template.FuncMap{
	"sub":        func(a, b int) int { return a - b },
	"hasPrefix":  strings.HasPrefix,
	"split":      strings.Split,
	"deref":      func(p *int64) int64 { if p != nil { return *p }; return 0 },
	"deref_int":  func(p *int) int { if p != nil { return *p }; return 0 },
	"deref_bool": func(p *bool) bool { if p != nil { return *p }; return false },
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
		"tokens.html",
		"settings.html",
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
		template.New("").ParseFS(templatesFS, "templates/login.html"),
	)
}

func renderTemplate(w http.ResponseWriter, name string, data any) {
	t, ok := tmplMap[name]
	if !ok {
		slog.Error("web: unknown template", "name", name)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	if err := t.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("web: template error", "template", name, "error", err)
	}
}

func RegisterWebRoutes(r chi.Router, s *Server) {
	r.Handle("/static/*", http.FileServer(http.FS(staticFS)))

	r.Get("/", s.webDashboard)
	r.Get("/hosts", s.webHosts)
	r.Get("/hosts/{id}", s.webHostDetail)
	r.Get("/groups", s.webGroups)
	r.Get("/groups/{id}", s.webGroupDetail)
	r.Get("/services", s.webServices)
	r.Get("/sentinels", s.webSentinels)
	r.Get("/discovered", s.webDiscovered)
	r.Get("/active-checks", s.webActiveChecks)
	r.Get("/active-checks/{id}", s.webActiveCheckDetail)
	r.Get("/tokens", s.webTokens)
	r.Get("/settings", s.webSettings)
}

type pageData struct {
	Title       string
	Username    string
	Version     string
	CurrentPath string
	Config      interface{}
	Data        interface{}
}

func (s *Server) newPageData(r *http.Request, title string, data interface{}) pageData {
	return pageData{
		Title:       title,
		Username:    auth.Username(r.Context()),
		Version:     version.Version,
		CurrentPath: r.URL.Path,
		Config:      s.Config,
		Data:        data,
	}
}

// buildSentinelMap returns a map of sentinel ID → name for use in templates.
func (s *Server) buildSentinelMap() map[int64]string {
	sentinels, _ := db.ListSentinels(s.DB)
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
	summary, err := db.GetDashboardSummary(s.DB)
	if err != nil {
		slog.Error("web: failed to get dashboard", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	gaps, _ := db.GetGaps(s.DB)
	failingActive, _ := db.GetFailingActiveChecks(s.DB)

	data := map[string]any{
		"Summary":       summary,
		"Gaps":          gaps,
		"FailingActive": failingActive,
	}

	renderTemplate(w, "dashboard.html", s.newPageData(r, "Dashboard", data))
}

func (s *Server) webHosts(w http.ResponseWriter, r *http.Request) {
	tag := r.URL.Query().Get("tag")
	search := r.URL.Query().Get("search")
	group := r.URL.Query().Get("group")

	hosts, err := db.ListHosts(s.DB, tag, search, group)
	if err != nil {
		slog.Error("web: failed to list hosts", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	services, _ := db.ListServiceDefinitions(s.DB, "", nil)
	groups, _ := db.ListServiceGroups(s.DB)
	checkSummaries, _ := db.GetHostCheckSummaries(s.DB)

	// Build groupID → display name map for the template
	groupMap := make(map[int64]string)
	for _, g := range groups {
		name := g.DisplayName
		if name == "" {
			name = g.Name
		}
		groupMap[g.ID] = name
	}

	data := map[string]any{
		"Hosts":          hosts,
		"Services":       services,
		"Groups":         groups,
		"GroupMap":        groupMap,
		"CheckSummaries": checkSummaries,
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

	host, err := db.GetHost(s.DB, id)
	if err != nil || host == nil {
		http.Error(w, "Host not found", 404)
		return
	}

	checks, _ := db.GetCheckLatestForHost(s.DB, id)
	activeChecks, _ := db.GetActiveCheckLatestForHost(s.DB, id)
	aliases, _ := db.ListHostAliases(s.DB, id)
	expectations, _ := db.GetHostExpectations(s.DB, id)
	services, _ := db.ListServiceDefinitions(s.DB, "", nil)
	groups, _ := db.ListServiceGroups(s.DB)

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
	pluginChecksDefs, _ := db.ListActiveChecksByHost(s.DB, id)
	type PluginCheckWithResult struct {
		Check   db.ActiveCheck
		Results []db.ActiveCheckResult // one per source (server + sentinels)
	}
	var pluginChecks []PluginCheckWithResult
	for _, ac := range pluginChecksDefs {
		results, _ := db.GetLastActiveCheckResultPerSource(s.DB, ac.ID)
		pluginChecks = append(pluginChecks, PluginCheckWithResult{Check: ac, Results: results})
	}

	sentinelMap := s.buildSentinelMap()

	channels, _ := db.ListNotificationChannels(s.DB, auth.Username(r.Context()))
	hostChannelIDs, _ := db.ListHostChannelIDs(s.DB, id)

	hostChannelSet := make(map[int64]bool)
	for _, cid := range hostChannelIDs {
		hostChannelSet[cid] = true
	}

	data := map[string]any{
		"Host":           host,
		"Checks":         checks,
		"ActiveChecks":   activeChecks,
		"Aliases":        aliases,
		"Expectations":   expectations,
		"Services":       services,
		"Groups":         groups,
		"ExpMap":         expMap,
		"ServiceMap":     svcMap,
		"GroupMap":        groupMap,
		"ProviderLinks":  providerLinks,
		"PluginChecks":   pluginChecks,
		"SentinelMap":    sentinelMap,
		"Channels":       channels,
		"HostChannelIDs": hostChannelIDs,
		"HostChannelSet": hostChannelSet,
	}

	renderTemplate(w, "host_detail.html", s.newPageData(r, host.Hostname, data))
}

func (s *Server) webGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := db.ListServiceGroups(s.DB)
	if err != nil {
		slog.Error("web: failed to list groups", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	summary, _ := db.GetDashboardSummary(s.DB)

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

	group, err := db.GetServiceGroup(s.DB, id)
	if err != nil || group == nil {
		http.Error(w, "Group not found", 404)
		return
	}

	services, _ := db.ListServiceDefinitions(s.DB, "", &id)

	data := map[string]any{
		"Group":    group,
		"Services": services,
	}

	renderTemplate(w, "group_detail.html", s.newPageData(r, group.Name, data))
}

func (s *Server) webSentinels(w http.ResponseWriter, r *http.Request) {
	sentinels, err := db.ListSentinels(s.DB)
	if err != nil {
		slog.Error("web: failed to list sentinels", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	data := map[string]any{
		"Sentinels": sentinels,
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

	services, err := db.ListServiceDefinitions(s.DB, category, groupID)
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

	groups, _ := db.ListServiceGroups(s.DB)

	data := map[string]any{
		"Services": services,
		"Groups":   groups,
		"Filter": map[string]string{
			"category": category,
			"group_id": groupIDStr,
		},
	}

	renderTemplate(w, "services.html", s.newPageData(r, "Services", data))
}

func (s *Server) webDiscovered(w http.ResponseWriter, r *http.Request) {
	hosts, err := db.ListDiscoveredHosts(s.DB)
	if err != nil {
		slog.Error("web: failed to list discovered", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	services, _ := db.ListServiceDefinitions(s.DB, "", nil)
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

	checks, err := db.ListActiveChecks(s.DB)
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
		result, _ := db.GetLastActiveCheckResult(s.DB, c.ID)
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

	hosts, _ := db.ListHosts(s.DB, "", "", "")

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
		"LastResults":  lastResults,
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

	check, err := db.GetActiveCheck(s.DB, id)
	if err != nil || check == nil {
		http.Error(w, "Active check not found", 404)
		return
	}

	lastResult, _ := db.GetLastActiveCheckResult(s.DB, id)
	results, _ := db.ListActiveCheckResults(s.DB, id, 100)

	hosts, _ := db.ListHosts(s.DB, "", "", "")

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
	hostChannelIDs, _ := db.ListHostChannelIDs(s.DB, check.HostID)
	channels, _ := db.ListNotificationChannels(s.DB, auth.Username(r.Context()))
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

	channels, err := db.ListNotificationChannels(s.DB, username)
	if err != nil {
		slog.Error("web: failed to list channels", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	if channels == nil {
		channels = []db.NotificationChannel{}
	}

	data := map[string]any{
		"Channels": channels,
	}

	renderTemplate(w, "settings.html", s.newPageData(r, "Settings", data))
}

func (s *Server) webTokens(w http.ResponseWriter, r *http.Request) {
	username := auth.Username(r.Context())

	tokens, err := db.ListAPITokens(s.DB, username)
	if err != nil {
		slog.Error("web: failed to list tokens", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}
	if tokens == nil {
		tokens = []db.APIToken{}
	}

	data := map[string]any{
		"Tokens": tokens,
	}

	renderTemplate(w, "tokens.html", s.newPageData(r, "API Tokens", data))
}
