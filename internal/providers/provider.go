package providers

import "context"

// HostResult represents a single host found by a provider.
type HostResult struct {
	Identifier string
	Present    bool
	Metadata   map[string]any
}

// Provider queries an external system and returns discovered hosts.
type Provider interface {
	Name() string
	Collect(ctx context.Context) ([]HostResult, error)
	Validate() error
}

// Factory creates a Provider from a service name and JSON config string.
type Factory func(name string, configJSON string) (Provider, error)

var registry = map[string]Factory{}

// Register adds a provider factory to the global registry.
func Register(typeName string, factory Factory) {
	registry[typeName] = factory
}

// Get returns the factory for a provider type, or nil if not registered.
func Get(typeName string) Factory {
	return registry[typeName]
}
