package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const notificationTestTimeout = 5 * time.Second

// notificationTest is an API server with one probe, which sends its
// notifications to a fake ntfy server.
type notificationTest struct {
	api      *httptest.Server
	ntfyURL  string
	db       *sql.DB
	received chan string // title of each notification
}

func newNotificationTest(t *testing.T) *notificationTest {
	t.Helper()

	received := make(chan string, 10)
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			Topic string `json:"topic"`
			Title string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Errorf("decode notification: %v", err)
		}
		// ntfy parses JSON only at its root URL.
		if r.URL.Path != "/" || msg.Topic != "t" {
			t.Errorf("expected topic 't' at '/', got topic %q at %q", msg.Topic, r.URL.Path)
		}
		// Give the API request time to finish. If that cancels the
		// notification, don't count it as received.
		time.Sleep(100 * time.Millisecond)
		if r.Context().Err() == nil {
			received <- msg.Title
		}
	}))
	t.Cleanup(ntfy.Close)

	server := testServer(t)
	for _, stmt := range []string{
		`INSERT INTO watchers (id, name, token, approved) VALUES (1, 'w', 'watcher-token', 1)`,
		`INSERT INTO probe_types (id, name, version) VALUES (1, 'debug', '1.0.0')`,
		fmt.Sprintf(`INSERT INTO notification_channels (id, name, type, config) VALUES (1, 'n', 'ntfy', '{"server_url": %q, "topic": "t"}')`, ntfy.URL),
		`INSERT INTO probe_configs (id, probe_type_id, watcher_id, name, interval, notification_channels) VALUES (1, 1, 1, 'Probe', '1h', '[1]')`,
	} {
		if _, err := server.db.DB().Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := server.dispatcher.LoadChannels(context.Background()); err != nil {
		t.Fatalf("load channels: %v", err)
	}

	api := httptest.NewServer(server.routes())
	t.Cleanup(api.Close)
	return &notificationTest{api: api, ntfyURL: ntfy.URL, db: server.db.DB(), received: received}
}

// pushResult reports a probe result executed the given number of minutes after a fixed start time.
// metrics is a JSON object or null.
func (n *notificationTest) pushResult(t *testing.T, minute int, status, metrics string) {
	t.Helper()

	executedAt := time.Date(2026, 1, 1, 0, minute, 0, 0, time.UTC).Format(time.RFC3339)
	body := fmt.Sprintf(`{"probe_config_id": 1, "status": %q, "message": "m", "metrics": %s, "scheduled_at": %q, "executed_at": %q}`,
		status, metrics, executedAt, executedAt)
	req, err := http.NewRequest("POST", n.api.URL+"/api/push/result", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer watcher-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("push result: status %d", resp.StatusCode)
	}
}

// expectNotification fails the test unless the next notification has the given title.
func (n *notificationTest) expectNotification(t *testing.T, want string) {
	t.Helper()

	select {
	case title := <-n.received:
		if title != want {
			t.Fatalf("expected title %q, got %q", want, title)
		}
	case <-time.After(notificationTestTimeout):
		t.Fatalf("notification %q was not delivered", want)
	}
}

func TestNotificationOutlivesRequest(t *testing.T) {
	n := newNotificationTest(t)
	n.pushResult(t, 0, "critical", "null")
	n.expectNotification(t, "[critical] Probe")
}

// The steps share one probe, so each status is a change from the one before it.
// If a step wrongly sends a notification, a later expectNotification call
// receives it and fails because the title is wrong.
func TestAttentionNotifications(t *testing.T) {
	n := newNotificationTest(t)
	for minute, step := range []struct{ status, wantTitle string }{
		{"attention", ""},
		{"critical", "[critical] Probe"},
		{"attention", "[attention] Probe"},
		{"ok", ""},
		{"attention", ""},
		{"warning", "[warning] Probe"},
		{"attention", "[attention] Probe"},
		{"unknown", "[unknown] Probe"},
		{"attention", ""},
		{"critical", "[critical] Probe"},
		{"ok", "[ok] Probe"},
	} {
		n.pushResult(t, minute, step.status, "null")
		if step.wantTitle != "" {
			n.expectNotification(t, step.wantTitle)
		}
	}
}

func TestProbeConfigAttentionCount(t *testing.T) {
	n := newNotificationTest(t)
	for minute, tt := range []struct {
		status, metrics string
		want            any // nil if the field is omitted
	}{
		{"attention", `{"attention_count": 3}`, 3.0},
		{"attention", `null`, 1.0},
		{"ok", `{"attention_count": 3}`, nil},
	} {
		n.pushResult(t, minute, tt.status, tt.metrics)

		req, err := http.NewRequest("GET", n.api.URL+"/api/probe-configs", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer test-token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var configs []map[string]any
		err = json.NewDecoder(resp.Body).Decode(&configs)
		resp.Body.Close()
		if err != nil || len(configs) != 1 {
			t.Fatalf("expected one probe config, got %v (error %v)", configs, err)
		}
		if got := configs[0]["attention_count"]; got != tt.want {
			t.Errorf("status %s, metrics %s: expected attention_count %v, got %v", tt.status, tt.metrics, tt.want, got)
		}
	}
}

func TestNotificationChannelChangesApplyWithoutRestart(t *testing.T) {
	n := newNotificationTest(t)
	saveChannel := func(method, path string, enabled bool) {
		t.Helper()
		body := fmt.Sprintf(`{"name": "n", "type": "ntfy", "config": {"server_url": %q, "topic": "t"}, "enabled": %t}`, n.ntfyURL, enabled)
		req, err := http.NewRequest(method, n.api.URL+"/api/notification-channels"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer test-token")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("%s channel: status %d", method, resp.StatusCode)
		}
	}

	// Channel 2 doesn't exist yet. The POST request below creates it.
	if _, err := n.db.Exec(`UPDATE probe_configs SET notification_channels = '[2]'`); err != nil {
		t.Fatal(err)
	}
	saveChannel("POST", "", true)
	n.pushResult(t, 0, "critical", "null")
	n.expectNotification(t, "[critical] Probe")

	saveChannel("PUT", "/2", false)
	n.pushResult(t, 1, "warning", "null")
	saveChannel("PUT", "/2", true)
	n.pushResult(t, 2, "ok", "null")
	n.expectNotification(t, "[ok] Probe")
}
