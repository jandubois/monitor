package watcher

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// runScheduler schedules a shell script as a probe with a one-second interval,
// reloads the configs every 50ms for the given duration, and returns the results.
// The fake web service moves next_run_at only when a result arrives, so a
// reload during a run still sees the old time.
func runScheduler(t *testing.T, script string, duration time.Duration) []ResultRequest {
	t.Helper()

	path := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var results []ResultRequest
	nextRun := time.Now()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/push/configs/test", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode([]ProbeConfigResponse{{
			ID: 1, Name: "probe", ExecutablePath: path, Interval: "1s", NextRunAt: &nextRun,
		}})
	})
	mux.HandleFunc("POST /api/push/result", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var result ResultRequest
		if err := json.NewDecoder(r.Body).Decode(&result); err != nil {
			t.Errorf("decode result: %v", err)
		}
		results = append(results, result)
		nextRun = result.ExecutedAt.Add(time.Second)
		if next, err := time.Parse(time.RFC3339, result.NextRun); err == nil {
			nextRun = next
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewClient(server.URL, "token")
	executor := NewExecutor(10, "")
	executor.SetResultWriter(NewHTTPResultWriter(client, "test"))
	scheduler := NewScheduler(client, executor, "test")
	defer scheduler.stopAllTimers()

	for deadline := time.Now().Add(duration); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if err := scheduler.Reload(context.Background()); err != nil {
			t.Fatalf("reload: %v", err)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	return results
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
