package api

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
)

var databaseNamePattern = regexp.MustCompile(`(?i)^DB[0-9]+$`)

const (
	databaseMarker         = "exchange_db_collector_health"
	databaseInventoryCount = "exchange_db_inventory_count"
	databaseExpected       = "exchange_db_copy_expected"
	databaseState          = "exchange_db_copy_state"
	databaseCopyQueue      = "exchange_db_copy_queue_length"
	databaseReplayQueue    = "exchange_db_replay_queue_length"
)

type DatabaseCopyCell struct {
	PeerMetricState
	Expected    bool
	Complete    bool
	StateName   string
	StateCode   int
	CopyQueue   *float64
	ReplayQueue *float64
}

func (cell DatabaseCopyCell) CopyQueueText() string {
	if cell.CopyQueue == nil {
		return "—"
	}
	return fmt.Sprintf("%.0f", *cell.CopyQueue)
}

func (cell DatabaseCopyCell) ReplayQueueText() string {
	if cell.ReplayQueue == nil {
		return "—"
	}
	return fmt.Sprintf("%.0f", *cell.ReplayQueue)
}

type GroupDatabaseRow struct {
	PeerMetricState
	Database       string
	Cells          []DatabaseCopyCell
	ActiveHost     *db.Host
	ExpectedCopies int
}

type GroupDatabaseMatrix struct {
	Columns          []db.Host
	Rows             []GroupDatabaseRow
	ObservedAt       time.Time
	FreshnessSeconds int
	Healthy          int
	Total            int
}

type databaseHostSnapshot struct {
	Collector PeerMetricState
	Marker    *db.HostMetric
	Metrics   map[string]map[string]db.HostMetric
	Complete  bool
}

func databaseFreshness(metric *db.HostMetric, now time.Time) *PeerMetricState {
	if metric == nil {
		return &PeerMetricState{Status: "missing", Label: "No data", Message: "Database metric has not been received"}
	}
	if metric.UpdatedAt.IsZero() || now.Sub(metric.UpdatedAt) > groupPeerFreshness {
		return &PeerMetricState{Status: "stale", Label: "Stale", Message: "Database observation is older than 180 seconds", UpdatedAt: metric.UpdatedAt.UTC()}
	}
	if metric.UpdatedAt.After(now) {
		return &PeerMetricState{Status: "unknown", Label: "Unknown", Message: "Database observation timestamp is in the future", UpdatedAt: metric.UpdatedAt.UTC()}
	}
	return nil
}

func selectDatabaseMetric(current *db.HostMetric, next db.HostMetric) *db.HostMetric {
	if current == nil || next.UpdatedAt.After(current.UpdatedAt) {
		copy := next
		return &copy
	}
	if next.UpdatedAt.Equal(current.UpdatedAt) && (next.Status != current.Status || next.MetricValue != current.MetricValue) {
		copy := *current
		copy.Status = "unknown"
		copy.Message = "Conflicting database observations in the same collection"
		return &copy
	}
	return current
}

