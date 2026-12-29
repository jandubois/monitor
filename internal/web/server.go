package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jandubois/monitor/internal/config"
	"github.com/jandubois/monitor/internal/db"
	"github.com/jandubois/monitor/internal/notify"
)

// Server is the web backend.
type Server struct {
	db         *db.DB
	config     *config.WebConfig
	server     *http.Server
	dispatcher *notify.Dispatcher
}

// NewServer creates a new web server.
func NewServer(database *db.DB, cfg *config.WebConfig) (*Server, error) {
	if cfg.LimitedToken != "" && cfg.LimitedToken == cfg.AuthToken {
		return nil, errors.New("the limited token must differ from the admin token")
	}

	dispatcher := notify.NewDispatcher(database.DB())

	s := &Server{
		db:         database,
		config:     cfg,
		dispatcher: dispatcher,
	}
	s.server = &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Port),
		Handler: s.routes(),
	}
	return s, nil
}

// Run starts the web server.
func (s *Server) Run(ctx context.Context) error {
	s.loadNotificationChannels(ctx)

	// Start background watcher connection monitor
	if s.config.ConnectionThreshold > 0 {
		go s.monitorWatcherConnections(ctx, s.config.ConnectionThreshold)
		slog.Info("watcher connection monitor started", "threshold", s.config.ConnectionThreshold)
	}

	go s.deleteOldResultsHourly(ctx)

	errCh := make(chan error, 1)
	go func() {
		slog.Info("web server listening", "addr", s.server.Addr)
		if err := s.server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutting down web server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return s.server.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

// loadNotificationChannels loads the enabled channels from the database into the dispatcher.
func (s *Server) loadNotificationChannels(ctx context.Context) {
	if err := s.dispatcher.LoadChannels(ctx); err != nil {
		slog.Error("failed to load notification channels", "error", err)
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// Health check (no auth)
	mux.HandleFunc("GET /api/health", s.handleHealth)

	// Push API (used by watchers)
	// Registration is unauthenticated - watcher sends token in body
	mux.HandleFunc("POST /api/push/register", s.handlePushRegister)
	// Other push endpoints require watcher token authentication
	mux.Handle("POST /api/push/heartbeat", s.requireWatcherAuth(http.HandlerFunc(s.handlePushHeartbeat)))
	mux.Handle("POST /api/push/result", s.requireWatcherAuth(http.HandlerFunc(s.handlePushResult)))
	mux.Handle("POST /api/push/alert", s.requireWatcherAuth(http.HandlerFunc(s.handlePushAlert)))
	mux.Handle("GET /api/push/configs/{watcher}", s.requireWatcherAuth(http.HandlerFunc(s.handlePushGetConfigs)))

	// The user API accepts only the admin token, except for the routes with
	// requireLimitedAuth. Their responses must not contain tokens or the
	// settings of notification channels.

	// Watchers API
	mux.Handle("GET /api/watchers", s.requireLimitedAuth(http.HandlerFunc(s.handleListWatchers)))
	mux.Handle("GET /api/watchers/{id}", s.requireLimitedAuth(http.HandlerFunc(s.handleGetWatcher)))
	mux.Handle("DELETE /api/watchers/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteWatcher)))
	mux.Handle("PUT /api/watchers/{id}/paused", s.requireAuth(http.HandlerFunc(s.handleSetWatcherPaused)))
	mux.Handle("GET /api/watchers/{id}/events", s.requireAuth(http.HandlerFunc(s.handleGetWatcherEvents)))
	mux.Handle("PUT /api/watchers/{id}/events/acknowledge", s.requireAuth(http.HandlerFunc(s.handleAcknowledgeWatcherEvents)))

	// Watcher events API
	mux.Handle("GET /api/watcher-events", s.requireAuth(http.HandlerFunc(s.handleListWatcherEvents)))
	mux.Handle("PUT /api/watcher-events/{id}/acknowledge", s.requireAuth(http.HandlerFunc(s.handleAcknowledgeWatcherEvent)))

	// API routes (with auth)
	mux.Handle("GET /api/status", s.requireAuth(http.HandlerFunc(s.handleStatus)))
	mux.Handle("GET /api/probe-types", s.requireAuth(http.HandlerFunc(s.handleListProbeTypes)))
	mux.Handle("POST /api/probe-types/discover", s.requireAuth(http.HandlerFunc(s.handleDiscoverProbeTypes)))
	mux.Handle("GET /api/probe-configs", s.requireLimitedAuth(http.HandlerFunc(s.handleListProbeConfigs)))
	mux.Handle("POST /api/probe-configs", s.requireAuth(http.HandlerFunc(s.handleCreateProbeConfig)))
	mux.Handle("GET /api/probe-configs/{id}", s.requireLimitedAuth(http.HandlerFunc(s.handleGetProbeConfig)))
	mux.Handle("PUT /api/probe-configs/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateProbeConfig)))
	mux.Handle("DELETE /api/probe-configs/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteProbeConfig)))
	mux.Handle("POST /api/probe-configs/{id}/run", s.requireLimitedAuth(http.HandlerFunc(s.handleRunProbeConfig)))
	mux.Handle("PUT /api/probe-configs/{id}/enabled", s.requireLimitedAuth(http.HandlerFunc(s.handleSetProbeEnabled)))
	mux.Handle("PUT /api/probe-configs/{id}/acknowledge", s.requireLimitedAuth(http.HandlerFunc(s.handleAcknowledgeProbe)))
	mux.Handle("DELETE /api/probe-configs/{id}/acknowledge", s.requireLimitedAuth(http.HandlerFunc(s.handleUnacknowledgeProbe)))
	mux.Handle("GET /api/probe-configs/{id}/incidents", s.requireLimitedAuth(http.HandlerFunc(s.handleListIncidents)))
	mux.Handle("PUT /api/incidents/{id}/acknowledge", s.requireLimitedAuth(http.HandlerFunc(s.handleAcknowledgeIncident)))
	mux.Handle("PUT /api/groups", s.requireAuth(http.HandlerFunc(s.handleRenameGroup)))
	mux.Handle("PUT /api/keywords", s.requireAuth(http.HandlerFunc(s.handleRenameKeyword)))
	mux.Handle("GET /api/keyword-colors", s.requireAuth(http.HandlerFunc(s.handleGetKeywordColors)))
	mux.Handle("PUT /api/keyword-colors", s.requireAuth(http.HandlerFunc(s.handleSetKeywordColor)))
	mux.Handle("GET /api/results", s.requireLimitedAuth(http.HandlerFunc(s.handleQueryResults)))
	mux.Handle("GET /api/results/{config_id}", s.requireLimitedAuth(http.HandlerFunc(s.handleGetResults)))
	mux.Handle("GET /api/results/{config_id}/changes", s.requireLimitedAuth(http.HandlerFunc(s.handleGetStatusChanges)))
	mux.Handle("GET /api/notification-channels", s.requireAuth(http.HandlerFunc(s.handleListNotificationChannels)))
	mux.Handle("POST /api/notification-channels", s.requireAuth(http.HandlerFunc(s.handleCreateNotificationChannel)))
	mux.Handle("PUT /api/notification-channels/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateNotificationChannel)))
	mux.Handle("DELETE /api/notification-channels/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteNotificationChannel)))
	mux.Handle("POST /api/notification-channels/{id}/test", s.requireAuth(http.HandlerFunc(s.handleTestNotificationChannel)))

	// Serve static files for everything else (React SPA)
	mux.Handle("/", staticHandler())

	return mux
}
