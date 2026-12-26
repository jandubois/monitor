package web

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
)

// contextKey is a type for context keys used in this package.
type contextKey string

const (
	// watcherIDKey is the context key for the authenticated watcher's ID.
	watcherIDKey contextKey = "watcherID"
	// watcherNameKey is the context key for the authenticated watcher's name.
	watcherNameKey contextKey = "watcherName"
)

// WatcherIDFromContext returns the watcher ID from the request context.
func WatcherIDFromContext(ctx context.Context) (int, bool) {
	id, ok := ctx.Value(watcherIDKey).(int)
	return id, ok
}

// WatcherNameFromContext returns the watcher name from the request context.
func WatcherNameFromContext(ctx context.Context) (string, bool) {
	name, ok := ctx.Value(watcherNameKey).(string)
	return name, ok
}

// requireAuth lets only the admin token use an endpoint.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return s.requireUserToken(next, false)
}

// requireLimitedAuth lets both the admin token and the limited token use an endpoint.
func (s *Server) requireLimitedAuth(next http.Handler) http.Handler {
	return s.requireUserToken(next, true)
}

func (s *Server) requireUserToken(next http.Handler, allowLimited bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		token := strings.TrimPrefix(auth, "Bearer ")
		if !equalTokens(token, s.config.AuthToken) {
			if s.config.LimitedToken == "" || !equalTokens(token, s.config.LimitedToken) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if !allowLimited {
				http.Error(w, "this endpoint requires the admin token", http.StatusForbidden)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

// equalTokens compares two tokens in constant time, so that response times don't
// tell an attacker how much of a guessed token is correct.
func equalTokens(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (s *Server) requireWatcherAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		token := strings.TrimPrefix(auth, "Bearer ")
		if token == auth {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		// Look up watcher by token
		var watcherID int
		var watcherName string
		var approved int
		err := s.db.DB().QueryRowContext(r.Context(),
			`SELECT id, name, approved FROM watchers WHERE token = ?`, token,
		).Scan(&watcherID, &watcherName, &approved)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if err != nil {
			// The watcher retries a 5xx answer, but drops the result on a 4xx one.
			slog.Error("failed to look up watcher token", "error", err)
			http.Error(w, "failed to look up watcher token", http.StatusInternalServerError)
			return
		}

		// Check if watcher is approved
		if approved == 0 {
			http.Error(w, "watcher not approved", http.StatusForbidden)
			return
		}

		// Store watcher info in context
		ctx := context.WithValue(r.Context(), watcherIDKey, watcherID)
		ctx = context.WithValue(ctx, watcherNameKey, watcherName)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
