package store

import "time"

type RelationalStore interface {
	CreateHost(h *Host) error
	GetHost(id int64) (*Host, error)
	ListHosts(tag, search, groupName string) ([]Host, error)
	UpdateHost(h *Host) error
	DeleteHost(id int64) error

	CreateServiceGroup(g *ServiceGroup) error
	GetServiceGroup(id int64) (*ServiceGroup, error)
	ListServiceGroups() ([]ServiceGroup, error)
	UpdateServiceGroup(g *ServiceGroup) error
	DeleteServiceGroup(id int64) error

	CreateServiceDefinition(s *ServiceDefinition) error
	GetServiceDefinition(id int64) (*ServiceDefinition, error)
	ListServiceDefinitions(category string, groupID *int64) ([]ServiceDefinition, error)
	UpdateServiceDefinition(s *ServiceDefinition) error
	DeleteServiceDefinition(id int64) error
	ListEnabledProviderServices() ([]ServiceDefinition, error)
	ListPublicGroups() ([]ServiceGroup, error)

	GetHostExpectations(hostID int64) ([]HostExpectation, error)
	SetHostExpectations(hostID int64, expectations []HostExpectation) error
	EnsureDefaultExpectations(hostID int64) error
	EnsureDefaultExpectationsForService(serviceID int64) error
	EnsureAllDefaultExpectations() (int64, error)
	EnsureDefaultPingCheck(hostID int64, hostname string) error
	EnsureDefaultPingChecks(hostID int64, hostname string) error

	ListHostAliases(hostID int64) ([]HostAlias, error)
	CreateHostAlias(a *HostAlias) error
	DeleteHostAlias(hostID, aliasID int64) error
	FindHostByIdentifier(identifier string) (*Host, error)
	ListHostsByTag(key, value string) ([]Host, error)
	ListTagKeys() ([]string, error)
	ListTagValues(key string) ([]string, error)
	SetHostTags(hostID int64, tags []Tag) error
	GetHostTags(hostID int64) ([]Tag, error)

	GetCheckLatestForHost(hostID int64) ([]CheckLatest, error)
	GetAllCheckLatest() ([]CheckLatest, error)
	GetGaps() ([]GapEntry, error)
	UpsertCheckLatest(hostID, serviceID int64, present bool, metadata string) error
	UpsertDiscoveredHost(identifier string, serviceID int64, metadata string) error
	MarkHostsAbsentForService(serviceID int64, presentHostIDs []int64, checkedAt time.Time) (int64, error)
	GetHostCheckSummaries() (map[int64]CheckSummary, error)
	GetDashboardSummary() (*DashboardSummary, error)

	GetActiveCheckLatestForHost(hostID int64) ([]ActiveCheckLatest, error)
	GetAllActiveCheckLatest() ([]ActiveCheckLatest, error)
	GetFailingActiveChecks() ([]ActiveCheckLatest, error)
	CountChecksRunSince(since time.Time) (int, error)

	CreateSentinel(s *Sentinel) error
	GetSentinel(id int64) (*Sentinel, error)
	GetSentinelByName(name string) (*Sentinel, error)
	ListSentinels() ([]Sentinel, error)
	ListDeployableSentinels() ([]Sentinel, error)
	UpdateSentinel(s *Sentinel) error
	UpdateSentinelDeployToken(id int64, encryptedToken string) error
	DeleteSentinel(id int64) error
	UpdateSentinelLastSeen(id int64) error
	UpdateSentinelIPv6(id int64, hasIPv6 bool) error

	GetSetting(key string) (string, error)
	SetSetting(key, value string) error

	ListSentinelExclusions(sentinelID int64) ([]int64, error)
	CreateSentinelExclusion(sentinelID, checkID int64) error
	DeleteSentinelExclusion(sentinelID, checkID int64) error
	ListActiveChecksForSentinel(sentinelID int64) ([]ActiveCheck, error)

	ListDiscoveredHosts() ([]DiscoveredHost, error)
	DismissDiscoveredHost(id int64) error
	GetDiscoveredHost(id int64) (*DiscoveredHost, error)

	CreateAuditLog(entry *AuditLogEntry) error
	ListAuditLog(username, action, since, until string) ([]AuditLogEntry, error)
	PruneAuditLog(days int) (int64, error)
	PruneDismissedDiscoveredHosts(days int) (int64, error)

	CreateAPIToken(name, tokenHash, username string, expiresAt *time.Time) (int64, error)
	ListAPITokens(username string) ([]APIToken, error)
	GetAPITokenByHash(tokenHash string) (*APIToken, error)
	UpdateAPITokenLastUsed(id int64) error
	DeleteAPIToken(id int64, username string) error

	CreateNotificationChannel(nc *NotificationChannel) error
	GetNotificationChannel(id int64) (*NotificationChannel, error)
	ListNotificationChannels(username string) ([]NotificationChannel, error)
	UpdateNotificationChannel(nc *NotificationChannel) error
	DeleteNotificationChannel(id int64, username string) error
	SetHostChannels(hostID int64, channelIDs []int64) error
	ListHostChannelIDs(hostID int64) ([]int64, error)
	ListChannelURLsForHost(hostID int64) ([]string, error)

	OpenIncident(inc *Incident) error
	ResolveIncidents(checkID int64) error
	GetOpenIncidents() ([]Incident, error)
	ListIncidents(since time.Time, status string) ([]Incident, error)
}

