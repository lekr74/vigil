package store

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

type ActiveCheckResultMeta struct {
	HostID int64
}

type ActiveCheckAvailability struct {
	HostID    int64
	UptimePct float64
}

type ActiveCheckHistoryBackend interface {
	Close() error
	InsertActiveCheckResult(r *ActiveCheckResult, meta ActiveCheckResultMeta) error
	GetLastActiveCheckResult(checkID int64) (*ActiveCheckResult, error)
	ListActiveCheckResults(checkID int64, limit int) ([]ActiveCheckResult, error)
	GetLastActiveCheckResultPerSource(checkID int64) ([]ActiveCheckResult, error)
	PurgeOldActiveCheckResults(days, batchSize int) (int64, error)
	GetActiveCheckHistory(checkID int64, since time.Time) ([]ActiveCheckHistoryPoint, error)
	GetServiceAvailability(since time.Time, enabledCheckIDs []int64) ([]ActiveCheckAvailability, error)
}

type CompositeStore struct {
	OpenedStore
	activeCheckHistory ActiveCheckHistoryBackend
}

func NewCompositeStore(base OpenedStore, activeCheckHistory ActiveCheckHistoryBackend) *CompositeStore {
	return &CompositeStore{
		OpenedStore:        base,
		activeCheckHistory: activeCheckHistory,
	}
}

func (s *CompositeStore) Close() error {
	var err error
	if s.activeCheckHistory != nil {
		err = errors.Join(err, s.activeCheckHistory.Close())
	}
	if s.OpenedStore != nil {
		err = errors.Join(err, s.OpenedStore.Close())
	}
	return err
}

func (s *CompositeStore) InsertActiveCheckResult(r *ActiveCheckResult) error {
	meta, err := s.loadActiveCheckResultMeta(r.CheckID)
	if err != nil {
		return err
	}
	return s.activeCheckHistory.InsertActiveCheckResult(r, meta)
}

func (s *CompositeStore) GetLastActiveCheckResult(checkID int64) (*ActiveCheckResult, error) {
	return s.activeCheckHistory.GetLastActiveCheckResult(checkID)
}

func (s *CompositeStore) ListActiveCheckResults(checkID int64, limit int) ([]ActiveCheckResult, error) {
	return s.activeCheckHistory.ListActiveCheckResults(checkID, limit)
}

func (s *CompositeStore) GetLastActiveCheckResultPerSource(checkID int64) ([]ActiveCheckResult, error) {
	return s.activeCheckHistory.GetLastActiveCheckResultPerSource(checkID)
}

func (s *CompositeStore) CountChecksRunSince(since time.Time) (int, error) {
	backend, ok := s.activeCheckHistory.(interface {
		CountChecksRunSince(time.Time) (int, error)
	})
	if !ok {
		return 0, fmt.Errorf("store: active check history backend does not support recent check counts")
	}
	return backend.CountChecksRunSince(since)
}

func (s *CompositeStore) PurgeOldActiveCheckResults(days, batchSize int) (int64, error) {
	return s.activeCheckHistory.PurgeOldActiveCheckResults(days, batchSize)
}

func (s *CompositeStore) GetActiveCheckHistory(checkID int64, since time.Time) ([]ActiveCheckHistoryPoint, error) {
	return s.activeCheckHistory.GetActiveCheckHistory(checkID, since)
}

func (s *CompositeStore) GetServiceAvailability(since time.Time) ([]ServiceAvailability, error) {
	checks, err := s.ListActiveChecks()
	if err != nil {
		return nil, fmt.Errorf("store: list active checks for availability: %w", err)
	}

	enabledCheckIDs := make([]int64, 0, len(checks))
	for _, check := range checks {
		if check.Enabled {
			enabledCheckIDs = append(enabledCheckIDs, check.ID)
		}
	}
	if len(enabledCheckIDs) == 0 {
		return []ServiceAvailability{}, nil
	}

	availability, err := s.activeCheckHistory.GetServiceAvailability(since, enabledCheckIDs)
	if err != nil {
		return nil, err
	}
	if len(availability) == 0 {
		return []ServiceAvailability{}, nil
	}

	hosts, err := s.ListHosts("", "", "")
	if err != nil {
		return nil, fmt.Errorf("store: list hosts for availability mapping: %w", err)
	}
	hostByID := make(map[int64]Host, len(hosts))
	for _, host := range hosts {
		hostByID[host.ID] = host
	}

	groups, err := s.ListServiceGroups()
	if err != nil {
		return nil, fmt.Errorf("store: list groups for availability mapping: %w", err)
	}
	groupNames := make(map[int64]string, len(groups))
	for _, group := range groups {
		groupNames[group.ID] = group.Name
	}

	result := make([]ServiceAvailability, 0, len(availability))
	for _, row := range availability {
		host, ok := hostByID[row.HostID]
		if !ok {
			continue
		}

		groupName := ""
		if host.GroupID != nil {
			groupName = groupNames[*host.GroupID]
		}

		result = append(result, ServiceAvailability{
			ServiceID:   host.ID,
			ServiceName: host.Hostname,
			GroupName:   groupName,
			UptimePct:   row.UptimePct,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].ServiceName == result[j].ServiceName {
			return result[i].ServiceID < result[j].ServiceID
		}
		return result[i].ServiceName < result[j].ServiceName
	})

	return result, nil
}

func (s *CompositeStore) loadActiveCheckResultMeta(checkID int64) (ActiveCheckResultMeta, error) {
	check, err := s.GetActiveCheck(checkID)
	if err != nil {
		return ActiveCheckResultMeta{}, fmt.Errorf("store: get active check for history metadata: %w", err)
	}
	if check == nil {
		return ActiveCheckResultMeta{}, fmt.Errorf("store: active check %d not found", checkID)
	}

	return ActiveCheckResultMeta{HostID: check.HostID}, nil
}
