package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installedPlistPath returns the path of the plist under homeDir, and creates its directory.
func installedPlistPath(t *testing.T, homeDir string) string {
	t.Helper()

	dir := filepath.Join(homeDir, "Library", "LaunchAgents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, launchAgentLabel+".plist")
}

func TestPlistHasNoToken(t *testing.T) {
	path := installedPlistPath(t, t.TempDir())
	if err := writePlist(path, plistData{Name: "mac"}); err != nil {
		t.Fatal(err)
	}
	plist, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist), "<string>mac</string>") {
		t.Errorf("plist doesn't contain the watcher name:\n%s", plist)
	}
	for _, key := range []string{"EnvironmentVariables", "AUTH_TOKEN"} {
		if strings.Contains(string(plist), key) {
			t.Errorf("plist contains %s", key)
		}
	}
}

func TestInstallWithoutFlagsUsesDefaultsWhenNotInstalled(t *testing.T) {
	cfg, err := chooseInstallConfig(installCmd, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PushURL != "http://localhost:8080" || cfg.APIPort != 8081 {
		t.Errorf("got %+v, want the default push URL and port", cfg)
	}
}

func TestInstallWithoutFlagsRefusesUnreadablePlist(t *testing.T) {
	homeDir := t.TempDir()
	if err := os.WriteFile(installedPlistPath(t, homeDir), []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := chooseInstallConfig(installCmd, homeDir)
	if err == nil || !strings.Contains(err.Error(), "failed to read plist") {
		t.Errorf("got config %+v and error %v, want an error about the plist", cfg, err)
	}
}
