-- Incidents reported by probes. The row stays after the user acknowledges the
-- incident, so that a probe can report the same key again without a new alarm.
CREATE TABLE incidents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    probe_config_id INTEGER NOT NULL REFERENCES probe_configs(id) ON DELETE CASCADE,
    key TEXT NOT NULL,
    summary TEXT NOT NULL,
    url TEXT,
    first_seen_at TEXT NOT NULL DEFAULT (datetime('now')),
    acknowledged_at TEXT,
    UNIQUE (probe_config_id, key)
);

-- The probe's status when the user acknowledged its alarm. The alarm stays
-- silent until the status changes. NULL if the alarm isn't acknowledged.
ALTER TABLE probe_configs ADD COLUMN acknowledged_status TEXT;