func indexDatabaseMetrics(metrics []db.HostMetric, loadErr error, now time.Time) databaseHostSnapshot {
	snapshot := databaseHostSnapshot{Metrics: make(map[string]map[string]db.HostMetric)}
	if loadErr != nil {
		snapshot.Collector = unavailablePeerMetric()
		return snapshot
	}
	var count *db.HostMetric
	for _, metric := range metrics {
		switch metric.MetricName {
		case databaseMarker:
			snapshot.Marker = selectDatabaseMetric(snapshot.Marker, metric)
		case databaseInventoryCount:
			count = selectDatabaseMetric(count, metric)
		case databaseExpected, databaseState, databaseCopyQueue, databaseReplayQueue:
			name := metric.Labels["database"]
			if !databaseNamePattern.MatchString(name) {
				continue
			}
			name = strings.ToUpper(name)
			if snapshot.Metrics[name] == nil {
				snapshot.Metrics[name] = make(map[string]db.HostMetric)
			}
			if current, ok := snapshot.Metrics[name][metric.MetricName]; ok {
				snapshot.Metrics[name][metric.MetricName] = *selectDatabaseMetric(&current, metric)
			} else {
				snapshot.Metrics[name][metric.MetricName] = metric
			}
		}
	}
	if problem := databaseFreshness(snapshot.Marker, now); problem != nil {
		snapshot.Collector = *problem
		return snapshot
	}
	marker := snapshot.Marker
	snapshot.Collector = PeerMetricState{Status: "error", Label: "Collection failed", Message: marker.Message, UpdatedAt: marker.UpdatedAt.UTC()}
	if marker.Status != "ok" || marker.MetricValue != 1 {
		return snapshot
	}
	if problem := databaseFreshness(count, now); problem != nil {
		snapshot.Collector = *problem
		snapshot.Collector.Message = "Complete database inventory count is unavailable. " + problem.Message
		return snapshot
	}
	if count.Status != "ok" || !validDatabaseCount(count.MetricValue) || !count.UpdatedAt.Equal(marker.UpdatedAt) {
		snapshot.Collector = PeerMetricState{Status: "unknown", Label: "Incomplete", Message: "Database inventory count is invalid or from a different collection", UpdatedAt: marker.UpdatedAt.UTC()}
		return snapshot
	}
	observed := 0
	for _, names := range snapshot.Metrics {
		if expected, ok := names[databaseExpected]; ok && expected.UpdatedAt.Equal(marker.UpdatedAt) && expected.Status == "ok" && (expected.MetricValue == 0 || expected.MetricValue == 1) {
			observed++
		}
	}
	if float64(observed) != count.MetricValue {
		snapshot.Collector = PeerMetricState{Status: "unknown", Label: "Incomplete", Message: fmt.Sprintf("Inventory declares %.0f DBx databases but %d current placements were received", count.MetricValue, observed), UpdatedAt: marker.UpdatedAt.UTC()}
		return snapshot
	}
	for _, names := range snapshot.Metrics {
		expected, ok := names[databaseExpected]
		if !ok || !expected.UpdatedAt.Equal(marker.UpdatedAt) {
			continue
		}
		if expected.MetricValue == 0 {
			for _, name := range []string{databaseState, databaseCopyQueue, databaseReplayQueue} {
				if metric, exists := names[name]; exists && metric.UpdatedAt.Equal(marker.UpdatedAt) {
					snapshot.Collector = PeerMetricState{Status: "unknown", Label: "Incomplete", Message: "Database inventory declares no configured copy but reports copy data in the same collection", UpdatedAt: marker.UpdatedAt.UTC()}
					return snapshot
				}
			}
			continue
		}
		for _, name := range []string{databaseState, databaseCopyQueue, databaseReplayQueue} {
			if _, issue := databaseBatchMetric(names, name, marker, now); issue != nil {
				snapshot.Collector = *issue
				snapshot.Collector.Message = "Configured copy collection is incomplete. " + issue.Message
				return snapshot
			}
		}
	}
	snapshot.Complete = true
	snapshot.Collector = PeerMetricState{Status: "ok", Label: "Collected", Message: fmt.Sprintf("%.0f DBx databases inventoried; copy health shown separately", count.MetricValue), UpdatedAt: marker.UpdatedAt.UTC()}
	return snapshot
}

func validDatabaseCount(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value == math.Trunc(value)
}

func databaseBatchMetric(metrics map[string]db.HostMetric, name string, marker *db.HostMetric, now time.Time) (*db.HostMetric, *PeerMetricState) {
	metric, ok := metrics[name]
	if !ok {
		return nil, &PeerMetricState{Status: "missing", Label: "Incomplete", Message: "This collection is missing " + name}
	}
	if problem := databaseFreshness(&metric, now); problem != nil {
		return nil, problem
	}
	if marker == nil || !metric.UpdatedAt.Equal(marker.UpdatedAt) {
		return nil, &PeerMetricState{Status: "unknown", Label: "Incomplete", Message: "Database metrics come from different collections", UpdatedAt: metric.UpdatedAt.UTC()}
	}
	return &metric, nil
}

var databaseStateNames = map[int]string{
	0: "Unknown", 1: "Mounted", 2: "Healthy", 3: "Failed", 4: "Suspended", 5: "FailedAndSuspended",
	6: "DisconnectedAndHealthy", 7: "DisconnectedAndResynchronizing", 8: "Seeding", 9: "SeedingSource",
	10: "Initializing", 11: "Resynchronizing", 12: "Dismounted", 13: "ServiceDown", 14: "NonExchangeReplication", 15: "Misconfigured",
}

