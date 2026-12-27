package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const notificationTestTimeout = 5 * time.Second

// notificationTest is an apiTest whose probe 1 sends its notifications to a
// fake ntfy server.
type notificationTest struct {
	*apiTest
	ntfyURL  string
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

	a := newAPITest(t)
	for _, stmt := range []string{
		fmt.Sprintf(`INSERT INTO notification_channels (id, name, type, config) VALUES (1, 'n', 'ntfy', '{"server_url": %q, "topic": "t"}')`, ntfy.URL),
		`UPDATE probe_configs SET notification_channels = '[1]' WHERE id = 1`,
	} {
		a.exec(t, stmt)
	}
	if err := a.server.dispatcher.LoadChannels(context.Background()); err != nil {
		t.Fatalf("load channels: %v", err)
	}
	return &notificationTest{apiTest: a, ntfyURL: ntfy.URL, received: received}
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
		{"attention", "[attention] Probe"},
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
		if got := n.probeConfig(t, 1)["attention_count"]; got != tt.want {
			t.Errorf("status %s, metrics %s: expected attention_count %v, got %v", tt.status, tt.metrics, tt.want, got)
		}
	}
}

func TestChannelChangesFinishAfterClientDisconnects(t *testing.T) {
	n := newNotificationTest(t)
	disconnected, cancel := context.WithCancel(context.Background())
	cancel()
	change := func(handler http.HandlerFunc, method, id string, enabled bool) {
		body := fmt.Sprintf(`{"name": "n", "type": "ntfy", "enabled": %t, "config": {"server_url": %q, "topic": "t"}}`, enabled, n.ntfyURL)
		req := httptest.NewRequestWithContext(disconnected, method, "/", strings.NewReader(body))
		req.SetPathValue("id", id)
		handler(httptest.NewRecorder(), req)
	}

	n.exec(t, `UPDATE probe_configs SET notification_channels = '[2]' WHERE id = 1`)
	change(n.server.handleCreateNotificationChannel, "POST", "", false)
	change(n.server.handleUpdateNotificationChannel, "PUT", "2", true)
	n.pushResult(t, 0, "critical", "null")
	n.expectNotification(t, "[critical] Probe")

	change(n.server.handleDeleteNotificationChannel, "DELETE", "2", false)
	var channels int
	if err := n.server.db.DB().QueryRow(`SELECT COUNT(*) FROM notification_channels`).Scan(&channels); err != nil {
		t.Fatal(err)
	}
	if channels != 1 {
		t.Errorf("expected 1 channel after the deletion, got %d", channels)
	}
}

func TestFailedLoadKeepsChannels(t *testing.T) {
	n := newNotificationTest(t)
	// Reading this view fails at channel 0, before channel 1.
	n.exec(t, `ALTER TABLE notification_channels RENAME TO channels`)
	n.exec(t, `INSERT INTO channels (id, name, type, config) VALUES (-1, 'n', 'ntfy', '{}'), (0, 'n', 'ntfy', 'invalid')`)
	n.exec(t, `CREATE VIEW notification_channels AS SELECT id, name, type, json(config) AS config, enabled FROM channels`)

	if err := n.server.dispatcher.LoadChannels(context.Background()); err == nil {
		t.Error("expected an error")
	}
	n.pushResult(t, 0, "critical", "null")
	n.expectNotification(t, "[critical] Probe")
}

func TestDeletedChannelIsRemovedFromProbes(t *testing.T) {
	n := newNotificationTest(t)
	n.exec(t, `INSERT INTO probe_configs (id, probe_type_id, watcher_id, name, interval, notification_channels) VALUES
		(3, 1, 1, 'P', '1h', '[11,1,2]'), (4, 1, 1, 'P', '1h', '[2,11]'), (5, 1, 1, 'P', '1h', 'null')`)
	n.expectStatus(t, http.StatusNoContent, "DELETE", "/api/notification-channels/1", "")

	var got string
	if err := n.server.db.DB().QueryRow(`
		SELECT group_concat(id || ':' || COALESCE(notification_channels, 'NULL'), ' ') FROM probe_configs
	`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "1:[] 2:NULL 3:[11,2] 4:[2,11] 5:null"; got != want {
		t.Errorf("expected %s, got %s", want, got)
	}
}

func TestNotificationChannelChangesApplyWithoutRestart(t *testing.T) {
	n := newNotificationTest(t)
	saveChannel := func(method, path string, enabled bool) {
		t.Helper()
		body := fmt.Sprintf(`{"name": "n", "type": "ntfy", "config": {"server_url": %q, "topic": "t"}, "enabled": %t}`, n.ntfyURL, enabled)
		if status, _ := n.request(t, method, "/api/notification-channels"+path, "test-token", body); status >= 300 {
			t.Fatalf("%s channel: status %d", method, status)
		}
	}

	// Channel 2 doesn't exist yet. The POST request below creates it.
	n.exec(t, `UPDATE probe_configs SET notification_channels = '[2]' WHERE id = 1`)
	saveChannel("POST", "", true)
	n.pushResult(t, 0, "critical", "null")
	n.expectNotification(t, "[critical] Probe")

	saveChannel("PUT", "/2", false)
	n.pushResult(t, 1, "warning", "null")
	saveChannel("PUT", "/2", true)
	n.pushResult(t, 2, "ok", "null")
	n.expectNotification(t, "[ok] Probe")
}
