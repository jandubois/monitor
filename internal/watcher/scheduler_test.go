package watcher

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jandubois/monitor/internal/config"
)

// schedulerTest is a scheduler for one probe, with a fake web service.
type schedulerTest struct {
	scheduler *Scheduler
	path      string // The probe's shell script

	mu      sync.Mutex
	results []ResultRequest
}

// newSchedulerTest creates a scheduler whose probe is a shell script. The fake
// web service moves next_run_at only when a result arrives, so a reload during
// a run still sees the old time.
func newSchedulerTest(t *testing.T, script, interval string, nextRun time.Time) *schedulerTest {
	t.Helper()

	path := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}

	s := &schedulerTest{path: path}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/push/configs/test", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		_ = json.NewEncoder(w).Encode([]ProbeConfigResponse{{
			ID: 1, Name: "probe", ExecutablePath: path, Interval: interval, NextRunAt: &nextRun,
		}})
	})
	mux.HandleFunc("POST /api/push/result", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		var result ResultRequest
		if err := json.NewDecoder(r.Body).Decode(&result); err != nil {
			t.Errorf("decode result: %v", err)
		}
		s.results = append(s.results, result)
		nextRun = result.ExecutedAt.Add(time.Second)
		if next, err := time.Parse(time.RFC3339, result.NextRun); err == nil {
			nextRun = next
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	client := NewClient(server.URL, "token")
	executor := NewExecutor(10, "")
	executor.SetResultWriter(NewHTTPResultWriter(client, "test"))
	s.scheduler = NewScheduler(client, executor, "test")
	t.Cleanup(s.scheduler.stopAllTimers)
	return s
}

// runScheduler schedules a shell script as a probe with a one-second interval,
// reloads the configs every 50ms for the given duration, and returns the results.
func runScheduler(t *testing.T, script string, duration time.Duration) []ResultRequest {
	t.Helper()

	s := newSchedulerTest(t, script, "1s", time.Now())
	for deadline := time.Now().Add(duration); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if err := s.scheduler.Reload(context.Background()); err != nil {
			t.Fatalf("reload: %v", err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.results
}

func TestSchedulerWaitsIntervalBetweenRuns(t *testing.T) {
	t.Parallel()
	results := runScheduler(t, `sleep 0.5; echo '{"status":"ok"}'`, 6*time.Second)
	if len(results) < 2 {
		t.Fatalf("got %d runs, want at least 2", len(results))
	}
	for i := 1; i < len(results); i++ {
		// The interval counts from executed_at, so a correct gap can be shorter
		// than 1s only if the system clock is adjusted.
		if gap := results[i].ScheduledAt.Sub(results[i-1].ExecutedAt); gap < 900*time.Millisecond {
			t.Errorf("run %d started %v after run %d ended, want the 1s interval", i, gap, i-1)
		}
	}
}

func TestSchedulerHonorsNextRunFromProbe(t *testing.T) {
	t.Parallel()
	next := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	results := runScheduler(t, `echo '{"status":"ok","next_run":"`+next+`"}'`, 3*time.Second)
	if len(results) != 1 {
		t.Errorf("got %d runs, want 1 because the probe asked to run again in an hour", len(results))
	}
}

// recordRun is a line of a probe script that lets schedulerTest.runs count the run.
const recordRun = `echo >> "$0.runs"; `

// runs returns how often the probe has started.
func (s *schedulerTest) runs(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(s.path + ".runs")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return len(data)
}

func (s *schedulerTest) trigger(ctx context.Context, t *testing.T) {
	t.Helper()
	if err := s.scheduler.TriggerImmediate(ctx, "1"); err != nil {
		t.Fatal(err)
	}
}

func TestTriggerRunsProbeOnce(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		nextRun  time.Duration
		triggers int
	}{
		{"overdue", -time.Hour, 1},
		{"not due", time.Hour, 1},
		{"triggered again during the run", time.Hour, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newSchedulerTest(t, recordRun+`sleep 1; echo '{"status":"ok"}'`, "1h", time.Now().Add(tt.nextRun))
			for range tt.triggers {
				s.trigger(context.Background(), t)
				time.Sleep(200 * time.Millisecond)
			}
			time.Sleep(1300 * time.Millisecond)
			if got := s.runs(t); got != 1 {
				t.Errorf("got %d runs, want 1", got)
			}
		})
	}
}

func TestTriggerFails(t *testing.T) {
	t.Parallel()
	stopped := httptest.NewServer(nil)
	stopped.Close()

	for _, tt := range []struct{ name, id, webURL, want string }{
		{"reload fails", "1", stopped.URL, "reload before trigger"},
		{"probe of another watcher", "2", "", "probe 2 isn't scheduled on this watcher"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newSchedulerTest(t, recordRun+`echo '{"status":"ok"}'`, "1h", time.Now().Add(time.Hour))
			if err := s.scheduler.Reload(context.Background()); err != nil {
				t.Fatal(err)
			}
			if tt.webURL != "" {
				s.scheduler.client = NewClient(tt.webURL, "token")
			}

			w := &Watcher{config: &config.WatcherConfig{AuthToken: "token"}, scheduler: s.scheduler}
			req := httptest.NewRequest("POST", "/trigger/"+tt.id, nil)
			req.Header.Set("Authorization", "Bearer token")
			rec := httptest.NewRecorder()
			w.createAPIServer().Handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("got %d %s, want status 500 and %q", rec.Code, rec.Body, tt.want)
			}

			time.Sleep(300 * time.Millisecond)
			if got := s.runs(t); got != 0 {
				t.Errorf("got %d runs, want 0", got)
			}
		})
	}
}

func TestTriggeredProbeRunsAgainWithoutResult(t *testing.T) {
	t.Parallel()
	s := newSchedulerTest(t, recordRun+`echo '{"status":"ok"}'`, "1s", time.Now().Add(500*time.Millisecond))
	// The client resends a result for 18s if the server fails, so don't send it at all.
	s.scheduler.executor.SetResultWriter(nil)

	ctx, cancel := context.WithCancel(context.Background())
	s.trigger(ctx, t)
	cancel() // As net/http does when the trigger request ends

	for deadline := time.Now().Add(5 * time.Second); s.runs(t) < 2; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("got %d runs after 5s, want another run after the 1s interval", s.runs(t))
		}
	}
}
