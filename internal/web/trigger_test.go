package web

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jandubois/monitor/internal/config"
	"github.com/jandubois/monitor/internal/watcher"
)

// waitFor waits until the SQL condition is true.
func (a *apiTest) waitFor(t *testing.T, condition string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var ok bool
		if err := a.server.db.DB().QueryRow(`SELECT ` + condition).Scan(&ok); err != nil {
			t.Fatalf("%s: %v", condition, err)
		}
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still false after 10s: %s", condition)
		}
	}
}

// runWatcher starts a watcher that registers as watcher 1 and runs a shell
// script for probes 1 and 2. It returns the watcher's callback URL.
func (a *apiTest) runWatcher(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "probe")
	script := `#!/bin/sh
case $1 in
--describe) echo '{"name":"script","version":"1.0.0"}' ;;
*) echo '{"status":"ok"}' ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// The watcher would run a built-in probe, such as debug, by executing this test binary.
	a.exec(t, `UPDATE probe_types SET name = 'script'`)

	listener, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	callbackURL := fmt.Sprintf("http://localhost:%d", port)
	w, err := watcher.New(&config.WatcherConfig{
		Name:          "w",
		ExtraProbes:   []string{path},
		MaxConcurrent: 1,
		APIPort:       port,
		PushURL:       a.url,
		CallbackURL:   callbackURL,
		AuthToken:     "watcher-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("watcher: %v", err)
		}
	})
	a.waitFor(t, `EXISTS (SELECT 1 FROM watcher_probe_types WHERE probe_type_id = 1)`)
	return callbackURL
}

func TestTriggerRunsProbe(t *testing.T) {
	a := newAPITest(t)
	a.exec(t, `UPDATE probe_configs SET enabled = 0, next_run_at = datetime('now', '+1 hour') WHERE id = 2`)
	a.runWatcher(t)

	if code, body := a.request(t, "POST", "/api/probe-configs/1/run", "test-token", ""); code != http.StatusOK || body != `{"status":"triggered"}` {
		t.Errorf("run: got %d %s, want the watcher to accept the trigger", code, body)
	}
	a.waitFor(t, `EXISTS (SELECT 1 FROM probe_results WHERE probe_config_id = 1)`)

	a.expectStatus(t, http.StatusOK, "PUT", "/api/probe-configs/2/enabled", `{"enabled": true}`)
	a.waitFor(t, `EXISTS (SELECT 1 FROM probe_results WHERE probe_config_id = 2)`)
}

func TestTriggerFallsBackToPoll(t *testing.T) {
	rejecting := httptest.NewServer(http.NotFoundHandler())
	defer rejecting.Close()
	stopped := httptest.NewServer(nil)
	stopped.Close()

	for name, callbackURL := range map[string]string{
		"no callback URL": "",
		"request fails":   stopped.URL,
		"request refused": rejecting.URL,
	} {
		t.Run(name, func(t *testing.T) {
			a := newAPITest(t)
			a.exec(t, `UPDATE watchers SET callback_url = '`+callbackURL+`'`)

			if code, body := a.request(t, "POST", "/api/probe-configs/1/run", "test-token", ""); code != http.StatusOK || body != `{"status":"scheduled"}` {
				t.Errorf("run: got %d %s, want scheduled", code, body)
			}
			a.expectStatus(t, http.StatusOK, "PUT", "/api/probe-configs/2/enabled", `{"enabled": true}`)

			for id := 1; id <= 2; id++ {
				var due bool
				if err := a.server.db.DB().QueryRow(`SELECT COALESCE(next_run_at <= datetime('now'), 0) FROM probe_configs WHERE id = ?`, id).Scan(&due); err != nil {
					t.Fatal(err)
				}
				if !due {
					t.Errorf("probe %d isn't due", id)
				}
			}
		})
	}
}

func TestTriggerTimesOut(t *testing.T) {
	t.Parallel()
	a := newAPITest(t)
	listener, err := net.Listen("tcp", "localhost:0") // Accepts connections, but never answers
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	giveUp := time.AfterFunc(8*time.Second, func() {
		t.Error("the server still waits for the watcher after 8s")
		_ = listener.Close()
	})
	defer giveUp.Stop()
	a.exec(t, `UPDATE watchers SET callback_url = 'http://`+listener.Addr().String()+`'`)

	if code, body := a.request(t, "POST", "/api/probe-configs/1/run", "test-token", ""); code != http.StatusOK || body != `{"status":"scheduled"}` {
		t.Errorf("got %d %s, want scheduled", code, body)
	}
}

func TestDiscoverKeepsCallbackURL(t *testing.T) {
	a := newAPITest(t)
	callbackURL := a.runWatcher(t)

	watcherAPI := &apiTest{url: callbackURL}
	if code, body := watcherAPI.request(t, "POST", "/discover", "watcher-token", ""); code != http.StatusOK {
		t.Errorf("discover: got %d %s", code, body)
	}
	a.waitFor(t, `EXISTS (SELECT 1 FROM watchers WHERE callback_url = '`+callbackURL+`')`)
}
