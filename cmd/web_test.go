package cmd

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestWebRefusesPendingMigration(t *testing.T) {
	t.Setenv("LIMITED_TOKEN", "")
	// If the server starts anyway, the invalid port makes it fail with another error.
	args := []string{"--database", filepath.Join(t.TempDir(), "monitor.db"), "--auth-token=admin", "--limited-token=", "--port=-1"}
	if err := webCmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	err := runWeb(webCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "run `monitor migrate` first") {
		t.Errorf("got error %v, want the server to ask for the migration", err)
	}
}

func TestWebRefusesAdminTokenAsLimitedToken(t *testing.T) {
	// If the server starts anyway, the invalid port makes it fail with another error.
	args := []string{"--database", filepath.Join(t.TempDir(), "monitor.db"), "--auth-token=same", "--port=-1"}
	for _, tt := range []struct {
		name, env string
		args      []string
	}{
		{"environment", "same", args},
		{"flag", "", append(args, "--limited-token=same")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("LIMITED_TOKEN", tt.env)
			if err := webCmd.ParseFlags(tt.args); err != nil {
				t.Fatal(err)
			}
			err := runWeb(webCmd, nil)
			if err == nil || !strings.Contains(err.Error(), "limited token must differ") {
				t.Errorf("got error %v, want the server to refuse the token", err)
			}
		})
	}
}
