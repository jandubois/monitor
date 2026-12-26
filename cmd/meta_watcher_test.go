package cmd

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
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

func TestMetaWatcherTokens(t *testing.T) {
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
		interval:     time.Minute,
		client:       &http.Client{Timeout: 10 * time.Second},
		probeConfigs: make(map[int]int),
		triggerCh:    make(chan int, 1),
	}
	go mw.runAPIServer(ctx)
	waitForServer(t, mw.webURL+"/api/health")
	waitForServer(t, mw.callbackURL+"/health")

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

func TestEvaluateWatcherConnection(t *testing.T) {
	mw := &metaWatcher{threshold: time.Minute}
	events := []watcherEvent{{EventType: "connection_lost", Severity: "error"}}

	for _, tt := range []struct {
		name     string
		lastSeen time.Duration
		want     string
	}{
		{"reconnected", 0, "ok"},
		{"disconnected", 2 * time.Minute, "critical"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := watcherInfo{Name: "nas", Approved: true, LastSeenAt: time.Now().Add(-tt.lastSeen)}
			status, summary, _ := mw.evaluateWatcher(w, events)
			if status != tt.want {
				t.Errorf("status = %q (%s), want %q", status, summary, tt.want)
			}
		})
	}
}
