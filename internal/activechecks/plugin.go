package activechecks

import (
	"context"
	"encoding/json"
	"time"
)

type CheckStatus string

const (
	StatusUp       CheckStatus = "up"
	StatusDown     CheckStatus = "down"
	StatusDegraded CheckStatus = "degraded"
)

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
