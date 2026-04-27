package api

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/asrinfopro/vigil/internal/auth"
	"github.com/asrinfopro/vigil/internal/checker"
	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/metrics"
	"github.com/asrinfopro/vigil/internal/notifications"
	"github.com/asrinfopro/vigil/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"golang.org/x/time/rate"
)

type Server struct {
	DB       *sql.DB
	Store    store.Store
	Config   *config.Config
	Metrics  *metrics.Metrics
	Checker  *checker.Checker
	OIDCAuth *auth.OIDCAuth
	Notifier *notifications.Notifier
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; frame-src 'self'")
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		w.Header().Del("Server")
		next.ServeHTTP(w, r)
	})
}

func rateLimited(limiter *rate.Limiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow() {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next(w, r)
	}
}

func NewRouter(s *Server) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)

	// Body size limit (10 MB)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 10*1024*1024)
			next.ServeHTTP(w, r)
		})
	})

	// Global throttle
	r.Use(middleware.ThrottleBacklog(100, 200, 5*time.Second))

	// Static files: always public
	r.Handle("/static/*", http.FileServer(http.FS(staticFS)))

	if s.OIDCAuth != nil {
		// OIDC public routes
		r.Get("/auth/login", s.webLogin)
		r.Get("/auth/start", s.OIDCAuth.HandleStart)
		r.Get("/auth/callback", s.OIDCAuth.HandleCallback)
		r.Get("/auth/logout", s.OIDCAuth.HandleLogout)

		// Everything else requires authentication
		r.Group(func(r chi.Router) {
			r.Use(s.OIDCAuth.Middleware)
			r.Use(auth.CSRFProtection(s.Config.Auth.OIDC.CookieSecret))
			registerProtectedRoutes(r, s)
		})
	} else {
		// Dev mode
		r.Group(func(r chi.Router) {
			r.Use(auth.DevMiddleware)
			registerProtectedRoutes(r, s)
		})
	}

	return r
}

var triggerLimiter = rate.NewLimiter(1, 5) // 1 req/s burst 5

