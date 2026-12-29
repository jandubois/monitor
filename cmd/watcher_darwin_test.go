package cmd

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestWatcherExitsAfterUpgrade replaces the program of a running watcher the way
// `brew upgrade` does, and then starts the watcher again as launchd does. It
// needs macOS, because on Linux a program started through a symlink only knows
// the path of the symlink's target.
func TestWatcherExitsAfterUpgrade(t *testing.T) {
	built := filepath.Join(t.TempDir(), "monitor")
	if out, err := exec.Command("go", "build", "-o", built, "..").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	program, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name           string
		registerStatus int
		lastRequest    string // The last request before the watcher waits
	}{
		{"while a heartbeat hangs", http.StatusOK, "heartbeat"},
		{"while registration fails", http.StatusServiceUnavailable, "register"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			oldProgram, newProgram := filepath.Join(dir, "old"), filepath.Join(dir, "new")
			link := filepath.Join(dir, "monitor")
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(os.WriteFile(oldProgram, program, 0o755))
			check(os.Symlink(oldProgram, link))

			requests := make(chan string, 100)
			mux := http.NewServeMux()
			mux.HandleFunc("POST /api/push/register", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.registerStatus)
				_, _ = w.Write([]byte("{}"))
				requests <- "register"
			})
			mux.HandleFunc("POST /api/push/heartbeat", func(w http.ResponseWriter, r *http.Request) {
				// The server notices that the client is gone only after reading the body.
				_, _ = io.Copy(io.Discard, r.Body)
				requests <- "heartbeat"
				<-r.Context().Done()
			})
			mux.HandleFunc("GET /api/push/configs/test", func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("[]"))
			})
			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)
			port := strconv.Itoa(freePort(t))

			// start runs the watcher until it has sent lastRequest. The returned
			// channel receives the result of the process.
			start := func() (*bytes.Buffer, chan error) {
				t.Helper()
				var log bytes.Buffer
				cmd := exec.Command(link, "watcher", "--name", "test", "--push-url", server.URL,
					"--probes-dir", dir, "--api-port", port, "--upgrade-check-interval", "20ms")
				cmd.Stdout, cmd.Stderr = &log, &log
				check(cmd.Start())
				t.Cleanup(func() { _ = cmd.Process.Kill() })
				exited := make(chan error, 1)
				go func() { exited <- cmd.Wait() }()

				timeout := time.After(10 * time.Second)
				for {
					select {
					case request := <-requests:
						if request == tt.lastRequest {
							return &log, exited
						}
					case err := <-exited:
						t.Fatalf("watcher exited: %v\n%s", err, log.String())
					case <-timeout:
						t.Fatalf("watcher didn't send a %s request", tt.lastRequest)
					}
				}
			}
			log, exited := start()
			expectRunning := func(when string) {
				t.Helper()
				select {
				case err := <-exited:
					t.Fatalf("watcher exited %s: %v\n%s", when, err, log.String())
				case <-time.After(300 * time.Millisecond):
				}
			}

			now := time.Now()
			check(os.Chtimes(oldProgram, now, now))
			expectRunning("after its program was touched")

			check(os.Remove(link))
			check(os.Remove(oldProgram))
			expectRunning("while its program was missing")

			check(os.WriteFile(newProgram, program, 0o755))
			check(os.Symlink(newProgram, link))
			select {
			case err := <-exited:
				if err != nil {
					t.Fatalf("watcher failed: %v\n%s", err, log.String())
				}
			case <-time.After(10 * time.Second):
				t.Fatal("watcher still runs after its program was replaced")
			}
			if !strings.Contains(log.String(), "program was replaced") || strings.Contains(log.String(), "Usage:") {
				t.Errorf("log should give the reason for the exit, without the usage text:\n%s", log.String())
			}

			log, exited = start()
			expectRunning("after the upgrade")
		})
	}
}
