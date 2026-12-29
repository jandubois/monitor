# Monitor Architecture

Personal infrastructure monitoring system with self-describing probes and multi-watcher support.

## Overview

```
                          ┌─────────────────────────────────────┐
                          │         Web Service (central)       │
                          │                                     │
┌─────────────────────┐   │  - REST API for SPA                 │   ┌─────────────────────┐
│       SQLite        │◄──│  - Push API for watchers            │──▶│   Browser (SPA)     │
│                     │   │  - Serves React static files        │   │   - Dashboard       │
│  - watchers         │   │  - Auth middleware                  │   │   - Config UI       │
│  - probe_types      │   │  - Notification dispatcher          │   │   - History/Trends  │
│  - probe_configs    │   │                                     │   └─────────────────────┘
│  - probe_results    │   └──────────────┬──────────────────────┘
└─────────────────────┘                  │
                                         │ HTTPS (push results, fetch configs)
                          ┌──────────────┴──────────────┐
                          │                             │
                          ▲                             ▲
                          │                             │
              ┌───────────┴─────┐           ┌──────────┴───────┐
              │  Watcher (NAS)  │           │  Watcher (Mac)   │
              │                 │           │                  │
              │  Probes:        │           │  Probes:         │
              │  - disk-space   │           │  - disk-space    │
              │  - rd-releases  │           │  - git-lint*     │
              │  - github       │           │  - github        │
              └────────┬────────┘           └────────┬─────────┘
                       │                             │
                       ▼                             ▼
               External APIs              Local filesystem, git repos
               (GitHub, etc.)
```

**Design principles:**
- Web service is the central hub; all writes go through its API
- Watchers push results via HTTP (no direct database access)
- Multiple watchers supported, each with its own probes
- Probes can check local resources or external APIs
- Single Go binary with `watcher` and `web` modes

## Components

### Go Binary (`monitor`)

Single binary with two operational modes:

**`monitor watcher --name <name>`** — Background scheduler service
- Registers with web service on startup
- Discovers local probes and registers their types
- Fetches probe configs assigned to this watcher
- Schedules and executes probes as subprocesses
- Pushes results to web service via HTTP
- Sends periodic heartbeat
- Local HTTP API for control:
  - `GET /health` — Liveness check (public)
  - `POST /reload` — Reload configs (requires auth)
  - `POST /trigger/{id}` — Trigger probe run (requires auth)
  - `POST /discover` — Re-discover probes (requires auth)

**`monitor web`** — Central web service
- REST API for SPA (CRUD operations)
- Push API for watchers (results, heartbeats, registration)
- Push API for external alerts (webhooks)
- Notification dispatcher (triggers on status changes)
- Serves embedded React static files

### Database (SQLite)

The system uses SQLite with WAL mode for concurrent reads. `monitor migrate` creates and updates the schema. `monitor web` refuses to start if a migration is pending or didn't finish.

```sql
-- Registered watchers
watchers (
    id INTEGER PRIMARY KEY,
    name TEXT UNIQUE NOT NULL,
    token TEXT,                        -- per-watcher auth token
    approved INTEGER DEFAULT 0,        -- must be approved before active
    last_seen_at TEXT,
    version TEXT,
    callback_url TEXT,
    paused INTEGER DEFAULT 0,
    registered_at TEXT
)

-- Probe types (discovered via --describe)
probe_types (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    version TEXT NOT NULL,
    description TEXT,
    arguments TEXT,                    -- JSON
    registered_at TEXT,
    updated_at TEXT,
    UNIQUE(name, version)
)

-- Probe types available on each watcher
watcher_probe_types (
    watcher_id INTEGER REFERENCES watchers(id),
    probe_type_id INTEGER REFERENCES probe_types(id),
    executable_path TEXT NOT NULL,
    subcommand TEXT,
    PRIMARY KEY (watcher_id, probe_type_id)
)

-- Configured probe instances
probe_configs (
    id INTEGER PRIMARY KEY,
    probe_type_id INTEGER REFERENCES probe_types(id),
    watcher_id INTEGER REFERENCES watchers(id),
    name TEXT NOT NULL,
    enabled INTEGER DEFAULT 1,
    arguments TEXT,                    -- JSON
    interval TEXT NOT NULL,            -- '1m', '5m', '1h', '1d'
    timeout_seconds INTEGER DEFAULT 60,
    next_run_at TEXT,
    group_path TEXT,
    keywords TEXT,                     -- JSON array
    notification_channels TEXT,        -- JSON array of IDs
    created_at TEXT,
    updated_at TEXT,
    acknowledged_status TEXT           -- alarm status that the user acknowledged, or NULL
)

-- Probe results
probe_results (
    id INTEGER PRIMARY KEY,
    probe_config_id INTEGER REFERENCES probe_configs(id),
    watcher_id INTEGER REFERENCES watchers(id),
    status TEXT NOT NULL,              -- 'ok', 'attention', 'warning', 'critical', 'unknown'
    message TEXT,
    metrics TEXT,                      -- JSON
    data TEXT,                         -- JSON
    duration_ms INTEGER,
    next_run_at TEXT,
    scheduled_at TEXT,
    executed_at TEXT,
    recorded_at TEXT
)

-- Incidents reported by probes
incidents (
    id INTEGER PRIMARY KEY,
    probe_config_id INTEGER REFERENCES probe_configs(id),
    key TEXT NOT NULL,
    summary TEXT NOT NULL,
    url TEXT,
    first_seen_at TEXT NOT NULL,
    acknowledged_at TEXT,              -- NULL while the incident is open
    UNIQUE(probe_config_id, key)
)

-- Notification channels
notification_channels (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    type TEXT NOT NULL,                -- 'pushover', 'ntfy'
    config TEXT,                       -- JSON
    enabled INTEGER DEFAULT 1
)
```

