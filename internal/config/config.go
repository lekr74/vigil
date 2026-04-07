package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server              ServerConfig       `yaml:"server"`
	Database            DatabaseConfig     `yaml:"database"`
	TimeSeries          TimeSeriesConfig   `yaml:"timeseries"`
	Auth                AuthConfig         `yaml:"auth"`
	Grafana             GrafanaConfig      `yaml:"grafana"`
	Housekeeping        HousekeepingConfig `yaml:"housekeeping"`
	GitLab              GitLabConfig       `yaml:"gitlab"`
	EncryptionKey       string             `yaml:"encryption_key"`
	AllowPrivateTargets bool               `yaml:"allow_private_targets"`
}

type ServerConfig struct {
	Listen        string `yaml:"listen"`
	MetricsListen string `yaml:"metrics_listen"`
}

type DatabaseConfig struct {
	Driver    string         `yaml:"driver"`
	Path      string         `yaml:"path"`
	DualWrite bool           `yaml:"dual_write"`
	Postgres  PostgresConfig `yaml:"postgres"`
}

type PostgresConfig struct {
	Host         string `yaml:"host"`
	Port         int    `yaml:"port"`
	Database     string `yaml:"database"`
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	SSLMode      string `yaml:"sslmode"`
	MaxOpenConns int    `yaml:"max_open_conns"`
	MaxIdleConns int    `yaml:"max_idle_conns"`
}

type TimeSeriesConfig struct {
	Driver   string         `yaml:"driver"`
	InfluxDB InfluxDBConfig `yaml:"influxdb"`
}

type InfluxDBConfig struct {
	URL       string `yaml:"url"`
	Token     string `yaml:"token"`
	Org       string `yaml:"org"`
	Bucket    string `yaml:"bucket"`
	Retention string `yaml:"retention"`
}

type AuthConfig struct {
	OIDC    OIDCConfig `yaml:"oidc"`
	DevMode bool       `yaml:"dev_mode"`
}

type OIDCConfig struct {
	IssuerURL    string `yaml:"issuer_url"`
	ClientID     string `yaml:"client_id"`
	ClientSecret string `yaml:"client_secret"`
	RedirectURL  string `yaml:"redirect_url"`
	CookieSecret string `yaml:"cookie_secret"` // 64 hex chars (32 bytes)
	AdminGroup   string `yaml:"admin_group"`   // OIDC group name for admin role (e.g. "vigil-admins")
}

type GrafanaConfig struct {
	PublicDashboardURL string `yaml:"public_dashboard_url"`
	BaseURL            string `yaml:"base_url"`
	DashboardUID       string `yaml:"dashboard_uid"`
	OrgID              int    `yaml:"org_id"`
}

type HousekeepingConfig struct {
	AuditRetentionDays int `yaml:"audit_retention_days"`
	PruneInterval      int `yaml:"prune_interval"`
}

type GitLabConfig struct {
	URL       string `yaml:"url"`        // e.g. "https://git.support123.fr"
	ProjectID string `yaml:"project_id"` // e.g. "lekr/vigil"
	Ref       string `yaml:"ref"`        // branch to trigger, default "main"
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: failed to read %s: %w", path, err)
	}

	cfg := &Config{
		Server: ServerConfig{
			Listen:        "0.0.0.0:8080",
			MetricsListen: "127.0.0.1:9101",
		},
		Database: DatabaseConfig{
			Driver: "sqlite",
			Path:   "/var/lib/vigil/vigil.db",
			Postgres: PostgresConfig{
				Port:         5432,
				SSLMode:      "prefer",
				MaxOpenConns: 25,
				MaxIdleConns: 10,
			},
		},
		TimeSeries: TimeSeriesConfig{
			Driver: "sqlite",
			InfluxDB: InfluxDBConfig{
				Retention: "30d",
			},
		},
		Auth: AuthConfig{},
		Housekeeping: HousekeepingConfig{
			AuditRetentionDays: 90,
			PruneInterval:      3600,
		},
		GitLab: GitLabConfig{
			Ref: "main",
		},
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("config: failed to parse %s: %w", path, err)
	}

	return cfg, nil
}

func (c DatabaseConfig) EffectiveDriver() string {
	if c.Driver == "" {
		return "sqlite"
	}
	return c.Driver
}

func (c TimeSeriesConfig) EffectiveDriver() string {
	if c.Driver == "" {
		return "sqlite"
	}
	return c.Driver
}
