package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jandubois/monitor/internal/db"
)

const (
	maxStatusRuns = 5

	// completeHistory is how far back the server is sure to have all results of a
	// probe that runs at least once a day. It is a day less than resultRetention
	// because a daily probe's oldest result that is left can be almost a day
	// younger than resultRetention.
	completeHistory = resultRetention - 24*time.Hour
)

// statusRun is a series of consecutive results with the same status, as the API
// returns it.
type statusRun struct {
	Status string `json:"status"`
	// Since is the time of the oldest result of the run.
	Since time.Time `json:"since"`
	// StartKnown is false if the server may have deleted older results of the run.
	StartKnown bool `json:"start_known"`
}

func (s *Server) handleGetStatusChanges(w http.ResponseWriter, r *http.Request) {
	runs, err := s.statusRuns(r.Context(), r.PathValue("config_id"), time.Now())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(runs)
}

// statusRuns returns the probe's newest status runs, newest first.
func (s *Server) statusRuns(ctx context.Context, configID string, now time.Time) ([]statusRun, error) {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	// A run can have tens of thousands of results, and all requests share one
	// database connection, so a slow query here delays the other requests. Separate
	// queries for the newest and the oldest result of each run are faster than a
	// window function over all results.
	var id int
	var status, executedAt string
	err = tx.QueryRowContext(ctx, `
		SELECT id, status, executed_at FROM probe_results
		WHERE probe_config_id = ?
		ORDER BY executed_at DESC, id DESC LIMIT 1
	`, configID).Scan(&id, &status, &executedAt)

	runs := []statusRun{}
	for err == nil && len(runs) < maxStatusRuns {
		run := statusRun{Status: status, StartKnown: true}

		// Find the newest result of the run before this one.
		err = tx.QueryRowContext(ctx, `
			SELECT id, status, executed_at FROM probe_results
			WHERE probe_config_id = ? AND status != ? AND (executed_at, id) < (?, ?)
			ORDER BY executed_at DESC, id DESC LIMIT 1
		`, configID, status, executedAt, id).Scan(&id, &status, &executedAt)
		isOldest := errors.Is(err, sql.ErrNoRows)
		if isOldest {
			// These values sort before all results.
			id, executedAt = 0, ""
		} else if err != nil {
			break
		}

		var since db.NullTime
		if err := tx.QueryRowContext(ctx, `
			SELECT executed_at FROM probe_results
			WHERE probe_config_id = ? AND (executed_at, id) > (?, ?)
			ORDER BY executed_at, id LIMIT 1
		`, configID, executedAt, id).Scan(&since); err != nil {
			return nil, err
		}
		run.Since = since.Time
		if isOldest {
			run.StartKnown = since.Time.After(now.Add(-completeHistory))
		}
		runs = append(runs, run)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return runs, nil
}
