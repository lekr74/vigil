package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

func (s *PostgresStore) CreateActiveCheck(ac *ActiveCheck) error {
	err := s.queryRow(
		`INSERT INTO active_checks (host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, notify_urls, notify_down_threshold, notify_up_threshold)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		ac.HostID, ac.ServiceID, ac.PluginType, ac.Target, string(ac.Config), ac.Conditions, ac.CheckInterval, ac.Timeout, ac.Enabled,
		ac.NotifyURLs, ac.NotifyDownThreshold, ac.NotifyUpThreshold,
	).Scan(&ac.ID)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: active check already exists for this host/plugin/target combination")
		}
		return fmt.Errorf("store: create active check: %w", err)
	}
	return nil
}

func (s *PostgresStore) GetActiveCheck(id int64) (*ActiveCheck, error) {
	ac := &ActiveCheck{}
	var configStr string
	err := s.queryRow(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks WHERE id = ?`,
		id,
	).Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get active check: %w", err)
	}
	ac.Config = json.RawMessage(configStr)
	return ac, nil
}

func (s *PostgresStore) ListActiveChecks() ([]ActiveCheck, error) {
	rows, err := s.query(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks ORDER BY id`,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list active checks: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var ac ActiveCheck
		var configStr string
		if err := rows.Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold); err != nil {
			return nil, fmt.Errorf("store: scan active check: %w", err)
		}
		ac.Config = json.RawMessage(configStr)
		checks = append(checks, ac)
	}
	return checks, nil
}

func (s *PostgresStore) ListActiveChecksByHost(hostID int64) ([]ActiveCheck, error) {
	rows, err := s.query(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks WHERE host_id = ? ORDER BY id`,
		hostID,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list active checks by host: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var ac ActiveCheck
		var configStr string
		if err := rows.Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold); err != nil {
			return nil, fmt.Errorf("store: scan active check: %w", err)
		}
		ac.Config = json.RawMessage(configStr)
		checks = append(checks, ac)
	}
	return checks, nil
}

func (s *PostgresStore) ListActiveChecksByService(serviceID int64) ([]ActiveCheck, error) {
	rows, err := s.query(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks WHERE service_id = ? ORDER BY id`,
		serviceID,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list active checks by service: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var ac ActiveCheck
		var configStr string
		if err := rows.Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold); err != nil {
			return nil, fmt.Errorf("store: scan active check: %w", err)
		}
		ac.Config = json.RawMessage(configStr)
		checks = append(checks, ac)
	}
	return checks, nil
}

func (s *PostgresStore) ListDueActiveChecks() ([]ActiveCheck, error) {
	rows, err := s.query(
		`SELECT ac.id, ac.host_id, ac.service_id, ac.plugin_type, ac.target, ac.config, ac.conditions, ac.check_interval, ac.timeout, ac.enabled, ac.next_run_at, ac.created_at, ac.updated_at, ac.notify_urls, ac.notify_down_threshold, ac.notify_up_threshold, h.hostname
		 FROM active_checks ac
		 JOIN hosts h ON h.id = ac.host_id
		 WHERE ac.enabled = true AND ac.next_run_at <= datetime('now') ORDER BY ac.next_run_at`,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list due active checks: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var ac ActiveCheck
		var configStr string
		if err := rows.Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold, &ac.Hostname); err != nil {
			return nil, fmt.Errorf("store: scan due active check: %w", err)
		}
		ac.Config = json.RawMessage(configStr)
		checks = append(checks, ac)
	}
	return checks, nil
}

func (s *PostgresStore) UpdateActiveCheck(ac *ActiveCheck) error {
	result, err := s.exec(
		`UPDATE active_checks SET host_id = ?, service_id = ?, plugin_type = ?, target = ?, config = ?, conditions = ?, check_interval = ?, timeout = ?, enabled = ?, notify_urls = ?, notify_down_threshold = ?, notify_up_threshold = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		ac.HostID, ac.ServiceID, ac.PluginType, ac.Target, string(ac.Config), ac.Conditions, ac.CheckInterval, ac.Timeout, ac.Enabled, ac.NotifyURLs, ac.NotifyDownThreshold, ac.NotifyUpThreshold, ac.ID,
	)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: active check already exists for this host/plugin/target combination")
		}
		return fmt.Errorf("store: update active check: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) DeleteActiveCheck(id int64) error {
	result, err := s.exec("DELETE FROM active_checks WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("store: delete active check: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) UpdateNextRunAt(id int64, intervalSec int) error {
	if _, err := s.exec(
		`UPDATE active_checks SET next_run_at = datetime('now', ? || ' seconds') WHERE id = ?`,
		fmt.Sprintf("+%d", intervalSec), id,
	); err != nil {
		return fmt.Errorf("store: update next_run_at: %w", err)
	}
	return nil
}

func (s *PostgresStore) InsertActiveCheckResult(r *ActiveCheckResult) error {
	err := s.queryRow(
		`INSERT INTO active_check_results (check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met)
		 VALUES (?, ?, CURRENT_TIMESTAMP, ?, ?, ?, ?, ?) RETURNING id`,
		r.CheckID, r.SentinelID, r.Status, r.LatencyMs, r.Message, string(r.Details), r.ConditionsMet,
	).Scan(&r.ID)
	if err != nil {
		return fmt.Errorf("store: insert active check result: %w", err)
	}
	return nil
}

func (s *PostgresStore) GetLastActiveCheckResult(checkID int64) (*ActiveCheckResult, error) {
	result := &ActiveCheckResult{}
	var detailsStr *string
	err := s.queryRow(
		`SELECT id, check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met
		 FROM active_check_results WHERE check_id = ? ORDER BY timestamp DESC LIMIT 1`,
		checkID,
	).Scan(&result.ID, &result.CheckID, &result.SentinelID, &result.Timestamp, &result.Status, &result.LatencyMs, &result.Message, &detailsStr, &result.ConditionsMet)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get last active check result: %w", err)
	}
	if detailsStr != nil {
		result.Details = json.RawMessage(*detailsStr)
	}
	return result, nil
}

