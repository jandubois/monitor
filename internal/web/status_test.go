package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jandubois/monitor/internal/probe"
)

func TestProbeStateStatus(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	const threshold = 3 * time.Minute // three times the timeout of 60 seconds
	for _, tt := range []struct {
		name       string
		lastStatus probe.Status
		late       time.Duration
		change     func(*probeState) // nil if the probe has the default settings
		want       string            // status, condition, overdue
	}{
		{"on schedule", "ok", -time.Minute, nil, "ok ok false"},
		{"late by the threshold", "ok", threshold, nil, "ok ok false"},
		{"just overdue", "ok", threshold + time.Second, nil, "warning warning true"},
		{"late by one interval", "ok", time.Hour, nil, "warning warning true"},
		{"late by more than one interval", "ok", time.Hour + time.Second, nil, "critical critical true"},

		{"interval below the threshold, not overdue", "ok", threshold, func(p *probeState) { p.interval = "1m" }, "ok ok false"},
		{"interval below the threshold, overdue", "ok", threshold + time.Second, func(p *probeState) { p.interval = "1m" }, "critical critical true"},
		{"interval of 0", "ok", 48 * time.Hour, func(p *probeState) { p.interval = "0" }, "warning warning true"},
		{"disabled", "ok", 48 * time.Hour, func(p *probeState) { p.enabled = false }, "ok ok false"},
		{"not scheduled", "ok", 0, func(p *probeState) { p.nextRunAt = time.Time{} }, "ok ok false"},

		{"overdue keeps warning", "warning", 48 * time.Hour, nil, "warning warning true"},
		{"overdue keeps critical", "critical", 5 * time.Minute, nil, "critical critical true"},
		{"overdue replaces unknown", "unknown", 5 * time.Minute, nil, "warning warning true"},
		{"overdue replaces attention", "attention", 5 * time.Minute, nil, "warning warning true"},
		{"overdue without results", "", 5 * time.Minute, nil, "warning warning true"},
		{"no results", "", 0, nil, "  false"},

		{"open incident", "ok", 0, func(p *probeState) { p.openIncidents = 1 }, "critical ok false"},
		{"open incident, overdue", "ok", 5 * time.Minute, func(p *probeState) { p.openIncidents = 1 }, "critical warning true"},
		{"open incident, disabled", "warning", 0, func(p *probeState) { p.enabled, p.openIncidents = false, 1 }, "critical warning false"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			state := probeState{lastStatus: tt.lastStatus, enabled: true, nextRunAt: now.Add(-tt.late), timeoutSeconds: 60, interval: "1h"}
			if tt.change != nil {
				tt.change(&state)
			}
			status, condition, overdue := state.status(now)
			if got := fmt.Sprintf("%s %s %t", status, condition, overdue); got != tt.want {
				t.Errorf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

// setLate makes the next run of probe 1 late by the given number of minutes.
func (a *apiTest) setLate(t *testing.T, minutes int) {
	t.Helper()
	a.exec(t, fmt.Sprintf(`UPDATE probe_configs SET next_run_at = datetime('now', '-%d minutes') WHERE id = 1`, minutes))
}

// expectState compares probe 1's status fields with want. The response must omit
// every status field that isn't in want.
func (a *apiTest) expectState(t *testing.T, want string) {
	t.Helper()
	config := a.probeConfig(t, 1)
	got := ""
	for _, field := range []string{"status", "condition_status", "attention_count", "overdue", "acknowledged", "alarm"} {
		if value, ok := config[field]; ok {
			got += fmt.Sprintf(" %s=%v", field, value)
		}
	}
	if got != " "+want {
		t.Fatalf("expected %s\ngot     %s", want, got)
	}
}

func (a *apiTest) acknowledge(t *testing.T, status string) {
	t.Helper()
	a.expectStatus(t, http.StatusOK, "PUT", "/api/probe-configs/1/acknowledge", fmt.Sprintf(`{"status": %q}`, status))
}

func TestAcknowledgedOverdueProbeAlarmsAgain(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "ok", "null")
	a.expectState(t, "status=ok condition_status=ok")

	a.setLate(t, 10)
	a.expectState(t, "status=warning condition_status=warning overdue=true alarm=true")
	a.acknowledge(t, "warning")
	a.expectState(t, "status=warning condition_status=warning overdue=true acknowledged=true")

	a.setLate(t, 120)
	a.expectState(t, "status=critical condition_status=critical overdue=true alarm=true")

	a.exec(t, `UPDATE probe_configs SET enabled = 0`)
	a.expectState(t, "status=ok condition_status=ok")
	a.expectStatus(t, http.StatusConflict, "PUT", "/api/probe-configs/1/acknowledge", `{"status": "critical"}`)
}

// The watcher doesn't have a callback URL, so a requested run only makes the probe
// due, and an overdue probe isn't overdue any more.
func TestRequestedRunEndsOverdueAcknowledgement(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "ok", "null")
	a.setLate(t, 120)
	a.acknowledge(t, "critical")
	a.expectStatus(t, http.StatusOK, "POST", "/api/probe-configs/1/run", "")
	a.expectState(t, "status=ok condition_status=ok")
	a.setLate(t, 120)
	a.expectState(t, "status=critical condition_status=critical overdue=true alarm=true")

	// The status of the last result doesn't change, so its acknowledgement stays.
	a.pushResult(t, 1, "critical", "null")
	a.acknowledge(t, "critical")
	a.expectStatus(t, http.StatusOK, "POST", "/api/probe-configs/1/run", "")
	a.expectState(t, "status=critical condition_status=critical acknowledged=true")
}

// The watcher accepts a requested run, so triggerProbe doesn't make the probe due.
// Resuming the probe has to do that.
func TestResumedProbeIsNotOverdue(t *testing.T) {
	watcher := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer watcher.Close()

	for _, tt := range []struct {
		path, body string
		wantCode   int
	}{
		{"/api/probe-configs/1/enabled", `{"enabled": true}`, http.StatusOK},
		{"/api/probe-configs/1", `{"watcher_id": 1, "name": "p", "enabled": true, "interval": "1h", "timeout_seconds": 60}`, http.StatusNoContent},
	} {
		t.Run(tt.path, func(t *testing.T) {
			a := newAPITest(t)
			a.exec(t, `UPDATE watchers SET callback_url = '`+watcher.URL+`'`)
			a.pushResult(t, 0, "ok", "null")
			a.setLate(t, 120)
			a.acknowledge(t, "critical")
			a.exec(t, `UPDATE probe_configs SET enabled = 0`)
			a.expectStatus(t, tt.wantCode, "PUT", tt.path, tt.body)
			a.expectState(t, "status=ok condition_status=ok")

			// The acknowledgement of the old overdue status has ended.
			a.setLate(t, 120)
			a.expectState(t, "status=critical condition_status=critical overdue=true alarm=true")

			// The probe is already enabled, so it stays overdue.
			a.expectStatus(t, tt.wantCode, "PUT", tt.path, tt.body)
			a.expectState(t, "status=critical condition_status=critical overdue=true alarm=true")
		})
	}
}

func TestAcknowledgedConditionWithOpenIncident(t *testing.T) {
	a := newAPITest(t)
	if code := a.postResult(t, 1, 0, "warning", `, "incidents": [{"key": "a", "summary": "A"}]`); code != http.StatusOK {
		t.Fatalf("push result: status %d", code)
	}
	a.acknowledge(t, "warning")
	a.expectState(t, "status=critical condition_status=warning acknowledged=true alarm=true")

	a.exec(t, `UPDATE probe_configs SET enabled = 0`)
	a.expectState(t, "status=critical condition_status=warning acknowledged=true")
	a.exec(t, `UPDATE probe_configs SET enabled = 1`)

	a.expectStatus(t, http.StatusOK, "PUT", "/api/incidents/1/acknowledge", "")
	a.expectState(t, "status=warning condition_status=warning acknowledged=true")
}

func TestPausedWatcherSilencesAlarms(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "ok", "null")
	a.pushIncidents(t, 1, 1, `[{"key": "a", "summary": "A"}]`)
	a.setLate(t, 10)
	a.expectState(t, "status=critical condition_status=warning overdue=true alarm=true")

	a.exec(t, `UPDATE watchers SET paused = 1`)
	a.expectState(t, "status=critical condition_status=warning overdue=true")
	a.acknowledge(t, "warning")
	a.expectState(t, "status=critical condition_status=warning overdue=true acknowledged=true")
}

func TestAlarmForUnknownAndAttention(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "unknown", "null")
	a.expectState(t, "status=unknown condition_status=unknown alarm=true")
	a.acknowledge(t, "unknown")
	a.expectState(t, "status=unknown condition_status=unknown acknowledged=true")

	a.pushResult(t, 1, "attention", "null")
	a.expectState(t, "status=attention condition_status=attention attention_count=1")
	a.setLate(t, 10)
	a.expectState(t, "status=warning condition_status=warning overdue=true alarm=true")
}

