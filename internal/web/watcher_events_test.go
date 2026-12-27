package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"
)

type listedEvent struct {
	ID             int
	Timestamp      string
	Acknowledged   bool
	AcknowledgedAt string `json:"acknowledged_at"`
}

// getList decodes the list at the given path.
func getList[T any](t *testing.T, a *apiTest, path string) []T {
	t.Helper()
	code, body := a.request(t, "GET", path, "test-token", "")
	var list []T
	if err := json.Unmarshal([]byte(body), &list); code != http.StatusOK || err != nil {
		t.Fatalf("%s: got %d %s: %v", path, code, body, err)
	}
	return list
}

// expectOpenEvents checks each watcher's number of open events, by watcher ID.
func (a *apiTest) expectOpenEvents(t *testing.T, want map[int]int) {
	t.Helper()
	got := map[int]int{}
	for _, w := range getList[struct {
		ID         int
		OpenEvents int `json:"open_events"`
	}](t, a, "/api/watchers") {
		got[w.ID] = w.OpenEvents
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("open events by watcher: got %v, want %v", got, want)
	}
}

// insertEvents adds events with the IDs first to last to watcher 1, one per second.
func (a *apiTest) insertEvents(t *testing.T, first, last int, severity string, acknowledged int) {
	t.Helper()
	a.exec(t, fmt.Sprintf(`
		WITH RECURSIVE n(i) AS (SELECT %d UNION ALL SELECT i + 1 FROM n WHERE i < %d)
		INSERT INTO watcher_events (id, watcher_id, event_type, severity, summary, acknowledged, timestamp)
			SELECT i, 1, 'type', %q, 's', %d, datetime('2024-01-01', i || ' seconds') FROM n
	`, first, last, severity, acknowledged))
}

func TestOnlyWarningEventsAreOpen(t *testing.T) {
	a := newAPITest(t)
	for _, severity := range []string{SeverityWarning, SeverityInfo, SeverityError} {
		if err := a.server.insertWatcherEvent(context.Background(), 1, "type", severity, "s", nil); err != nil {
			t.Fatal(err)
		}
	}

	for _, e := range getList[listedEvent](t, a, "/api/watchers/1/events") {
		if e.Acknowledged != (e.ID != 1) || e.AcknowledgedAt != "" {
			t.Errorf("got %+v, want only event 1 open and no acknowledgement times", e)
		}
	}
	a.expectOpenEvents(t, map[int]int{1: 1})
}

func TestAcknowledgeEventsUpToID(t *testing.T) {
	a := newAPITest(t)
	a.exec(t, `INSERT INTO watchers (id, name) VALUES (2, 'w2')`)
	a.insertEvents(t, 1, 103, SeverityWarning, 0)
	a.exec(t, `UPDATE watcher_events SET watcher_id = 2 WHERE id = 1`)
	a.expectOpenEvents(t, map[int]int{1: 102, 2: 1})

	const path = "/api/watchers/1/events/acknowledge"
	for _, body := range []string{"", "{", "{}", `{"up_to_id": 0}`, `{"up_to_id": -1}`, `{"up_to_id": "103"}`} {
		a.expectStatus(t, http.StatusBadRequest, "PUT", path, body)
	}
	a.expectOpenEvents(t, map[int]int{1: 102, 2: 1})

	if code, body := a.request(t, "PUT", path, "test-token", `{"up_to_id": 102}`); code != http.StatusOK || body != `{"acknowledged":101}` {
		t.Errorf("got %d %s, want 101 acknowledged events", code, body)
	}
	a.expectOpenEvents(t, map[int]int{1: 1, 2: 1})
	if open := getList[listedEvent](t, a, "/api/watcher-events?unacknowledged=true&watcher_id=1"); len(open) != 1 || open[0].ID != 103 {
		t.Errorf("got open events %+v, want only event 103", open)
	}
}

func TestWatcherEventTimes(t *testing.T) {
	a := newAPITest(t)
	a.insertEvents(t, 1, 2, SeverityWarning, 0)
	a.expectStatus(t, http.StatusOK, "PUT", "/api/watcher-events/1/acknowledge", "")

	for _, path := range []string{"/api/watchers/1/events", "/api/watcher-events"} {
		for _, e := range getList[listedEvent](t, a, path) {
			if want := fmt.Sprintf("2024-01-01T00:00:0%dZ", e.ID); e.Timestamp != want {
				t.Errorf("%s: got timestamp %s, want %s", path, e.Timestamp, want)
			}
			if e.ID == 1 {
				if at, err := time.Parse(time.RFC3339, e.AcknowledgedAt); err != nil || time.Since(at) > time.Minute {
					t.Errorf("%s: got acknowledged_at %q, want the current time: %v", path, e.AcknowledgedAt, err)
				}
			}
		}
	}

	for _, since := range []string{"2024-01-01T00:00:01Z", "2024-01-01 00:00:01"} {
		if events := getList[listedEvent](t, a, "/api/watcher-events?since="+url.QueryEscape(since)); len(events) != 1 || events[0].ID != 2 {
			t.Errorf("since %s: got %+v, want only event 2", since, events)
		}
	}
}

func TestOpenEventsAreListedFirst(t *testing.T) {
	a := newAPITest(t)
	a.insertEvents(t, 1, 2, SeverityWarning, 0)
	a.insertEvents(t, 3, 102, SeverityInfo, 1)

	var ids []int
	for _, e := range getList[listedEvent](t, a, "/api/watchers/1/events") {
		ids = append(ids, e.ID)
	}
	if len(ids) != 100 || !reflect.DeepEqual(ids[:4], []int{2, 1, 102, 101}) {
		t.Errorf("got %d events %v, want 100 that start with 2, 1, 102, 101", len(ids), ids)
	}
}