type TimeSeriesStore interface {
	CreateActiveCheck(ac *ActiveCheck) error
	GetActiveCheck(id int64) (*ActiveCheck, error)
	ListActiveChecks() ([]ActiveCheck, error)
	ListActiveChecksByHost(hostID int64) ([]ActiveCheck, error)
	ListActiveChecksByService(serviceID int64) ([]ActiveCheck, error)
	ListDueActiveChecks() ([]ActiveCheck, error)
	UpdateActiveCheck(ac *ActiveCheck) error
	DeleteActiveCheck(id int64) error
	UpdateNextRunAt(id int64, intervalSec int) error

	InsertActiveCheckResult(r *ActiveCheckResult) error
	GetLastActiveCheckResult(checkID int64) (*ActiveCheckResult, error)
	ListActiveCheckResults(checkID int64, limit int) ([]ActiveCheckResult, error)
	GetLastActiveCheckResultPerSource(checkID int64) ([]ActiveCheckResult, error)
	PurgeOldActiveCheckResults(days, batchSize int) (int64, error)
	GetActiveCheckHistory(checkID int64, since time.Time) ([]ActiveCheckHistoryPoint, error)
	GetServiceAvailability(since time.Time) ([]ServiceAvailability, error)

	UpsertHostMetric(hostID int64, m *HostMetric) error
	UpsertHostMetrics(hostID int64, metrics []HostMetric) error
	GetHostMetrics(hostID int64) ([]HostMetric, error)
	GetHostMetricsByName(hostID int64, name string) ([]HostMetric, error)
	ListMetricNames() ([]string, error)
	ListMetricsInStatus(status string) ([]HostMetric, error)
	ListMetricAlerts() ([]HostMetric, error)
	DeleteStaleMetrics(olderThan time.Duration) (int64, error)
}

type Store interface {
	RelationalStore
	TimeSeriesStore
}

type OpenedStore interface {
	Store
	Close() error
}

type APITokenStore interface {
	GetAPITokenByHash(tokenHash string) (*APIToken, error)
	UpdateAPITokenLastUsed(id int64) error
}

type NotificationStore interface {
	ListChannelURLsForHost(hostID int64) ([]string, error)
	OpenIncident(inc *Incident) error
	ResolveIncidents(checkID int64) error
}

type CorrelationStore interface {
	FindHostByIdentifier(identifier string) (*Host, error)
	UpsertCheckLatest(hostID, serviceID int64, present bool, metadata string) error
	UpsertDiscoveredHost(identifier string, serviceID int64, metadata string) error
}

type HousekeepingStore interface {
	PruneAuditLog(days int) (int64, error)
	PruneDismissedDiscoveredHosts(days int) (int64, error)
	PurgeOldActiveCheckResults(days, batchSize int) (int64, error)
	DeleteStaleMetrics(olderThan time.Duration) (int64, error)
}
