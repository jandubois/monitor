package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jandubois/monitor/internal/config"
	"github.com/jandubois/monitor/internal/db"
	"github.com/jandubois/monitor/internal/web"
	"github.com/spf13/cobra"
)

var webCmd = &cobra.Command{
	Use:   "web",
	Short: "Run the web backend server",
	Long: `The web server provides a REST API for the React SPA, serves
the frontend static files, and accepts push requests from watchers.`,
	RunE: runWeb,
}

func init() {
	rootCmd.AddCommand(webCmd)

	webCmd.Flags().String("name", "", "Server name for display (defaults to hostname)")
	webCmd.Flags().Int("port", 8080, "Port to listen on")
	webCmd.Flags().String("auth-token", "", "Authentication token (or AUTH_TOKEN env)")
	webCmd.Flags().String("limited-token", "", "Optional second token, which can only read probes, results, and watchers, acknowledge alarms, undo an acknowledgement, and run, pause, or resume existing probes (or LIMITED_TOKEN env)")
	webCmd.Flags().Duration("connection-threshold", 2*time.Minute, "Duration before marking a watcher as disconnected (0 to disable)")
}

func runWeb(cmd *cobra.Command, args []string) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Handle shutdown signals
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		slog.Info("shutdown signal received")
		cancel()
	}()

	databasePath := getDatabasePath(cmd)
	name, _ := cmd.Flags().GetString("name")
	port, _ := cmd.Flags().GetInt("port")
	authToken, _ := cmd.Flags().GetString("auth-token")
	limitedToken, _ := cmd.Flags().GetString("limited-token")
	connectionThreshold, _ := cmd.Flags().GetDuration("connection-threshold")

	if name == "" {
		name = getShortHostname()
	}

	if authToken == "" {
		authToken = os.Getenv("AUTH_TOKEN")
	}
	if authToken == "" {
		return fmt.Errorf("auth token required (--auth-token or AUTH_TOKEN)")
	}
	if limitedToken == "" {
		limitedToken = os.Getenv("LIMITED_TOKEN")
	}

	// Connect to database
	database, err := db.Connect(ctx, databasePath)
	if err != nil {
		return fmt.Errorf("database connection failed: %w", err)
	}
	defer database.Close()

	cfg := &config.WebConfig{
		Name:                name,
		Port:                port,
		AuthToken:           authToken,
		LimitedToken:        limitedToken,
		ConnectionThreshold: connectionThreshold,
	}

	server, err := web.NewServer(database, cfg)
	if err != nil {
		return fmt.Errorf("web server initialization failed: %w", err)
	}

	if err := database.CheckSchema(ctx); err != nil {
		return err
	}

	slog.Info("starting web server", "name", name, "port", port)
	return server.Run(ctx)
}