The web service deletes probe results that are more than 30 days old, but always keeps each probe's latest result. It does this at startup and then every hour, in small batches so that other requests don't have to wait long. It never deletes incidents or watcher events by age.

### Probes

Self-describing executables run as subprocesses. See [probes.md](probes.md) for the SDK and [probe-reference.md](probe-reference.md) for available probes.

**Self-description:**
```bash
$ disk-space --describe
{
  "name": "disk-space",
  "version": "1.0.0",
  "description": "Check available disk space",
  "arguments": {
    "required": { "path": {"type": "string"} },
    "optional": { "min_free_gb": {"type": "number", "default": 10} }
  }
}
```

**Execution:**

Arguments are passed as command-line flags and environment variables:

```bash
# Command line
disk-space --path /volume1 --min-free-gb 100

# Environment variables (also available)
PROBE_PATH=/volume1 PROBE_MIN_FREE_GB=100 disk-space
```

**Result format:**
```json
{
  "status": "ok",
  "message": "571 GB free on /volume1 (53%)",
  "metrics": {"free_bytes": 571230126080, "free_percent": 53.0},
  "data": {"filesystem": "ext4"},
  "next_run": "2024-01-19T06:00:00Z"
}
```

**Status values:**
- `ok`: Normal operation
- `attention`: Someone is waiting for the user, but nothing is broken
- `warning`: Degraded, but not yet a failure
- `critical`: Immediate action required
- `unknown`: Could not determine status

