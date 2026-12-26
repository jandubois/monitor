package web

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jandubois/monitor/internal/db"
	"github.com/jandubois/monitor/internal/notify"
	"github.com/jandubois/monitor/internal/probe"
)

// RegisterRequest is sent by watchers on startup.
type RegisterRequest struct {
	Name        string              `json:"name"`
	Version     string              `json:"version"`
	Token       string              `json:"token"`
	CallbackURL string              `json:"callback_url,omitempty"`
	ProbeTypes  []RegisterProbeType `json:"probe_types"`
}

// RegisterProbeType describes a probe type available on a watcher.
type RegisterProbeType struct {
	Name            string         `json:"name"`
	Version         string         `json:"version"`
	Description     string         `json:"description"`
	Arguments       map[string]any `json:"arguments"`
	Output          map[string]any `json:"output,omitempty"`
	DefaultName     string         `json:"default_name,omitempty"`
	DefaultInterval string         `json:"default_interval,omitempty"`
	ExecutablePath  string         `json:"executable_path"`
	Subcommand      string         `json:"subcommand,omitempty"`
}

// HeartbeatRequest is sent periodically by watchers.
type HeartbeatRequest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ResultRequest is sent by watchers when a probe completes.
type ResultRequest struct {
	Watcher       string         `json:"watcher"`
	ProbeConfigID int            `json:"probe_config_id"`
	Status        string         `json:"status"`
	Summary       string         `json:"summary,omitempty"`
	Message       string         `json:"message"`
	Metrics       map[string]any `json:"metrics"`
	Data          map[string]any `json:"data"`
	DurationMs    int            `json:"duration_ms"`
	NextRun       string         `json:"next_run,omitempty"`
	ScheduledAt   time.Time      `json:"scheduled_at"`
	ExecutedAt    time.Time      `json:"executed_at"`

	Incidents []probe.Incident `json:"incidents,omitempty"`
}

