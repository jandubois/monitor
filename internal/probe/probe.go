package probe

import "strings"

// Status represents the outcome of a probe execution.
type Status string

const (
	StatusOK        Status = "ok"
	StatusAttention Status = "attention" // Someone is waiting for the user; nothing is broken
	StatusWarning   Status = "warning"
	StatusCritical  Status = "critical"
	StatusUnknown   Status = "unknown"
)

// Result is the standard output format for probes.
type Result struct {
	Status  Status         `json:"status"`
	Summary string         `json:"summary,omitempty"` // One-line for collapsed view; falls back to first line of Message
	Message string         `json:"message"`
	Metrics map[string]any `json:"metrics,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
	NextRun string         `json:"next_run,omitempty"` // ISO timestamp to override next scheduled run

	Incidents []Incident `json:"incidents,omitempty"`
}

// Incident is something that happened and can't clear by itself. It stays open
// until the user acknowledges it, even if later results no longer list it.
type Incident struct {
	Key     string `json:"key"` // Identifies the incident among all incidents of the same probe config
	Summary string `json:"summary"`
	URL     string `json:"url,omitempty"`
}

// Description is the self-description format for probes.
// The system treats (Name, Version) as a unique identifier.
// Increment Version when Output schema changes to avoid conflicts between watchers.
type Description struct {
	Name            string       `json:"name"`
	Description     string       `json:"description"`
	Version         string       `json:"version"` // Increment when Output schema changes
	Arguments       Arguments    `json:"arguments"`
	Output          OutputSchema `json:"output,omitempty"`           // Documents expected metrics/data fields
	DefaultName     string       `json:"default_name,omitempty"`     // Go template for default config name (e.g., "Disk: {{.path}}")
	DefaultInterval string       `json:"default_interval,omitempty"` // Suggested run frequency (e.g., "1h", "5m")
	Subcommand      string       `json:"subcommand,omitempty"`       // If set, execute as: binary <subcommand> --args
}

// Arguments describes required and optional probe arguments.
type Arguments struct {
	Required map[string]ArgumentSpec `json:"required,omitempty"`
	Optional map[string]ArgumentSpec `json:"optional,omitempty"`
}

// ArgumentSpec describes a single argument.
type ArgumentSpec struct {
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Default     any      `json:"default,omitempty"`
	Enum        []string `json:"enum,omitempty"`
}

// OutputSchema documents the expected probe output fields.
type OutputSchema struct {
	Metrics map[string]MetricSpec `json:"metrics,omitempty"`
	Data    map[string]DataSpec   `json:"data,omitempty"`
}

// MetricSpec describes a metric field in probe output.
type MetricSpec struct {
	Type        string `json:"type"`                  // "number" or "integer"
	Unit        string `json:"unit,omitempty"`        // "bytes", "percent", "hours", etc.
	Description string `json:"description,omitempty"` // Human-readable label
}

// DataSpec describes a data field in probe output.
type DataSpec struct {
	Type        string `json:"type"`                  // "string", "number", "boolean", "array", "object"
	Description string `json:"description,omitempty"` // Human-readable label
}

// ToJSONKey converts a display name to a JSON key.
// "Exclude AI Files" → "exclude_ai_files"
func ToJSONKey(displayName string) string {
	return strings.ToLower(strings.ReplaceAll(displayName, " ", "_"))
}

// ToCLIFlag converts a display name to a CLI flag name (without --).
// "Exclude AI Files" → "exclude-ai-files"
func ToCLIFlag(displayName string) string {
	return strings.ToLower(strings.ReplaceAll(displayName, " ", "-"))
}

