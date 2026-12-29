package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"text/template"

	"github.com/spf13/cobra"
)

const launchAgentLabel = "com.jandubois.monitor"
const legacyLaunchAgentLabel = "io.github.jandubois.monitor"

const defaultAPIPort = 8081

var errNotInstalled = errors.New("service is not installed")

var launchAgentPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>{{.Label}}</string>
    <key>ProgramArguments</key>
    <array>
        <string>{{html .Executable}}</string>
        <string>watcher</string>
        <string>--name</string>
        <string>{{html .Name}}</string>
        <string>--push-url</string>
        <string>{{html .PushURL}}</string>
        <string>--callback-url</string>
        <string>{{html .CallbackURL}}</string>
        <string>--api-port</string>
        <string>{{.APIPort}}</string>{{range .Probes}}
        <string>--probe</string>
        <string>{{html .}}</string>{{end}}
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>{{html .LogPath}}</string>
    <key>StandardErrorPath</key>
    <string>{{html .LogPath}}</string>
</dict>
</plist>
`

type plistData struct {
	Label       string
	Executable  string
	Name        string
	PushURL     string
	CallbackURL string
	APIPort     int
	LogPath     string
	Probes      []string
}

// installConfig holds the user-specified settings for a LaunchAgent installation.
type installConfig struct {
	Name        string
	PushURL     string
	CallbackURL string
	APIPort     int
	Probes      []string
}

var installCmd = &cobra.Command{
	Use:   "install",
	Short: "Install monitor watcher as a launchd service (macOS)",
	Long: `Install the monitor watcher as a macOS LaunchAgent that starts on login
and runs continuously in the background.

The service will be installed to ~/Library/LaunchAgents and will restart
automatically after a crash or an upgrade.

