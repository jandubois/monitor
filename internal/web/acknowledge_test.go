package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// openIncidents returns the summaries of the incidents in the probe's list
// entry, or "omitted" if the entry doesn't have that field.
func (a *apiTest) openIncidents(t *testing.T, configID int) string {
	t.Helper()

	incidents, ok := a.probeConfig(t, configID)["incidents"].([]any)
	if !ok {
		return "omitted"
	}
	var summaries []string
	for _, incident := range incidents {
		summaries = append(summaries, incident.(map[string]any)["summary"].(string))
	}
	return strings.Join(summaries, ",")
}

func (a *apiTest) expectOpenIncidents(t *testing.T, configID int, want string) {
	t.Helper()
	if got := a.openIncidents(t, configID); got != want {
		t.Fatalf("probe %d: expected open incidents %q, got %q", configID, want, got)
	}
}

func (a *apiTest) expectAcknowledged(t *testing.T, want bool) {
	t.Helper()
	got, present := a.probeConfig(t, 1)["acknowledged"]
	if present != want || (want && got != true) {
		t.Fatalf("expected acknowledged %t, got %v", want, got)
	}
}

func TestIncidentStaysOpenUntilAcknowledged(t *testing.T) {
	a := newAPITest(t)
	a.expectOpenIncidents(t, 1, "omitted")

	a.pushIncidents(t, 1, 0, `[{"key": "a", "summary": "A"}, {"key": "b", "summary": "B"}]`)
	a.expectOpenIncidents(t, 1, "B,A")
	a.pushIncidents(t, 1, 1, `[]`)
	a.expectOpenIncidents(t, 1, "B,A")

	a.expectStatus(t, http.StatusOK, "PUT", "/api/incidents/1/acknowledge", "")
	a.expectOpenIncidents(t, 1, "B")
	a.pushIncidents(t, 1, 2, `[{"key": "a", "summary": "A2"}, {"key": "b", "summary": "B2"}]`)
	a.expectOpenIncidents(t, 1, "B")
}

func TestIncidentKeyBelongsToOneProbe(t *testing.T) {
	a := newAPITest(t)
	a.pushIncidents(t, 1, 0, `[{"key": "a", "summary": "A1"}]`)
	a.pushIncidents(t, 2, 0, `[{"key": "a", "summary": "A2"}]`)
	a.expectStatus(t, http.StatusOK, "PUT", "/api/incidents/1/acknowledge", "")
	a.expectOpenIncidents(t, 1, "omitted")
	a.expectOpenIncidents(t, 2, "A2")
}

func TestIncidentWithoutKeyIsSkipped(t *testing.T) {
	a := newAPITest(t)
	a.pushIncidents(t, 1, 0, `[{"summary": "no key"}, {"key": "a", "summary": "A"}]`)
	a.expectOpenIncidents(t, 1, "A")
	if got := a.probeConfig(t, 1)["last_status"]; got != "ok" {
		t.Errorf("expected last_status ok, got %v", got)
	}
}

func TestListIncidents(t *testing.T) {
	a := newAPITest(t)
	expect := func(want string) {
		t.Helper()
		if _, got := a.request(t, "GET", "/api/probe-configs/1/incidents", "test-token", ""); got != want {
			t.Fatalf("expected %s\ngot %.500s", want, got)
		}
	}
	expect(`[]`)

	a.pushIncidents(t, 1, 0, `[{"key": "a", "summary": "A", "url": "https://example.com/a"}, {"key": "b", "summary": "B"}]`)
	a.pushIncidents(t, 2, 0, `[{"key": "c", "summary": "C"}]`)
	a.expectStatus(t, http.StatusOK, "PUT", "/api/incidents/1/acknowledge", "")
	a.exec(t, `UPDATE incidents SET first_seen_at = '2026-01-01 00:00:00'`)
	a.exec(t, `UPDATE incidents SET acknowledged_at = '2026-01-02 00:00:00' WHERE acknowledged_at IS NOT NULL`)
	// Acknowledging again keeps the first time.
	a.expectStatus(t, http.StatusOK, "PUT", "/api/incidents/1/acknowledge", "")
	expect(`[{"id":2,"key":"b","summary":"B","first_seen_at":"2026-01-01T00:00:00Z"},` +
		`{"id":1,"key":"a","summary":"A","url":"https://example.com/a","first_seen_at":"2026-01-01T00:00:00Z","acknowledged_at":"2026-01-02T00:00:00Z"}]`)
}