// AlertRequest is sent by external systems.
type AlertRequest struct {
	Source  string         `json:"source"`
	Status  string         `json:"status"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

// ProbeConfigResponse is returned to watchers fetching their configs.
type ProbeConfigResponse struct {
	ID             int            `json:"id"`
	ProbeTypeName  string         `json:"probe_type_name"`
	ProbeVersion   string         `json:"probe_version"`
	ExecutablePath string         `json:"executable_path"`
	Subcommand     string         `json:"subcommand,omitempty"`
	Name           string         `json:"name"`
	Arguments      map[string]any `json:"arguments"`
	Interval       string         `json:"interval"`
	TimeoutSeconds int            `json:"timeout_seconds"`
	NextRunAt      *time.Time     `json:"next_run_at"`
}

func (s *Server) handlePushRegister(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return
	}
	if req.Token == "" {
		http.Error(w, "token is required", http.StatusBadRequest)
		return
	}

	// Verify callback URL points to this watcher
	if req.CallbackURL != "" {
		if err := s.verifyCallbackURL(ctx, req.CallbackURL, req.Token); err != nil {
			slog.Warn("callback URL verification failed", "name", req.Name, "callback_url", req.CallbackURL, "error", err)
			http.Error(w, fmt.Sprintf("callback URL verification failed: %v", err), http.StatusBadRequest)
			return
		}
	}

	now := time.Now().UTC().Format(db.SQLiteTimeFormat)

	// Check for existing watcher
	var watcherID int
	var existingToken *string
	var existingVersion *string
	var approved int
	isNewWatcher := false
	err := s.db.DB().QueryRowContext(ctx,
		`SELECT id, token, version, approved FROM watchers WHERE name = ?`, req.Name,
	).Scan(&watcherID, &existingToken, &existingVersion, &approved)

	if err != nil {
		// Insert new watcher (unapproved, not paused - approval is a separate concept from pausing)
		result, err := s.db.DB().ExecContext(ctx, `
			INSERT INTO watchers (name, version, token, callback_url, last_seen_at, registered_at, paused, approved)
			VALUES (?, ?, ?, ?, ?, ?, 0, 0)
		`, req.Name, req.Version, req.Token, req.CallbackURL, now, now)
		if err != nil {
			slog.Error("failed to register watcher", "name", req.Name, "error", err)
			http.Error(w, "failed to register watcher", http.StatusInternalServerError)
			return
		}
		id, _ := result.LastInsertId()
		watcherID = int(id)
		approved = 0
		isNewWatcher = true
		slog.Info("new watcher registered (pending approval)", "name", req.Name)
	} else {
		// Existing watcher - check if token changed
		tokenChanged := existingToken != nil && *existingToken != req.Token

		if tokenChanged {
			// Token changed - update token and require re-approval (keep paused state unchanged)
			_, err = s.db.DB().ExecContext(ctx, `
				UPDATE watchers SET version = ?, token = ?, callback_url = ?, last_seen_at = ?, approved = 0
				WHERE id = ?
			`, req.Version, req.Token, req.CallbackURL, now, watcherID)
			approved = 0
			slog.Info("watcher reconnected with new token (pending approval)", "name", req.Name)
			_ = s.insertWatcherEvent(ctx, watcherID, EventTokenChanged, SeverityWarning,
				"Watcher reconnected with new token (requires re-approval)",
				map[string]any{"version": req.Version})
		} else {
			// Same token - preserve approved status
			_, err = s.db.DB().ExecContext(ctx, `
				UPDATE watchers SET version = ?, token = ?, callback_url = ?, last_seen_at = ?
				WHERE id = ?
			`, req.Version, req.Token, req.CallbackURL, now, watcherID)
		}
		if err != nil {
			slog.Error("failed to update watcher", "name", req.Name, "error", err)
			http.Error(w, "failed to update watcher", http.StatusInternalServerError)
			return
		}

		// Check for watcher version change
		if existingVersion != nil && *existingVersion != req.Version {
			_ = s.insertWatcherEvent(ctx, watcherID, EventWatcherVersionChanged, SeverityInfo,
				fmt.Sprintf("Watcher version changed from %s to %s", *existingVersion, req.Version),
				map[string]any{
					"old_version": *existingVersion,
					"new_version": req.Version,
				})
		}

		// Check if this watcher was previously disconnected (connection_lost without connection_restored)
		if s.hasRecentConnectionLostEvent(ctx, watcherID) {
			_ = s.insertWatcherEvent(ctx, watcherID, EventConnectionRestored, SeverityInfo,
				"Watcher reconnected",
				map[string]any{"version": req.Version})
		}
	}

	// Generate "registered" event for new watchers
	if isNewWatcher {
		_ = s.insertWatcherEvent(ctx, watcherID, EventRegistered, SeverityInfo,
			fmt.Sprintf("Watcher '%s' registered", req.Name),
			map[string]any{
				"version":     req.Version,
				"probe_count": len(req.ProbeTypes),
			})
	}

	// Register probe types
	for _, pt := range req.ProbeTypes {
		if pt.Version == "" {
			pt.Version = "0.0.0"
		}

		// Check for existing probe version on this watcher for version change events
		var existingProbeVersion *string
		_ = s.db.DB().QueryRowContext(ctx, `
			SELECT pt.version FROM watcher_probe_types wpt
			JOIN probe_types pt ON pt.id = wpt.probe_type_id
			WHERE wpt.watcher_id = ? AND pt.name = ?
		`, watcherID, pt.Name).Scan(&existingProbeVersion)

		argumentsJSON, _ := json.Marshal(pt.Arguments)
		var outputJSON []byte
		if pt.Output != nil {
			outputJSON, _ = json.Marshal(pt.Output)
		}

		// Upsert probe type - check if it exists first
		var probeTypeID int
		err := s.db.DB().QueryRowContext(ctx, `
			SELECT id FROM probe_types WHERE name = ? AND version = ?
		`, pt.Name, pt.Version).Scan(&probeTypeID)
		if err != nil {
			// Insert new probe type
			result, err := s.db.DB().ExecContext(ctx, `
				INSERT INTO probe_types (name, version, description, arguments, output, default_name, default_interval, registered_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			`, pt.Name, pt.Version, pt.Description, string(argumentsJSON), string(outputJSON), pt.DefaultName, pt.DefaultInterval, now)
			if err != nil {
				slog.Error("failed to register probe type", "name", pt.Name, "error", err)
				continue
			}
			id, _ := result.LastInsertId()
			probeTypeID = int(id)
		} else {
			// Update existing probe type
			_, err = s.db.DB().ExecContext(ctx, `
				UPDATE probe_types SET description = ?, arguments = ?, output = ?, default_name = ?, default_interval = ?, updated_at = ?
				WHERE id = ?
			`, pt.Description, string(argumentsJSON), string(outputJSON), pt.DefaultName, pt.DefaultInterval, now, probeTypeID)
			if err != nil {
				slog.Error("failed to update probe type", "name", pt.Name, "error", err)
				continue
			}
		}

		// Link probe type to watcher with executable path and subcommand
		// Use INSERT OR REPLACE for SQLite
		_, err = s.db.DB().ExecContext(ctx, `
			INSERT INTO watcher_probe_types (watcher_id, probe_type_id, executable_path, subcommand)
			VALUES (?, ?, ?, ?)
			ON CONFLICT (watcher_id, probe_type_id) DO UPDATE SET
				executable_path = excluded.executable_path,
				subcommand = excluded.subcommand
		`, watcherID, probeTypeID, pt.ExecutablePath, pt.Subcommand)
		if err != nil {
			slog.Error("failed to link probe type to watcher", "watcher", req.Name, "probe", pt.Name, "error", err)
		}

		// Remove old versions of this probe from the watcher.
		// When a watcher upgrades a probe, we only want the new version registered.
		_, _ = s.db.DB().ExecContext(ctx, `
			DELETE FROM watcher_probe_types
			WHERE watcher_id = ?
			  AND probe_type_id IN (
			      SELECT id FROM probe_types WHERE name = ? AND id != ?
			  )
		`, watcherID, pt.Name, probeTypeID)

		// Migrate configs using old versions of this probe to the new version.
		_, _ = s.db.DB().ExecContext(ctx, `
			UPDATE probe_configs SET probe_type_id = ?
			WHERE watcher_id = ?
			  AND probe_type_id IN (
			      SELECT id FROM probe_types WHERE name = ? AND id != ?
			  )
		`, probeTypeID, watcherID, pt.Name, probeTypeID)

		// Delete orphaned probe_types (no watchers and no configs reference them).
		_, _ = s.db.DB().ExecContext(ctx, `
			DELETE FROM probe_types
			WHERE name = ? AND id != ?
			  AND NOT EXISTS (SELECT 1 FROM watcher_probe_types WHERE probe_type_id = probe_types.id)
			  AND NOT EXISTS (SELECT 1 FROM probe_configs WHERE probe_type_id = probe_types.id)
		`, pt.Name, probeTypeID)

		// Generate probe version change events
		if existingProbeVersion != nil && *existingProbeVersion != pt.Version {
			if compareVersions(pt.Version, *existingProbeVersion) > 0 {
				_ = s.insertWatcherEvent(ctx, watcherID, EventProbeVersionUpgrade, SeverityInfo,
					fmt.Sprintf("Probe %s upgraded from %s to %s", pt.Name, *existingProbeVersion, pt.Version),
					map[string]any{
						"probe_name":  pt.Name,
						"old_version": *existingProbeVersion,
						"new_version": pt.Version,
					})
			} else {
				_ = s.insertWatcherEvent(ctx, watcherID, EventProbeVersionDowngrade, SeverityWarning,
					fmt.Sprintf("Probe %s downgraded from %s to %s", pt.Name, *existingProbeVersion, pt.Version),
					map[string]any{
						"probe_name":  pt.Name,
						"old_version": *existingProbeVersion,
						"new_version": pt.Version,
					})
			}
		}
	}

	slog.Info("watcher registered", "name", req.Name, "version", req.Version, "probe_types", len(req.ProbeTypes), "approved", approved != 0)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"watcher_id":        watcherID,
		"registered_probes": len(req.ProbeTypes),
		"approved":          approved != 0,
	})
}

func (s *Server) handlePushHeartbeat(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get watcher info from context (set by requireWatcherAuth middleware)
	watcherID, ok := WatcherIDFromContext(ctx)
	if !ok {
		http.Error(w, "watcher not authenticated", http.StatusUnauthorized)
		return
	}

	var req HeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Check if this watcher was previously disconnected before updating last_seen_at
	wasDisconnected := s.hasRecentConnectionLostEvent(ctx, watcherID)

	now := time.Now().UTC().Format(db.SQLiteTimeFormat)

	_, err := s.db.DB().ExecContext(ctx, `
		UPDATE watchers SET last_seen_at = ?, version = ? WHERE id = ?
	`, now, req.Version, watcherID)
	if err != nil {
		http.Error(w, "failed to update heartbeat", http.StatusInternalServerError)
		return
	}

	// Generate connection_restored event if watcher was previously disconnected
	if wasDisconnected {
		_ = s.insertWatcherEvent(ctx, watcherID, EventConnectionRestored, SeverityInfo,
			"Watcher reconnected",
			map[string]any{"version": req.Version})
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) handlePushResult(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get watcher info from context (set by requireWatcherAuth middleware)
	watcherID, ok := WatcherIDFromContext(ctx)
	if !ok {
		http.Error(w, "watcher not authenticated", http.StatusUnauthorized)
		return
	}

	var req ResultRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Parse next_run if provided by probe, otherwise calculate from interval
	var nextRunAt *time.Time
	if req.NextRun != "" {
		t, err := time.Parse(time.RFC3339, req.NextRun)
		if err == nil {
			nextRunAt = &t
		}
	} else {
		// Calculate next_run from interval
		var intervalStr string
		err := s.db.DB().QueryRowContext(ctx, `SELECT interval FROM probe_configs WHERE id = ?`, req.ProbeConfigID).Scan(&intervalStr)
		if err == nil {
			if interval, err := parseInterval(intervalStr); err == nil && interval > 0 {
				t := req.ExecutedAt.Add(interval)
				nextRunAt = &t
			}
		}
	}

	// Insert result
	metricsJSON, _ := json.Marshal(req.Metrics)
	dataJSON, _ := json.Marshal(req.Data)
	var nextRunAtStr *string
	if nextRunAt != nil {
		s := nextRunAt.UTC().Format(db.SQLiteTimeFormat)
		nextRunAtStr = &s
	}

	err := s.recordResult(ctx, req.ProbeConfigID, req.Status, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO probe_results (probe_config_id, watcher_id, status, summary, message, metrics, data, duration_ms, next_run_at, scheduled_at, executed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, req.ProbeConfigID, watcherID, req.Status, req.Summary, req.Message, string(metricsJSON), string(dataJSON), req.DurationMs, nextRunAtStr, req.ScheduledAt.UTC().Format(db.SQLiteTimeFormat), req.ExecutedAt.UTC().Format(db.SQLiteTimeFormat))
		if err != nil {
			return err
		}
		if err := insertIncidents(ctx, tx, req.ProbeConfigID, req.Incidents); err != nil {
			return err
		}

		// Update next_run_at on probe_config
		if nextRunAtStr != nil {
			_, err := tx.ExecContext(ctx, `
				UPDATE probe_configs SET next_run_at = ? WHERE id = ?
			`, nextRunAtStr, req.ProbeConfigID)
			if err != nil {
				return fmt.Errorf("update next_run_at: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("failed to insert result", "probe_config_id", req.ProbeConfigID, "error", err)
		http.Error(w, "failed to record result", http.StatusInternalServerError)
		return
	}

	// Check for status change and send notifications
	s.checkStatusChangeAndNotify(ctx, req.ProbeConfigID, probe.Status(req.Status), req.Message)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// recordResult runs insert, which stores a new probe result, in a transaction
// that also clears the probe's acknowledgement if the status has changed.
func (s *Server) recordResult(ctx context.Context, configID int, status string, insert func(tx *sql.Tx) error) error {
	tx, err := s.db.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// The acknowledged status can differ from the last result's status, because
	// the user can acknowledge an overdue probe whose last result is ok. If the
	// new result then has the acknowledged status, it is still a new alarm, so
	// the acknowledgement ends.
	// The query reads the last result, so it has to run before the insert.
	_, err = tx.ExecContext(ctx, `
		UPDATE probe_configs AS pc SET acknowledged_status = NULL
		WHERE pc.id = ? AND (pc.acknowledged_status IS NOT ? OR `+lastStatusQuery+` IS NOT ?)
	`, configID, status, status)
	if err != nil {
		return fmt.Errorf("clear acknowledgement: %w", err)
	}

	if err := insert(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) checkStatusChangeAndNotify(ctx context.Context, configID int, newStatus probe.Status, message string) {
	// Get probe config details, watcher paused status, and previous status
	var probeName string
	var notificationChannels db.JSONIntArray
	var prevStatus *string
	var watcherPaused int

	err := s.db.DB().QueryRowContext(ctx, `
		SELECT pc.name, pc.notification_channels,
		       (SELECT status FROM probe_results WHERE probe_config_id = pc.id ORDER BY executed_at DESC, id DESC LIMIT 1 OFFSET 1),
		       COALESCE(w.paused, 0)
		FROM probe_configs pc
		LEFT JOIN watchers w ON w.id = pc.watcher_id
		WHERE pc.id = ?
	`, configID).Scan(&probeName, &notificationChannels, &prevStatus, &watcherPaused)
	if err != nil {
		slog.Error("failed to get probe config for notification", "config_id", configID, "error", err)
		return
	}

	// Skip notifications if watcher is paused
	if watcherPaused != 0 {
		return
	}

	if len(notificationChannels) == 0 {
		return
	}

	change := &notify.StatusChange{
		ProbeName: probeName,
		NewStatus: newStatus,
		Message:   message,
	}
	if prevStatus != nil {
		change.OldStatus = probe.Status(*prevStatus)
	}
	if !change.ShouldNotify() {
		return
	}

	s.dispatcher.NotifyStatusChange(ctx, notificationChannels, change)
}

func (s *Server) handlePushAlert(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req AlertRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if req.Source == "" {
		http.Error(w, "source is required", http.StatusBadRequest)
		return
	}

	now := time.Now().UTC().Format(db.SQLiteTimeFormat)

	// Find or create a probe config for this external source
	var configID int
	var notificationChannels db.JSONIntArray

	err := s.db.DB().QueryRowContext(ctx, `
		SELECT id, notification_channels FROM probe_configs WHERE name = ? AND watcher_id IS NULL
	`, req.Source).Scan(&configID, &notificationChannels)
	if err != nil {
		// Create probe type and config for external alerts
		var probeTypeID int
		err = s.db.DB().QueryRowContext(ctx, `
			SELECT id FROM probe_types WHERE name = ? AND version = ?
		`, "external-alert", "1.0.0").Scan(&probeTypeID)
		if err != nil {
			// Insert the probe type
			result, err := s.db.DB().ExecContext(ctx, `
				INSERT INTO probe_types (name, version, description, arguments, registered_at)
				VALUES (?, ?, ?, ?, ?)
			`, "external-alert", "1.0.0", "External alert source", "{}", now)
			if err != nil {
				http.Error(w, "failed to create probe type", http.StatusInternalServerError)
				return
			}
			id, _ := result.LastInsertId()
			probeTypeID = int(id)
		}

		result, err := s.db.DB().ExecContext(ctx, `
			INSERT INTO probe_configs (probe_type_id, name, enabled, arguments, interval, timeout_seconds)
			VALUES (?, ?, 1, '{}', '0', 0)
		`, probeTypeID, req.Source)
		if err != nil {
			http.Error(w, "failed to create probe config", http.StatusInternalServerError)
			return
		}
		id, _ := result.LastInsertId()
		configID = int(id)
	}

	// Insert result (no watcher_id for external alerts)
	dataJSON, _ := json.Marshal(req.Data)
	err = s.recordResult(ctx, configID, req.Status, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO probe_results (probe_config_id, status, summary, message, data, duration_ms, scheduled_at, executed_at)
			VALUES (?, ?, NULL, ?, ?, 0, ?, ?)
		`, configID, req.Status, req.Message, string(dataJSON), now, now)
		return err
	})
	if err != nil {
		http.Error(w, "failed to record alert", http.StatusInternalServerError)
		return
	}

	// Notify on critical alerts
	if probe.Status(req.Status) == probe.StatusCritical && len(notificationChannels) > 0 {
		change := &notify.StatusChange{
			ProbeName: req.Source,
			NewStatus: probe.Status(req.Status),
			Message:   req.Message,
		}
		s.dispatcher.NotifyStatusChange(ctx, notificationChannels, change)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"config_id": configID,
		"status":    "recorded",
	})
}

