package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/asrinfopro/vigil/internal/config"
	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/store"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type contextKey string

const UsernameKey contextKey = "username"
const RoleKey contextKey = "role"

const (
	RoleAdmin  = "admin"
	RoleViewer = "viewer"
)

const (
	sessionCookieName = "vigil_session"
	stateCookieName   = "vigil_state"
	sessionMaxAge     = 28800 // 8 hours
)

// SessionData is stored encrypted in the session cookie.
type SessionData struct {
	Username string   `json:"username"`
	Email    string   `json:"email"`
	Groups   []string `json:"groups"`
}

// Username extracts the username from the request context.
func Username(ctx context.Context) string {
	if v, ok := ctx.Value(UsernameKey).(string); ok {
		return v
	}
	return ""
}

// Role extracts the role from the request context ("admin" or "viewer").
func Role(ctx context.Context) string {
	if v, ok := ctx.Value(RoleKey).(string); ok {
		return v
	}
	return RoleViewer
}

// IsAdmin returns true if the user has the admin role.
func IsAdmin(ctx context.Context) bool {
	return Role(ctx) == RoleAdmin
}

// OIDCAuth handles OAuth2/OIDC authentication with Authentik.
type OIDCAuth struct {
	oauth2Config oauth2.Config
	verifier     *oidc.IDTokenVerifier
	cookieSecret string // hex key for crypto.Encrypt/Decrypt
	secure       bool   // true if redirect_url is https
	adminGroup   string // OIDC group name for admin role
	Store        store.APITokenStore
}

// NewOIDCAuth creates an OIDCAuth using OIDC discovery.
func NewOIDCAuth(ctx context.Context, cfg config.OIDCConfig) (*OIDCAuth, error) {
	if cfg.IssuerURL == "" || cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, fmt.Errorf("auth: oidc issuer_url, client_id, and client_secret are required")
	}
	if cfg.CookieSecret == "" {
		return nil, fmt.Errorf("auth: oidc cookie_secret is required (generate with: openssl rand -hex 32)")
	}

	// Validate cookie_secret is valid hex of correct length
	if _, err := hex.DecodeString(cfg.CookieSecret); err != nil || len(cfg.CookieSecret) != 64 {
		return nil, fmt.Errorf("auth: cookie_secret must be 64 hex chars (32 bytes)")
	}

	provider, err := oidc.NewProvider(ctx, cfg.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("auth: OIDC discovery failed: %w", err)
	}

	oauth2Config := oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		RedirectURL:  cfg.RedirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "groups"},
	}

	verifier := provider.Verifier(&oidc.Config{ClientID: cfg.ClientID})

	return &OIDCAuth{
		oauth2Config: oauth2Config,
		verifier:     verifier,
		cookieSecret: cfg.CookieSecret,
		secure:       strings.HasPrefix(cfg.RedirectURL, "https://"),
		adminGroup:   cfg.AdminGroup,
	}, nil
}

// HandleStart redirects the user to the OIDC provider's authorization page.
func (a *OIDCAuth) HandleStart(w http.ResponseWriter, r *http.Request) {
	state, err := randomHex(16)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     stateCookieName,
		Value:    state,
		Path:     "/",
		MaxAge:   300, // 5 minutes
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})

	http.Redirect(w, r, a.oauth2Config.AuthCodeURL(state), http.StatusFound)
}

// HandleCallback handles the OIDC callback after user authenticates.
func (a *OIDCAuth) HandleCallback(w http.ResponseWriter, r *http.Request) {
	// Verify state
	stateCookie, err := r.Cookie(stateCookieName)
	if err != nil || stateCookie.Value == "" {
		slog.Warn("auth: missing state cookie")
		http.Error(w, "Invalid state", http.StatusBadRequest)
		return
	}

	if r.URL.Query().Get("state") != stateCookie.Value {
		slog.Warn("auth: state mismatch")
		http.Error(w, "Invalid state", http.StatusBadRequest)
		return
	}

	// Clear state cookie
	http.SetCookie(w, &http.Cookie{
		Name:     stateCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})

	// Check for error from provider
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		desc := r.URL.Query().Get("error_description")
		slog.Warn("auth: provider returned error", "error", errParam, "description", desc)
		http.Error(w, fmt.Sprintf("Authentication error: %s", errParam), http.StatusForbidden)
		return
	}

	// Exchange code for tokens
	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "Missing code", http.StatusBadRequest)
		return
	}

	oauth2Token, err := a.oauth2Config.Exchange(r.Context(), code)
	if err != nil {
		slog.Error("auth: token exchange failed", "error", err)
		http.Error(w, "Authentication failed", http.StatusInternalServerError)
		return
	}

	// Extract and verify ID token
	rawIDToken, ok := oauth2Token.Extra("id_token").(string)
	if !ok {
		slog.Error("auth: no id_token in response")
		http.Error(w, "Authentication failed", http.StatusInternalServerError)
		return
	}

	idToken, err := a.verifier.Verify(r.Context(), rawIDToken)
	if err != nil {
		slog.Error("auth: ID token verification failed", "error", err)
		http.Error(w, "Authentication failed", http.StatusInternalServerError)
		return
	}

	// Extract claims
	var claims struct {
		PreferredUsername string   `json:"preferred_username"`
		Email             string   `json:"email"`
		Groups            []string `json:"groups"`
	}
	if err := idToken.Claims(&claims); err != nil {
		slog.Error("auth: failed to extract claims", "error", err)
		http.Error(w, "Authentication failed", http.StatusInternalServerError)
		return
	}

	username := claims.PreferredUsername
	if username == "" {
		username = claims.Email
	}
	if username == "" {
		slog.Error("auth: no username or email in claims")
		http.Error(w, "Authentication failed: no username", http.StatusForbidden)
		return
	}

	// Create session
	session := SessionData{
		Username: username,
		Email:    claims.Email,
		Groups:   claims.Groups,
	}

	sessionJSON, err := json.Marshal(session)
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	encrypted, err := crypto.Encrypt(string(sessionJSON), a.cookieSecret)
	if err != nil {
		slog.Error("auth: failed to encrypt session", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    encrypted,
		Path:     "/",
		MaxAge:   sessionMaxAge,
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})

	slog.Info("auth: user logged in", "username", username)
	http.Redirect(w, r, "/", http.StatusFound)
}

