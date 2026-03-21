package activechecks

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

type CheckStatus string

const (
	StatusUp       CheckStatus = "up"
	StatusDown     CheckStatus = "down"
	StatusDegraded CheckStatus = "degraded"
	StatusSkipped  CheckStatus = "skipped"
)

// IsIPv6Plugin returns true if the plugin type requires IPv6 connectivity.
func IsIPv6Plugin(pluginType string) bool {
	return strings.HasSuffix(pluginType, "6")
}

type CheckResult struct {
	Status    CheckStatus
	Latency   time.Duration
	Message   string
	Details   map[string]any
	Error     error
	Timestamp time.Time
}

// PluginMeta describes the UI-facing metadata for an active check plugin.
type PluginMeta struct {
	DisplayName   string `json:"display_name"`
	Placeholder   string `json:"placeholder"`
	ConditionHint string `json:"condition_hint"`
}

// Plugin is the interface that each active check type implements.
type Plugin interface {
	Type() string
	Validate(config json.RawMessage) error
	Execute(ctx context.Context, target string, config json.RawMessage) (*CheckResult, error)
	DefaultConfig() json.RawMessage
}

// PluginWithMeta is implemented by plugins that expose UI metadata.
type PluginWithMeta interface {
	Meta() PluginMeta
}
