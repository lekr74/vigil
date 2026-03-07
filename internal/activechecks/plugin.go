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

// Plugin is the interface that each active check type implements.
type Plugin interface {
	Type() string
	Validate(config json.RawMessage) error
	Execute(ctx context.Context, target string, config json.RawMessage) (*CheckResult, error)
	DefaultConfig() json.RawMessage
}
