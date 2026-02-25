package auth

import (
	"context"
	"log/slog"
	"net/http"
)

type contextKey string

const UsernameKey contextKey = "username"

func Username(ctx context.Context) string {
	if v, ok := ctx.Value(UsernameKey).(string); ok {
		return v
	}
	return ""
}

func Middleware(headerUsername string, devMode bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			username := r.Header.Get(headerUsername)

			if username == "" && devMode {
				username = "dev"
			}

			if username == "" {
				slog.Warn("auth: no username header", "header", headerUsername, "remote", r.RemoteAddr)
				http.Error(w, `{"error": "unauthorized"}`, http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), UsernameKey, username)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