func (s *Server) handlePushGetConfigs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get watcher info from context (set by requireWatcherAuth middleware)
	watcherID, ok := WatcherIDFromContext(ctx)
	if !ok {
		http.Error(w, "watcher not authenticated", http.StatusUnauthorized)
		return
	}

	// Verify the requested watcher matches the authenticated watcher
	watcherName := r.PathValue("watcher")
	authWatcherName, _ := WatcherNameFromContext(ctx)
	if watcherName != authWatcherName {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	// Get configs assigned to this watcher with probe type info.
	// Match by probe NAME (not exact probe_type_id) so configs continue working
	// when a watcher upgrades to a newer probe version.
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT pc.id, pt.name, wpt_pt.version, wpt.executable_path, wpt.subcommand, pc.name, pc.arguments,
		       pc.interval, pc.timeout_seconds, pc.next_run_at
		FROM probe_configs pc
		JOIN probe_types pt ON pt.id = pc.probe_type_id
		JOIN watcher_probe_types wpt ON wpt.watcher_id = ?
		JOIN probe_types wpt_pt ON wpt_pt.id = wpt.probe_type_id AND wpt_pt.name = pt.name
		WHERE pc.watcher_id = ? AND pc.enabled = 1
	`, watcherID, watcherID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var configs []ProbeConfigResponse
	for rows.Next() {
		var cfg ProbeConfigResponse
		var subcommand *string
		var arguments db.JSONMap
		var nextRunAt db.NullTime
		if err := rows.Scan(
			&cfg.ID, &cfg.ProbeTypeName, &cfg.ProbeVersion, &cfg.ExecutablePath, &subcommand,
			&cfg.Name, &arguments, &cfg.Interval, &cfg.TimeoutSeconds, &nextRunAt,
		); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		cfg.Arguments = arguments
		if subcommand != nil {
			cfg.Subcommand = *subcommand
		}
		if nextRunAt.Valid {
			cfg.NextRunAt = &nextRunAt.Time
		}
		configs = append(configs, cfg)
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(configs)
}

// parseInterval parses interval strings like "5m", "1h", "1d".
func parseInterval(s string) (time.Duration, error) {
	if len(s) < 2 {
		return 0, nil
	}

	var value int
	var unit byte
	_, err := fmt.Sscanf(s, "%d%c", &value, &unit)
	if err != nil {
		return time.ParseDuration(s)
	}

	switch unit {
	case 'm':
		return time.Duration(value) * time.Minute, nil
	case 'h':
		return time.Duration(value) * time.Hour, nil
	case 'd':
		return time.Duration(value) * 24 * time.Hour, nil
	default:
		return time.ParseDuration(s)
	}
}

// verifyCallbackURL checks that the callback URL points to a watcher with the expected token.
func (s *Server) verifyCallbackURL(ctx context.Context, callbackURL, expectedToken string) error {
	healthURL := callbackURL + "/health"
	req, err := http.NewRequestWithContext(ctx, "GET", healthURL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("reach callback URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("callback URL returned status %d", resp.StatusCode)
	}

	var health struct {
		Status    string `json:"status"`
		Name      string `json:"name"`
		TokenHash string `json:"token_hash"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		return fmt.Errorf("parse health response: %w", err)
	}

	expectedHash := sha256.Sum256([]byte(expectedToken))
	expectedHashStr := hex.EncodeToString(expectedHash[:])
	if health.TokenHash != expectedHashStr {
		return fmt.Errorf("token mismatch: callback URL belongs to a different watcher")
	}

	return nil
}

// compareVersions compares two semantic version strings.
// Returns >0 if a > b, <0 if a < b, 0 if equal.
func compareVersions(a, b string) int {
	parseVersion := func(v string) (major, minor, patch int) {
		fmt.Sscanf(v, "%d.%d.%d", &major, &minor, &patch)
		return
	}

	aMajor, aMinor, aPatch := parseVersion(a)
	bMajor, bMinor, bPatch := parseVersion(b)

	if aMajor != bMajor {
		return aMajor - bMajor
	}
	if aMinor != bMinor {
		return aMinor - bMinor
	}
	return aPatch - bPatch
}
