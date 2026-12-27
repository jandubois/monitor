package db

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckSchema(t *testing.T) {
	const pending = "run `monitor migrate` first"
	for _, tt := range []struct {
		name    string
		migrate bool
		change  string
		want    string // Part of the error, or empty if the schema is fine
	}{
		{"empty database", false, "", pending},
		{"current", true, "", ""},
		{"latest migration pending", true, `DELETE FROM schema_migrations WHERE version = (SELECT MAX(version) FROM schema_migrations)`, pending},
		{"dirty", true, `UPDATE schema_migrations SET dirty = 1 WHERE version = (SELECT MAX(version) FROM schema_migrations)`, "`monitor migrate`: database is in dirty state"},
		{"newer than the program", true, `INSERT INTO schema_migrations (version) VALUES (999)`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "monitor.db")
			if tt.migrate {
				if err := RunMigrations(dbPath); err != nil {
					t.Fatal(err)
				}
			}
			database, err := Connect(context.Background(), dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			if _, err := database.DB().Exec(tt.change); err != nil {
				t.Fatal(err)
			}

			err = database.CheckSchema(context.Background())
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("got error %v, want %q", err, tt.want)
			}
		})
	}
}

func TestMigrationsRollBackAndReapply(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "monitor.db")

	if err := RunMigrations(dbPath); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	if err := RollbackMigrations(dbPath); err != nil {
		t.Fatalf("roll back: %v", err)
	}
	if err := RunMigrations(dbPath); err != nil {
		t.Fatalf("migrate up after rollback: %v", err)
	}

	database, err := Connect(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer database.Close()

	for _, query := range []string{
		`SELECT probe_config_id, key, summary, url, first_seen_at, acknowledged_at FROM incidents`,
		`SELECT acknowledged_status FROM probe_configs`,
	} {
		if _, err := database.DB().Exec(query); err != nil {
			t.Errorf("%s: %v", query, err)
		}
	}
}

func TestMigrationAcknowledgesHistory(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "monitor.db")
	if err := RunMigrations(dbPath); err != nil {
		t.Fatal(err)
	}
	database, err := Connect(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	migrations, _, err := readMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB().Exec(`
		INSERT INTO watchers (id, name) VALUES (1, 'w');
		INSERT INTO watcher_events (watcher_id, event_type, severity, summary) VALUES
			(1, 'registered', 'info', 's'), (1, 'connection_lost', 'error', 's'), (1, 'token_changed', 'warning', 's');
	` + migrations[9].up); err != nil {
		t.Fatal(err)
	}

	var open string
	if err := database.DB().QueryRow(`SELECT GROUP_CONCAT(severity) FROM watcher_events WHERE acknowledged = 0`).Scan(&open); err != nil {
		t.Fatal(err)
	}
	if open != "warning" {
		t.Errorf("open events: got %s, want only the warning", open)
	}
}