func databaseCell(snapshot databaseHostSnapshot, name string, now time.Time) DatabaseCopyCell {
	cell := DatabaseCopyCell{PeerMetricState: snapshot.Collector}
	if !snapshot.Complete {
		return cell
	}
	metrics := snapshot.Metrics[name]
	expected, problem := databaseBatchMetric(metrics, databaseExpected, snapshot.Marker, now)
	if problem != nil {
		cell.PeerMetricState = *problem
		return cell
	}
	if expected.Status != "ok" || (expected.MetricValue != 0 && expected.MetricValue != 1) {
		cell.PeerMetricState = PeerMetricState{Status: "unknown", Label: "Unknown", Message: "Configured placement is invalid", UpdatedAt: expected.UpdatedAt.UTC()}
		return cell
	}
	cell.UpdatedAt = expected.UpdatedAt.UTC()
	if expected.MetricValue == 0 {
		cell.Complete = true
		cell.Status, cell.Label, cell.Message = "not_configured", "Not configured", "This current complete inventory confirms no local copy is configured"
		return cell // Historical state/queue rows must never override a current expected=0.
	}
	cell.Expected = true
	state, problem := databaseBatchMetric(metrics, databaseState, snapshot.Marker, now)
	if problem != nil {
		cell.PeerMetricState = *problem
		return cell
	}
	code := int(state.MetricValue)
	stateName, recognized := databaseStateNames[code]
	if !recognized || !validDatabaseCount(state.MetricValue) {
		cell.Status, cell.Label, cell.Message = "unknown", "Unknown", "Unrecognized database copy state"
		return cell
	}
	cell.StateCode, cell.StateName = code, stateName
	cell.Message = state.Message
	cell.Status, cell.Label = "critical", stateName
	if code == 1 || code == 2 {
		if state.Status != "ok" {
			cell.Status, cell.Label, cell.Message = "unknown", "Unknown", "Copy state and reported status are inconsistent"
			return cell
		}
		cell.Status = "ok"
		if code == 1 {
			cell.Label = "Active · Mounted"
		} else {
			cell.Label = "Passive · Healthy"
		}
	}
	for _, queueName := range []string{databaseCopyQueue, databaseReplayQueue} {
		queue, issue := databaseBatchMetric(metrics, queueName, snapshot.Marker, now)
		if issue != nil {
			cell.PeerMetricState = *issue
			return cell
		}
		if !validDatabaseCount(queue.MetricValue) || (queue.Status != "ok" && queue.Status != "warning" && queue.Status != "critical") {
			cell.Status, cell.Label, cell.Message = "unknown", "Unknown", "Database queue observation is invalid"
			return cell
		}
		value := queue.MetricValue
		if queueName == databaseCopyQueue {
			cell.CopyQueue = &value
		} else {
			cell.ReplayQueue = &value
		}
		if cell.Status == "ok" && queue.Status != "ok" {
			cell.Status = queue.Status
			cell.Message += ". " + queue.Message
		} else if cell.Status == "warning" && queue.Status == "critical" {
			cell.Status = "critical"
		}
	}
	cell.Complete = true
	return cell
}

func buildGroupDatabaseMatrix(hosts []db.Host, snapshots map[int64]databaseHostSnapshot, now time.Time) *GroupDatabaseMatrix {
	if len(hosts) == 0 {
		return nil
	}
	matrix := &GroupDatabaseMatrix{Columns: hosts, ObservedAt: now.UTC(), FreshnessSeconds: int(groupPeerFreshness.Seconds())}
	names := make(map[string]struct{})
	for _, snapshot := range snapshots {
		for name, metrics := range snapshot.Metrics {
			// A complete inventory count permits removal of retired DBs. For a
			// failed/old collector keep its last names so it cannot disappear green.
			if snapshot.Complete {
				expected, ok := metrics[databaseExpected]
				if !ok || !expected.UpdatedAt.Equal(snapshot.Marker.UpdatedAt) {
					continue
				}
			}
			names[name] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	sort.Slice(ordered, func(i, j int) bool {
		left, errLeft := strconv.ParseUint(ordered[i][2:], 10, 64)
		right, errRight := strconv.ParseUint(ordered[j][2:], 10, 64)
		if errLeft == nil && errRight == nil && left != right {
			return left < right
		}
		return ordered[i] < ordered[j]
	})
	for _, name := range ordered {
		row := GroupDatabaseRow{Database: name, PeerMetricState: PeerMetricState{Status: "unknown", Label: "Incomplete", Message: "Current state cannot be established for every configured copy"}}
		complete, healthy, warning, critical := true, true, false, false
		var active []db.Host
		for _, host := range hosts {
			cell := databaseCell(snapshots[host.ID], name, now)
			row.Cells = append(row.Cells, cell)
			complete = complete && cell.Complete
			if cell.Expected {
				row.ExpectedCopies++
			}
			if cell.Expected && cell.Status != "ok" {
				healthy = false
			}
			if cell.Status == "warning" {
				warning = true
			}
			if cell.Status == "critical" {
				critical = true
			}
			if cell.Complete && cell.StateCode == 1 && cell.Expected {
				active = append(active, host)
			}
			if row.UpdatedAt.IsZero() || (!cell.UpdatedAt.IsZero() && cell.UpdatedAt.Before(row.UpdatedAt)) {
				row.UpdatedAt = cell.UpdatedAt
			}
		}
		if complete && row.ExpectedCopies > 0 {
			switch {
			case len(active) == 0:
				row.Status, row.Label, row.Message = "critical", "No active copy", "All placements are current but no copy is Mounted"
			case len(active) > 1:
				row.Status, row.Label, row.Message = "critical", "Multiple active copies", "More than one current copy is reported Mounted; verify Exchange state"
			default:
				row.ActiveHost = &active[0]
				if healthy {
					row.Status, row.Label, row.Message = "ok", "Healthy", "Exactly one active copy; all configured copies and queues are current and healthy"
					matrix.Healthy++
				} else if warning && !critical {
					row.Status, row.Label, row.Message = "warning", "Attention", "An active copy is identified; at least one copy or queue needs attention"
				} else {
					row.Status, row.Label, row.Message = "critical", "Unhealthy", "An active copy is identified; at least one configured copy is unhealthy"
				}
			}
		} else if complete {
			row.Message = "No copy is configured on any host in this group"
		}
		matrix.Rows = append(matrix.Rows, row)
	}
	matrix.Total = len(matrix.Rows)
	return matrix
}