// HandleLogout clears the session cookie.
func (a *OIDCAuth) HandleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/auth/login", http.StatusFound)
}

// Middleware checks for a valid Bearer token or session cookie and injects the username into context.
func (a *OIDCAuth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check Bearer token first (for API clients — always admin role)
		if authHeader := r.Header.Get("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
			token := strings.TrimPrefix(authHeader, "Bearer ")
			hash := sha256Hex(token)
			if a.Store == nil {
				slog.Error("auth: api token store not configured")
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
			apiToken, err := a.Store.GetAPITokenByHash(hash)
			if err != nil || apiToken == nil {
				slog.Warn("auth: invalid api token",
					"ip", r.RemoteAddr,
					"forwarded_for", r.Header.Get("X-Forwarded-For"),
				)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"error": "invalid token"}`))
				return
			}
			go func() {
				if err := a.Store.UpdateAPITokenLastUsed(apiToken.ID); err != nil {
					slog.Warn("auth: failed to update api token last_used", "token_id", apiToken.ID, "error", err)
				}
			}()
			ctx := context.WithValue(r.Context(), UsernameKey, apiToken.Username)
			ctx = context.WithValue(ctx, RoleKey, RoleAdmin)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		// Fall back to session cookie
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			a.handleUnauthorized(w, r)
			return
		}

		sessionJSON, err := crypto.Decrypt(cookie.Value, a.cookieSecret)
		if err != nil {
			slog.Warn("auth: invalid session cookie", "error", err)
			// Clear the bad cookie
			http.SetCookie(w, &http.Cookie{
				Name:     sessionCookieName,
				Value:    "",
				Path:     "/",
				MaxAge:   -1,
				HttpOnly: true,
				Secure:   a.secure,
				SameSite: http.SameSiteLaxMode,
			})
			a.handleUnauthorized(w, r)
			return
		}

		var session SessionData
		if err := json.Unmarshal([]byte(sessionJSON), &session); err != nil {
			slog.Warn("auth: corrupt session data", "error", err)
			a.handleUnauthorized(w, r)
			return
		}

		ctx := context.WithValue(r.Context(), UsernameKey, session.Username)

		// Determine role from OIDC groups
		role := RoleViewer
		if a.adminGroup == "" {
			// No admin_group configured → everyone is admin (backward compatible)
			role = RoleAdmin
		} else {
			for _, g := range session.Groups {
				if g == a.adminGroup {
					role = RoleAdmin
					break
				}
			}
		}
		ctx = context.WithValue(ctx, RoleKey, role)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *OIDCAuth) handleUnauthorized(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Content-Type", "application/json")
		http.Error(w, `{"error": "unauthorized"}`, http.StatusUnauthorized)
		return
	}
	http.Redirect(w, r, "/auth/login", http.StatusFound)
}

// DevMiddleware injects a dev username without any authentication (always admin).
func DevMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), UsernameKey, "dev")
		ctx = context.WithValue(ctx, RoleKey, RoleAdmin)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// AdminOnly is a middleware that restricts access to admin users.
// Viewers are redirected to /status (web) or get 403 (API).
func AdminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsAdmin(r.Context()) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				w.Write([]byte(`{"error": "admin access required"}`))
				return
			}
			http.Redirect(w, r, "/status", http.StatusFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// GenerateCSRFToken creates a CSRF token from the session cookie value.
func GenerateCSRFToken(sessionCookie, secret string) string {
	key, _ := hex.DecodeString(secret)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(sessionCookie))
	return hex.EncodeToString(mac.Sum(nil))
}

// CSRFProtection validates the X-CSRF-Token header on mutating requests.
// Bearer token requests are exempt (already authenticated per-request).
func CSRFProtection(cookieSecret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS" {
				next.ServeHTTP(w, r)
				return
			}
			// Exempt Bearer token requests
			if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				next.ServeHTTP(w, r)
				return
			}
			cookie, err := r.Cookie(sessionCookieName)
			if err != nil || cookie.Value == "" {
				next.ServeHTTP(w, r)
				return
			}
			expected := GenerateCSRFToken(cookie.Value, cookieSecret)
			token := r.Header.Get("X-CSRF-Token")
			if !hmac.Equal([]byte(token), []byte(expected)) {
				http.Error(w, "CSRF token mismatch", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
