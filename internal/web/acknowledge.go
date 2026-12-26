package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jandubois/monitor/internal/db"
	"github.com/jandubois/monitor/internal/probe"
)

// lastStatusQuery is a subquery for the status of the last result of the probe
// config pc. It is NULL if the probe doesn't have results yet. Results can share an
// executed_at, which has a resolution of one second, so the id decides.
const lastStatusQuery = `(SELECT status FROM probe_results WHERE probe_config_id = pc.id ORDER BY executed_at DESC, id DESC LIMIT 1)`

// Incident is an incident as the API returns it.
type Incident struct {
	ID             int        `json:"id"`
	ProbeConfigID  int        `json:"-"`
	Key            string     `json:"key"`
	Summary        string     `json:"summary"`
	URL            string     `json:"url,omitempty"`
	FirstSeenAt    time.Time  `json:"first_seen_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at,omitempty"`
}

// insertIncidents stores the incidents whose key the probe hasn't reported before.
func insertIncidents(ctx context.Context, tx *sql.Tx, configID int, incidents []probe.Incident) error {
	for _, incident := range incidents {
		if incident.Key == "" {
			slog.Warn("skipped incident without a key", "probe_config_id", configID, "summary", incident.Summary)
			continue
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO incidents (probe_config_id, key, summary, url) VALUES (?, ?, ?, ?)
			ON CONFLICT (probe_config_id, key) DO NOTHING
		`, configID, incident.Key, incident.Summary, incident.URL)
		if err != nil {
			return fmt.Errorf("insert incident %q: %w", incident.Key, err)
		}
	}
	return nil
}

// querier is a *sql.DB or a *sql.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// queryIncidents returns the incidents selected by the given SQL clauses.
func queryIncidents(ctx context.Context, q querier, clauses string, args ...any) ([]Incident, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, probe_config_id, key, summary, COALESCE(url, ''), first_seen_at, acknowledged_at
		FROM incidents `+clauses, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	incidents := []Incident{}
	for rows.Next() {
		var incident Incident
		var firstSeenAt, acknowledgedAt db.NullTime
		if err := rows.Scan(&incident.ID, &incident.ProbeConfigID, &incident.Key, &incident.Summary,
			&incident.URL, &firstSeenAt, &acknowledgedAt); err != nil {
			return nil, err
		}
		incident.FirstSeenAt = firstSeenAt.Time
		if acknowledgedAt.Valid {
			incident.AcknowledgedAt = &acknowledgedAt.Time
		}
		incidents = append(incidents, incident)
	}
	return incidents, rows.Err()
}

func (s *Server) handleListIncidents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	incidents, err := queryIncidents(ctx, s.db.DB(), `WHERE probe_config_id = ? ORDER BY id DESC LIMIT 100`, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(incidents)
}

func (s *Server) handleAcknowledgeIncident(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	result, err := s.db.DB().ExecContext(ctx, `
		UPDATE incidents SET acknowledged_at = COALESCE(acknowledged_at, datetime('now')) WHERE id = ?
	`, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "incident not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"acknowledged": true})
}

// currentCondition returns the status that the probe would have without open
// incidents, or "" if it doesn't have results yet and isn't overdue. The error
// is sql.ErrNoRows if the probe config doesn't exist.
func currentCondition(ctx context.Context, tx *sql.Tx, configID int) (probe.Status, error) {
	var state probeState
	var lastStatus sql.NullString
	var enabled int
	var nextRunAt db.NullTime
	err := tx.QueryRowContext(ctx, `
		SELECT `+lastStatusQuery+`, pc.enabled, pc.next_run_at, pc.timeout_seconds, pc.interval
		FROM probe_configs pc WHERE pc.id = ?
	`, configID).Scan(&lastStatus, &enabled, &nextRunAt, &state.timeoutSeconds, &state.interval)
	if err != nil {
		return "", err
	}
	state.lastStatus = probe.Status(lastStatus.String)
	state.enabled = enabled != 0
	state.nextRunAt = nextRunAt.Time
	_, condition, _ := state.status(time.Now())
	return condition, nil
}

func (s *Server) handleAcknowledgeProbe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	var req struct {
		Status probe.Status `json:"status"` // The condition_status that the user saw
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !isAlarm(req.Status) {
		http.Error(w, "status must be critical, warning, or unknown", http.StatusBadRequest)
		return
	}

	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() { _ = tx.Rollback() }()

	condition, err := currentCondition(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "probe config not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// Reject an outdated status, or the user would silence an alarm that they
	// haven't seen.
	if condition != req.Status {
		http.Error(w, fmt.Sprintf("the probe's condition_status isn't %s", req.Status), http.StatusConflict)
		return
	}

	_, err = tx.ExecContext(ctx, `UPDATE probe_configs SET acknowledged_status = ? WHERE id = ?`, req.Status, id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"acknowledged": true})
}

func (s *Server) handleUnacknowledgeProbe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	result, err := s.db.DB().ExecContext(ctx, `UPDATE probe_configs SET acknowledged_status = NULL WHERE id = ?`, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "probe config not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"acknowledged": false})
}
