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
	"strings"
	"time"

	"github.com/jandubois/monitor/internal/db"
	"github.com/jandubois/monitor/internal/probe"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get all watchers and their health status
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT name, last_seen_at, version, paused, approved FROM watchers ORDER BY name
	`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	watchers := []map[string]any{}
	allHealthy := true
	for rows.Next() {
		var name string
		var lastSeen db.NullTime
		var version *string
		var paused, approved int
		if err := rows.Scan(&name, &lastSeen, &version, &paused, &approved); err != nil {
			continue
		}
		healthy := lastSeen.Valid && time.Since(lastSeen.Time) < 30*time.Second
		// Only count non-paused, approved watchers for allHealthy
		if approved != 0 && paused == 0 && !healthy {
			allHealthy = false
		}
		watcher := map[string]any{
			"name":    name,
			"healthy": healthy,
			"paused":  paused != 0,
		}
		if lastSeen.Valid {
			watcher["last_seen"] = lastSeen.Time
		}
		if version != nil {
			watcher["version"] = *version
		}
		watchers = append(watchers, watcher)
	}

	// Get recent failure count
	var recentFailures int
	_ = s.db.DB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM probe_results
		WHERE status IN ('critical', 'unknown')
		AND executed_at > datetime('now', '-1 hour')
	`).Scan(&recentFailures)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"server_name":     s.config.Name,
		"watchers":        watchers,
		"all_healthy":     allHealthy,
		"recent_failures": recentFailures,
	})
}

