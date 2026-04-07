package store

import "github.com/asrinfopro/vigil/internal/db"

type Host = db.Host
type ServiceGroup = db.ServiceGroup
type ServiceDefinition = db.ServiceDefinition
type HostExpectation = db.HostExpectation
type HostAlias = db.HostAlias
type CheckLatest = db.CheckLatest
type GapEntry = db.GapEntry
type ActiveCheckLatest = db.ActiveCheckLatest
type Sentinel = db.Sentinel
type SentinelAssignment = db.SentinelAssignment
type DiscoveredHost = db.DiscoveredHost
type AuditLogEntry = db.AuditLogEntry
type APIToken = db.APIToken
type ActiveCheck = db.ActiveCheck
type ActiveCheckResult = db.ActiveCheckResult
type SentinelExclusion = db.SentinelExclusion
type NotificationChannel = db.NotificationChannel
type Incident = db.Incident
type ServiceAvailability = db.ServiceAvailability
type ActiveCheckHistoryPoint = db.ActiveCheckHistoryPoint
type Tag = db.Tag
type HostMetric = db.HostMetric
type CheckSummary = db.CheckSummary
type DashboardSummary = db.DashboardSummary
type GroupSummary = db.GroupSummary
