package web

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

const minutesPerDay = 24 * 60

// expectDeleted deletes the results older than 30 days in batches of two. It
// fails the test unless that deletes the given number of results.
func (a *apiTest) expectDeleted(t *testing.T, want int64) {
	t.Helper()
	got, err := a.server.deleteOldResults(context.Background(), a.start.AddDate(0, 0, -30), 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("expected %d deleted results, got %d", want, got)
	}
}

// expectResults fails the test unless the database has exactly the results with
// the given ids.
func expectResults(t *testing.T, s *Server, want string) {
	t.Helper()
	var got string
	err := s.db.DB().QueryRow(`SELECT COALESCE(group_concat(id ORDER BY id), '') FROM probe_results`).Scan(&got)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("expected results %q, got %q", want, got)
	}
}

func TestDeleteOldResults(t *testing.T) {
	a := newAPITest(t)
	for _, day := range []int{-31, -29, 0} {
		a.pushResult(t, day*minutesPerDay, "ok", "null")
	}
	a.expectDeleted(t, 1)
	expectResults(t, a.server, "2,3")
}

func TestDeleteOldResultsKeepsLatest(t *testing.T) {
	a := newAPITest(t)
	// Results 2 and 3 share the latest execution time, so 3 is the latest result.
	for _, day := range []int{-50, -40, -40, -60} {
		a.pushResult(t, day*minutesPerDay, "ok", "null")
	}
	a.expectDeleted(t, 3)
	expectResults(t, a.server, "3")
}

func TestDeleteOldResultsInBatches(t *testing.T) {
	a := newAPITest(t)
	for day := -40; day < -30; day++ {
		a.postResult(t, 1, day*minutesPerDay, "ok", "")
		a.postResult(t, 2, day*minutesPerDay, "ok", "")
	}
	a.expectDeleted(t, 18)
	expectResults(t, a.server, "19,20")
}

func TestDeleteOldResultsKeepsIncidents(t *testing.T) {
	a := newAPITest(t)
	a.pushIncidents(t, 1, -31*minutesPerDay, `[{"key": "a", "summary": "A"}]`)
	a.pushIncidents(t, 1, 0, `[]`)
	a.expectDeleted(t, 1)
	a.expectOpenIncidents(t, 1, "A")
}

func TestDeleteOldResultsHourly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &apiTest{server: testServer(t)}
		a.exec(t, `INSERT INTO probe_types (id, name, version) VALUES (1, 'debug', '1.0.0')`)
		a.exec(t, `INSERT INTO probe_configs (id, probe_type_id, name, interval) VALUES (1, 1, 'Probe', '1h')`)
		addResult := func(id, daysAgo int) {
			t.Helper()
			a.exec(t, fmt.Sprintf(`INSERT INTO probe_results (id, probe_config_id, status, executed_at) VALUES (%d, 1, 'ok', '%s')`,
				id, time.Now().UTC().AddDate(0, 0, -daysAgo).Format(time.DateTime)))
		}
		addResult(1, 31)
		addResult(2, 29)

		ctx, cancel := context.WithCancel(context.Background())
		go a.server.deleteOldResultsHourly(ctx)
		time.Sleep(time.Minute)
		expectResults(t, a.server, "2")

		addResult(3, 31)
		time.Sleep(time.Hour)
		expectResults(t, a.server, "2")

		// The test fails if the job is still running when this function returns.
		cancel()
		synctest.Wait()
	})
}