func registerProtectedRoutes(r chi.Router, s *Server) {
	// Routes accessible to ALL authenticated users (admin + viewer)
	r.Get("/status", s.webStatus)

	// Viewer landing: redirect / to /status for non-admins
	r.Get("/", func(w http.ResponseWriter, req *http.Request) {
		if !auth.IsAdmin(req.Context()) {
			http.Redirect(w, req, "/status", http.StatusFound)
			return
		}
		s.webDashboard(w, req)
	})

	// Sentinel internal API (used by sentinel binary, auth via Bearer token = admin)
	r.Route("/api/v1/sentinel", func(r chi.Router) {
		r.Get("/config", s.GetSentinelConfig)
		r.Post("/results", s.PostSentinelResults)
		r.Post("/metrics", s.PostSentinelMetrics)
	})

	// Admin-only routes
	r.Group(func(r chi.Router) {
		r.Use(auth.AdminOnly)

		// API v1 (admin)
		r.Route("/api/v1", func(r chi.Router) {
			// Hosts
			r.Get("/hosts", s.ListHosts)
			r.Post("/hosts", s.CreateHost)
			r.Get("/hosts/{id}", s.GetHost)
			r.Put("/hosts/{id}", s.UpdateHost)
			r.Delete("/hosts/{id}", s.DeleteHost)

			r.Get("/hosts/{id}/aliases", s.ListHostAliases)
			r.Post("/hosts/{id}/aliases", s.CreateHostAlias)
			r.Delete("/hosts/{id}/aliases/{aid}", s.DeleteHostAlias)

			r.Get("/hosts/{id}/expectations", s.GetHostExpectations)
			r.Put("/hosts/{id}/expectations", s.SetHostExpectations)
			r.Get("/hosts/{id}/active-checks", s.ListActiveChecksByHostAPI)
			r.Get("/hosts/{id}/channels", s.ListHostChannelsAPI)
			r.Put("/hosts/{id}/channels", s.SetHostChannelsAPI)
			r.Get("/hosts/{id}/tags", s.GetHostTags)
			r.Put("/hosts/{id}/tags", s.SetHostTags)
			r.Get("/hosts/{id}/metrics", s.GetHostMetrics)

			// Service Groups
			r.Get("/groups", s.ListGroups)
			r.Post("/groups", s.CreateGroup)
			r.Put("/groups/{id}", s.UpdateGroup)
			r.Delete("/groups/{id}", s.DeleteGroup)
			r.Get("/groups/{id}/services", s.ListGroupServices)

			// Service Definitions
			r.Get("/services", s.ListServices)
			r.Post("/services", s.CreateService)
			r.Put("/services/{id}", s.UpdateService)
			r.Delete("/services/{id}", s.DeleteService)

			// Checks (passive)
			r.Get("/checks/latest", s.GetChecksLatest)
			r.Get("/checks/gaps", s.GetChecksGaps)
			r.Post("/checks/trigger", rateLimited(triggerLimiter, s.TriggerChecks))

			// Active checks (status)
			r.Get("/active/latest", s.GetActiveLatest)
			r.Get("/active/failing", s.GetActiveFailing)

			// Active checks (CRUD)
			r.Get("/active-checks", s.ListActiveChecks)
			r.Post("/active-checks", s.CreateActiveCheck)
			r.Get("/active-checks/plugins", s.ListPlugins)
			r.Get("/active-checks/{id}", s.GetActiveCheckByID)
			r.Put("/active-checks/{id}", s.UpdateActiveCheck)
			r.Delete("/active-checks/{id}", s.DeleteActiveCheck)
			r.Get("/active-checks/{id}/results", s.ListActiveCheckResults)
			r.Post("/active-checks/{id}/trigger", rateLimited(triggerLimiter, s.TriggerActiveCheck))

			// Sentinels
			r.Get("/sentinels", s.ListSentinels)
			r.Post("/sentinels", s.CreateSentinel)
			r.Post("/sentinels/deploy", s.DeploySentinels)
			r.Put("/sentinels/{id}", s.UpdateSentinel)
			r.Delete("/sentinels/{id}", s.DeleteSentinel)
			r.Post("/sentinels/{id}/deploy", s.DeploySentinels)
			r.Get("/sentinels/{id}/exclusions", s.ListSentinelExclusions)
			r.Post("/sentinels/{id}/exclusions", s.CreateSentinelExclusion)
			r.Delete("/sentinels/{id}/exclusions/{check_id}", s.DeleteSentinelExclusion)

			// Settings
			r.Get("/settings/{key}", s.GetSettingStatus)
			r.Put("/settings/{key}", s.UpdateSetting)

			// API tokens
			r.Get("/tokens", s.ListMyTokens)
			r.Post("/tokens", s.CreateToken)
			r.Delete("/tokens/{id}", s.DeleteToken)

			// Notification channels
			r.Get("/channels", s.ListMyNotificationChannels)
			r.Post("/channels", s.CreateNotificationChannel)
			r.Put("/channels/{id}", s.UpdateNotificationChannel)
			r.Delete("/channels/{id}", s.DeleteNotificationChannel)
			r.Post("/channels/{id}/test", s.TestNotificationChannel)

			// Tags
			r.Get("/tags", s.ListTagKeys)
			r.Get("/tags/{key}/values", s.ListTagValues)

			// Metrics (read)
			r.Get("/metrics/alerts", s.GetMetricAlerts)
			r.Get("/metrics/names", s.GetMetricNames)

			// Discovered hosts
			r.Get("/discovered", s.ListDiscovered)
			r.Post("/discovered/{id}/adopt", s.AdoptDiscovered)
			r.Post("/discovered/{id}/dismiss", s.DismissDiscovered)

			// Dashboard, Audit & Version
			r.Get("/dashboard/summary", s.GetDashboardSummary)
			r.Get("/dashboard/live", s.GetDashboardLive)
			r.Get("/audit", s.ListAudit)
			r.Get("/version", s.GetVersion)
		})

		// Admin Web UI
		RegisterAdminWebRoutes(r, s)
	})
}
