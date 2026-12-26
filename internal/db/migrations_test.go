package db

import (
	"context"
	"path/filepath"
	"testing"
)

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
