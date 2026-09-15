package api

import (
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
)

// Keep this explicit until collection freshness is configurable per group.
const groupPeerFreshness = 180 * time.Second

type PeerMetricState struct {
	Status    string
	Label     string
	Message   string
	UpdatedAt time.Time
}

type GroupHostMonitoring struct {
	Host              db.Host
	Collector         PeerMetricState
	DatabaseCollector PeerMetricState
}

type GroupPeerRow struct {
	Host      db.Host
	Collector PeerMetricState
	Cells     []PeerMetricState
}

type GroupPeerMatrix struct {
	Columns          []db.Host
	Rows             []GroupPeerRow
	FreshnessSeconds int
	ObservedAt       time.Time
	Healthy          int
	Expected         int
}

type groupMonitoringStore interface {
	ListHosts(tag, search, groupName string) ([]db.Host, error)
	GetHostMetrics(hostID int64) ([]db.HostMetric, error)
}

func loadGroupMonitoring(st groupMonitoringStore, group db.ServiceGroup, now time.Time) ([]GroupHostMonitoring, *GroupPeerMatrix, error) {
	hosts, peers, _, err := loadGroupMonitoringWithDatabases(st, group, now)
	return hosts, peers, err
}

func loadGroupMonitoringWithDatabases(st groupMonitoringStore, group db.ServiceGroup, now time.Time) ([]GroupHostMonitoring, *GroupPeerMatrix, *GroupDatabaseMatrix, error) {
	hosts, err := st.ListHosts("", "", group.Name)
	if err != nil {
		return nil, nil, nil, err
	}
	// Use the store's group filter and retain the ID boundary explicitly: never
	// infer membership from hostname, tags, services or a similar group name.
	members := make([]db.Host, 0, len(hosts))
	for _, host := range hosts {
		if host.GroupID != nil && *host.GroupID == group.ID {
			members = append(members, host)
		}
	}
	sort.Slice(members, func(i, j int) bool {
		left, right := normalizePeerHostname(members[i].Hostname), normalizePeerHostname(members[j].Hostname)
		if left == right {
			return members[i].ID < members[j].ID
		}
		return left < right
	})
	matrix := &GroupPeerMatrix{
		Columns: members, FreshnessSeconds: int(groupPeerFreshness.Seconds()),
		ObservedAt: now.UTC(), Expected: len(members) * (len(members) - 1),
	}
	groupHosts := make([]GroupHostMonitoring, 0, len(members))
	databaseSnapshots := make(map[int64]databaseHostSnapshot, len(members))
	for _, host := range members {
		row := GroupPeerRow{Host: host, Collector: missingPeerMetric(), Cells: make([]PeerMetricState, 0, len(members))}
		metrics, metricErr := st.GetHostMetrics(host.ID)
		databaseSnapshots[host.ID] = indexDatabaseMetrics(metrics, metricErr, now)
		if metricErr != nil {
			slog.Error("web: failed to load group host monitoring", "host_id", host.ID, "error", metricErr)
			row.Collector = unavailablePeerMetric()
		}
		peers := make(map[string]db.HostMetric)
		var collector *db.HostMetric
		if metricErr == nil {
			for _, metric := range metrics {
				switch metric.MetricName {
				case "exchange_peer_collector_health":
					if collector == nil || preferPeerMetric(metric, *collector, now) {
						copy := metric
						collector = &copy
					}
				case "exchange_peer_reachable":
					peer := normalizePeerHostname(metric.Labels["peer"])
					if peer == "" {
						continue
					}
					if existing, ok := peers[peer]; !ok || preferPeerMetric(metric, existing, now) {
						peers[peer] = metric
					}
				}
			}
			if collector != nil {
				row.Collector = peerMetricState(*collector, now)
			}
		}
		for _, destination := range members {
			cell := missingPeerMetric()
			switch {
			case host.ID == destination.ID:
				cell = PeerMetricState{Status: "self", Label: "—", Message: "Same host; no peer probe expected"}
			case metricErr != nil:
				cell = unavailablePeerMetric()
			default:
				if metric, ok := peers[normalizePeerHostname(destination.Hostname)]; ok {
					cell = peerMetricState(metric, now)
				}
			}
			if cell.Status == "ok" {
				matrix.Healthy++
			}
			row.Cells = append(row.Cells, cell)
		}
		groupHosts = append(groupHosts, GroupHostMonitoring{Host: host, Collector: row.Collector, DatabaseCollector: databaseSnapshots[host.ID].Collector})
		matrix.Rows = append(matrix.Rows, row)
	}
	if len(members) < 2 {
		matrix = nil
	}
	return groupHosts, matrix, buildGroupDatabaseMatrix(members, databaseSnapshots, now), nil
}

func normalizePeerHostname(hostname string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))
}

func missingPeerMetric() PeerMetricState {
	return PeerMetricState{Status: "missing", Label: "No data", Message: "No result received for this collector or direction"}
}

func unavailablePeerMetric() PeerMetricState {
	return PeerMetricState{Status: "error", Label: "Unavailable", Message: "Monitoring data could not be loaded"}
}

func peerMetricState(metric db.HostMetric, now time.Time) PeerMetricState {
	state := PeerMetricState{Message: metric.Message, UpdatedAt: metric.UpdatedAt.UTC()}
	switch {
	case metric.UpdatedAt.IsZero() || now.Sub(metric.UpdatedAt) > groupPeerFreshness:
		state.Status, state.Label = "stale", "Stale"
		state.Message = "Result older than 180 seconds; last reported status: " + metric.Status
		if metric.Message != "" {
			state.Message += ". " + metric.Message
		}
	case metric.UpdatedAt.After(now.Add(time.Minute)):
		state.Status, state.Label = "unknown", "Unknown"
		state.Message = "Result timestamp is in the future; freshness cannot be established"
	case metric.Status == "critical":
		state.Status, state.Label = "critical", "Down"
	case metric.Status == "warning":
		state.Status, state.Label = "warning", "Warning"
	case metric.Status == "ok" && metric.MetricValue == 1:
		state.Status, state.Label = "ok", "OK"
	default:
		state.Status, state.Label = "unknown", "Unknown"
		state.Message = "Unrecognized or inconsistent result; success cannot be established"
		if metric.Message != "" {
			state.Message += ". " + metric.Message
		}
	}
	return state
}

// Case/trailing-dot variants may have separate persisted label sets. Use the
// newest observation; on a timestamp tie prefer a non-healthy state, not green.
func preferPeerMetric(candidate, existing db.HostMetric, now time.Time) bool {
	if !candidate.UpdatedAt.Equal(existing.UpdatedAt) {
		return candidate.UpdatedAt.After(existing.UpdatedAt)
	}
	rank := map[string]int{"ok": 0, "warning": 1, "critical": 2, "stale": 3, "unknown": 4}
	candidateRank, existingRank := rank[peerMetricState(candidate, now).Status], rank[peerMetricState(existing, now).Status]
	if candidateRank != existingRank {
		return candidateRank > existingRank
	}
	return candidate.ID > existing.ID
}
