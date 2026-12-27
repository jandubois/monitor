package cmd

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jandubois/monitor/internal/config"
	"github.com/jandubois/monitor/internal/db"
	"github.com/jandubois/monitor/internal/web"
)

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().(*net.TCPAddr).Port
}

// waitForServer waits until the server at the given URL answers.
func waitForServer(t *testing.T, url string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		resp, err := http.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
}

// startMetaWatcher starts a web server with the approved watcher "nas", and the
// API server of a meta-watcher that hasn't registered yet.
func startMetaWatcher(t *testing.T) (*metaWatcher, *db.DB) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	path := filepath.Join(t.TempDir(), "monitor.db")
	if err := db.RunMigrations(path); err != nil {
		t.Fatal(err)
	}
	database, err := db.Connect(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if _, err := database.DB().Exec(`INSERT INTO watchers (name, token, approved) VALUES ('nas', 'nas-token', 1)`); err != nil {
		t.Fatal(err)
	}

	webPort := freePort(t)
	server, err := web.NewServer(database, &config.WebConfig{Port: webPort, AuthToken: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("web server: %v", err)
		}
	})

	apiPort := freePort(t)
	mw := &metaWatcher{
		webURL:       fmt.Sprintf("http://localhost:%d", webPort),
		callbackURL:  fmt.Sprintf("http://localhost:%d", apiPort),
		apiPort:      apiPort,
		token:        "admin",
		watcherToken: deriveWatcherToken("admin"),
		threshold:    time.Minute,
		interval:     time.Minute,
		client:       &http.Client{Timeout: 10 * time.Second},
		probeConfigs: make(map[int]int),
		triggerCh:    make(chan int, 1),
	}
	go mw.runAPIServer(ctx)
	waitForServer(t, mw.webURL+"/api/health")
	waitForServer(t, mw.callbackURL+"/health")
	return mw, database
}

func TestMetaWatcherTokens(t *testing.T) {
	ctx := t.Context()
	mw, database := startMetaWatcher(t)

	// check runs the periodic check and expects the given number of stored results.
	check := func(want int) {
		t.Helper()
		if err := mw.check(ctx); err != nil {
			t.Fatal(err)
		}
		var got int
		if err := database.DB().QueryRow(`SELECT COUNT(*) FROM probe_results`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("got %d results, want %d", got, want)
		}
	}
	check(0) // The server refuses results until the user approves the meta-watcher.

	var token string
	if err := database.DB().QueryRow(`SELECT token FROM watchers WHERE name = 'meta-watcher'`).Scan(&token); err != nil {
		t.Fatal(err)
	}
	if token == "admin" || token != mw.watcherToken {
		t.Errorf("registered with token %q, want its own token %q", token, mw.watcherToken)
	}

	if err := mw.putJSON(ctx, fmt.Sprintf("/api/watchers/%d/paused", mw.watcherID), map[string]bool{"approve": true}); err != nil {
		t.Fatal(err)
	}
	check(1)

	var run struct{ Status string }
	if err := mw.postJSON(ctx, "/api/probe-configs/1/run", nil, &run, mw.token); err != nil {
		t.Fatal(err)
	}
	if run.Status != "triggered" {
		t.Errorf("run: got status %q, want the meta-watcher to accept the trigger", run.Status)
	}
}

func TestMetaWatcherWarnings(t *testing.T) {
	mw, database := startMetaWatcher(t)
	if err := mw.register(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB().Exec(`
		INSERT INTO watchers (id, name, token) VALUES (10, 'mac', 'mac-token');
		UPDATE watchers SET approved = 1, last_seen_at = datetime('now');
		INSERT INTO watcher_events (watcher_id, event_type, severity, summary, timestamp)
			SELECT id, 'token_changed', 'warning', 'old warning', '2024-01-01 00:00:00' FROM watchers WHERE name = 'nas';
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 101)
		INSERT INTO watcher_events (watcher_id, event_type, severity, summary, timestamp)
			SELECT 10, 'token_changed', 'warning', 'warning ' || i, '2024-01-02 00:00:00' FROM n;
	`); err != nil {
		t.Fatal(err)
	}
	if err := mw.check(t.Context()); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		probe, newest string
		count         int
	}{
		{"Monitor: nas", "- old warning", 1},
		{"Monitor: mac", "- warning 101", 101},
	} {
		var status, summary, message string
		var count int
		if err := database.DB().QueryRow(`
			SELECT r.status, r.summary, r.message, json_extract(r.metrics, '$.unacknowledged_events')
			FROM probe_results r JOIN probe_configs c ON c.id = r.probe_config_id WHERE c.name = ?
		`, tt.probe).Scan(&status, &summary, &message, &count); err != nil {
			t.Fatal(err)
		}
		wantSummary := fmt.Sprintf("%d warning event(s)", tt.count)
		if status != "warning" || count != tt.count || summary != wantSummary || !strings.HasSuffix(message, tt.newest) {
			t.Errorf("%s: got %s, %d events, %q, %q; want %d events and the message to end with %q",
				tt.probe, status, count, summary, message, tt.count, tt.newest)
		}
	}
}

func TestEvaluateWatcher(t *testing.T) {
	// The server doesn't run, so the meta-watcher can't fetch the open events.
	mw := &metaWatcher{
		webURL:    fmt.Sprintf("http://localhost:%d", freePort(t)),
		threshold: time.Minute,
		client:    http.DefaultClient,
	}

	for _, tt := range []struct {
		name     string
		lastSeen time.Duration
		open     int
		want     string
	}{
		{"connected", 0, 0, "ok"},
		{"connected with warnings", 0, 3, "warning"},
		{"disconnected with warnings", 2 * time.Minute, 3, "critical"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := watcherInfo{Name: "nas", Approved: true, LastSeenAt: time.Now().Add(-tt.lastSeen), OpenEvents: tt.open}
			status, summary, _ := mw.evaluateWatcher(t.Context(), w)
			if status != tt.want {
				t.Errorf("status = %q (%s), want %q", status, summary, tt.want)
			}
		})
	}
}