func TestAcknowledgementLastsUntilStatusChanges(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "critical", "null")
	a.expectAcknowledged(t, false)
	a.expectStatus(t, http.StatusOK, "PUT", "/api/probe-configs/1/acknowledge", `{"status": "critical"}`)
	a.expectAcknowledged(t, true)
	a.pushResult(t, 1, "critical", "null")
	a.expectAcknowledged(t, true)
	a.pushResult(t, 2, "ok", "null")
	a.expectAcknowledged(t, false)
	a.pushResult(t, 3, "critical", "null")
	a.expectAcknowledged(t, false)
}

// The user acknowledges an overdue probe, whose last result is still ok. A
// critical result is then a new alarm.
func TestNewAlarmClearsEarlierAcknowledgement(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "ok", "null")
	a.setLate(t, 120)
	a.acknowledge(t, "critical")
	a.expectAcknowledged(t, true)
	a.pushResult(t, 1, "critical", "null")
	a.expectAcknowledged(t, false)
}

// The alerts usually arrive within one second, so their executed_at is the same.
func TestAlertClearsAcknowledgement(t *testing.T) {
	a := newAPITest(t)
	a.exec(t, `INSERT INTO probe_configs (id, probe_type_id, name, interval) VALUES (3, 1, 'ext', '0')`)
	push := func(status string, wantAcknowledged any) {
		t.Helper()
		code, body := a.request(t, "POST", "/api/push/alert", "watcher-token",
			fmt.Sprintf(`{"source": "ext", "status": %q, "message": "m"}`, status))
		if code != http.StatusCreated {
			t.Fatalf("push alert: status %d: %s", code, body)
		}
		config := a.probeConfig(t, 3)
		if config["last_status"] != status || config["acknowledged"] != wantAcknowledged {
			t.Fatalf("expected status %s and acknowledged %v, got %v and %v",
				status, wantAcknowledged, config["last_status"], config["acknowledged"])
		}
	}
	push("critical", nil)
	a.expectStatus(t, http.StatusOK, "PUT", "/api/probe-configs/3/acknowledge", `{"status": "critical"}`)
	push("critical", true)
	push("ok", nil)
	push("critical", nil)
}

func TestFailedIncidentRejectsWholeResult(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "critical", "null")
	a.expectStatus(t, http.StatusOK, "PUT", "/api/probe-configs/1/acknowledge", `{"status": "critical"}`)
	a.exec(t, `CREATE TRIGGER reject BEFORE INSERT ON incidents BEGIN SELECT RAISE(ABORT, 'rejected'); END`)
	if code := a.postResult(t, 1, 1, "ok", `, "incidents": [{"key": "a", "summary": "A"}]`); code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", code)
	}
	if got := a.probeConfig(t, 1)["last_status"]; got != "critical" {
		t.Errorf("expected last_status critical, got %v", got)
	}
	a.expectAcknowledged(t, true)
}

func TestUndoAcknowledgement(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "critical", "null")
	a.acknowledge(t, "critical")
	a.expectState(t, "status=critical condition_status=critical acknowledged=true")
	// The second call has nothing to undo.
	for range 2 {
		a.expectStatus(t, http.StatusOK, "DELETE", "/api/probe-configs/1/acknowledge", "")
		a.expectState(t, "status=critical condition_status=critical alarm=true")
	}
	a.expectStatus(t, http.StatusNotFound, "DELETE", "/api/probe-configs/99/acknowledge", "")
}

func TestAcknowledgeErrors(t *testing.T) {
	a := newAPITest(t)
	a.pushResult(t, 0, "warning", "null")
	for _, tt := range []struct {
		want       int
		path, body string
	}{
		{http.StatusBadRequest, "/api/probe-configs/1/acknowledge", `{"status": "ok"}`},
		{http.StatusBadRequest, "/api/probe-configs/1/acknowledge", `{"status": "attention"}`},
		{http.StatusBadRequest, "/api/probe-configs/1/acknowledge", `not JSON`},
		{http.StatusNotFound, "/api/probe-configs/99/acknowledge", `{"status": "critical"}`},
		{http.StatusConflict, "/api/probe-configs/1/acknowledge", `{"status": "critical"}`},
		{http.StatusConflict, "/api/probe-configs/2/acknowledge", `{"status": "critical"}`}, // no results yet
		{http.StatusNotFound, "/api/incidents/99/acknowledge", ""},
	} {
		a.expectStatus(t, tt.want, "PUT", tt.path, tt.body)
	}
	a.expectStatus(t, http.StatusNotFound, "GET", "/api/probe-configs/99", "")
	a.expectAcknowledged(t, false)

	for _, endpoint := range [][2]string{
		{"PUT", "/api/probe-configs/1/acknowledge"},
		{"PUT", "/api/incidents/1/acknowledge"},
		{"GET", "/api/probe-configs/1/incidents"},
	} {
		if code, _ := a.request(t, endpoint[0], endpoint[1], "", ""); code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: expected status 401, got %d", endpoint[0], endpoint[1], code)
		}
	}
}