A result can also list `incidents`, which stay open until the user acknowledges them. See [Incidents](probes.md#incidents).

**Available probes:** disk-space, command, github, github-attention, rd-releases, debug

### Web Frontend

TypeScript/React SPA served by the Go backend.

**Stack:** React 19, TypeScript, React Query, Recharts, Tailwind CSS

**Features:**
- Dashboard with all probe statuses
- Detail view with history and metrics charts
- Configuration UI using self-described arguments
- Notification channel management
- Watcher health monitoring
- A URL for each page: `/` (dashboard), `/probes/<id>` (probe detail), `/failures` (failure log)

## Authentication

The system uses separate tokens for users and watchers:

**User authentication** (`AUTH_TOKEN` environment variable)
- Admin token for web UI and API access
- Accepted by all [User API](#user-api) endpoints
- Passed via `Authorization: Bearer <token>` header

**Limited user token** (`LIMITED_TOKEN` environment variable or `--limited-token`, optional)
- For apps that shouldn't hold the admin token, which can create `command` probes and so run shell commands on the watchers
- Can read probes, results, and watchers, acknowledge alarms, undo an acknowledgement, and run, pause, or resume existing probes
- Gets 403 from all other user endpoints
- Must differ from `AUTH_TOKEN`, or the server refuses to start

**Watcher authentication** (per-watcher tokens)
- Each watcher generates a unique token on first run
- Stored in `~/.config/monitor/<name>.token`
- Token sent during registration and subsequent requests
- New watchers require approval before becoming active
- The meta-watcher doesn't store a token. It derives its own from `AUTH_TOKEN` with HMAC-SHA256, so it needs a new approval after `AUTH_TOKEN` changes. It sends the admin token only to the user API

**Watcher approval flow:**
1. Watcher starts and registers with web service
2. Web service creates watcher record with `approved = 0`
3. Admin approves watcher via UI or API
4. Watcher can now fetch configs and submit results

## API Reference

### User API

All endpoints require `Authorization: Bearer <token>` with the admin token, but where the description below starts with `*`, the limited token works too.

```
GET    /api/health                    # Health check (no auth)
GET    /api/status                    # System overview

GET    /api/watchers                  # * List watchers
GET    /api/watchers/{id}             # * Get watcher
DELETE /api/watchers/{id}             # Delete watcher
PUT    /api/watchers/{id}/paused      # Pause/unpause (also approves)
GET    /api/watchers/{id}/events      # List up to 100 of the watcher's events, open ones first, then the latest
PUT    /api/watchers/{id}/events/acknowledge # Acknowledge the watcher's open events up to an ID

GET    /api/watcher-events            # List events (?watcher_id=, ?type=, ?severity=, ?since=, ?unacknowledged=true, ?limit=)
PUT    /api/watcher-events/{id}/acknowledge # Acknowledge an event

GET    /api/probe-types               # List all probe types
GET    /api/probe-types?watcher={id}  # List types for watcher
POST   /api/probe-types/discover      # Trigger discovery

GET    /api/probe-configs             # * List configs (?group=, ?keywords=, ?watcher=)
POST   /api/probe-configs             # Create config
GET    /api/probe-configs/{id}        # * Get config
PUT    /api/probe-configs/{id}        # Update config
DELETE /api/probe-configs/{id}        # Delete config
POST   /api/probe-configs/{id}/run    # * Trigger run
PUT    /api/probe-configs/{id}/enabled # * Enable/disable (resume/pause)
PUT    /api/probe-configs/{id}/acknowledge # * Acknowledge the current alarm
DELETE /api/probe-configs/{id}/acknowledge # * Undo that acknowledgement
GET    /api/probe-configs/{id}/incidents # * List the probe's latest 100 incidents, open and acknowledged

PUT    /api/incidents/{id}/acknowledge # * Acknowledge an incident

GET    /api/results                   # * Query results (?config_id=, ?status=, ?since=)
GET    /api/results/{config_id}       # * Results for config
GET    /api/results/{config_id}/changes # * The probe's last five statuses and when each began

GET    /api/notification-channels
POST   /api/notification-channels
PUT    /api/notification-channels/{id}
DELETE /api/notification-channels/{id}
POST   /api/notification-channels/{id}/test
```

Only watcher events with severity `warning` are open until the user acknowledges them, and `open_events` in `GET /api/watchers` counts them. To acknowledge all of a watcher's open events, send the highest event ID that you have seen, such as `{"up_to_id": 42}`, so that an event that arrived later stays open.

To acknowledge an alarm, send the probe's `condition_status`, such as `{"status": "critical"}`. The server accepts `critical`, `warning`, and `unknown`, and returns 409 if `condition_status` has changed since. The acknowledgement ends when a result has a different status. If the status came from the probe being overdue (rule 3 below), it ends with the next result, when the user resumes a paused probe, or when the user requests a run and the watcher doesn't accept the request. A `DELETE` request ends the acknowledgement right away, and succeeds even if there isn't one. The acknowledgement of an incident can't be undone.

`GET /api/probe-configs` and `GET /api/probe-configs/{id}` return each probe's settings, its last result, and these fields:

- `status`: The status to show. The first matching rule decides:
  1. `critical` if the probe has an open incident
  2. The status of the last result if it is `critical` or `warning`
  3. If the probe is overdue, `critical` when it is late by more than its interval, otherwise `warning`
  4. The status of the last result
- `condition_status`: The same, but without rule 1, so it ignores open incidents.
- `overdue`: `true` if the next run is late by more than three times the timeout. A disabled probe is never overdue.
- `acknowledged`: `true` if the user has acknowledged the current `condition_status`.
- `alarm`: `true` if the probe has an open incident, or if its `condition_status` is `critical`, `warning`, or `unknown` and isn't acknowledged. A disabled probe never has an alarm, and neither does a probe whose watcher is paused.
- `incidents`: The probe's open incidents.
- `attention_count`: The number of waiting items if `status` is `attention`.
- `recent_statuses`: The statuses of the last 15 results, newest first. They ignore incidents and overdue runs, so the first one can differ from `status`.

The server omits `overdue`, `acknowledged`, and `alarm` when they aren't `true`, and `incidents` when none are open. If the probe doesn't have results yet, it omits `recent_statuses`. In that case it also omits `status` and `condition_status`, unless the probe is overdue.

`GET /api/results/{config_id}/changes` groups consecutive results with the same status and returns the latest five groups, newest first, such as `[{"status": "critical", "since": "2026-01-15T05:45:00Z", "start_known": true}]`. `since` is the time of the group's oldest result. `start_known` is `false` if the server may have deleted older results with that status, so the status may have begun before `since`. Like `recent_statuses`, the groups ignore incidents and overdue runs.

### Push API (Watchers)

Watcher endpoints use per-watcher token authentication.

**Registration** (`POST /api/push/register`) — No auth required
```json
{
  "name": "nas",
  "version": "1.0.0",
  "token": "watcher-generated-token",
  "callback_url": "http://nas.local:8081",
  "probe_types": [
    {
      "name": "disk-space",
      "version": "1.0.0",
      "description": "Check disk space",
      "arguments": {...},
      "executable_path": "/app/probes/disk-space"
    }
  ]
}
```

**Heartbeat** (`POST /api/push/heartbeat`) — Watcher token required

**Result submission** (`POST /api/push/result`) — Watcher token required
```json
{
  "probe_config_id": 123,
  "status": "ok",
  "message": "532 GB free",
  "metrics": {...},
  "data": {...},
  "duration_ms": 42,
  "executed_at": "2024-01-18T12:00:00Z"
}
```

**Fetch configs** (`GET /api/push/configs/{watcher}`) — Watcher token required

**External alert** (`POST /api/push/alert`) — Watcher token required
```json
{
  "source": "github-actions",
  "status": "critical",
  "message": "Build failed: main branch",
  "data": {"repo": "user/repo", "url": "https://..."}
}
```

## Scheduling

**Interval format:** `<number><unit>` — m (minutes), h (hours), d (days)
- Examples: `1m`, `5m`, `15m`, `30m`, `1h`, `2h`, `6h`, `12h`, `1d`, `7d`

**Next run calculation:**
1. If probe returns `next_run` timestamp, use that
2. Otherwise: `last_executed_at + interval`

**Dynamic scheduling:** A probe can return `next_run` to override the interval. For example, a backup probe might check every 30 minutes until backup completes, then return `next_run` for tomorrow.

## Notifications

**Supported channels:** Pushover, ntfy

**Triggers:**
- Status change (ok→warning, ok→critical, etc.)
- Recovery (from critical, warning or unknown to ok or attention)
- External alerts (always notify on critical)

Other changes to `attention` don't send a notification, and neither does attention→ok.

## Deployment

**Docker Compose (recommended):**

```yaml
services:
  migrate:
    image: monitor:latest
    command: ["migrate", "--database", "/data/monitor.db"]
    volumes:
      - ./data:/data

  web:
    image: monitor:latest
    command: ["web", "--database", "/data/monitor.db"]
    ports:
      - "8080:8080"
    environment:
      AUTH_TOKEN: ${AUTH_TOKEN}
    volumes:
      - ./data:/data
    depends_on:
      migrate:
        condition: service_completed_successfully

  watcher:
    image: monitor:latest
    command: ["watcher", "--name", "default", "--push-url", "http://web:8080", "--probes-dir", "/app/probes"]
    volumes:
      - ${HOME}:/host-home:ro
    depends_on:
      - web
```

**Remote watcher (macOS):**

```bash
# Install as LaunchAgent
./monitor install \
  --push-url https://monitor.example.com

# Or run manually
./monitor watcher \
  --name macbook \
  --push-url https://monitor.example.com \
  --callback-url http://macbook.local:8081 \
  --probes-dir ./probes
```

The `--callback-url` enables direct probe triggering from the web UI.

## Project Structure

```
cmd/                 CLI commands (web, watcher, install)
internal/
  web/               Web service (handlers, push API)
  watcher/           Watcher (scheduler, executor, client)
  db/                SQLite connection and migrations
  notify/            Notification dispatcher
  probe/             Probe types and result structures
  probes/            Built-in probe implementations
probes/              External probe executables
web/frontend/        React SPA
app/                 macOS menu bar app (Swift)
docs/
  architecture.md    This document
  probes.md          Probe SDK
  probe-reference.md Probe user guide
```
