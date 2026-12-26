package web

import (
	"context"
	"log/slog"
	"time"

	"github.com/jandubois/monitor/internal/db"
)

const (
	resultRetention   = 30 * 24 * time.Hour
	deletionInterval  = time.Hour
	deletionBatchSize = 250
	deletionPause     = 50 * time.Millisecond
)

// deleteOldResultsHourly deletes old probe results right away and then every
// hour, until ctx is cancelled.
func (s *Server) deleteOldResultsHourly(ctx context.Context) {
	ticker := time.NewTicker(deletionInterval)
	defer ticker.Stop()

	for {
		deleted, err := s.deleteOldResults(ctx, time.Now().Add(-resultRetention), deletionBatchSize, deletionPause)
		if deleted > 0 {
			slog.Info("deleted old probe results", "count", deleted)
		}
		if err != nil && ctx.Err() == nil {
			slog.Error("failed to delete old probe results", "error", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// deleteOldResults deletes the results executed before the cutoff, except each
// probe config's latest result. It returns the number of deleted results, even
// if it also returns an error.
func (s *Server) deleteOldResults(ctx context.Context, cutoff time.Time, batchSize int, pause time.Duration) (int64, error) {
	configIDs, err := s.probeConfigIDs(ctx)
	if err != nil {
		return 0, err
	}

	var deleted int64
	for _, configID := range configIDs {
		for {
			n, err := s.deleteResultBatch(ctx, configID, cutoff, batchSize)
			deleted += n
			if err != nil {
				return deleted, err
			}

			// All requests share one database connection, so let them use it
			// between batches.
			select {
			case <-ctx.Done():
				return deleted, ctx.Err()
			case <-time.After(pause):
			}
			if n < int64(batchSize) {
				break
			}
		}
	}
	return deleted, nil
}

func (s *Server) probeConfigIDs(ctx context.Context) ([]int, error) {
	rows, err := s.db.DB().QueryContext(ctx, `SELECT id FROM probe_configs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// deleteResultBatch deletes up to batchSize of the probe config's results that
// were executed before the cutoff, oldest first, but never its latest result.
func (s *Server) deleteResultBatch(ctx context.Context, configID int, cutoff time.Time, batchSize int) (int64, error) {
	result, err := s.db.DB().ExecContext(ctx, `
		DELETE FROM probe_results WHERE id IN (
			SELECT id FROM probe_results
			WHERE probe_config_id = ?1 AND executed_at < ?2
			  AND id != (SELECT id FROM probe_results WHERE probe_config_id = ?1 ORDER BY executed_at DESC, id DESC LIMIT 1)
			ORDER BY executed_at LIMIT ?3
		)
	`, configID, cutoff.UTC().Format(db.SQLiteTimeFormat), batchSize)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