func (s *PostgresStore) ListActiveCheckResults(checkID int64, limit int) ([]ActiveCheckResult, error) {
	rows, err := s.query(
		`SELECT id, check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met
		 FROM active_check_results WHERE check_id = ? ORDER BY timestamp DESC LIMIT ?`,
		checkID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list active check results: %w", err)
	}
	defer rows.Close()

	var results []ActiveCheckResult
	for rows.Next() {
		var result ActiveCheckResult
		var detailsStr *string
		if err := rows.Scan(&result.ID, &result.CheckID, &result.SentinelID, &result.Timestamp, &result.Status, &result.LatencyMs, &result.Message, &detailsStr, &result.ConditionsMet); err != nil {
			return nil, fmt.Errorf("store: scan active check result: %w", err)
		}
		if detailsStr != nil {
			result.Details = json.RawMessage(*detailsStr)
		}
		results = append(results, result)
	}
	return results, nil
}

func (s *PostgresStore) GetLastActiveCheckResultPerSource(checkID int64) ([]ActiveCheckResult, error) {
	rows, err := s.query(
		`SELECT r.id, r.check_id, r.sentinel_id, r.timestamp, r.status, r.latency_ms, r.message, r.details, r.conditions_met
		 FROM active_check_results r
		 INNER JOIN (
		     SELECT COALESCE(sentinel_id, 0) AS src, MAX(id) AS max_id
		     FROM active_check_results
		     WHERE check_id = ?
		     GROUP BY COALESCE(sentinel_id, 0)
		 ) latest ON r.id = latest.max_id
		 ORDER BY r.sentinel_id NULLS FIRST`,
		checkID,
	)
	if err != nil {
		return nil, fmt.Errorf("store: get last results per source: %w", err)
	}
	defer rows.Close()

	var results []ActiveCheckResult
	for rows.Next() {
		var result ActiveCheckResult
		var detailsStr *string
		if err := rows.Scan(&result.ID, &result.CheckID, &result.SentinelID, &result.Timestamp, &result.Status, &result.LatencyMs, &result.Message, &detailsStr, &result.ConditionsMet); err != nil {
			return nil, fmt.Errorf("store: scan result per source: %w", err)
		}
		if detailsStr != nil {
			result.Details = json.RawMessage(*detailsStr)
		}
		results = append(results, result)
	}
	return results, nil
}

