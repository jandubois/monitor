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

// notificationTest is an API server with one probe, which sends its
// notifications to a fake ntfy server.
type notificationTest struct {
	api      *httptest.Server
	received chan string // title of each notification
}

func newNotificationTest(t *testing.T) *notificationTest {
	t.Helper()

	received := make(chan string, 10)
	ntfy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			Title string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Errorf("decode notification: %v", err)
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
	return &notificationTest{api: api, received: received}
}

// pushResult reports a probe result executed the given number of minutes after a fixed start time.
func (n *notificationTest) pushResult(t *testing.T, minute int, status string) {
	t.Helper()

	executedAt := time.Date(2026, 1, 1, 0, minute, 0, 0, time.UTC).Format(time.RFC3339)
	body := fmt.Sprintf(`{"probe_config_id": 1, "status": %q, "message": "m", "scheduled_at": %q, "executed_at": %q}`,
		status, executedAt, executedAt)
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

func TestNotificationOutlivesRequest(t *testing.T) {
	n := newNotificationTest(t)
	n.pushResult(t, 0, "critical")

	select {
	case title := <-n.received:
		if title != "[critical] Probe" {
			t.Errorf("expected title '[critical] Probe', got %q", title)
		}
	case <-time.After(notificationTestTimeout):
		t.Fatal("notification was not delivered")
	}
}
