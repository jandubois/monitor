# Monitor

Personal infrastructure monitoring system with self-describing probes and multi-watcher support.

## Quick Start

```bash
# Start all services
docker compose up -d

# View logs
docker compose logs -f watcher

# Access web UI
open http://localhost:8080
```

Default auth token: `changeme` (set `AUTH_TOKEN` env var to change). Set `LIMITED_TOKEN` to add a second token for apps that shouldn't have full access; see [Authentication](docs/architecture.md#authentication).

## Architecture

A central **web service** stores configuration and results in SQLite. One or more **watchers** run on different machines, executing probes and pushing results via HTTP.

```
┌──────────────┐     HTTP      ┌──────────────┐
│   Watcher    │──────────────▶│  Web Service │◀── Browser (SPA)
│  (nas, mac)  │  push results │              │
│              │◀──────────────│    SQLite    │
│   Probes:    │  fetch config │              │
│  disk-space  │               └──────────────┘
│  command     │
└──────────────┘
```

Watchers have no direct database access. See [docs/architecture.md](docs/architecture.md) for full architecture details.

## Probes

Probes are self-describing executables. The watcher discovers them on startup via `--describe`:

```bash
$ ./probes/disk-space/disk-space --describe
{
  "name": "disk-space",
  "version": "1.0.0",
  "description": "Check available disk space on a path",
  "arguments": {
    "required": { "path": {"type": "string", "description": "Path to check"} },
    "optional": { "min_free_gb": {"type": "number", "default": 10} }
  }
}
```

When executed, probes return JSON with status, message, and optional metrics:

```bash
$ ./probes/disk-space/disk-space --path / --min-free-gb 10
{
  "status": "ok",
  "message": "217.5 GB free on / (89.4%)",
  "metrics": {"free_bytes": 217538662400, "free_percent": 89.4}
}
```

**Available probes:** disk-space, command, github, github-attention, rd-releases, debug. See [docs/probe-reference.md](docs/probe-reference.md) for details.

**Adding a probe:** Create an executable in `probes/<name>/` that implements `--describe` and returns JSON results. Restart the watcher to discover it. See [docs/probes.md](docs/probes.md) for the SDK.

## Running a Remote Watcher

**On macOS (recommended):** Use the install command to set up a LaunchAgent:

```bash
./monitor install \
  --push-url https://monitor.example.com
```

This auto-constructs the callback URL from the system hostname and API port. Use `--callback-url` to override if needed.

When you upgrade `monitor`, for example with `brew upgrade`, the watcher exits, and launchd starts the new version. macOS may ask again whether `monitor` can access your local network. Until you click Allow, the watcher can't reach a server on that network.

**Manual execution:**

```bash
./monitor watcher \
  --name macbook \
  --push-url https://monitor.example.com \
  --callback-url http://macbook.local:8081 \
  --probes-dir ./probes
```

The `--callback-url` enables direct probe triggering. Without it, triggered runs use polling (slower).

If you start a watcher by hand, start it again after an upgrade, because it exits too.

## Menu Bar App

`app/` is a macOS app that shows the number of alarms and waiting items in the menu bar. Click it to see the list of probes, where you can acknowledge alarms. Click a probe to see its details, acknowledge its incidents, run it, or pause and resume it. Press Esc to go back to the list. The app needs macOS 26. Homebrew installs it on Macs with Apple silicon:

```bash
brew install --cask jandubois/tap/monitor-app
```

The app isn't notarized by Apple, so macOS blocks it when you first open it. After that, open System Settings > Privacy & Security and click Open Anyway. `brew upgrade` keeps this approval.

To build the app yourself, you need Xcode:

```bash
make install-app    # Installs ~/Applications/Monitor.app
```

If several Macs share this folder, quit the app on all of them before you install an update. If you also installed the app with Homebrew, keep only one of the two copies, because macOS treats both as the same app.

The app keeps its token in the keychain. After an update, macOS asks for the keychain password, because it treats the new build as a different app; choose Always Allow.

Enter the server's URL and its [limited token](docs/architecture.md#authentication) in the app's settings. There you can also record a keyboard shortcut that opens the list of probes from any app, and closes it again.

The app sends a macOS notification when an alarm starts, gets worse or ends, and for each new incident. Click the notification to see the probe's details. macOS asks whether to allow notifications after the app first connects to the server.

## API

All endpoints require `Authorization: Bearer <token>` header.

| Endpoint | Description |
|----------|-------------|
| `GET /api/status` | System health overview |
| `GET /api/watchers` | List registered watchers |
| `GET /api/probe-configs` | List probe configurations |
| `POST /api/probe-configs` | Create probe configuration |
| `GET /api/results?config_id=N` | Query probe results |
| `POST /api/push/alert` | External alert webhook |

See [docs/architecture.md](docs/architecture.md) for complete API reference.

## Development

```bash
# Run locally (requires Go 1.26+)
go run . migrate --database /tmp/monitor.db
AUTH_TOKEN=changeme go run . web --database /tmp/monitor.db
go run . watcher --name dev --push-url http://localhost:8080

# Build probes
cd probes/disk-space && go build -o disk-space .

# Run tests
go test ./...                           # Go tests
make test-app                           # Menu bar app tests (macOS only)
cd web/frontend && npm run test:run     # Frontend tests
npm run test:e2e                        # E2E tests (requires running server)

# Build the menu bar app as "build/Monitor (dev).app", with settings of its own
make app
```

## Project Structure

```
cmd/                 CLI commands (web, watcher, install)
internal/
  web/               Web service (handlers, push API, server)
  watcher/           Watcher (scheduler, executor, HTTP client)
  db/                Database connection and migrations
  notify/            Notification dispatcher
  probe/             Probe types and result structures
  probes/            Built-in probes (disk-space, command, etc.)
probes/              External probe executables
web/frontend/        React SPA (TypeScript, Tailwind)
app/                 macOS menu bar app (Swift)
e2e/                 Playwright end-to-end tests
docs/                Architecture and SDK documentation
```