func (s *PostgresStore) PurgeOldActiveCheckResults(days, batchSize int) (int64, error) {
	var totalDeleted int64
	for {
		result, err := s.exec(`DELETE FROM active_check_results WHERE id IN (
			SELECT id FROM active_check_results WHERE timestamp < datetime('now', ? || ' days') LIMIT ?
		)`, fmt.Sprintf("-%d", days), batchSize)
		if err != nil {
			return totalDeleted, fmt.Errorf("store: purge old active check results: %w", err)
		}
		rows, _ := result.RowsAffected()
		totalDeleted += rows
		if rows < int64(batchSize) {
			break
		}
	}
	return totalDeleted, nil
}

func (s *PostgresStore) CreateAPIToken(name, tokenHash, username string, expiresAt *time.Time) (int64, error) {
	var id int64
	err := s.queryRow(
		`INSERT INTO api_tokens (name, token_hash, username, expires_at) VALUES (?, ?, ?, ?) RETURNING id`,
		name, tokenHash, username, expiresAt,
	).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

func (s *PostgresStore) ListAPITokens(username string) ([]APIToken, error) {
	rows, err := s.query(
		`SELECT id, name, username, enabled, last_used, created_at, expires_at
		 FROM api_tokens WHERE username = ? ORDER BY created_at DESC`,
		username,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tokens []APIToken
	for rows.Next() {
		var token APIToken
		if err := rows.Scan(&token.ID, &token.Name, &token.Username, &token.Enabled, &token.LastUsed, &token.CreatedAt, &token.ExpiresAt); err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}
	return tokens, nil
}

func (s *PostgresStore) GetAPITokenByHash(tokenHash string) (*APIToken, error) {
	var token APIToken
	err := s.queryRow(
		`SELECT id, name, username, enabled, last_used, created_at, expires_at
		 FROM api_tokens WHERE token_hash = ? AND enabled = true`,
		tokenHash,
	).Scan(&token.ID, &token.Name, &token.Username, &token.Enabled, &token.LastUsed, &token.CreatedAt, &token.ExpiresAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if token.ExpiresAt != nil && token.ExpiresAt.Before(time.Now()) {
		return nil, nil
	}
	return &token, nil
}

func (s *PostgresStore) UpdateAPITokenLastUsed(id int64) error {
	_, err := s.exec(`UPDATE api_tokens SET last_used = ? WHERE id = ?`, time.Now(), id)
	return err
}

func (s *PostgresStore) DeleteAPIToken(id int64, username string) error {
	result, err := s.exec(`DELETE FROM api_tokens WHERE id = ? AND username = ?`, id, username)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) CreateNotificationChannel(nc *NotificationChannel) error {
	err := s.queryRow(
		`INSERT INTO notification_channels (name, type, url, enabled, username) VALUES (?, ?, ?, ?, ?) RETURNING id`,
		nc.Name, nc.Type, nc.URL, nc.Enabled, nc.Username,
	).Scan(&nc.ID)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: channel name already exists")
		}
		return err
	}
	return nil
}

func (s *PostgresStore) GetNotificationChannel(id int64) (*NotificationChannel, error) {
	nc := &NotificationChannel{}
	err := s.queryRow(
		`SELECT id, name, type, url, enabled, username, created_at FROM notification_channels WHERE id = ?`,
		id,
	).Scan(&nc.ID, &nc.Name, &nc.Type, &nc.URL, &nc.Enabled, &nc.Username, &nc.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return nc, err
}

func (s *PostgresStore) ListNotificationChannels(username string) ([]NotificationChannel, error) {
	rows, err := s.query(
		`SELECT id, name, type, url, enabled, username, created_at FROM notification_channels WHERE username = ? ORDER BY name`,
		username,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var channels []NotificationChannel
	for rows.Next() {
		var nc NotificationChannel
		if err := rows.Scan(&nc.ID, &nc.Name, &nc.Type, &nc.URL, &nc.Enabled, &nc.Username, &nc.CreatedAt); err != nil {
			return nil, err
		}
		channels = append(channels, nc)
	}
	return channels, nil
}

func (s *PostgresStore) UpdateNotificationChannel(nc *NotificationChannel) error {
	result, err := s.exec(
		`UPDATE notification_channels SET name = ?, type = ?, url = ?, enabled = ? WHERE id = ? AND username = ?`,
		nc.Name, nc.Type, nc.URL, nc.Enabled, nc.ID, nc.Username,
	)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: channel name already exists")
		}
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) DeleteNotificationChannel(id int64, username string) error {
	result, err := s.exec(`DELETE FROM notification_channels WHERE id = ? AND username = ?`, id, username)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) SetHostChannels(hostID int64, channelIDs []int64) error {
	tx, err := s.begin()
	if err != nil {
		return err
	}
	defer tx.rollback()

	if _, err := tx.exec(`DELETE FROM host_channels WHERE host_id = ?`, hostID); err != nil {
		return err
	}
	for _, chID := range channelIDs {
		if _, err := tx.exec(`INSERT INTO host_channels (host_id, channel_id) VALUES (?, ?)`, hostID, chID); err != nil {
			return err
		}
	}
	return tx.commit()
}

func (s *PostgresStore) ListHostChannelIDs(hostID int64) ([]int64, error) {
	rows, err := s.query(`SELECT channel_id FROM host_channels WHERE host_id = ?`, hostID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *PostgresStore) ListChannelURLsForHost(hostID int64) ([]string, error) {
	rows, err := s.query(
		`SELECT nc.url FROM host_channels hc
		 JOIN notification_channels nc ON nc.id = hc.channel_id
		 WHERE hc.host_id = ? AND nc.enabled = true`,
		hostID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var urls []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			return nil, err
		}
		urls = append(urls, url)
	}
	return urls, nil
}

func (s *PostgresStore) OpenIncident(inc *Incident) error {
	err := s.queryRow(
		`INSERT INTO incidents (type, check_id, host_id, service_id, status, title, message) VALUES (?, ?, ?, ?, 'open', ?, ?) RETURNING id`,
		inc.Type, inc.CheckID, inc.HostID, inc.ServiceID, inc.Title, inc.Message,
	).Scan(&inc.ID)
	if err != nil {
		return fmt.Errorf("store: open incident: %w", err)
	}
	return nil
}

func (s *PostgresStore) ResolveIncidents(checkID int64) error {
	if _, err := s.exec(
		`UPDATE incidents SET status = 'resolved', resolved_at = CURRENT_TIMESTAMP WHERE check_id = ? AND status = 'open'`,
		checkID,
	); err != nil {
		return fmt.Errorf("store: resolve incidents: %w", err)
	}
	return nil
}

func (s *PostgresStore) GetOpenIncidents() ([]Incident, error) {
	rows, err := s.query(
		`SELECT id, type, check_id, host_id, service_id, status, title, message, started_at, resolved_at
		 FROM incidents WHERE status = 'open' ORDER BY started_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("store: get open incidents: %w", err)
	}
	defer rows.Close()
	return scanPostgresIncidents(rows)
}

func (s *PostgresStore) ListIncidents(since time.Time, status string) ([]Incident, error) {
	query := `SELECT id, type, check_id, host_id, service_id, status, title, message, started_at, resolved_at
		FROM incidents WHERE started_at >= ?`
	args := []any{since}
	if status != "" {
		query += " AND status = ?"
		args = append(args, status)
	}
	query += " ORDER BY started_at DESC LIMIT 100"

	rows, err := s.query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list incidents: %w", err)
	}
	defer rows.Close()
	return scanPostgresIncidents(rows)
}

func scanPostgresIncidents(rows *sql.Rows) ([]Incident, error) {
	var incidents []Incident
	for rows.Next() {
		var inc Incident
		if err := rows.Scan(&inc.ID, &inc.Type, &inc.CheckID, &inc.HostID, &inc.ServiceID, &inc.Status, &inc.Title, &inc.Message, &inc.StartedAt, &inc.ResolvedAt); err != nil {
			return nil, fmt.Errorf("store: scan incident: %w", err)
		}
		incidents = append(incidents, inc)
	}
	return incidents, nil
}

func (s *PostgresStore) GetActiveCheckHistory(checkID int64, since time.Time) ([]ActiveCheckHistoryPoint, error) {
	rows, err := s.query(
		`SELECT timestamp, status, latency_ms FROM active_check_results
		 WHERE check_id = ? AND timestamp >= ? ORDER BY timestamp ASC LIMIT 500`,
		checkID, since,
	)
	if err != nil {
		return nil, fmt.Errorf("store: get active check history: %w", err)
	}
	defer rows.Close()

	var points []ActiveCheckHistoryPoint
	for rows.Next() {
		var point ActiveCheckHistoryPoint
		if err := rows.Scan(&point.Timestamp, &point.Status, &point.LatencyMs); err != nil {
			return nil, fmt.Errorf("store: scan history point: %w", err)
		}
		points = append(points, point)
	}
	return points, nil
}

func (s *PostgresStore) GetServiceAvailability(since time.Time) ([]ServiceAvailability, error) {
	rows, err := s.query(`
		SELECT ac.host_id, COALESCE(h.hostname, ''), COALESCE(sg.name, ''),
			ROUND((100.0 * SUM(CASE WHEN r.status = 'up' THEN 1 ELSE 0 END) / NULLIF(COUNT(*), 0))::numeric, 2)::double precision
		FROM active_check_results r
		JOIN active_checks ac ON ac.id = r.check_id
		JOIN hosts h ON h.id = ac.host_id
		LEFT JOIN service_groups sg ON sg.id = h.group_id
		WHERE r.timestamp >= ? AND ac.enabled = true
		GROUP BY ac.host_id, h.hostname, sg.name
		ORDER BY h.hostname
	`, since)
	if err != nil {
		return nil, fmt.Errorf("store: get service availability: %w", err)
	}
	defer rows.Close()

	var avail []ServiceAvailability
	for rows.Next() {
		var sa ServiceAvailability
		if err := rows.Scan(&sa.ServiceID, &sa.ServiceName, &sa.GroupName, &sa.UptimePct); err != nil {
			return nil, fmt.Errorf("store: scan availability: %w", err)
		}
		avail = append(avail, sa)
	}
	return avail, nil
}

func (s *PostgresStore) SetHostTags(hostID int64, tags []Tag) error {
	tx, err := s.begin()
	if err != nil {
		return fmt.Errorf("store: begin tx: %w", err)
	}
	defer tx.rollback()

	if _, err := tx.exec(`DELETE FROM host_tags WHERE host_id = ?`, hostID); err != nil {
		return fmt.Errorf("store: delete host tags: %w", err)
	}
	for _, tag := range tags {
		if tag.Key == "" {
			continue
		}
		if _, err := tx.exec(`INSERT INTO host_tags (host_id, key, value) VALUES (?, ?, ?)`, hostID, tag.Key, tag.Value); err != nil {
			return fmt.Errorf("store: insert host tag: %w", err)
		}
	}
	return tx.commit()
}

func (s *PostgresStore) GetHostTags(hostID int64) ([]Tag, error) {
	rows, err := s.query(`SELECT key, value FROM host_tags WHERE host_id = ? ORDER BY key, value`, hostID)
	if err != nil {
		return nil, fmt.Errorf("store: get host tags: %w", err)
	}
	defer rows.Close()

	var tags []Tag
	for rows.Next() {
		var tag Tag
		if err := rows.Scan(&tag.Key, &tag.Value); err != nil {
			return nil, fmt.Errorf("store: scan host tag: %w", err)
		}
		tags = append(tags, tag)
	}
	return tags, nil
}

func (s *PostgresStore) ListHostsByTag(key, value string) ([]Host, error) {
	rows, err := s.query(`
		SELECT h.id, h.hostname, h.display_name, h.description, h.tags, h.group_id, h.created_at, h.updated_at
		FROM hosts h
		JOIN host_tags ht ON ht.host_id = h.id
		WHERE ht.key = ? AND ht.value = ?
		ORDER BY h.hostname`, key, value)
	if err != nil {
		return nil, fmt.Errorf("store: list hosts by tag: %w", err)
	}
	defer rows.Close()

	var hosts []Host
	for rows.Next() {
		var host Host
		if err := rows.Scan(&host.ID, &host.Hostname, &host.DisplayName, &host.Description, &host.Tags, &host.GroupID, &host.CreatedAt, &host.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan host by tag: %w", err)
		}
		hosts = append(hosts, host)
	}
	return hosts, nil
}

func (s *PostgresStore) ListTagKeys() ([]string, error) {
	rows, err := s.query(`SELECT DISTINCT key FROM host_tags ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("store: list tag keys: %w", err)
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("store: scan tag key: %w", err)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func (s *PostgresStore) ListTagValues(key string) ([]string, error) {
	rows, err := s.query(`SELECT DISTINCT value FROM host_tags WHERE key = ? ORDER BY value`, key)
	if err != nil {
		return nil, fmt.Errorf("store: list tag values: %w", err)
	}
	defer rows.Close()

	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, fmt.Errorf("store: scan tag value: %w", err)
		}
		values = append(values, value)
	}
	return values, nil
}

func (s *PostgresStore) UpsertHostMetric(hostID int64, m *HostMetric) error {
	labelsJSON, err := json.Marshal(m.Labels)
	if err != nil {
		return fmt.Errorf("store: marshal metric labels: %w", err)
	}
	if _, err := s.exec(`
		INSERT INTO host_metrics (host_id, metric_name, metric_value, unit, labels, status, message, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(host_id, metric_name, labels)
		DO UPDATE SET metric_value = excluded.metric_value, unit = excluded.unit,
			status = excluded.status, message = excluded.message, updated_at = CURRENT_TIMESTAMP`,
		hostID, m.MetricName, m.MetricValue, m.Unit, string(labelsJSON), m.Status, m.Message,
	); err != nil {
		return fmt.Errorf("store: upsert host metric: %w", err)
	}
	return nil
}

func (s *PostgresStore) UpsertHostMetrics(hostID int64, metrics []HostMetric) error {
	tx, err := s.begin()
	if err != nil {
		return fmt.Errorf("store: begin tx: %w", err)
	}
	defer tx.rollback()

	stmt, err := tx.prepare(`
		INSERT INTO host_metrics (host_id, metric_name, metric_value, unit, labels, status, message, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(host_id, metric_name, labels)
		DO UPDATE SET metric_value = excluded.metric_value, unit = excluded.unit,
			status = excluded.status, message = excluded.message, updated_at = CURRENT_TIMESTAMP`)
	if err != nil {
		return fmt.Errorf("store: prepare upsert: %w", err)
	}
	defer stmt.Close()

	for _, metric := range metrics {
		labelsJSON, err := json.Marshal(metric.Labels)
		if err != nil {
			return fmt.Errorf("store: marshal metric labels: %w", err)
		}
		if _, err := stmt.Exec(hostID, metric.MetricName, metric.MetricValue, metric.Unit, string(labelsJSON), metric.Status, metric.Message); err != nil {
			return fmt.Errorf("store: upsert host metric %q: %w", metric.MetricName, err)
		}
	}
	return tx.commit()
}

func (s *PostgresStore) GetHostMetrics(hostID int64) ([]HostMetric, error) {
	return s.queryPostgresHostMetrics(`
		SELECT id, host_id, metric_name, metric_value, unit, labels, status, message, updated_at
		FROM host_metrics WHERE host_id = ? ORDER BY metric_name, labels`, hostID)
}

func (s *PostgresStore) GetHostMetricsByName(hostID int64, name string) ([]HostMetric, error) {
	return s.queryPostgresHostMetrics(`
		SELECT id, host_id, metric_name, metric_value, unit, labels, status, message, updated_at
		FROM host_metrics WHERE host_id = ? AND metric_name = ? ORDER BY labels`, hostID, name)
}

func (s *PostgresStore) ListMetricNames() ([]string, error) {
	rows, err := s.query(`SELECT DISTINCT metric_name FROM host_metrics ORDER BY metric_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list metric names: %w", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan metric name: %w", err)
		}
		names = append(names, name)
	}
	return names, nil
}

func (s *PostgresStore) ListMetricsInStatus(status string) ([]HostMetric, error) {
	return s.queryPostgresHostMetrics(`
		SELECT hm.id, hm.host_id, hm.metric_name, hm.metric_value, hm.unit, hm.labels, hm.status, hm.message, hm.updated_at
		FROM host_metrics hm WHERE hm.status = ? ORDER BY hm.updated_at DESC`, status)
}

func (s *PostgresStore) ListMetricAlerts() ([]HostMetric, error) {
	rows, err := s.query(`
		SELECT hm.id, hm.host_id, hm.metric_name, hm.metric_value, hm.unit, hm.labels, hm.status, hm.message, hm.updated_at, h.hostname
		FROM host_metrics hm
		JOIN hosts h ON h.id = hm.host_id
		WHERE hm.status IN ('warning', 'critical')
		ORDER BY CASE hm.status WHEN 'critical' THEN 0 ELSE 1 END, hm.updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list metric alerts: %w", err)
	}
	defer rows.Close()

	var metrics []HostMetric
	for rows.Next() {
		var metric HostMetric
		var labelsJSON string
		if err := rows.Scan(&metric.ID, &metric.HostID, &metric.MetricName, &metric.MetricValue, &metric.Unit, &labelsJSON, &metric.Status, &metric.Message, &metric.UpdatedAt, &metric.Hostname); err != nil {
			return nil, fmt.Errorf("store: scan metric alert: %w", err)
		}
		if err := json.Unmarshal([]byte(labelsJSON), &metric.Labels); err != nil {
			metric.Labels = map[string]string{}
		}
		metrics = append(metrics, metric)
	}
	return metrics, nil
}

func (s *PostgresStore) DeleteStaleMetrics(olderThan time.Duration) (int64, error) {
	cutoff := time.Now().Add(-olderThan)
	result, err := s.exec(`DELETE FROM host_metrics WHERE updated_at < ?`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("store: delete stale metrics: %w", err)
	}
	count, _ := result.RowsAffected()
	return count, nil
}

func (s *PostgresStore) queryPostgresHostMetrics(query string, args ...any) ([]HostMetric, error) {
	rows, err := s.query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query host metrics: %w", err)
	}
	defer rows.Close()

	var metrics []HostMetric
	for rows.Next() {
		var metric HostMetric
		var labelsJSON string
		if err := rows.Scan(&metric.ID, &metric.HostID, &metric.MetricName, &metric.MetricValue, &metric.Unit, &labelsJSON, &metric.Status, &metric.Message, &metric.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan host metric: %w", err)
		}
		if err := json.Unmarshal([]byte(labelsJSON), &metric.Labels); err != nil {
			metric.Labels = map[string]string{}
		}
		metrics = append(metrics, metric)
	}
	return metrics, nil
}

func (s *PostgresStore) ListPublicGroups() ([]ServiceGroup, error) {
	rows, err := s.query(
		"SELECT id, name, display_name, description, icon, sort_order, public, created_at FROM service_groups WHERE public = true ORDER BY sort_order, name",
	)
	if err != nil {
		return nil, fmt.Errorf("store: list public groups: %w", err)
	}
	defer rows.Close()

	var groups []ServiceGroup
	for rows.Next() {
		var group ServiceGroup
		if err := rows.Scan(&group.ID, &group.Name, &group.DisplayName, &group.Description, &group.Icon, &group.SortOrder, &group.Public, &group.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan public group: %w", err)
		}
		groups = append(groups, group)
	}
	return groups, nil
}

func (s *PostgresStore) PruneAuditLog(days int) (int64, error) {
	result, err := s.exec(
		`DELETE FROM audit_log WHERE created_at < CURRENT_TIMESTAMP - (?::bigint * INTERVAL '1 day')`,
		days,
	)
	if err != nil {
		return 0, fmt.Errorf("store: prune audit_log: %w", err)
	}
	rows, _ := result.RowsAffected()
	return rows, nil
}

func (s *PostgresStore) PruneDismissedDiscoveredHosts(days int) (int64, error) {
	result, err := s.exec(
		`DELETE FROM discovered_hosts WHERE dismissed = true AND first_seen < CURRENT_TIMESTAMP - (?::bigint * INTERVAL '1 day')`,
		days,
	)
	if err != nil {
		return 0, fmt.Errorf("store: prune discovered_hosts: %w", err)
	}
	rows, _ := result.RowsAffected()
	return rows, nil
}
