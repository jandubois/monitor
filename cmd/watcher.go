package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jandubois/monitor/internal/config"
	"github.com/jandubois/monitor/internal/watcher"
	"github.com/spf13/cobra"
)

var watcherCmd = &cobra.Command{
	Use:   "watcher",
	Short: "Run the background scheduler service",
	Long: `The watcher service schedules and executes probes, pushing results
to the central web service via HTTP.

The watcher name defaults to the hostname. Use --name to override.`,
	RunE: runWatcher,
}

func init() {
	rootCmd.AddCommand(watcherCmd)

	watcherCmd.Flags().String("name", "", "Unique watcher name (defaults to hostname)")
	watcherCmd.Flags().String("push-url", "http://localhost:8080", "URL of the web service")
	watcherCmd.Flags().String("callback-url", "", "URL where web service can reach this watcher (for triggers)")
	watcherCmd.Flags().String("probes-dir", "./probes", "Directory containing probe executables")
	watcherCmd.Flags().StringSlice("probe", nil, "Additional probe executable path (can be repeated)")
	watcherCmd.Flags().Int("max-concurrent", 10, "Maximum concurrent probe executions")
	watcherCmd.Flags().Int("api-port", defaultAPIPort, "Port for local watcher API (health check, reload)")
	// Tests shorten the interval. Users don't need to change it.
	watcherCmd.Flags().Duration("upgrade-check-interval", 10*time.Second, "Time between checks for a new version of the program")
	_ = watcherCmd.Flags().MarkHidden("upgrade-check-interval")
}

var errProgramReplaced = errors.New("program was replaced")

func runWatcher(cmd *cobra.Command, args []string) error {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	// Handle shutdown signals
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		slog.Info("shutdown signal received")
		cancel(nil)
	}()

	// Exit after an upgrade. This check has its own goroutine, because requests to
	// the web service can hang.
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("get executable path: %w", err)
	}
	started, err := os.Stat(executable)
	if err != nil {
		return fmt.Errorf("check executable: %w", err)
	}
	checkInterval, _ := cmd.Flags().GetDuration("upgrade-check-interval")
	go func() {
		for range time.Tick(checkInterval) {
			if programReplaced(executable, started) {
				slog.Info("program was replaced; exiting (launchd starts the new version; if you started the watcher by hand, start it again)", "path", executable)
				cancel(errProgramReplaced)
				return
			}
		}
	}()

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("get home directory: %w", err)
	}
	rotate := func() {
		if err := rotateLog(launchAgentLogPath(homeDir), os.Stderr, maxLogSize); err != nil {
			slog.Error("failed to rotate log", "error", err)
		}
	}
	// Finish the first check before the watcher logs its startup, because lines
	// written during a rotation can get lost.
	rotate()
	go func() {
		for range time.Tick(time.Hour) {
			rotate()
		}
	}()

	name, _ := cmd.Flags().GetString("name")
	pushURL, _ := cmd.Flags().GetString("push-url")
	callbackURL, _ := cmd.Flags().GetString("callback-url")
	probesDir, _ := cmd.Flags().GetString("probes-dir")
	extraProbes, _ := cmd.Flags().GetStringSlice("probe")
	maxConcurrent, _ := cmd.Flags().GetInt("max-concurrent")
	apiPort, _ := cmd.Flags().GetInt("api-port")

	// Default name to hostname (without domain)
	if name == "" {
		name = getShortHostname()
	}

	// Load or create watcher token
	authToken, err := watcher.LoadOrCreateToken(name)
	if err != nil {
		return fmt.Errorf("load or create token: %w", err)
	}
	slog.Debug("loaded watcher token", "name", name)

	// Load configuration
	cfg := &config.WatcherConfig{
		Name:          name,
		ProbesDir:     probesDir,
		ExtraProbes:   extraProbes,
		MaxConcurrent: maxConcurrent,
		APIPort:       apiPort,
		PushURL:       pushURL,
		CallbackURL:   callbackURL,
		AuthToken:     authToken,
	}

	// Create and run watcher
	w, err := watcher.New(cfg)
	if err != nil {
		return fmt.Errorf("watcher initialization failed: %w", err)
	}

	slog.Info("starting watcher",
		"name", name,
		"push_url", pushURL,
		"probes_dir", probesDir,
		"max_concurrent", maxConcurrent,
	)
	err = w.Run(ctx)
	if errors.Is(context.Cause(ctx), errProgramReplaced) {
		// Run returns an error if the exit interrupted the registration, but the exit
		// is intended.
		return nil
	}
	return err
}

// programReplaced reports whether the file at path is no longer the one described
// by started. It returns false while the file is missing, as it is during an
// upgrade.
func programReplaced(path string, started os.FileInfo) bool {
	current, err := os.Stat(path)
	if err != nil || os.SameFile(started, current) {
		return false
	}
	// A different inode alone isn't proof, because not every file system keeps the
	// inode of an unchanged file.
	return current.Size() != started.Size() || !current.ModTime().Equal(started.ModTime())
}

func getShortHostname() string {
	hostname, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	// Strip domain suffix
	if idx := strings.Index(hostname, "."); idx != -1 {
		hostname = hostname[:idx]
	}
	return hostname
}
