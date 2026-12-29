package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReadInstalledConfig(t *testing.T) {
	want := &installConfig{
		Name:        "mac",
		PushURL:     "http://nas:8080",
		CallbackURL: "http://mac.local:9000/?a=1&b=<2>",
		APIPort:     9000,
		Probes:      []string{"/probes/one", "/probes/two"},
	}

	for _, tt := range []struct{ name, environment string }{
		{"without a token", ""},
		{"with a token", "<key>EnvironmentVariables</key><dict><key>AUTH_TOKEN</key><string>secret</string></dict>"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			homeDir := t.TempDir()
			path := installedPlistPath(t, homeDir)
			if err := writePlist(path, plistData{
				Name:        want.Name,
				PushURL:     want.PushURL,
				CallbackURL: want.CallbackURL,
				APIPort:     want.APIPort,
				Probes:      want.Probes,
			}); err != nil {
				t.Fatal(err)
			}
			plist, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			edited := strings.Replace(string(plist), "<key>RunAtLoad</key>", tt.environment+"<key>RunAtLoad</key>", 1)
			if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
				t.Fatal(err)
			}

			got, err := readInstalledConfig(homeDir)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

// TestNewPlistDataKeepsSymlink runs itself through a symlink, because
// newPlistData returns the path of the running program.
func TestNewPlistDataKeepsSymlink(t *testing.T) {
	if want := os.Getenv("WANT_EXECUTABLE"); want != "" {
		data, err := newPlistData("", &installConfig{})
		if err != nil {
			t.Fatal(err)
		}
		if data.Executable != want {
			t.Errorf("got %s, want %s", data.Executable, want)
		}
		return
	}

	target, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "monitor")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WANT_EXECUTABLE", link)

	for _, path := range []string{link, "./monitor"} {
		cmd := exec.Command(path, "-test.run=^"+t.Name()+"$")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("started as %s: %v\n%s", path, err, out)
		}
	}
}

func TestReadInstalledConfigWithoutAPIPort(t *testing.T) {
	homeDir := t.TempDir()
	plist := `<plist version="1.0"><dict><key>ProgramArguments</key><array>
		<string>monitor</string><string>watcher</string><string>--push-url</string><string>http://nas:8080</string>
	</array></dict></plist>`
	if err := os.WriteFile(installedPlistPath(t, homeDir), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := readInstalledConfig(homeDir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIPort != 8081 {
		t.Errorf("got API port %d, want the default 8081", cfg.APIPort)
	}
}

func TestReadInstalledConfigWithoutPushURL(t *testing.T) {
	homeDir := t.TempDir()
	if err := os.WriteFile(installedPlistPath(t, homeDir), []byte(`<plist version="1.0"><dict/></plist>`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := readInstalledConfig(homeDir)
	if err == nil || !strings.Contains(err.Error(), "no --push-url in plist") {
		t.Errorf("got config %+v and error %v, want an error about the push URL", cfg, err)
	}
}
