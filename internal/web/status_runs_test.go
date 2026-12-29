package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// expectStatusRuns compares probe 1's status runs with want. Each run is a status,
// the minute of its oldest result, and whether its start is known.
func (a *apiTest) expectStatusRuns(t *testing.T, want ...string) {
	t.Helper()
	runs := []string{}
	for _, run := range want {
		var status string
		var minute int
		var startKnown bool
		if _, err := fmt.Sscan(run, &status, &minute, &startKnown); err != nil {
			t.Fatal(err)
		}
		since := a.start.Add(time.Duration(minute) * time.Minute).UTC().Format(time.RFC3339)
		runs = append(runs, fmt.Sprintf(`{"status":%q,"since":%q,"start_known":%t}`, status, since, startKnown))
	}
	wantBody := "[" + strings.Join(runs, ",") + "]"
	code, body := a.request(t, "GET", "/api/results/1/changes", "test-token", "")
	if code != http.StatusOK || body != wantBody {
		t.Errorf("expected %s\ngot %d %s", wantBody, code, body)
	}
}

func TestStatusRuns(t *testing.T) {
	const knownAge = 29 * minutesPerDay
	for _, tt := range []struct {
		name    string
		results []string // minute and status, in the order of their ids
		want    []string
	}{
		{"no results", nil, nil},
		{"several runs", []string{"-4 critical", "-3 ok", "-1 critical", "0 critical", "-2 ok"},
			[]string{"critical -1 true", "ok -3 true", "critical -4 true"}},
		{"more than five runs", []string{"-6 ok", "-5 critical", "-4 ok", "-3 warning", "-2 ok", "-1 warning", "0 ok"},
			[]string{"ok 0 true", "warning -1 true", "ok -2 true", "warning -3 true", "ok -4 true"}},
		{"same time", []string{"-1 ok", "-1 critical", "-1 critical", "-1 ok", "0 ok"},
			[]string{"ok -1 true", "critical -1 true", "ok -1 true"}},
		{"older results can't have been deleted yet", []string{fmt.Sprint(1-knownAge, " ok"), "0 ok"},
			[]string{fmt.Sprint("ok ", 1-knownAge, " true")}},
		{"older results may have been deleted", []string{fmt.Sprint(-1-knownAge, " ok"), "0 ok"},
			[]string{fmt.Sprint("ok ", -1-knownAge, " false")}},
		{"only the oldest run can have an unknown start", []string{fmt.Sprint(-2-knownAge, " critical"), fmt.Sprint(-1-knownAge, " ok")},
			[]string{fmt.Sprint("ok ", -1-knownAge, " true"), fmt.Sprint("critical ", -2-knownAge, " false")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := newAPITest(t)
			// The answer must not include another probe's results.
			a.postResult(t, 2, -1, "unknown", "")
			for _, result := range tt.results {
				var minute int
				var status string
				if _, err := fmt.Sscan(result, &minute, &status); err != nil {
					t.Fatal(err)
				}
				a.pushResult(t, minute, status, "null")
			}
			a.expectStatusRuns(t, tt.want...)
		})
	}
}

func TestStatusRunIsLongerThanTheResultList(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, -151, "ok", "null")
	a.exec(t, fmt.Sprintf(`
		WITH RECURSIVE ages(minutes) AS (SELECT 0 UNION ALL SELECT minutes + 1 FROM ages WHERE minutes < 150)
		INSERT INTO probe_results (probe_config_id, status, executed_at)
		SELECT 1, 'critical', datetime('%s', '-' || minutes || ' minutes') FROM ages
	`, a.start.UTC().Format(time.DateTime)))
	a.expectStatusRuns(t, "critical -150 true", "ok -151 true")
}

func TestStatusRunsOfUnknownProbe(t *testing.T) {
	a := newAPITest(t)
	if code, body := a.request(t, "GET", "/api/results/99/changes", "test-token", ""); code != http.StatusOK || body != "[]" {
		t.Errorf("expected 200 [], got %d %s", code, body)
	}
}
