package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
)

type SQLiteStore struct {
	db *sql.DB
}

func NewSQLite(database *sql.DB) *SQLiteStore {
	return &SQLiteStore{db: database}
}

func OpenSQLite(path string) (*SQLiteStore, error) {
	database, err := db.Open(path)
	if err != nil {
		return nil, err
	}
	return NewSQLite(database), nil
}

func OpenSQLiteMemory() (*SQLiteStore, error) {
	database, err := db.OpenMemory()
	if err != nil {
		return nil, err
	}
	return NewSQLite(database), nil
}

func OpenSQLiteMemoryForTest(t interface {
	Helper()
	Cleanup(func())
	Fatalf(string, ...any)
}) *SQLiteStore {
	t.Helper()
	database, err := OpenSQLiteMemory()
	if err != nil {
		t.Fatalf("failed to open sqlite store: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

func (s *SQLiteStore) CreateHost(h *Host) error        { return db.CreateHost(s.db, h) }
func (s *SQLiteStore) GetHost(id int64) (*Host, error) { return db.GetHost(s.db, id) }
func (s *SQLiteStore) ListHosts(tag, search, groupName string) ([]Host, error) {
	return db.ListHosts(s.db, tag, search, groupName)
}
func (s *SQLiteStore) UpdateHost(h *Host) error  { return db.UpdateHost(s.db, h) }
func (s *SQLiteStore) DeleteHost(id int64) error { return db.DeleteHost(s.db, id) }
func (s *SQLiteStore) CreateServiceGroup(g *ServiceGroup) error {
	return db.CreateServiceGroup(s.db, g)
}
func (s *SQLiteStore) GetServiceGroup(id int64) (*ServiceGroup, error) {
	return db.GetServiceGroup(s.db, id)
}
func (s *SQLiteStore) ListServiceGroups() ([]ServiceGroup, error) { return db.ListServiceGroups(s.db) }
func (s *SQLiteStore) UpdateServiceGroup(g *ServiceGroup) error {
	return db.UpdateServiceGroup(s.db, g)
}
func (s *SQLiteStore) DeleteServiceGroup(id int64) error { return db.DeleteServiceGroup(s.db, id) }
func (s *SQLiteStore) CreateServiceDefinition(sd *ServiceDefinition) error {
	return db.CreateServiceDefinition(s.db, sd)
}
func (s *SQLiteStore) GetServiceDefinition(id int64) (*ServiceDefinition, error) {
	return db.GetServiceDefinition(s.db, id)
}
func (s *SQLiteStore) ListServiceDefinitions(category string, groupID *int64) ([]ServiceDefinition, error) {
	return db.ListServiceDefinitions(s.db, category, groupID)
}
func (s *SQLiteStore) UpdateServiceDefinition(sd *ServiceDefinition) error {
	return db.UpdateServiceDefinition(s.db, sd)
}
func (s *SQLiteStore) DeleteServiceDefinition(id int64) error {
	return db.DeleteServiceDefinition(s.db, id)
}
func (s *SQLiteStore) GetHostExpectations(hostID int64) ([]HostExpectation, error) {
	return db.GetHostExpectations(s.db, hostID)
}
func (s *SQLiteStore) SetHostExpectations(hostID int64, expectations []HostExpectation) error {
	return db.SetHostExpectations(s.db, hostID, expectations)
}
func (s *SQLiteStore) EnsureDefaultExpectations(hostID int64) error {
	return db.EnsureDefaultExpectations(s.db, hostID)
}
func (s *SQLiteStore) EnsureDefaultExpectationsForService(serviceID int64) error {
	return db.EnsureDefaultExpectationsForService(s.db, serviceID)
}
func (s *SQLiteStore) EnsureAllDefaultExpectations() (int64, error) {
	return db.EnsureAllDefaultExpectations(s.db)
}
func (s *SQLiteStore) EnsureDefaultPingCheck(hostID int64, hostname string) error {
	return db.EnsureDefaultPingCheck(s.db, hostID, hostname)
}
func (s *SQLiteStore) EnsureDefaultPingChecks(hostID int64, hostname string) error {
	return db.EnsureDefaultPingChecks(s.db, hostID, hostname)
}
func (s *SQLiteStore) ListHostAliases(hostID int64) ([]HostAlias, error) {
	return db.ListHostAliases(s.db, hostID)
}
func (s *SQLiteStore) CreateHostAlias(a *HostAlias) error { return db.CreateHostAlias(s.db, a) }
func (s *SQLiteStore) DeleteHostAlias(hostID, aliasID int64) error {
	return db.DeleteHostAlias(s.db, hostID, aliasID)
}
func (s *SQLiteStore) GetCheckLatestForHost(hostID int64) ([]CheckLatest, error) {
	return db.GetCheckLatestForHost(s.db, hostID)
}
func (s *SQLiteStore) GetAllCheckLatest() ([]CheckLatest, error) { return db.GetAllCheckLatest(s.db) }
func (s *SQLiteStore) GetGaps() ([]GapEntry, error)              { return db.GetGaps(s.db) }
func (s *SQLiteStore) GetActiveCheckLatestForHost(hostID int64) ([]ActiveCheckLatest, error) {
	return db.GetActiveCheckLatestForHost(s.db, hostID)
}
func (s *SQLiteStore) GetAllActiveCheckLatest() ([]ActiveCheckLatest, error) {
	return db.GetAllActiveCheckLatest(s.db)
}
func (s *SQLiteStore) GetFailingActiveChecks() ([]ActiveCheckLatest, error) {
	return db.GetFailingActiveChecks(s.db)
}
func (s *SQLiteStore) CountChecksRunSince(since time.Time) (int, error) {
	return db.CountChecksRunSince(s.db, since)
}
func (s *SQLiteStore) CreateSentinel(sent *Sentinel) error     { return db.CreateSentinel(s.db, sent) }
func (s *SQLiteStore) GetSentinel(id int64) (*Sentinel, error) { return db.GetSentinel(s.db, id) }
func (s *SQLiteStore) GetSentinelByName(name string) (*Sentinel, error) {
	return db.GetSentinelByName(s.db, name)
}
func (s *SQLiteStore) ListSentinels() ([]Sentinel, error) { return db.ListSentinels(s.db) }
func (s *SQLiteStore) ListDeployableSentinels() ([]Sentinel, error) {
	return db.ListDeployableSentinels(s.db)
}
func (s *SQLiteStore) UpdateSentinel(sent *Sentinel) error { return db.UpdateSentinel(s.db, sent) }
func (s *SQLiteStore) UpdateSentinelDeployToken(id int64, encryptedToken string) error {
	return db.UpdateSentinelDeployToken(s.db, id, encryptedToken)
}
func (s *SQLiteStore) DeleteSentinel(id int64) error { return db.DeleteSentinel(s.db, id) }
func (s *SQLiteStore) UpdateSentinelLastSeen(id int64) error {
	return db.UpdateSentinelLastSeen(s.db, id)
}
func (s *SQLiteStore) UpdateSentinelIPv6(id int64, hasIPv6 bool) error {
	return db.UpdateSentinelIPv6(s.db, id, hasIPv6)
}
func (s *SQLiteStore) GetSetting(key string) (string, error) { return db.GetSetting(s.db, key) }
func (s *SQLiteStore) SetSetting(key, value string) error    { return db.SetSetting(s.db, key, value) }
func (s *SQLiteStore) ListSentinelExclusions(sentinelID int64) ([]int64, error) {
	return db.ListSentinelExclusions(s.db, sentinelID)
}
func (s *SQLiteStore) CreateSentinelExclusion(sentinelID, checkID int64) error {
	return db.CreateSentinelExclusion(s.db, sentinelID, checkID)
}
func (s *SQLiteStore) DeleteSentinelExclusion(sentinelID, checkID int64) error {
	return db.DeleteSentinelExclusion(s.db, sentinelID, checkID)
}
func (s *SQLiteStore) ListActiveChecksForSentinel(sentinelID int64) ([]ActiveCheck, error) {
	return db.ListActiveChecksForSentinel(s.db, sentinelID)
}
func (s *SQLiteStore) ListDiscoveredHosts() ([]DiscoveredHost, error) {
	return db.ListDiscoveredHosts(s.db)
}
func (s *SQLiteStore) DismissDiscoveredHost(id int64) error {
	return db.DismissDiscoveredHost(s.db, id)
}
func (s *SQLiteStore) GetDiscoveredHost(id int64) (*DiscoveredHost, error) {
	return db.GetDiscoveredHost(s.db, id)
}
func (s *SQLiteStore) CreateAuditLog(entry *AuditLogEntry) error {
	return db.CreateAuditLog(s.db, entry)
}
func (s *SQLiteStore) ListAuditLog(username, action, since, until string) ([]AuditLogEntry, error) {
	return db.ListAuditLog(s.db, username, action, since, until)
}
func (s *SQLiteStore) UpsertCheckLatest(hostID, serviceID int64, present bool, metadata string) error {
	return db.UpsertCheckLatest(s.db, hostID, serviceID, present, metadata)
}
func (s *SQLiteStore) UpsertDiscoveredHost(identifier string, serviceID int64, metadata string) error {
	return db.UpsertDiscoveredHost(s.db, identifier, serviceID, metadata)
}
func (s *SQLiteStore) FindHostByIdentifier(identifier string) (*Host, error) {
	return db.FindHostByIdentifier(s.db, identifier)
}
func (s *SQLiteStore) ListEnabledProviderServices() ([]ServiceDefinition, error) {
	return db.ListEnabledProviderServices(s.db)
}
func (s *SQLiteStore) MarkHostsAbsentForService(serviceID int64, presentHostIDs []int64, checkedAt time.Time) (int64, error) {
	return db.MarkHostsAbsentForService(s.db, serviceID, presentHostIDs, checkedAt)
}
func (s *SQLiteStore) GetHostCheckSummaries() (map[int64]CheckSummary, error) {
	return db.GetHostCheckSummaries(s.db)
}
func (s *SQLiteStore) GetDashboardSummary() (*DashboardSummary, error) {
	return db.GetDashboardSummary(s.db)
}
func (s *SQLiteStore) CreateActiveCheck(ac *ActiveCheck) error { return db.CreateActiveCheck(s.db, ac) }
func (s *SQLiteStore) GetActiveCheck(id int64) (*ActiveCheck, error) {
	return db.GetActiveCheck(s.db, id)
}
func (s *SQLiteStore) ListActiveChecks() ([]ActiveCheck, error) { return db.ListActiveChecks(s.db) }
func (s *SQLiteStore) ListActiveChecksByHost(hostID int64) ([]ActiveCheck, error) {
	return db.ListActiveChecksByHost(s.db, hostID)
}
func (s *SQLiteStore) ListActiveChecksByService(serviceID int64) ([]ActiveCheck, error) {
	return db.ListActiveChecksByService(s.db, serviceID)
}
func (s *SQLiteStore) ListDueActiveChecks() ([]ActiveCheck, error) {
	return db.ListDueActiveChecks(s.db)
}
func (s *SQLiteStore) UpdateActiveCheck(ac *ActiveCheck) error { return db.UpdateActiveCheck(s.db, ac) }
func (s *SQLiteStore) DeleteActiveCheck(id int64) error        { return db.DeleteActiveCheck(s.db, id) }
func (s *SQLiteStore) UpdateNextRunAt(id int64, intervalSec int) error {
	return db.UpdateNextRunAt(s.db, id, intervalSec)
}
func (s *SQLiteStore) InsertActiveCheckResult(r *ActiveCheckResult) error {
	return db.InsertActiveCheckResult(s.db, r)
}
func (s *SQLiteStore) GetLastActiveCheckResult(checkID int64) (*ActiveCheckResult, error) {
	return db.GetLastActiveCheckResult(s.db, checkID)
}
func (s *SQLiteStore) ListActiveCheckResults(checkID int64, limit int) ([]ActiveCheckResult, error) {
	return db.ListActiveCheckResults(s.db, checkID, limit)
}
func (s *SQLiteStore) GetLastActiveCheckResultPerSource(checkID int64) ([]ActiveCheckResult, error) {
	return db.GetLastActiveCheckResultPerSource(s.db, checkID)
}
func (s *SQLiteStore) PurgeOldActiveCheckResults(days, batchSize int) (int64, error) {
	return db.PurgeOldActiveCheckResults(s.db, days, batchSize)
}
func (s *SQLiteStore) CreateAPIToken(name, tokenHash, username string, expiresAt *time.Time) (int64, error) {
	return db.CreateAPIToken(s.db, name, tokenHash, username, expiresAt)
}
func (s *SQLiteStore) ListAPITokens(username string) ([]APIToken, error) {
	return db.ListAPITokens(s.db, username)
}
func (s *SQLiteStore) GetAPITokenByHash(tokenHash string) (*APIToken, error) {
	return db.GetAPITokenByHash(s.db, tokenHash)
}
func (s *SQLiteStore) UpdateAPITokenLastUsed(id int64) error {
	return db.UpdateAPITokenLastUsed(s.db, id)
}
func (s *SQLiteStore) DeleteAPIToken(id int64, username string) error {
	return db.DeleteAPIToken(s.db, id, username)
}
func (s *SQLiteStore) CreateNotificationChannel(nc *NotificationChannel) error {
	return db.CreateNotificationChannel(s.db, nc)
}
func (s *SQLiteStore) GetNotificationChannel(id int64) (*NotificationChannel, error) {
	return db.GetNotificationChannel(s.db, id)
}
func (s *SQLiteStore) ListNotificationChannels(username string) ([]NotificationChannel, error) {
	return db.ListNotificationChannels(s.db, username)
}
func (s *SQLiteStore) UpdateNotificationChannel(nc *NotificationChannel) error {
	return db.UpdateNotificationChannel(s.db, nc)
}
func (s *SQLiteStore) DeleteNotificationChannel(id int64, username string) error {
	return db.DeleteNotificationChannel(s.db, id, username)
}
func (s *SQLiteStore) SetHostChannels(hostID int64, channelIDs []int64) error {
	return db.SetHostChannels(s.db, hostID, channelIDs)
}
func (s *SQLiteStore) ListHostChannelIDs(hostID int64) ([]int64, error) {
	return db.ListHostChannelIDs(s.db, hostID)
}
func (s *SQLiteStore) ListChannelURLsForHost(hostID int64) ([]string, error) {
	return db.ListChannelURLsForHost(s.db, hostID)
}
func (s *SQLiteStore) OpenIncident(inc *Incident) error { return db.OpenIncident(s.db, inc) }
func (s *SQLiteStore) ResolveIncidents(checkID int64) error {
	return db.ResolveIncidents(s.db, checkID)
}
func (s *SQLiteStore) GetOpenIncidents() ([]Incident, error) { return db.GetOpenIncidents(s.db) }
func (s *SQLiteStore) ListIncidents(since time.Time, status string) ([]Incident, error) {
	return db.ListIncidents(s.db, since, status)
}
func (s *SQLiteStore) GetActiveCheckHistory(checkID int64, since time.Time) ([]ActiveCheckHistoryPoint, error) {
	return db.GetActiveCheckHistory(s.db, checkID, since)
}
func (s *SQLiteStore) GetServiceAvailability(since time.Time) ([]ServiceAvailability, error) {
	return db.GetServiceAvailability(s.db, since)
}
func (s *SQLiteStore) SetHostTags(hostID int64, tags []Tag) error {
	return db.SetHostTags(s.db, hostID, tags)
}
func (s *SQLiteStore) GetHostTags(hostID int64) ([]Tag, error) { return db.GetHostTags(s.db, hostID) }
func (s *SQLiteStore) ListHostsByTag(key, value string) ([]Host, error) {
	return db.ListHostsByTag(s.db, key, value)
}
func (s *SQLiteStore) ListTagKeys() ([]string, error)             { return db.ListTagKeys(s.db) }
func (s *SQLiteStore) ListTagValues(key string) ([]string, error) { return db.ListTagValues(s.db, key) }
func (s *SQLiteStore) UpsertHostMetric(hostID int64, m *HostMetric) error {
	return db.UpsertHostMetric(s.db, hostID, m)
}
func (s *SQLiteStore) UpsertHostMetrics(hostID int64, metrics []HostMetric) error {
	return db.UpsertHostMetrics(s.db, hostID, metrics)
}
func (s *SQLiteStore) GetHostMetrics(hostID int64) ([]HostMetric, error) {
	return db.GetHostMetrics(s.db, hostID)
}
func (s *SQLiteStore) GetHostMetricsByName(hostID int64, name string) ([]HostMetric, error) {
	return db.GetHostMetricsByName(s.db, hostID, name)
}
func (s *SQLiteStore) ListMetricNames() ([]string, error) { return db.ListMetricNames(s.db) }
func (s *SQLiteStore) ListMetricsInStatus(status string) ([]HostMetric, error) {
	return db.ListMetricsInStatus(s.db, status)
}
func (s *SQLiteStore) ListMetricAlerts() ([]HostMetric, error) { return db.ListMetricAlerts(s.db) }
func (s *SQLiteStore) DeleteStaleMetrics(olderThan time.Duration) (int64, error) {
	return db.DeleteStaleMetrics(s.db, olderThan)
}
func (s *SQLiteStore) ListPublicGroups() ([]ServiceGroup, error) { return db.ListPublicGroups(s.db) }

func (s *SQLiteStore) PruneAuditLog(days int) (int64, error) {
	query := fmt.Sprintf("DELETE FROM audit_log WHERE created_at < datetime('now', '-%d days')", days)
	result, err := s.db.Exec(query)
	if err != nil {
		return 0, fmt.Errorf("store: prune audit_log: %w", err)
	}
	rows, _ := result.RowsAffected()
	return rows, nil
}

func (s *SQLiteStore) PruneDismissedDiscoveredHosts(days int) (int64, error) {
	result, err := s.db.Exec(
		fmt.Sprintf("DELETE FROM discovered_hosts WHERE dismissed = true AND first_seen < datetime('now', '-%d days')", days),
	)
	if err != nil {
		return 0, fmt.Errorf("store: prune discovered_hosts: %w", err)
	}
	rows, _ := result.RowsAffected()
	return rows, nil
}