When called without flags on an existing installation, reinstalls using
the current settings.`,
	RunE: runInstall,
}

var uninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Uninstall monitor watcher service (macOS)",
	Long:  `Stop and remove the monitor watcher LaunchAgent.`,
	RunE:  runUninstall,
}

func init() {
	rootCmd.AddCommand(installCmd)
	rootCmd.AddCommand(uninstallCmd)

	installCmd.Flags().String("name", "", "Unique watcher name (defaults to hostname)")
	installCmd.Flags().String("push-url", "http://localhost:8080", "URL of the web service")
	installCmd.Flags().Int("api-port", defaultAPIPort, "Port for watcher API")
	installCmd.Flags().String("callback-url", "", "Callback URL override (default: http://<hostname>:<api-port>)")
	installCmd.Flags().StringSlice("probe", nil, "Additional probe executable path (can be repeated)")
}

func runInstall(cmd *cobra.Command, args []string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("install command is only supported on macOS")
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get home directory: %w", err)
	}

	cfg, err := chooseInstallConfig(cmd, homeDir)
	if err != nil {
		return err
	}
	return installService(homeDir, cfg)
}

// chooseInstallConfig returns the settings given by the command's flags, with
// defaults for the rest. Without any flags, it returns the settings of the
// installed service, if there is one.
func chooseInstallConfig(cmd *cobra.Command, homeDir string) (*installConfig, error) {
	if cmd.Flags().NFlag() == 0 {
		// Installing replaces the plist. If we can't read it, return the error,
		// because the defaults would overwrite the user's settings.
		cfg, err := readInstalledConfig(homeDir)
		if !errors.Is(err, errNotInstalled) {
			return cfg, err
		}
	}

	name, _ := cmd.Flags().GetString("name")
	pushURL, _ := cmd.Flags().GetString("push-url")
	apiPort, _ := cmd.Flags().GetInt("api-port")
	callbackURL, _ := cmd.Flags().GetString("callback-url")
	probes, _ := cmd.Flags().GetStringSlice("probe")

	// Default name to short hostname (without domain)
	if name == "" {
		name = getShortHostname()
	}

	// Construct callback URL from full hostname and port if not explicitly set
	if callbackURL == "" {
		callbackURL = fmt.Sprintf("http://%s:%d", getFullHostname(), apiPort)
	}

	return &installConfig{
		Name:        name,
		PushURL:     pushURL,
		CallbackURL: callbackURL,
		APIPort:     apiPort,
		Probes:      probes,
	}, nil
}

// launchAgentLogPath returns the file that receives the LaunchAgent's output.
func launchAgentLogPath(homeDir string) string {
	return filepath.Join(homeDir, "Library", "Logs", "monitor", "monitor.log")
}

// newPlistData returns the contents of the LaunchAgent plist for cfg.
func newPlistData(homeDir string, cfg *installConfig) (plistData, error) {
	// Don't resolve symlinks. Homebrew's bin/monitor links to a file in the
	// directory of one version, and an upgrade deletes that directory.
	executable, err := os.Executable()
	if err != nil {
		return plistData{}, fmt.Errorf("failed to get executable path: %w", err)
	}

	return plistData{
		Label:       launchAgentLabel,
		Executable:  executable,
		Name:        cfg.Name,
		PushURL:     cfg.PushURL,
		CallbackURL: cfg.CallbackURL,
		APIPort:     cfg.APIPort,
		LogPath:     launchAgentLogPath(homeDir),
		Probes:      cfg.Probes,
	}, nil
}

func installService(homeDir string, cfg *installConfig) error {
	data, err := newPlistData(homeDir, cfg)
	if err != nil {
		return err
	}

	launchAgentsDir := filepath.Join(homeDir, "Library", "LaunchAgents")
	plistPath := filepath.Join(launchAgentsDir, launchAgentLabel+".plist")

	if err := os.MkdirAll(launchAgentsDir, 0755); err != nil {
		return fmt.Errorf("failed to create LaunchAgents directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(data.LogPath), 0755); err != nil {
		return fmt.Errorf("failed to create log directory: %w", err)
	}

	// Remove legacy and current plists before reinstalling
	removeLaunchAgent(homeDir, legacyLaunchAgentLabel)
	removeLaunchAgent(homeDir, launchAgentLabel)

	if err := writePlist(plistPath, data); err != nil {
		return err
	}

	if err := exec.Command("launchctl", "load", plistPath).Run(); err != nil {
		return fmt.Errorf("failed to load service: %w", err)
	}

	fmt.Printf("Installed and started %s\n", launchAgentLabel)
	fmt.Printf("Logs: %s\n", data.LogPath)
	fmt.Printf("Plist: %s\n", plistPath)
	return nil
}

// writePlist writes the LaunchAgent plist for data to path.
func writePlist(path string, data plistData) error {
	tmpl, err := template.New("plist").Parse(launchAgentPlist)
	if err != nil {
		return fmt.Errorf("failed to parse plist template: %w", err)
	}

	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("failed to create plist file: %w", err)
	}
	defer f.Close()

	if err := tmpl.Execute(f, data); err != nil {
		return fmt.Errorf("failed to write plist: %w", err)
	}
	return nil
}

// readInstalledConfig extracts settings from an existing LaunchAgent plist.
func readInstalledConfig(homeDir string) (*installConfig, error) {
	agentsDir := filepath.Join(homeDir, "Library", "LaunchAgents")

	// Try current label first, then legacy
	var plistPath string
	for _, label := range []string{launchAgentLabel, legacyLaunchAgentLabel} {
		p := filepath.Join(agentsDir, label+".plist")
		_, err := os.Stat(p)
		if err == nil {
			plistPath = p
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("failed to check for plist: %w", err)
		}
	}
	if plistPath == "" {
		return nil, errNotInstalled
	}

	out, err := exec.Command("plutil", "-convert", "json", "-o", "-", plistPath).Output()
	if err != nil {
		return nil, fmt.Errorf("failed to read plist %s: %w", plistPath, err)
	}

	var contents struct {
		ProgramArguments []string `json:"ProgramArguments"`
	}
	if err := json.Unmarshal(out, &contents); err != nil {
		return nil, fmt.Errorf("failed to parse plist %s: %w", plistPath, err)
	}

	// monitor v0.2 and earlier wrote plists without --api-port.
	cfg := &installConfig{APIPort: defaultAPIPort}

	// Parse flag pairs from ProgramArguments (skip executable and "watcher")
	progArgs := contents.ProgramArguments
	for i := 2; i < len(progArgs)-1; i += 2 {
		switch progArgs[i] {
		case "--name":
			cfg.Name = progArgs[i+1]
		case "--push-url":
			cfg.PushURL = progArgs[i+1]
		case "--callback-url":
			cfg.CallbackURL = progArgs[i+1]
		case "--api-port":
			cfg.APIPort, err = strconv.Atoi(progArgs[i+1])
			if err != nil {
				return nil, fmt.Errorf("invalid api-port in plist: %w", err)
			}
		case "--probe":
			cfg.Probes = append(cfg.Probes, progArgs[i+1])
		}
	}
	if cfg.PushURL == "" {
		return nil, fmt.Errorf("no --push-url in plist %s", plistPath)
	}

	return cfg, nil
}

func runUninstall(cmd *cobra.Command, args []string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("uninstall command is only supported on macOS")
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get home directory: %w", err)
	}

	removedLegacy := removeLaunchAgent(homeDir, legacyLaunchAgentLabel)
	removedCurrent := removeLaunchAgent(homeDir, launchAgentLabel)

	if !removedLegacy && !removedCurrent {
		return errNotInstalled
	}
	return nil
}

// removeLaunchAgent unloads and deletes a launch agent plist. Returns true if the plist existed.
func removeLaunchAgent(homeDir, label string) bool {
	plistPath := filepath.Join(homeDir, "Library", "LaunchAgents", label+".plist")
	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		return false
	}
	_ = exec.Command("launchctl", "unload", plistPath).Run()
	if err := os.Remove(plistPath); err != nil {
		fmt.Fprintf(os.Stderr, "warning: failed to remove %s: %v\n", plistPath, err)
		return false
	}
	fmt.Printf("Uninstalled %s\n", label)
	return true
}

// getFullHostname returns the FQDN by doing a reverse DNS lookup on our IP.
func getFullHostname() string {
	// Find our non-loopback IPv4 address
	ifaces, err := net.Interfaces()
	if err != nil {
		return fallbackHostname()
	}

	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok || ipnet.IP.IsLoopback() || ipnet.IP.To4() == nil {
				continue
			}
			// Do reverse DNS lookup
			names, err := net.LookupAddr(ipnet.IP.String())
			if err == nil && len(names) > 0 {
				// Remove trailing dot from DNS response
				return strings.TrimSuffix(names[0], ".")
			}
		}
	}

	return fallbackHostname()
}

func fallbackHostname() string {
	hostname, err := os.Hostname()
	if err != nil {
		return "localhost"
	}
	if strings.Contains(hostname, ".") {
		return hostname
	}
	return hostname + ".local"
}
