package api

import (
	"embed"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/go-chi/chi/v5"
)

//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static/*
var staticFS embed.FS

var templates *template.Template

func init() {
	templates = template.Must(template.New("").Funcs(template.FuncMap{
		"sub": func(a, b int) int { return a - b },
	}).ParseFS(templatesFS, "templates/*.html"))
}

func RegisterWebRoutes(r chi.Router, s *Server) {
	r.Handle("/static/*", http.FileServer(http.FS(staticFS)))

	r.Get("/", s.webDashboard)
	r.Get("/hosts", s.webHosts)
	r.Get("/hosts/{id}", s.webHostDetail)
	r.Get("/groups", s.webGroups)
	r.Get("/groups/{id}", s.webGroupDetail)
	r.Get("/sentinels", s.webSentinels)
	r.Get("/discovered", s.webDiscovered)
}

type pageData struct {
	Title    string
	Username string
	Config   interface{}
	Data     interface{}
}

func (s *Server) newPageData(r *http.Request, title string, data interface{}) pageData {
	return pageData{
		Title:    title,
		Username: auth.Username(r.Context()),
		Config:   s.Config,
		Data:     data,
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

	if err := templates.ExecuteTemplate(w, "dashboard.html", s.newPageData(r, "Dashboard", data)); err != nil {
		slog.Error("web: template error", "error", err)
	}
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

	data := map[string]any{
		"Hosts":    hosts,
		"Services": services,
		"Groups":   groups,
		"Filter": map[string]string{
			"tag":    tag,
			"search": search,
			"group":  group,
		},
	}

	if err := templates.ExecuteTemplate(w, "hosts.html", s.newPageData(r, "Hosts", data)); err != nil {
		slog.Error("web: template error", "error", err)
	}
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

	data := map[string]any{
		"Host":         host,
		"Checks":       checks,
		"ActiveChecks": activeChecks,
		"Aliases":      aliases,
		"Expectations": expectations,
	}

	if err := templates.ExecuteTemplate(w, "host_detail.html", s.newPageData(r, host.Hostname, data)); err != nil {
		slog.Error("web: template error", "error", err)
	}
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

	if err := templates.ExecuteTemplate(w, "groups.html", s.newPageData(r, "Groups", data)); err != nil {
		slog.Error("web: template error", "error", err)
	}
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

	if err := templates.ExecuteTemplate(w, "group_detail.html", s.newPageData(r, group.Name, data)); err != nil {
		slog.Error("web: template error", "error", err)
	}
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

	if err := templates.ExecuteTemplate(w, "sentinels.html", s.newPageData(r, "Sentinels", data)); err != nil {
		slog.Error("web: template error", "error", err)
	}
}

func (s *Server) webDiscovered(w http.ResponseWriter, r *http.Request) {
	hosts, err := db.ListDiscoveredHosts(s.DB)
	if err != nil {
		slog.Error("web: failed to list discovered", "error", err)
		http.Error(w, "Internal Server Error", 500)
		return
	}

	data := map[string]any{
		"Hosts": hosts,
	}

	if err := templates.ExecuteTemplate(w, "discovered.html", s.newPageData(r, "Discovered Hosts", data)); err != nil {
		slog.Error("web: template error", "error", err)
	}
}