func (s *Server) handleListProbeTypes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Check for watcher filter
	watcherIDStr := r.URL.Query().Get("watcher")

	var rows interface {
		Next() bool
		Scan(dest ...any) error
		Close() error
	}
	var err error

	if watcherIDStr != "" {
		// Filter by watcher - include executable_path from watcher_probe_types
		watcherID, _ := strconv.Atoi(watcherIDStr)
		rows, err = s.db.DB().QueryContext(ctx, `
			SELECT pt.id, pt.name, pt.description, pt.version, pt.arguments,
			       pt.output, pt.default_interval, pt.default_name, wpt.executable_path,
			       pt.registered_at, pt.updated_at
			FROM probe_types pt
			JOIN watcher_probe_types wpt ON wpt.probe_type_id = pt.id
			WHERE wpt.watcher_id = ?
			ORDER BY pt.name, pt.version
		`, watcherID)
	} else {
		// No filter - return probe types that have at least one watcher
		rows, err = s.db.DB().QueryContext(ctx, `
			SELECT pt.id, pt.name, pt.description, pt.version, pt.arguments,
			       pt.output, pt.default_interval, pt.default_name,
			       pt.registered_at, pt.updated_at,
			       (SELECT GROUP_CONCAT(watcher_id) FROM watcher_probe_types WHERE probe_type_id = pt.id) as watcher_ids
			FROM probe_types pt
			WHERE EXISTS (SELECT 1 FROM watcher_probe_types WHERE probe_type_id = pt.id)
			ORDER BY pt.name, pt.version
		`)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() { _ = rows.Close() }()

	probeTypes := []map[string]any{}
	for rows.Next() {
		var id int
		var name, version string
		var description *string
		var arguments, output db.JSONMap
		var defaultInterval, defaultName *string
		var registeredAt db.NullTime
		var updatedAt db.NullTime

		pt := map[string]any{}

		if watcherIDStr != "" {
			var executablePath string
			if err := rows.Scan(&id, &name, &description, &version, &arguments, &output, &defaultInterval, &defaultName, &executablePath, &registeredAt, &updatedAt); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			pt["executable_path"] = executablePath
		} else {
			var watcherIDsStr *string
			if err := rows.Scan(&id, &name, &description, &version, &arguments, &output, &defaultInterval, &defaultName, &registeredAt, &updatedAt, &watcherIDsStr); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if watcherIDsStr != nil && *watcherIDsStr != "" {
				var watcherIDs []int
				for _, idStr := range strings.Split(*watcherIDsStr, ",") {
					if wid, err := strconv.Atoi(idStr); err == nil {
						watcherIDs = append(watcherIDs, wid)
					}
				}
				pt["watcher_ids"] = watcherIDs
			}
		}

		pt["id"] = id
		pt["name"] = name
		if description != nil {
			pt["description"] = *description
		} else {
			pt["description"] = ""
		}
		pt["version"] = version
		pt["arguments"] = arguments
		if output != nil {
			pt["output"] = output
		}
		if defaultInterval != nil {
			pt["default_interval"] = *defaultInterval
		}
		if defaultName != nil {
			pt["default_name"] = *defaultName
		}
		if registeredAt.Valid {
			pt["registered_at"] = registeredAt.Time
		}
		if updatedAt.Valid {
			pt["updated_at"] = updatedAt.Time
		}

		probeTypes = append(probeTypes, pt)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(probeTypes)
}

func (s *Server) handleDiscoverProbeTypes(w http.ResponseWriter, r *http.Request) {
	// In the new architecture, probe discovery happens on watchers
	// and is pushed via POST /api/push/register
	// This endpoint now just returns the current state
	ctx := r.Context()

	var count int
	_ = s.db.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM probe_types`).Scan(&count)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"message":     "probe types are discovered by watchers on startup",
		"probe_types": count,
	})
}

func (s *Server) handleListWatchers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT w.id, w.name, w.last_seen_at, w.version, w.registered_at, w.paused, w.approved,
		       (SELECT COUNT(*) FROM watcher_probe_types WHERE watcher_id = w.id) as probe_type_count,
		       (SELECT COUNT(*) FROM probe_configs WHERE watcher_id = w.id) as config_count,
		       (SELECT COUNT(*) FROM watcher_events WHERE watcher_id = w.id AND acknowledged = 0) as open_events
		FROM watchers w
		ORDER BY (CASE WHEN w.name = 'meta-watcher' THEN 0 ELSE 1 END), w.name
	`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	watchers := []map[string]any{}
	for rows.Next() {
		var id int
		var name string
		var lastSeen db.NullTime
		var version *string
		var registeredAt db.NullTime
		var paused, approved int
		var probeTypeCount, configCount, openEvents int

		if err := rows.Scan(&id, &name, &lastSeen, &version, &registeredAt, &paused, &approved, &probeTypeCount, &configCount, &openEvents); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		healthy := lastSeen.Valid && time.Since(lastSeen.Time) < 30*time.Second

		watcher := map[string]any{
			"id":               id,
			"name":             name,
			"healthy":          healthy,
			"paused":           paused != 0,
			"approved":         approved != 0,
			"probe_type_count": probeTypeCount,
			"config_count":     configCount,
			"open_events":      openEvents,
		}
		if registeredAt.Valid {
			watcher["registered_at"] = registeredAt.Time
		}
		if lastSeen.Valid {
			watcher["last_seen_at"] = lastSeen.Time
		}
		if version != nil {
			watcher["version"] = *version
		}

		watchers = append(watchers, watcher)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(watchers)
}

func (s *Server) handleGetWatcher(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	var name string
	var lastSeen db.NullTime
	var version *string
	var registeredAt db.NullTime
	var paused, approved int

	err := s.db.DB().QueryRowContext(ctx, `
		SELECT id, name, last_seen_at, version, registered_at, paused, approved
		FROM watchers WHERE id = ?
	`, id).Scan(&id, &name, &lastSeen, &version, &registeredAt, &paused, &approved)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	// Get probe types for this watcher
	ptRows, err := s.db.DB().QueryContext(ctx, `
		SELECT pt.id, pt.name, pt.version, pt.description, wpt.executable_path
		FROM probe_types pt
		JOIN watcher_probe_types wpt ON wpt.probe_type_id = pt.id
		WHERE wpt.watcher_id = ?
		ORDER BY pt.name
	`, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer ptRows.Close()

	probeTypes := []map[string]any{}
	for ptRows.Next() {
		var ptID int
		var ptName, ptVersion, execPath string
		var ptDesc *string
		if err := ptRows.Scan(&ptID, &ptName, &ptVersion, &ptDesc, &execPath); err != nil {
			continue
		}
		pt := map[string]any{
			"id":              ptID,
			"name":            ptName,
			"version":         ptVersion,
			"executable_path": execPath,
		}
		if ptDesc != nil {
			pt["description"] = *ptDesc
		}
		probeTypes = append(probeTypes, pt)
	}

	healthy := lastSeen.Valid && time.Since(lastSeen.Time) < 30*time.Second

	watcher := map[string]any{
		"id":          id,
		"name":        name,
		"healthy":     healthy,
		"paused":      paused != 0,
		"approved":    approved != 0,
		"probe_types": probeTypes,
	}
	if registeredAt.Valid {
		watcher["registered_at"] = registeredAt.Time
	}
	if lastSeen.Valid {
		watcher["last_seen_at"] = lastSeen.Time
	}
	if version != nil {
		watcher["version"] = *version
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(watcher)
}

func (s *Server) handleDeleteWatcher(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	result, err := s.db.DB().ExecContext(ctx, `DELETE FROM watchers WHERE id = ?`, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "watcher not found", http.StatusNotFound)
		return
	}

	// Disable probe configs that reference this watcher in their arguments
	// (e.g. meta-watcher's "Monitor: <name>" configs where arguments.watcher_id
	// points to the deleted watcher, but watcher_id column points to the meta-watcher)
	disableResult, err := s.db.DB().ExecContext(ctx, `
		UPDATE probe_configs SET enabled = 0, updated_at = datetime('now')
		WHERE json_extract(arguments, '$.watcher_id') = ?
	`, id)
	if err != nil {
		slog.Warn("failed to disable referencing probe configs", "watcher_id", id, "error", err)
	} else if n, _ := disableResult.RowsAffected(); n > 0 {
		slog.Info("disabled probe configs referencing deleted watcher", "watcher_id", id, "count", n)
	}

	slog.Info("watcher deleted", "id", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetWatcherPaused(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	var req struct {
		Paused  *bool `json:"paused"`
		Approve bool  `json:"approve"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var result interface{ RowsAffected() (int64, error) }
	var err error
	approved := false

	if req.Approve {
		// Approve without changing paused state
		result, err = s.db.DB().ExecContext(ctx, `UPDATE watchers SET approved = 1 WHERE id = ?`, id)
		approved = true
	} else if req.Paused != nil {
		pausedInt := 0
		if *req.Paused {
			pausedInt = 1
		}
		if *req.Paused {
			result, err = s.db.DB().ExecContext(ctx, `UPDATE watchers SET paused = ? WHERE id = ?`, pausedInt, id)
		} else {
			// Unpause and approve
			result, err = s.db.DB().ExecContext(ctx, `UPDATE watchers SET paused = ?, approved = 1 WHERE id = ?`, pausedInt, id)
			approved = true
		}
	} else {
		http.Error(w, "must specify paused or approve", http.StatusBadRequest)
		return
	}

	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "watcher not found", http.StatusNotFound)
		return
	}

	if approved {
		// Ping the watcher's health endpoint to verify it's alive and update last_seen_at
		var callbackURL *string
		_ = s.db.DB().QueryRowContext(ctx, `SELECT callback_url FROM watchers WHERE id = ?`, id).Scan(&callbackURL)
		if callbackURL != nil && *callbackURL != "" {
			healthURL := *callbackURL + "/health"
			if resp, err := watcherClient.Get(healthURL); err == nil {
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					_, _ = s.db.DB().ExecContext(ctx, `UPDATE watchers SET last_seen_at = datetime('now') WHERE id = ?`, id)
				}
			}
		}

		slog.Info("watcher approved", "id", id)
		// Auto-acknowledge token_changed events since approval implies acknowledgment
		_, _ = s.db.DB().ExecContext(ctx, `
			UPDATE watcher_events SET acknowledged = 1
			WHERE watcher_id = ? AND event_type = 'token_changed' AND acknowledged = 0
		`, id)
	} else if req.Paused != nil && *req.Paused {
		slog.Info("watcher paused", "id", id)
	} else {
		slog.Info("watcher unpaused", "id", id)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handleListProbeConfigs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Build query with optional filters
	clauses := "WHERE 1=1"
	args := []any{}

	// Filter by watcher
	if watcherID := r.URL.Query().Get("watcher"); watcherID != "" {
		clauses += " AND pc.watcher_id = ?"
		args = append(args, watcherID)
	}

	// Filter by group
	if group := r.URL.Query().Get("group"); group != "" {
		clauses += " AND (pc.group_path = ? OR pc.group_path LIKE ?)"
		args = append(args, group, group+"/%")
	}

	// Filter by keywords - use JSON functions for SQLite
	if keywords := r.URL.Query().Get("keywords"); keywords != "" {
		// For SQLite, we search if the keywords JSON array contains the value
		clauses += " AND EXISTS (SELECT 1 FROM json_each(pc.keywords) WHERE json_each.value = ?)"
		args = append(args, keywords)
	}

	clauses += " ORDER BY pc.name"

	configs, err := s.queryProbeConfigs(ctx, clauses, args...)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(configs)
}

// recentStatusCount is the number of results that recent_statuses covers.
const recentStatusCount = 15

// queryProbeConfigs returns the probe configs selected by the given SQL clauses,
// each with its last result, recent statuses, computed status, and open incidents.
func (s *Server) queryProbeConfigs(ctx context.Context, clauses string, args ...any) ([]map[string]any, error) {
	// Without the transaction, a result that arrives between the queries would mix
	// the old incidents with the new status.
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	incidents, err := queryIncidents(ctx, tx, `WHERE acknowledged_at IS NULL ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	openIncidents := map[int][]Incident{}
	for _, incident := range incidents {
		openIncidents[incident.ProbeConfigID] = append(openIncidents[incident.ProbeConfigID], incident)
	}

	// Use a subquery instead of LATERAL JOIN for SQLite compatibility
	rows, err := tx.QueryContext(ctx, `
		SELECT pc.id, pc.probe_type_id, pt.name as probe_type_name, pc.name, pc.enabled,
		       pc.arguments, pc.interval, pc.timeout_seconds, pc.notification_channels,
		       pc.watcher_id, w.name as watcher_name, COALESCE(w.paused, 0) as watcher_paused, pc.next_run_at, pc.group_path, pc.keywords,
		       pc.created_at, pc.updated_at,
		       `+lastStatusQuery+` as last_status,
		       (SELECT summary FROM probe_results WHERE probe_config_id = pc.id ORDER BY executed_at DESC, id DESC LIMIT 1) as last_summary,
		       (SELECT message FROM probe_results WHERE probe_config_id = pc.id ORDER BY executed_at DESC, id DESC LIMIT 1) as last_message,
		       (SELECT executed_at FROM probe_results WHERE probe_config_id = pc.id ORDER BY executed_at DESC, id DESC LIMIT 1) as last_executed_at,
		       (SELECT metrics FROM probe_results WHERE probe_config_id = pc.id ORDER BY executed_at DESC, id DESC LIMIT 1) as last_metrics,
		       (SELECT json_group_array(status ORDER BY executed_at DESC, id DESC) FROM (
		           SELECT id, status, executed_at FROM probe_results WHERE probe_config_id = pc.id ORDER BY executed_at DESC, id DESC LIMIT ?
		       )) as recent_statuses,
		       NOT EXISTS (
		           SELECT 1 FROM watcher_probe_types wpt
		           JOIN probe_types wpt_pt ON wpt_pt.id = wpt.probe_type_id
		           WHERE wpt_pt.name = pt.name
		       ) as orphaned,
		       pc.acknowledged_status
		FROM probe_configs pc
		JOIN probe_types pt ON pt.id = pc.probe_type_id
		LEFT JOIN watchers w ON w.id = pc.watcher_id
	`+clauses, append([]any{recentStatusCount}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	now := time.Now()
	configs := []map[string]any{}
	for rows.Next() {
		var id, probeTypeID, timeoutSeconds int
		var probeTypeName, name, interval string
		var enabled int
		var arguments db.JSONMap
		var notificationChannels db.JSONIntArray
		var watcherID *int
		var watcherName, groupPath *string
		var watcherPaused int
		var keywords db.JSONStringArray
		var nextRunAt db.NullTime
		var createdAt db.NullTime
		var updatedAt, lastExecutedAt db.NullTime
		var lastStatus, lastSummary, lastMessage, acknowledgedStatus *string
		var lastMetrics db.JSONMap
		var recentStatuses db.JSONStringArray
		var orphaned int

		if err := rows.Scan(
			&id, &probeTypeID, &probeTypeName, &name, &enabled,
			&arguments, &interval, &timeoutSeconds, &notificationChannels,
			&watcherID, &watcherName, &watcherPaused, &nextRunAt, &groupPath, &keywords,
			&createdAt, &updatedAt,
			&lastStatus, &lastSummary, &lastMessage, &lastExecutedAt, &lastMetrics, &recentStatuses,
			&orphaned, &acknowledgedStatus,
		); err != nil {
			return nil, err
		}

		config := map[string]any{
			"id":                    id,
			"probe_type_id":         probeTypeID,
			"probe_type_name":       probeTypeName,
			"name":                  name,
			"enabled":               enabled != 0,
			"arguments":             arguments,
			"interval":              interval,
			"timeout_seconds":       timeoutSeconds,
			"notification_channels": notificationChannels,
			"keywords":              keywords,
		}
		if createdAt.Valid {
			config["created_at"] = createdAt.Time
		}
		if updatedAt.Valid {
			config["updated_at"] = updatedAt.Time
		}
		if watcherID != nil {
			config["watcher_id"] = *watcherID
		}
		if watcherName != nil {
			config["watcher_name"] = *watcherName
		}
		if nextRunAt.Valid {
			config["next_run_at"] = nextRunAt.Time
		}
		if groupPath != nil {
			config["group_path"] = *groupPath
		}
		open := openIncidents[id]
		state := probeState{
			enabled:        enabled != 0,
			nextRunAt:      nextRunAt.Time,
			timeoutSeconds: timeoutSeconds,
			interval:       interval,
			openIncidents:  len(open),
		}
		if lastStatus != nil {
			config["last_status"] = *lastStatus
			state.lastStatus = probe.Status(*lastStatus)
		}
		if len(open) > 0 {
			config["incidents"] = open
		}
		status, condition, overdue := state.status(now)
		if status != "" {
			config["status"] = status
		}
		if condition != "" {
			config["condition_status"] = condition
		}
		if status == probe.StatusAttention {
			config["attention_count"] = attentionCount(lastMetrics)
		}
		if overdue {
			config["overdue"] = true
		}
		acknowledged := acknowledgedStatus != nil && probe.Status(*acknowledgedStatus) == condition
		if acknowledged {
			config["acknowledged"] = true
		}
		if state.enabled && watcherPaused == 0 && (len(open) > 0 || isAlarm(condition) && !acknowledged) {
			config["alarm"] = true
		}
		if len(recentStatuses) > 0 {
			config["recent_statuses"] = recentStatuses
		}
		if lastSummary != nil {
			config["last_summary"] = *lastSummary
		}
		if lastMessage != nil {
			config["last_message"] = *lastMessage
		}
		if lastExecutedAt.Valid {
			config["last_executed_at"] = lastExecutedAt.Time
		}
		if orphaned != 0 {
			config["orphaned"] = true
		}

		configs = append(configs, config)
	}
	return configs, rows.Err()
}

// attentionCount returns the number of waiting items, or 1 if the probe didn't report it.
func attentionCount(metrics db.JSONMap) int {
	if count, ok := metrics["attention_count"].(float64); ok {
		return int(count)
	}
	return 1
}

// timeoutOrDefault returns the timeout to store for a probe config, or an error
// if it is negative. A timeout of 0 becomes 60 seconds.
func timeoutOrDefault(seconds int) (int, error) {
	if seconds < 0 {
		return 0, errors.New("timeout_seconds must not be negative")
	}
	if seconds == 0 {
		return 60, nil
	}
	return seconds, nil
}

func (s *Server) handleCreateProbeConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req struct {
		ProbeTypeID          int            `json:"probe_type_id"`
		WatcherID            *int           `json:"watcher_id"`
		Name                 string         `json:"name"`
		Enabled              bool           `json:"enabled"`
		Arguments            map[string]any `json:"arguments"`
		Interval             string         `json:"interval"`
		TimeoutSeconds       int            `json:"timeout_seconds"`
		NotificationChannels []int          `json:"notification_channels"`
		GroupPath            *string        `json:"group_path"`
		Keywords             []string       `json:"keywords"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	timeoutSeconds, err := timeoutOrDefault(req.TimeoutSeconds)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	enabledInt := 0
	if req.Enabled {
		enabledInt = 1
	}

	argumentsJSON, _ := json.Marshal(req.Arguments)
	notificationChannelsJSON, _ := json.Marshal(req.NotificationChannels)
	keywordsJSON, _ := json.Marshal(req.Keywords)

	result, err := s.db.DB().ExecContext(ctx, `
		INSERT INTO probe_configs (probe_type_id, watcher_id, name, enabled, arguments, interval, timeout_seconds, notification_channels, group_path, keywords)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, req.ProbeTypeID, req.WatcherID, req.Name, enabledInt, string(argumentsJSON), req.Interval, timeoutSeconds, string(notificationChannelsJSON), req.GroupPath, string(keywordsJSON))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	id, _ := result.LastInsertId()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id})
}

func (s *Server) handleGetProbeConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	configs, err := s.queryProbeConfigs(ctx, `WHERE pc.id = ?`, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(configs) == 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(configs[0])
}

func (s *Server) handleUpdateProbeConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	var req struct {
		WatcherID            *int           `json:"watcher_id"`
		Name                 string         `json:"name"`
		Enabled              bool           `json:"enabled"`
		Arguments            map[string]any `json:"arguments"`
		Interval             string         `json:"interval"`
		TimeoutSeconds       int            `json:"timeout_seconds"`
		NotificationChannels []int          `json:"notification_channels"`
		GroupPath            *string        `json:"group_path"`
		Keywords             []string       `json:"keywords"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	timeoutSeconds, err := timeoutOrDefault(req.TimeoutSeconds)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	enabledInt := 0
	if req.Enabled {
		enabledInt = 1
		// See handleSetProbeEnabled.
		if err := s.makeProbeDue(ctx, id, false); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	argumentsJSON, _ := json.Marshal(req.Arguments)
	notificationChannelsJSON, _ := json.Marshal(req.NotificationChannels)
	keywordsJSON, _ := json.Marshal(req.Keywords)

	_, err = s.db.DB().ExecContext(ctx, `
		UPDATE probe_configs
		SET watcher_id = ?, name = ?, enabled = ?, arguments = ?, interval = ?,
		    timeout_seconds = ?, notification_channels = ?, group_path = ?, keywords = ?, updated_at = datetime('now')
		WHERE id = ?
	`, req.WatcherID, req.Name, enabledInt, string(argumentsJSON), req.Interval, timeoutSeconds, string(notificationChannelsJSON), req.GroupPath, string(keywordsJSON), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteProbeConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	_, err := s.db.DB().ExecContext(ctx, `DELETE FROM probe_configs WHERE id = ?`, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRenameGroup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req struct {
		OldName string `json:"old_name"`
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.OldName == "" {
		http.Error(w, "old_name is required", http.StatusBadRequest)
		return
	}

	// Update all probe configs with the old group name
	// Empty new_name means remove the group (set to NULL)
	var result sql.Result
	var err error
	if req.NewName == "" {
		result, err = s.db.DB().ExecContext(ctx,
			`UPDATE probe_configs SET group_path = NULL WHERE group_path = ?`,
			req.OldName)
	} else {
		result, err = s.db.DB().ExecContext(ctx,
			`UPDATE probe_configs SET group_path = ? WHERE group_path = ?`,
			req.NewName, req.OldName)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	affected, _ := result.RowsAffected()
	slog.Info("group renamed", "old_name", req.OldName, "new_name", req.NewName, "probes_updated", affected)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int64{"probes_updated": affected})
}

func (s *Server) handleRenameKeyword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req struct {
		OldName string `json:"old_name"`
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.OldName == "" {
		http.Error(w, "old_name is required", http.StatusBadRequest)
		return
	}

	// Find all probe configs that have this keyword
	rows, err := s.db.DB().QueryContext(ctx,
		`SELECT id, keywords FROM probe_configs WHERE keywords LIKE ?`,
		`%"`+req.OldName+`"%`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	// Collect all updates first, then close rows before executing updates
	type probeUpdate struct {
		id          int
		newKeywords []string
	}
	var updates []probeUpdate

	for rows.Next() {
		var id int
		var keywordsJSON sql.NullString
		if err := rows.Scan(&id, &keywordsJSON); err != nil {
			continue
		}

		if !keywordsJSON.Valid {
			continue
		}

		var keywords []string
		if err := json.Unmarshal([]byte(keywordsJSON.String), &keywords); err != nil {
			continue
		}

		// Replace the keyword
		changed := false
		newKeywords := make([]string, 0, len(keywords))
		for _, k := range keywords {
			if k == req.OldName {
				if req.NewName != "" {
					newKeywords = append(newKeywords, req.NewName)
				}
				changed = true
			} else {
				newKeywords = append(newKeywords, k)
			}
		}

		if changed {
			updates = append(updates, probeUpdate{id: id, newKeywords: newKeywords})
		}
	}
	rows.Close()

	// Now execute the updates
	var affected int64
	for _, u := range updates {
		var newKeywordsJSON any
		if len(u.newKeywords) > 0 {
			jsonBytes, _ := json.Marshal(u.newKeywords)
			newKeywordsJSON = string(jsonBytes)
		}

		_, err := s.db.DB().ExecContext(ctx,
			`UPDATE probe_configs SET keywords = ? WHERE id = ?`,
			newKeywordsJSON, u.id)
		if err == nil {
			affected++
		}
	}

	// If keyword was deleted (not renamed), also remove from keyword_colors
	if req.NewName == "" {
		_, _ = s.db.DB().ExecContext(ctx, `DELETE FROM keyword_colors WHERE keyword = ?`, req.OldName)
	}

	slog.Info("keyword renamed", "old_name", req.OldName, "new_name", req.NewName, "probes_updated", affected)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int64{"probes_updated": affected})
}

func (s *Server) handleGetKeywordColors(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get existing color assignments
	rows, err := s.db.DB().QueryContext(ctx, `SELECT keyword, color_index FROM keyword_colors`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	colors := make(map[string]int)
	usedIndices := make(map[int]bool)
	for rows.Next() {
		var keyword string
		var colorIndex int
		if err := rows.Scan(&keyword, &colorIndex); err != nil {
			continue
		}
		colors[keyword] = colorIndex
		usedIndices[colorIndex] = true
	}
	rows.Close()

	// Get all keywords from probe_configs
	configRows, err := s.db.DB().QueryContext(ctx, `SELECT keywords FROM probe_configs WHERE keywords IS NOT NULL`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	allKeywords := make(map[string]bool)
	for configRows.Next() {
		var keywordsJSON string
		if err := configRows.Scan(&keywordsJSON); err != nil {
			continue
		}
		var keywords []string
		if err := json.Unmarshal([]byte(keywordsJSON), &keywords); err != nil {
			continue
		}
		for _, kw := range keywords {
			allKeywords[kw] = true
		}
	}
	configRows.Close()

	// Auto-assign colors to keywords without one
	const numColors = 20 // Must match frontend COLOR_PALETTE length
	for kw := range allKeywords {
		if _, exists := colors[kw]; !exists {
			// Find next unused color index
			nextIndex := 0
			for i := 0; i < numColors; i++ {
				if !usedIndices[i] {
					nextIndex = i
					break
				}
				nextIndex = i + 1
			}
			nextIndex = nextIndex % numColors

			// Save to database
			_, err := s.db.DB().ExecContext(ctx, `
				INSERT INTO keyword_colors (keyword, color_index) VALUES (?, ?)
				ON CONFLICT(keyword) DO NOTHING
			`, kw, nextIndex)
			if err == nil {
				colors[kw] = nextIndex
				usedIndices[nextIndex] = true
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(colors)
}

func (s *Server) handleSetKeywordColor(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req struct {
		Keyword    string `json:"keyword"`
		ColorIndex int    `json:"color_index"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.Keyword == "" {
		http.Error(w, "keyword is required", http.StatusBadRequest)
		return
	}

	_, err := s.db.DB().ExecContext(ctx, `
		INSERT INTO keyword_colors (keyword, color_index) VALUES (?, ?)
		ON CONFLICT(keyword) DO UPDATE SET color_index = ?
	`, req.Keyword, req.ColorIndex, req.ColorIndex)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// triggerProbe asks the watcher of an enabled probe to run it now, and reports
// whether the watcher accepted. If it didn't, the probe becomes due, so the
// watcher runs it at its next poll. The error is sql.ErrNoRows if the probe is
// disabled, doesn't exist, or doesn't have a watcher.
func (s *Server) triggerProbe(ctx context.Context, id int) (bool, error) {
	var callbackURL, token string
	err := s.db.DB().QueryRowContext(ctx, `
		SELECT COALESCE(w.callback_url, ''), COALESCE(w.token, '')
		FROM probe_configs pc
		JOIN watchers w ON w.id = pc.watcher_id
		WHERE pc.id = ? AND pc.enabled = 1
	`, id).Scan(&callbackURL, &token)
	if err != nil {
		return false, err
	}

	if callbackURL != "" {
		err := postTrigger(ctx, fmt.Sprintf("%s/trigger/%d", callbackURL, id), token)
		if err == nil {
			return true, nil
		}
		slog.Warn("failed to trigger watcher directly, falling back to poll", "error", err)
	}

	return false, s.makeProbeDue(ctx, id, true)
}

// makeProbeDue makes the probe due now, unless its enabled state differs from the
// enabled argument.
func (s *Server) makeProbeDue(ctx context.Context, id int, enabled bool) error {
	// A probe that is due now isn't overdue, so its status is that of the last
	// result. An acknowledgement of any other status ends.
	_, err := s.db.DB().ExecContext(ctx, `
		UPDATE probe_configs AS pc SET next_run_at = datetime('now'),
			acknowledged_status = CASE WHEN acknowledged_status = `+lastStatusQuery+` THEN acknowledged_status END
		WHERE pc.id = ? AND pc.enabled = ?
	`, id, enabled)
	return err
}

// watcherClient sends requests to watchers. A user waits for the answer, so it
// gives up quickly if a watcher doesn't respond.
var watcherClient = &http.Client{Timeout: 5 * time.Second}

// postTrigger sends a trigger request to a watcher, which expects its own token.
func postTrigger(ctx context.Context, triggerURL, token string) error {
	req, err := http.NewRequestWithContext(ctx, "POST", triggerURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := watcherClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("watcher returned status %d", resp.StatusCode)
	}
	return nil
}

func (s *Server) handleRunProbeConfig(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))

	triggered, err := s.triggerProbe(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "probe config not found or disabled", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	status := "scheduled"
	if triggered {
		status = "triggered"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}

func (s *Server) handleSetProbeEnabled(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	enabledInt := 0
	if req.Enabled {
		enabledInt = 1
		// A paused probe keeps its old next_run_at, so it could be overdue as soon as
		// it is enabled. Make it due first, because a client can fetch the status
		// between the two updates.
		if err := s.makeProbeDue(ctx, id, false); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// Update enabled state
	_, err := s.db.DB().ExecContext(ctx, `
		UPDATE probe_configs SET enabled = ?, updated_at = datetime('now') WHERE id = ?
	`, enabledInt, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// If enabling (resuming), trigger immediate run
	if req.Enabled {
		if _, err := s.triggerProbe(ctx, id); err != nil {
			slog.Warn("failed to run resumed probe", "probe_config_id", id, "error", err)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"enabled": req.Enabled})
}

func (s *Server) handleQueryResults(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	configID := r.URL.Query().Get("config_id")
	status := r.URL.Query().Get("status")
	since := r.URL.Query().Get("since")
	limit := r.URL.Query().Get("limit")
	offset := r.URL.Query().Get("offset")

	query := `
		SELECT pr.id, pr.probe_config_id, pc.name as config_name, pr.status, pr.summary,
		       pr.message, pr.metrics, pr.data, pr.duration_ms, pr.scheduled_at,
		       pr.executed_at, pr.recorded_at
		FROM probe_results pr
		JOIN probe_configs pc ON pc.id = pr.probe_config_id
		WHERE 1=1
	`
	args := []any{}

	if configID != "" {
		query += " AND pr.probe_config_id = ?"
		args = append(args, configID)
	}
	if status != "" {
		// The parameter can list several statuses, separated by commas.
		query += " AND pr.status IN (SELECT value FROM json_each(?))"
		statusArray, _ := json.Marshal(strings.Split(status, ","))
		args = append(args, string(statusArray))
	}
	if since != "" {
		query += " AND pr.executed_at > ?"
		args = append(args, since)
	}

	query += " ORDER BY pr.executed_at DESC, pr.id DESC"

	if limit != "" {
		query += " LIMIT ?"
		args = append(args, limit)
	} else {
		query += " LIMIT 100"
	}

	if offset != "" {
		query += " OFFSET ?"
		args = append(args, offset)
	}

	rows, err := s.db.DB().QueryContext(ctx, query, args...)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	results := []map[string]any{}
	for rows.Next() {
		var id, probeConfigID, durationMs int
		var configName, statusVal string
		var summary, message *string
		var metrics, data db.JSONMap
		var scheduledAt, executedAt, recordedAt db.NullTime

		if err := rows.Scan(&id, &probeConfigID, &configName, &statusVal, &summary,
			&message, &metrics, &data, &durationMs, &scheduledAt, &executedAt, &recordedAt); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		result := map[string]any{
			"id":              id,
			"probe_config_id": probeConfigID,
			"config_name":     configName,
			"status":          statusVal,
			"metrics":         metrics,
			"data":            data,
			"duration_ms":     durationMs,
		}
		if summary != nil {
			result["summary"] = *summary
		}
		if message != nil {
			result["message"] = *message
		} else {
			result["message"] = ""
		}
		if scheduledAt.Valid {
			result["scheduled_at"] = scheduledAt.Time
		}
		if executedAt.Valid {
			result["executed_at"] = executedAt.Time
		}
		if recordedAt.Valid {
			result["recorded_at"] = recordedAt.Time
		}

		results = append(results, result)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(results)
}

func (s *Server) handleGetResults(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	configID := r.PathValue("config_id")

	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, probe_config_id, status, summary, message, metrics, data,
		       duration_ms, scheduled_at, executed_at, recorded_at
		FROM probe_results
		WHERE probe_config_id = ?
		ORDER BY executed_at DESC, id DESC
		LIMIT 100
	`, configID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	results := []map[string]any{}
	for rows.Next() {
		var id, probeConfigID, durationMs int
		var statusVal string
		var summary, message *string
		var metrics, data db.JSONMap
		var scheduledAt, executedAt, recordedAt db.NullTime

		if err := rows.Scan(&id, &probeConfigID, &statusVal, &summary, &message, &metrics, &data,
			&durationMs, &scheduledAt, &executedAt, &recordedAt); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		result := map[string]any{
			"id":              id,
			"probe_config_id": probeConfigID,
			"status":          statusVal,
			"metrics":         metrics,
			"data":            data,
			"duration_ms":     durationMs,
		}
		if summary != nil {
			result["summary"] = *summary
		}
		if message != nil {
			result["message"] = *message
		} else {
			result["message"] = ""
		}
		if scheduledAt.Valid {
			result["scheduled_at"] = scheduledAt.Time
		}
		if executedAt.Valid {
			result["executed_at"] = executedAt.Time
		}
		if recordedAt.Valid {
			result["recorded_at"] = recordedAt.Time
		}

		results = append(results, result)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(results)
}

func (s *Server) handleListNotificationChannels(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, name, type, config, enabled FROM notification_channels ORDER BY name
	`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	channels := []map[string]any{}
	for rows.Next() {
		var id int
		var name, channelType string
		var config db.JSONMap
		var enabled int

		if err := rows.Scan(&id, &name, &channelType, &config, &enabled); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		channels = append(channels, map[string]any{
			"id":      id,
			"name":    name,
			"type":    channelType,
			"config":  config,
			"enabled": enabled != 0,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(channels)
}

func (s *Server) handleCreateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	// Finish the change and the reload even if the client disconnects.
	ctx := context.WithoutCancel(r.Context())

	var req struct {
		Name    string         `json:"name"`
		Type    string         `json:"type"`
		Config  map[string]any `json:"config"`
		Enabled bool           `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	enabledInt := 0
	if req.Enabled {
		enabledInt = 1
	}

	configJSON, _ := json.Marshal(req.Config)

	result, err := s.db.DB().ExecContext(ctx, `
		INSERT INTO notification_channels (name, type, config, enabled)
		VALUES (?, ?, ?, ?)
	`, req.Name, req.Type, string(configJSON), enabledInt)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.loadNotificationChannels(ctx)

	id, _ := result.LastInsertId()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"id": id})
}

func (s *Server) handleUpdateNotificationChannel(w http.ResponseWriter, r *http.Request) {
	// Finish the change and the reload even if the client disconnects.
	ctx := context.WithoutCancel(r.Context())
	id, _ := strconv.Atoi(r.PathValue("id"))

	var req struct {
		Name    string         `json:"name"`
		Type    string         `json:"type"`
		Config  map[string]any `json:"config"`
		Enabled bool           `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	enabledInt := 0
	if req.Enabled {
		enabledInt = 1
	}

	configJSON, _ := json.Marshal(req.Config)

	_, err := s.db.DB().ExecContext(ctx, `
		UPDATE notification_channels
		SET name = ?, type = ?, config = ?, enabled = ?
		WHERE id = ?
	`, req.Name, req.Type, string(configJSON), enabledInt, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.loadNotificationChannels(ctx)

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteNotificationChannel(w http.ResponseWriter, r *http.Request) {
	// Finish the change and the reload even if the client disconnects.
	ctx := context.WithoutCancel(r.Context())
	id, _ := strconv.Atoi(r.PathValue("id"))

	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, id)
	if err == nil {
		// SQLite can give the id to a new channel, which would then get the
		// messages of these probes.
		_, err = tx.ExecContext(ctx, `
			UPDATE probe_configs SET notification_channels = (
				SELECT json_group_array(value) FROM json_each(probe_configs.notification_channels) WHERE value != ?
			)
			WHERE EXISTS (SELECT 1 FROM json_each(probe_configs.notification_channels) WHERE value = ?)
		`, id, id)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.loadNotificationChannels(ctx)

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTestNotificationChannel(w http.ResponseWriter, r *http.Request) {
	// This would send a test notification
	// For now, return not implemented
	http.Error(w, "not implemented", http.StatusNotImplemented)
}

func (s *Server) handleListWatcherEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	query := " WHERE 1=1"
	args := []any{}

	// Filter by watcher_id
	if watcherID := r.URL.Query().Get("watcher_id"); watcherID != "" {
		query += " AND we.watcher_id = ?"
		args = append(args, watcherID)
	}

	// Filter by event type
	if eventType := r.URL.Query().Get("type"); eventType != "" {
		query += " AND we.event_type = ?"
		args = append(args, eventType)
	}

	// Filter by severity
	if severity := r.URL.Query().Get("severity"); severity != "" {
		query += " AND we.severity = ?"
		args = append(args, severity)
	}

	// Filter by timestamp (since)
	if since := r.URL.Query().Get("since"); since != "" {
		query += " AND we.timestamp > datetime(?)"
		args = append(args, since)
	}

	// Filter unacknowledged only
	if r.URL.Query().Get("unacknowledged") == "true" {
		query += " AND we.acknowledged = 0"
	}

	query += " ORDER BY we.timestamp DESC, we.id DESC"

	// Limit
	limit := r.URL.Query().Get("limit")
	if limit == "" {
		limit = "100"
	}
	query += " LIMIT ?"
	args = append(args, limit)

	s.writeWatcherEvents(ctx, w, query, args...)
}

func (s *Server) handleGetWatcherEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	watcherID, _ := strconv.Atoi(r.PathValue("id"))

	// Open events come first, so that the limit doesn't hide them behind newer history.
	s.writeWatcherEvents(ctx, w, `
		WHERE we.watcher_id = ?
		ORDER BY we.acknowledged, we.timestamp DESC, we.id DESC
		LIMIT 100
	`, watcherID)
}

func (s *Server) handleAcknowledgeWatcherEvent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := strconv.Atoi(r.PathValue("id"))

	now := time.Now().UTC().Format(db.SQLiteTimeFormat)

	result, err := s.db.DB().ExecContext(ctx, `
		UPDATE watcher_events SET acknowledged = 1, acknowledged_at = ? WHERE id = ?
	`, now, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "event not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"acknowledged": true})
}

// handleAcknowledgeWatcherEvents acknowledges a watcher's open events up to the
// given ID, so that an event that the user hasn't seen yet stays open.
func (s *Server) handleAcknowledgeWatcherEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	watcherID, _ := strconv.Atoi(r.PathValue("id"))

	var req struct {
		UpToID int `json:"up_to_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.UpToID <= 0 {
		http.Error(w, "up_to_id must be a positive event ID", http.StatusBadRequest)
		return
	}

	now := time.Now().UTC().Format(db.SQLiteTimeFormat)

	result, err := s.db.DB().ExecContext(ctx, `
		UPDATE watcher_events SET acknowledged = 1, acknowledged_at = ?
		WHERE watcher_id = ? AND id <= ? AND acknowledged = 0
	`, now, watcherID, req.UpToID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	acknowledged, _ := result.RowsAffected()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int64{"acknowledged": acknowledged})
}
