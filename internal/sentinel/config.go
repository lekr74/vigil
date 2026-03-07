package sentinel

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Vigil    VigilConfig    `yaml:"vigil"`
	Sentinel SentinelConfig `yaml:"sentinel"`
}

type VigilConfig struct {
	URL   string `yaml:"url"`
	Token string `yaml:"token"`
}

type SentinelConfig struct {
	Name                string `yaml:"name"`
	PollInterval        int    `yaml:"poll_interval"`        // seconds, default 60
	AllowPrivateTargets bool   `yaml:"allow_private_targets"` // allow checks targeting private/internal IPs
}

// NeedsSetup returns true if the config is missing the token (needs setup mode).
func (c *Config) NeedsSetup() bool {
	return c.Vigil.Token == ""
}

// LoadConfig loads and validates the sentinel config from a YAML file.
// If the token is missing, it returns a partial config (NeedsSetup() == true).
func LoadConfig(path string) (*Config, error) {
	cfg := &Config{
		Sentinel: SentinelConfig{
			PollInterval: 60,
		},
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil // No config file yet → setup mode
		}
		return nil, fmt.Errorf("sentinel: read config %s: %w", path, err)
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("sentinel: parse config %s: %w", path, err)
	}

	if cfg.Vigil.URL == "" && cfg.Vigil.Token != "" {
		return nil, fmt.Errorf("sentinel: vigil.url is required")
	}
	if cfg.Sentinel.Name == "" && cfg.Vigil.Token != "" {
		return nil, fmt.Errorf("sentinel: sentinel.name is required")
	}
	if cfg.Sentinel.PollInterval < 10 {
		cfg.Sentinel.PollInterval = 10
	}

	return cfg, nil
}

// SaveConfig writes the config back to the YAML file.
func SaveConfig(path string, cfg *Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("sentinel: marshal config: %w", err)
	}
	if err := os.WriteFile(path, data, 0640); err != nil {
		return fmt.Errorf("sentinel: write config %s: %w", path, err)
	}
	return nil
}