func TestRecentStatuses(t *testing.T) {
	a := newAPITest(t)
	if got, ok := a.probeConfig(t, 1)["recent_statuses"]; ok {
		t.Errorf("got recent_statuses for a probe without results: %v", got)
	}

	a.pushResult(t, 0, "critical", "null") // too old to be included
	a.pushResult(t, 1, "warning", "null")
	for minute := 3; minute <= 15; minute++ {
		a.pushResult(t, minute, "ok", "null")
	}
	a.pushResult(t, 2, "unknown", "null") // arrives late

	want := "[" + strings.Repeat("ok ", 13) + "unknown warning]"
	if got := fmt.Sprint(a.probeConfig(t, 1)["recent_statuses"]); got != want {
		t.Errorf("expected %s, got %s", want, got)
	}
}

func TestQueryResultsByStatus(t *testing.T) {
	a := newAPITest(t)
	for minute, status := range []string{"critical", "ok", "warning"} {
		a.pushResult(t, minute, status, "null")
	}

	for query, want := range map[string]string{
		"critical":                 "critical",
		"critical,unknown,warning": "warning critical",
	} {
		_, body := a.request(t, "GET", "/api/results?status="+query, "test-token", "")
		var results []struct{ Status string }
		if err := json.Unmarshal([]byte(body), &results); err != nil {
			t.Fatalf("decode %s: %v", body, err)
		}
		var got []string
		for _, result := range results {
			got = append(got, result.Status)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("status=%s: expected %q, got %q", query, want, got)
		}
	}
}
