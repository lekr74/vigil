package db

import (
	"encoding/json"
	"time"
)

type Host struct {
	ID          int64     `json:"id"`
	Hostname    string    `json:"hostname"`
	DisplayName string    `json:"display_name,omitempty"`
	Description string    `json:"description,omitempty"`
	Tags        string    `json:"tags,omitempty"`
	GroupID     *int64    `json:"group_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type ServiceGroup struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	DisplayName string    `json:"display_name,omitempty"`
	Description string    `json:"description,omitempty"`
	Icon        string    `json:"icon,omitempty"`
	SortOrder   int       `json:"sort_order"`
	Public      bool      `json:"public"`
	CreatedAt   time.Time `json:"created_at"`
}

type ServiceDefinition struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	Type          string    `json:"type"`
	Category      string    `json:"category"`
	GroupID       *int64    `json:"group_id,omitempty"`
	DisplayName   string    `json:"display_name,omitempty"`
	Config        string    `json:"config,omitempty"`
	Enabled       bool      `json:"enabled"`
	Mandatory     bool      `json:"mandatory"`
	Public        bool      `json:"public"`
	CheckInterval int       `json:"check_interval"`
	CreatedAt     time.Time `json:"created_at"`
}

type HostExpectation struct {
	HostID    int64 `json:"host_id"`
	ServiceID int64 `json:"service_id"`
	Expected  bool  `json:"expected"`
}

type HostAlias struct {
	ID     int64  `json:"id"`
	HostID int64  `json:"host_id"`
	Alias  string `json:"alias"`
	Source string `json:"source,omitempty"`
}

type CheckLatest struct {
	HostID    int64     `json:"host_id"`
	ServiceID int64     `json:"service_id"`
	Present   bool      `json:"present"`
	Metadata  string    `json:"metadata,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

type ActiveCheckLatest struct {
	HostID     int64     `json:"host_id"`
	ServiceID  int64     `json:"service_id"`
	SentinelID int64     `json:"sentinel_id"`
	Success    bool      `json:"success"`
	LatencyMs  float64   `json:"latency_ms,omitempty"`
	Message    string    `json:"message,omitempty"`
	Metadata   string    `json:"metadata,omitempty"`
	CheckedAt  time.Time `json:"checked_at"`
}

type Sentinel struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	DisplayName string     `json:"display_name,omitempty"`
	Location    string     `json:"location,omitempty"`
	IP          string     `json:"ip,omitempty"`
	SSHUser     string     `json:"ssh_user,omitempty"`
	Arch        string     `json:"arch,omitempty"`
	DeployToken string     `json:"-"`
	AuthToken   string     `json:"-"`
	Username    string     `json:"username,omitempty"`
	HasIPv6     bool       `json:"has_ipv6"`
	LastSeen    *time.Time `json:"last_seen,omitempty"`
	Enabled     bool       `json:"enabled"`
	CreatedAt   time.Time  `json:"created_at"`
}

type SentinelAssignment struct {
	SentinelID int64 `json:"sentinel_id"`
	ServiceID  int64 `json:"service_id"`
}

type DiscoveredHost struct {
	ID        int64     `json:"id"`
	Identifier string   `json:"identifier"`
	ServiceID int64     `json:"service_id"`
	Metadata  string    `json:"metadata,omitempty"`
	FirstSeen time.Time `json:"first_seen"`
	Dismissed bool      `json:"dismissed"`
}

type AuditLogEntry struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username,omitempty"`
	Action    string    `json:"action"`
	Target    string    `json:"target,omitempty"`
	Details   string    `json:"details,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type APIToken struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Username  string     `json:"username"`
	Enabled   bool       `json:"enabled"`
	LastUsed  *time.Time `json:"last_used,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type ActiveCheck struct {
	ID            int64           `json:"id"`
	HostID        int64           `json:"host_id"`
	ServiceID     *int64          `json:"service_id,omitempty"`
	PluginType    string          `json:"plugin_type"`
	Target        string          `json:"target"`
	Config        json.RawMessage `json:"config"`
	Conditions    string          `json:"conditions"`
	CheckInterval int             `json:"check_interval"`
	Timeout       int             `json:"timeout"`
	Enabled       bool            `json:"enabled"`
	NextRunAt     time.Time       `json:"next_run_at"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`

	// Notification settings (per check)
	NotifyURLs          string `json:"notify_urls"`
	NotifyDownThreshold int    `json:"notify_down_threshold"`
	NotifyUpThreshold   int    `json:"notify_up_threshold"`

	// Transient field (not persisted, populated by JOIN)
	Hostname string `json:"-"`
}

type ActiveCheckResult struct {
	ID            int64           `json:"id"`
	CheckID       int64           `json:"check_id"`
	SentinelID    *int64          `json:"sentinel_id,omitempty"`
	Timestamp     time.Time       `json:"timestamp"`
	Status        string          `json:"status"`
	LatencyMs     *int            `json:"latency_ms"`
	Message       string          `json:"message"`
	Details       json.RawMessage `json:"details,omitempty"`
	ConditionsMet *bool           `json:"conditions_met"`
}

type SentinelExclusion struct {
	SentinelID int64 `json:"sentinel_id"`
	CheckID    int64 `json:"check_id"`
}

type NotificationChannel struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	URL       string    `json:"url,omitempty"`
	Enabled   bool      `json:"enabled"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

type Incident struct {
	ID         int64      `json:"id"`
	Type       string     `json:"type"`
	CheckID    *int64     `json:"check_id,omitempty"`
	HostID     *int64     `json:"host_id,omitempty"`
	ServiceID  *int64     `json:"service_id,omitempty"`
	Status     string     `json:"status"`
	Title      string     `json:"title"`
	Message    string     `json:"message,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

type ServiceAvailability struct {
	ServiceID   int64   `json:"service_id"`
	ServiceName string  `json:"service_name"`
	GroupName   string  `json:"group_name,omitempty"`
	UptimePct   float64 `json:"uptime_pct"`
}

type ActiveCheckHistoryPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Status    string    `json:"status"`
	LatencyMs *int      `json:"latency_ms"`
}

type Tag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type HostMetric struct {
	ID          int64             `json:"id"`
	HostID      int64             `json:"host_id"`
	MetricName  string            `json:"metric_name"`
	MetricValue float64           `json:"metric_value"`
	Unit        string            `json:"unit"`
	Labels      map[string]string `json:"labels"`
	Status      string            `json:"status"`
	Message     string            `json:"message"`
	UpdatedAt   time.Time         `json:"updated_at"`

	// Transient field (not persisted, populated by JOIN)
	Hostname string `json:"hostname,omitempty"`
}
