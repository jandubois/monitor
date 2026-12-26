package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// apiTest is an API server with an approved watcher and its probes 1 and 2.
type apiTest struct {
	server *Server
	url    string
	start  time.Time // execution time of the result for minute 0
}

func newAPITest(t *testing.T) *apiTest {
	t.Helper()

	server := testServer(t)
	api := httptest.NewServer(server.routes())
	t.Cleanup(api.Close)
	a := &apiTest{server: server, url: api.URL, start: time.Now()}
	a.exec(t, `INSERT INTO watchers (id, name, token, approved) VALUES (1, 'w', 'watcher-token', 1)`)
	a.exec(t, `INSERT INTO probe_types (id, name, version) VALUES (1, 'debug', '1.0.0')`)
	a.exec(t, `INSERT INTO probe_configs (id, probe_type_id, watcher_id, name, interval) VALUES (1, 1, 1, 'Probe', '1h'), (2, 1, 1, 'Probe 2', '1h')`)
	return a
}

func (a *apiTest) exec(t *testing.T, stmt string) {
	t.Helper()
	if _, err := a.server.db.DB().Exec(stmt); err != nil {
		t.Fatalf("%s: %v", stmt, err)
	}
}

// request sends an API request and returns the response's status code and body.
func (a *apiTest) request(t *testing.T, method, path, token, body string) (int, string) {
	t.Helper()

	req, err := http.NewRequest(method, a.url+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, strings.TrimSpace(string(data))
}

// expectStatus fails the test unless the user's request returns the given status code.
func (a *apiTest) expectStatus(t *testing.T, want int, method, path, body string) {
	t.Helper()
	if got, response := a.request(t, method, path, "test-token", body); got != want {
		t.Fatalf("%s %s %s: expected status %d, got %d: %.200s", method, path, body, want, got, response)
	}
}

// postResult reports a probe result executed the given number of minutes after a.start.
// fields holds additional JSON fields, each with a leading comma.
func (a *apiTest) postResult(t *testing.T, configID, minute int, status, fields string) int {
	t.Helper()
	executedAt := a.start.Add(time.Duration(minute) * time.Minute).Format(time.RFC3339)
	body := fmt.Sprintf(`{"probe_config_id": %d, "status": %q, "message": "m", "scheduled_at": %q, "executed_at": %q%s}`,
		configID, status, executedAt, executedAt, fields)
	code, _ := a.request(t, "POST", "/api/push/result", "watcher-token", body)
	return code
}

// pushResult reports a result of probe 1. metrics is a JSON object or null.
func (a *apiTest) pushResult(t *testing.T, minute int, status, metrics string) {
	t.Helper()
	if code := a.postResult(t, 1, minute, status, `, "metrics": `+metrics); code != http.StatusOK {
		t.Fatalf("push result: status %d", code)
	}
}

// pushIncidents reports an ok result with a JSON array of incidents.
func (a *apiTest) pushIncidents(t *testing.T, configID, minute int, incidents string) {
	t.Helper()
	if code := a.postResult(t, configID, minute, "ok", `, "incidents": `+incidents); code != http.StatusOK {
		t.Fatalf("push result: status %d", code)
	}
}

// probeConfig returns the given probe from the list of probe configs. It fails
// the test if the probe's own endpoint returns something else.
func (a *apiTest) probeConfig(t *testing.T, id int) map[string]any {
	t.Helper()

	_, body := a.request(t, "GET", "/api/probe-configs", "test-token", "")
	var configs []map[string]any
	if err := json.Unmarshal([]byte(body), &configs); err != nil {
		t.Fatalf("decode probe configs: %v", err)
	}
	for _, config := range configs {
		if config["id"] == float64(id) {
			_, body := a.request(t, "GET", fmt.Sprintf("/api/probe-configs/%d", id), "test-token", "")
			var single map[string]any
			if err := json.Unmarshal([]byte(body), &single); err != nil {
				t.Fatalf("decode probe config: %v", err)
			}
			if !reflect.DeepEqual(single, config) {
				t.Fatalf("probe config %d differs:\nlist   %v\nsingle %v", id, config, single)
			}
			return config
		}
	}
	t.Fatalf("probe config %d not found in %s", id, body)
	return nil
}
