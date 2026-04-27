package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (s *PostgresStore) CreateHost(h *Host) error {
	err := s.queryRow(
		"INSERT INTO hosts (hostname, display_name, description, tags, group_id) VALUES (?, ?, ?, ?, ?) RETURNING id",
		h.Hostname, h.DisplayName, h.Description, h.Tags, h.GroupID,
	).Scan(&h.ID)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: hostname already exists")
		}
		return fmt.Errorf("store: create host: %w", err)
	}
	return nil
}

func (s *PostgresStore) GetHost(id int64) (*Host, error) {
	h := &Host{}
	err := s.queryRow(
		"SELECT id, hostname, display_name, description, tags, group_id, created_at, updated_at FROM hosts WHERE id = ?",
		id,
	).Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get host: %w", err)
	}
	return h, nil
}

func (s *PostgresStore) ListHosts(tag, search, groupName string) ([]Host, error) {
	query := `SELECT DISTINCT h.id, h.hostname, h.display_name, h.description, h.tags, h.group_id, h.created_at, h.updated_at FROM hosts h`
	var conditions []string
	var args []any

	if groupName != "" {
		query += ` JOIN service_groups sg ON sg.id = h.group_id`
		conditions = append(conditions, "sg.name = ?")
		args = append(args, groupName)
	}
	if tag != "" {
		if parts := strings.SplitN(tag, ":", 2); len(parts) == 2 {
			query += ` JOIN host_tags ht ON ht.host_id = h.id`
			conditions = append(conditions, "ht.key = ? AND ht.value = ?")
			args = append(args, parts[0], parts[1])
		} else {
			conditions = append(conditions, "h.tags LIKE ?")
			args = append(args, "%\""+tag+"\"%")
		}
	}
	if search != "" {
		conditions = append(conditions, "(h.hostname LIKE ? OR h.display_name LIKE ?)")
		args = append(args, "%"+search+"%", "%"+search+"%")
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY h.hostname"

	rows, err := s.query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list hosts: %w", err)
	}
	defer rows.Close()

	var hosts []Host
	for rows.Next() {
		var h Host
		if err := rows.Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan host: %w", err)
		}
		hosts = append(hosts, h)
	}
	return hosts, nil
}

func (s *PostgresStore) UpdateHost(h *Host) error {
	result, err := s.exec(
		"UPDATE hosts SET hostname = ?, display_name = ?, description = ?, tags = ?, group_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		h.Hostname, h.DisplayName, h.Description, h.Tags, h.GroupID, h.ID,
	)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: hostname already exists")
		}
		return fmt.Errorf("store: update host: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) DeleteHost(id int64) error {
	result, err := s.exec("DELETE FROM hosts WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("store: delete host: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) CreateServiceGroup(g *ServiceGroup) error {
	err := s.queryRow(
		"INSERT INTO service_groups (name, display_name, description, icon, sort_order, public) VALUES (?, ?, ?, ?, ?, ?) RETURNING id",
		g.Name, g.DisplayName, g.Description, g.Icon, g.SortOrder, g.Public,
	).Scan(&g.ID)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: group name already exists")
		}
		return fmt.Errorf("store: create group: %w", err)
	}
	return nil
}

func (s *PostgresStore) GetServiceGroup(id int64) (*ServiceGroup, error) {
	g := &ServiceGroup{}
	err := s.queryRow(
		"SELECT id, name, display_name, description, icon, sort_order, public, created_at FROM service_groups WHERE id = ?",
		id,
	).Scan(&g.ID, &g.Name, &g.DisplayName, &g.Description, &g.Icon, &g.SortOrder, &g.Public, &g.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get group: %w", err)
	}
	return g, nil
}

func (s *PostgresStore) ListServiceGroups() ([]ServiceGroup, error) {
	rows, err := s.query("SELECT id, name, display_name, description, icon, sort_order, public, created_at FROM service_groups ORDER BY sort_order, name")
	if err != nil {
		return nil, fmt.Errorf("store: list groups: %w", err)
	}
	defer rows.Close()

	var groups []ServiceGroup
	for rows.Next() {
		var g ServiceGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.DisplayName, &g.Description, &g.Icon, &g.SortOrder, &g.Public, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan group: %w", err)
		}
		groups = append(groups, g)
	}
	return groups, nil
}

func (s *PostgresStore) UpdateServiceGroup(g *ServiceGroup) error {
	result, err := s.exec(
		"UPDATE service_groups SET name = ?, display_name = ?, description = ?, icon = ?, sort_order = ?, public = ? WHERE id = ?",
		g.Name, g.DisplayName, g.Description, g.Icon, g.SortOrder, g.Public, g.ID,
	)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: group name already exists")
		}
		return fmt.Errorf("store: update group: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) DeleteServiceGroup(id int64) error {
	result, err := s.exec("DELETE FROM service_groups WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("store: delete group: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) CreateServiceDefinition(sd *ServiceDefinition) error {
	err := s.queryRow(
		`INSERT INTO service_definitions (name, type, category, group_id, display_name, config, enabled, mandatory, public, check_interval)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		sd.Name, sd.Type, sd.Category, sd.GroupID, sd.DisplayName, sd.Config, sd.Enabled, sd.Mandatory, sd.Public, sd.CheckInterval,
	).Scan(&sd.ID)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: service name already exists")
		}
		return fmt.Errorf("store: create service: %w", err)
	}
	return nil
}

func (s *PostgresStore) GetServiceDefinition(id int64) (*ServiceDefinition, error) {
	svc := &ServiceDefinition{}
	err := s.queryRow(
		"SELECT id, name, type, category, group_id, display_name, config, enabled, mandatory, public, check_interval, created_at FROM service_definitions WHERE id = ?",
		id,
	).Scan(&svc.ID, &svc.Name, &svc.Type, &svc.Category, &svc.GroupID, &svc.DisplayName, &svc.Config, &svc.Enabled, &svc.Mandatory, &svc.Public, &svc.CheckInterval, &svc.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get service: %w", err)
	}
	return svc, nil
}

func (s *PostgresStore) ListServiceDefinitions(category string, groupID *int64) ([]ServiceDefinition, error) {
	query := "SELECT id, name, type, category, group_id, display_name, config, enabled, mandatory, public, check_interval, created_at FROM service_definitions"
	var conditions []string
	var args []any

	if category != "" {
		conditions = append(conditions, "category = ?")
		args = append(args, category)
	}
	if groupID != nil {
		conditions = append(conditions, "group_id = ?")
		args = append(args, *groupID)
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY name"

	rows, err := s.query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list services: %w", err)
	}
	defer rows.Close()

	var services []ServiceDefinition
	for rows.Next() {
		var svc ServiceDefinition
		if err := rows.Scan(&svc.ID, &svc.Name, &svc.Type, &svc.Category, &svc.GroupID, &svc.DisplayName, &svc.Config, &svc.Enabled, &svc.Mandatory, &svc.Public, &svc.CheckInterval, &svc.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan service: %w", err)
		}
		services = append(services, svc)
	}
	return services, nil
}

func (s *PostgresStore) UpdateServiceDefinition(sd *ServiceDefinition) error {
	result, err := s.exec(
		"UPDATE service_definitions SET name = ?, type = ?, category = ?, group_id = ?, display_name = ?, config = ?, enabled = ?, mandatory = ?, public = ?, check_interval = ? WHERE id = ?",
		sd.Name, sd.Type, sd.Category, sd.GroupID, sd.DisplayName, sd.Config, sd.Enabled, sd.Mandatory, sd.Public, sd.CheckInterval, sd.ID,
	)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: service name already exists")
		}
		return fmt.Errorf("store: update service: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) DeleteServiceDefinition(id int64) error {
	result, err := s.exec("DELETE FROM service_definitions WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("store: delete service: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) GetHostExpectations(hostID int64) ([]HostExpectation, error) {
	rows, err := s.query("SELECT host_id, service_id, expected FROM host_expectations WHERE host_id = ?", hostID)
	if err != nil {
		return nil, fmt.Errorf("store: list expectations: %w", err)
	}
	defer rows.Close()

	var exps []HostExpectation
	for rows.Next() {
		var exp HostExpectation
		if err := rows.Scan(&exp.HostID, &exp.ServiceID, &exp.Expected); err != nil {
			return nil, fmt.Errorf("store: scan expectation: %w", err)
		}
		exps = append(exps, exp)
	}
	return exps, nil
}

func (s *PostgresStore) SetHostExpectations(hostID int64, expectations []HostExpectation) error {
	tx, err := s.begin()
	if err != nil {
		return fmt.Errorf("store: begin tx: %w", err)
	}
	defer tx.rollback()

	if _, err := tx.exec("DELETE FROM host_expectations WHERE host_id = ?", hostID); err != nil {
		return fmt.Errorf("store: delete old expectations: %w", err)
	}
	for _, exp := range expectations {
		if _, err := tx.exec("INSERT INTO host_expectations (host_id, service_id, expected) VALUES (?, ?, ?)", hostID, exp.ServiceID, exp.Expected); err != nil {
			return fmt.Errorf("store: insert expectation: %w", err)
		}
	}
	return tx.commit()
}

func (s *PostgresStore) EnsureDefaultExpectations(hostID int64) error {
	_, err := s.exec(`
		INSERT INTO host_expectations (host_id, service_id, expected)
		SELECT ?, sd.id, true
		FROM service_definitions sd
		WHERE sd.category = 'provider'
		AND sd.mandatory = true
		AND NOT EXISTS (
			SELECT 1 FROM host_expectations he
			WHERE he.host_id = ? AND he.service_id = sd.id
		)
	`, hostID, hostID)
	if err != nil {
		return fmt.Errorf("store: ensure default expectations: %w", err)
	}
	return nil
}

func (s *PostgresStore) EnsureDefaultExpectationsForService(serviceID int64) error {
	_, err := s.exec(`
		INSERT INTO host_expectations (host_id, service_id, expected)
		SELECT h.id, ?, true
		FROM hosts h
		WHERE EXISTS (
			SELECT 1 FROM service_definitions sd
			WHERE sd.id = ? AND sd.mandatory = true
		)
		AND NOT EXISTS (
			SELECT 1 FROM host_expectations he
			WHERE he.host_id = h.id AND he.service_id = ?
		)
	`, serviceID, serviceID, serviceID)
	if err != nil {
		return fmt.Errorf("store: ensure default expectations for service: %w", err)
	}
	return nil
}

func (s *PostgresStore) EnsureAllDefaultExpectations() (int64, error) {
	result, err := s.exec(`
		INSERT INTO host_expectations (host_id, service_id, expected)
		SELECT h.id, sd.id, true
		FROM hosts h
		CROSS JOIN service_definitions sd
		WHERE sd.category = 'provider'
		AND sd.mandatory = true
		AND NOT EXISTS (
			SELECT 1 FROM host_expectations he
			WHERE he.host_id = h.id AND he.service_id = sd.id
		)
	`)
	if err != nil {
		return 0, fmt.Errorf("store: ensure all default expectations: %w", err)
	}
	n, _ := result.RowsAffected()
	return n, nil
}

func (s *PostgresStore) EnsureDefaultPingCheck(hostID int64, hostname string) error {
	_, err := s.exec(`
		INSERT INTO active_checks (host_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, notify_down_threshold, notify_up_threshold)
		SELECT ?, 'ping', ?, '{"count":3}', 'PacketLoss == 0 && Latency < 50', 300, 10, true, 3, 1
		WHERE NOT EXISTS (
			SELECT 1 FROM active_checks WHERE host_id = ? AND plugin_type = 'ping'
		)
	`, hostID, hostname, hostID)
	if err != nil {
		return fmt.Errorf("store: ensure default ping check: %w", err)
	}
	return nil
}

func (s *PostgresStore) EnsureDefaultPingChecks(hostID int64, hostname string) error {
	for _, pluginType := range []string{"ping4", "ping6"} {
		if _, err := s.exec(`
			INSERT INTO active_checks (host_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, notify_down_threshold, notify_up_threshold)
			SELECT ?, ?, ?, '{"count":3}', 'PacketLoss == 0 && Latency < 50', 300, 10, true, 3, 1
			WHERE NOT EXISTS (
				SELECT 1 FROM active_checks WHERE host_id = ? AND plugin_type = ?
			)
		`, hostID, pluginType, hostname, hostID, pluginType); err != nil {
			return fmt.Errorf("store: ensure default %s check: %w", pluginType, err)
		}
	}
	return nil
}

func (s *PostgresStore) ListHostAliases(hostID int64) ([]HostAlias, error) {
	rows, err := s.query("SELECT id, host_id, alias, source FROM host_aliases WHERE host_id = ?", hostID)
	if err != nil {
		return nil, fmt.Errorf("store: list aliases: %w", err)
	}
	defer rows.Close()

	var aliases []HostAlias
	for rows.Next() {
		var alias HostAlias
		if err := rows.Scan(&alias.ID, &alias.HostID, &alias.Alias, &alias.Source); err != nil {
			return nil, fmt.Errorf("store: scan alias: %w", err)
		}
		aliases = append(aliases, alias)
	}
	return aliases, nil
}

func (s *PostgresStore) CreateHostAlias(a *HostAlias) error {
	err := s.queryRow(
		"INSERT INTO host_aliases (host_id, alias, source) VALUES (?, ?, ?) RETURNING id",
		a.HostID, a.Alias, a.Source,
	).Scan(&a.ID)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: alias already exists for this source")
		}
		return fmt.Errorf("store: create alias: %w", err)
	}
	return nil
}

func (s *PostgresStore) DeleteHostAlias(hostID, aliasID int64) error {
	result, err := s.exec("DELETE FROM host_aliases WHERE id = ? AND host_id = ?", aliasID, hostID)
	if err != nil {
		return fmt.Errorf("store: delete alias: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) GetCheckLatestForHost(hostID int64) ([]CheckLatest, error) {
	rows, err := s.query("SELECT host_id, service_id, present, metadata, checked_at FROM check_latest WHERE host_id = ?", hostID)
	if err != nil {
		return nil, fmt.Errorf("store: list check_latest: %w", err)
	}
	defer rows.Close()

	var checks []CheckLatest
	for rows.Next() {
		var check CheckLatest
		if err := rows.Scan(&check.HostID, &check.ServiceID, &check.Present, &check.Metadata, &check.CheckedAt); err != nil {
			return nil, fmt.Errorf("store: scan check_latest: %w", err)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func (s *PostgresStore) GetAllCheckLatest() ([]CheckLatest, error) {
	rows, err := s.query("SELECT host_id, service_id, present, metadata, checked_at FROM check_latest")
	if err != nil {
		return nil, fmt.Errorf("store: list all check_latest: %w", err)
	}
	defer rows.Close()

	var checks []CheckLatest
	for rows.Next() {
		var check CheckLatest
		if err := rows.Scan(&check.HostID, &check.ServiceID, &check.Present, &check.Metadata, &check.CheckedAt); err != nil {
			return nil, fmt.Errorf("store: scan check_latest: %w", err)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func (s *PostgresStore) GetGaps() ([]GapEntry, error) {
	rows, err := s.query(`
		SELECT h.id, h.hostname, sd.id, sd.name, COALESCE(sg.name, '') AS group_name
		FROM host_expectations he
		JOIN hosts h ON h.id = he.host_id
		JOIN service_definitions sd ON sd.id = he.service_id
		LEFT JOIN service_groups sg ON sg.id = sd.group_id
		WHERE he.expected = true
		AND NOT EXISTS (
			SELECT 1 FROM check_latest cl
			WHERE cl.host_id = he.host_id AND cl.service_id = he.service_id AND cl.present = true
		)
		ORDER BY h.hostname, sd.name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: get gaps: %w", err)
	}
	defer rows.Close()

	var gaps []GapEntry
	for rows.Next() {
		var gap GapEntry
		if err := rows.Scan(&gap.HostID, &gap.Hostname, &gap.ServiceID, &gap.ServiceName, &gap.GroupName); err != nil {
			return nil, fmt.Errorf("store: scan gap: %w", err)
		}
		gaps = append(gaps, gap)
	}
	return gaps, nil
}

func (s *PostgresStore) GetActiveCheckLatestForHost(hostID int64) ([]ActiveCheckLatest, error) {
	rows, err := s.query(
		"SELECT host_id, service_id, sentinel_id, success, latency_ms, message, metadata, checked_at FROM active_check_latest WHERE host_id = ?",
		hostID,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list active_check_latest: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheckLatest
	for rows.Next() {
		var check ActiveCheckLatest
		if err := rows.Scan(&check.HostID, &check.ServiceID, &check.SentinelID, &check.Success, &check.LatencyMs, &check.Message, &check.Metadata, &check.CheckedAt); err != nil {
			return nil, fmt.Errorf("store: scan active_check_latest: %w", err)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func (s *PostgresStore) GetAllActiveCheckLatest() ([]ActiveCheckLatest, error) {
	rows, err := s.query("SELECT host_id, service_id, sentinel_id, success, latency_ms, message, metadata, checked_at FROM active_check_latest")
	if err != nil {
		return nil, fmt.Errorf("store: list all active_check_latest: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheckLatest
	for rows.Next() {
		var check ActiveCheckLatest
		if err := rows.Scan(&check.HostID, &check.ServiceID, &check.SentinelID, &check.Success, &check.LatencyMs, &check.Message, &check.Metadata, &check.CheckedAt); err != nil {
			return nil, fmt.Errorf("store: scan active_check_latest: %w", err)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func (s *PostgresStore) GetFailingActiveChecks() ([]ActiveCheckLatest, error) {
	rows, err := s.query("SELECT host_id, service_id, sentinel_id, success, latency_ms, message, metadata, checked_at FROM active_check_latest WHERE success = false")
	if err != nil {
		return nil, fmt.Errorf("store: list failing active checks: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheckLatest
	for rows.Next() {
		var check ActiveCheckLatest
		if err := rows.Scan(&check.HostID, &check.ServiceID, &check.SentinelID, &check.Success, &check.LatencyMs, &check.Message, &check.Metadata, &check.CheckedAt); err != nil {
			return nil, fmt.Errorf("store: scan failing active check: %w", err)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func (s *PostgresStore) CountChecksRunSince(since time.Time) (int, error) {
	var n int
	err := s.queryRow(`SELECT COUNT(*) FROM active_check_latest WHERE checked_at >= $1`, since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count checks run since: %w", err)
	}
	return n, nil
}

func (s *PostgresStore) CreateSentinel(sent *Sentinel) error {
	err := s.queryRow(
		`INSERT INTO sentinels (name, display_name, location, ip, ssh_user, arch, deploy_token, auth_token, username, enabled)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		sent.Name, sent.DisplayName, sent.Location, sent.IP, sent.SSHUser, sent.Arch, sent.DeployToken, sent.AuthToken, sent.Username, sent.Enabled,
	).Scan(&sent.ID)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: sentinel name already exists")
		}
		return fmt.Errorf("store: create sentinel: %w", err)
	}
	return nil
}

const postgresSentinelCols = "id, name, display_name, location, ip, ssh_user, arch, deploy_token, auth_token, username, has_ipv6, last_seen, enabled, created_at"

func scanPostgresSentinel(row interface{ Scan(...any) error }) (*Sentinel, error) {
	sent := &Sentinel{}
	err := row.Scan(&sent.ID, &sent.Name, &sent.DisplayName, &sent.Location, &sent.IP, &sent.SSHUser, &sent.Arch, &sent.DeployToken, &sent.AuthToken, &sent.Username, &sent.HasIPv6, &sent.LastSeen, &sent.Enabled, &sent.CreatedAt)
	return sent, err
}

func (s *PostgresStore) GetSentinel(id int64) (*Sentinel, error) {
	sent, err := scanPostgresSentinel(s.queryRow("SELECT "+postgresSentinelCols+" FROM sentinels WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get sentinel: %w", err)
	}
	return sent, nil
}

func (s *PostgresStore) GetSentinelByName(name string) (*Sentinel, error) {
	sent, err := scanPostgresSentinel(s.queryRow("SELECT "+postgresSentinelCols+" FROM sentinels WHERE name = ?", name))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get sentinel by name: %w", err)
	}
	return sent, nil
}

func (s *PostgresStore) ListSentinels() ([]Sentinel, error) {
	rows, err := s.query("SELECT " + postgresSentinelCols + " FROM sentinels ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("store: list sentinels: %w", err)
	}
	defer rows.Close()

	var sentinels []Sentinel
	for rows.Next() {
		sent, err := scanPostgresSentinel(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan sentinel: %w", err)
		}
		sentinels = append(sentinels, *sent)
	}
	return sentinels, nil
}

func (s *PostgresStore) ListDeployableSentinels() ([]Sentinel, error) {
	rows, err := s.query("SELECT " + postgresSentinelCols + " FROM sentinels WHERE enabled = true AND ip != '' AND deploy_token != '' ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("store: list deployable sentinels: %w", err)
	}
	defer rows.Close()

	var sentinels []Sentinel
	for rows.Next() {
		sent, err := scanPostgresSentinel(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan sentinel: %w", err)
		}
		sentinels = append(sentinels, *sent)
	}
	return sentinels, nil
}

func (s *PostgresStore) UpdateSentinel(sent *Sentinel) error {
	result, err := s.exec(
		"UPDATE sentinels SET name = ?, display_name = ?, location = ?, ip = ?, ssh_user = ?, arch = ?, enabled = ? WHERE id = ?",
		sent.Name, sent.DisplayName, sent.Location, sent.IP, sent.SSHUser, sent.Arch, sent.Enabled, sent.ID,
	)
	if err != nil {
		if isPostgresUniqueViolation(err) {
			return fmt.Errorf("conflict: sentinel name already exists")
		}
		return fmt.Errorf("store: update sentinel: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) UpdateSentinelDeployToken(id int64, encryptedToken string) error {
	if _, err := s.exec("UPDATE sentinels SET deploy_token = ? WHERE id = ?", encryptedToken, id); err != nil {
		return fmt.Errorf("store: update sentinel deploy_token: %w", err)
	}
	return nil
}

func (s *PostgresStore) DeleteSentinel(id int64) error {
	result, err := s.exec("DELETE FROM sentinels WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("store: delete sentinel: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) UpdateSentinelLastSeen(id int64) error {
	if _, err := s.exec("UPDATE sentinels SET last_seen = CURRENT_TIMESTAMP WHERE id = ?", id); err != nil {
		return fmt.Errorf("store: update sentinel last_seen: %w", err)
	}
	return nil
}

func (s *PostgresStore) UpdateSentinelIPv6(id int64, hasIPv6 bool) error {
	if _, err := s.exec("UPDATE sentinels SET has_ipv6 = ? WHERE id = ?", hasIPv6, id); err != nil {
		return fmt.Errorf("store: update sentinel has_ipv6: %w", err)
	}
	return nil
}

func (s *PostgresStore) GetSetting(key string) (string, error) {
	var value string
	err := s.queryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: get setting: %w", err)
	}
	return value, nil
}

func (s *PostgresStore) SetSetting(key, value string) error {
	if _, err := s.exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value); err != nil {
		return fmt.Errorf("store: set setting: %w", err)
	}
	return nil
}

func (s *PostgresStore) ListSentinelExclusions(sentinelID int64) ([]int64, error) {
	rows, err := s.query("SELECT check_id FROM sentinel_exclusions WHERE sentinel_id = ?", sentinelID)
	if err != nil {
		return nil, fmt.Errorf("store: list sentinel exclusions: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan sentinel exclusion: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *PostgresStore) CreateSentinelExclusion(sentinelID, checkID int64) error {
	if _, err := s.exec("INSERT INTO sentinel_exclusions (sentinel_id, check_id) VALUES (?, ?) ON CONFLICT DO NOTHING", sentinelID, checkID); err != nil {
		return fmt.Errorf("store: create sentinel exclusion: %w", err)
	}
	return nil
}

func (s *PostgresStore) DeleteSentinelExclusion(sentinelID, checkID int64) error {
	result, err := s.exec("DELETE FROM sentinel_exclusions WHERE sentinel_id = ? AND check_id = ?", sentinelID, checkID)
	if err != nil {
		return fmt.Errorf("store: delete sentinel exclusion: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) ListActiveChecksForSentinel(sentinelID int64) ([]ActiveCheck, error) {
	rows, err := s.query(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks
		 WHERE enabled = true
		 AND id NOT IN (SELECT check_id FROM sentinel_exclusions WHERE sentinel_id = ?)
		 ORDER BY id`,
		sentinelID,
	)
	if err != nil {
		return nil, fmt.Errorf("store: list active checks for sentinel: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var check ActiveCheck
		var configStr string
		if err := rows.Scan(&check.ID, &check.HostID, &check.ServiceID, &check.PluginType, &check.Target, &configStr, &check.Conditions, &check.CheckInterval, &check.Timeout, &check.Enabled, &check.NextRunAt, &check.CreatedAt, &check.UpdatedAt, &check.NotifyURLs, &check.NotifyDownThreshold, &check.NotifyUpThreshold); err != nil {
			return nil, fmt.Errorf("store: scan active check for sentinel: %w", err)
		}
		check.Config = json.RawMessage(configStr)
		checks = append(checks, check)
	}
	return checks, nil
}

func (s *PostgresStore) ListDiscoveredHosts() ([]DiscoveredHost, error) {
	rows, err := s.query("SELECT id, identifier, service_id, metadata, first_seen, dismissed FROM discovered_hosts WHERE dismissed = false ORDER BY first_seen DESC")
	if err != nil {
		return nil, fmt.Errorf("store: list discovered: %w", err)
	}
	defer rows.Close()

	var hosts []DiscoveredHost
	for rows.Next() {
		var host DiscoveredHost
		if err := rows.Scan(&host.ID, &host.Identifier, &host.ServiceID, &host.Metadata, &host.FirstSeen, &host.Dismissed); err != nil {
			return nil, fmt.Errorf("store: scan discovered: %w", err)
		}
		hosts = append(hosts, host)
	}
	return hosts, nil
}

func (s *PostgresStore) DismissDiscoveredHost(id int64) error {
	result, err := s.exec("UPDATE discovered_hosts SET dismissed = true WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("store: dismiss discovered: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func (s *PostgresStore) GetDiscoveredHost(id int64) (*DiscoveredHost, error) {
	host := &DiscoveredHost{}
	err := s.queryRow(
		"SELECT id, identifier, service_id, metadata, first_seen, dismissed FROM discovered_hosts WHERE id = ?",
		id,
	).Scan(&host.ID, &host.Identifier, &host.ServiceID, &host.Metadata, &host.FirstSeen, &host.Dismissed)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get discovered: %w", err)
	}
	return host, nil
}

func (s *PostgresStore) CreateAuditLog(entry *AuditLogEntry) error {
	if _, err := s.exec(
		"INSERT INTO audit_log (username, action, target, details) VALUES (?, ?, ?, ?)",
		entry.Username, entry.Action, entry.Target, entry.Details,
	); err != nil {
		return fmt.Errorf("store: create audit log: %w", err)
	}
	return nil
}

func (s *PostgresStore) ListAuditLog(username, action, since, until string) ([]AuditLogEntry, error) {
	query := "SELECT id, username, action, target, details, created_at FROM audit_log"
	var conditions []string
	var args []any

	if username != "" {
		conditions = append(conditions, "username = ?")
		args = append(args, username)
	}
	if action != "" {
		conditions = append(conditions, "action = ?")
		args = append(args, action)
	}
	if since != "" {
		conditions = append(conditions, "created_at >= ?")
		args = append(args, since)
	}
	if until != "" {
		conditions = append(conditions, "created_at <= ?")
		args = append(args, until)
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY created_at DESC LIMIT 500"

	rows, err := s.query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list audit: %w", err)
	}
	defer rows.Close()

	var entries []AuditLogEntry
	for rows.Next() {
		var entry AuditLogEntry
		if err := rows.Scan(&entry.ID, &entry.Username, &entry.Action, &entry.Target, &entry.Details, &entry.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan audit: %w", err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (s *PostgresStore) UpsertCheckLatest(hostID, serviceID int64, present bool, metadata string) error {
	if _, err := s.exec(`
		INSERT INTO check_latest (host_id, service_id, present, metadata, checked_at)
		VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT (host_id, service_id) DO UPDATE SET
			present = excluded.present,
			metadata = excluded.metadata,
			checked_at = excluded.checked_at
	`, hostID, serviceID, present, metadata); err != nil {
		return fmt.Errorf("store: upsert check_latest: %w", err)
	}
	return nil
}

func (s *PostgresStore) UpsertDiscoveredHost(identifier string, serviceID int64, metadata string) error {
	if _, err := s.exec(`
		INSERT INTO discovered_hosts (identifier, service_id, metadata, first_seen, dismissed)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP, false)
		ON CONFLICT (identifier, service_id) DO UPDATE SET
			metadata = excluded.metadata
	`, identifier, serviceID, metadata); err != nil {
		return fmt.Errorf("store: upsert discovered_host: %w", err)
	}
	return nil
}

func (s *PostgresStore) FindHostByIdentifier(identifier string) (*Host, error) {
	const cols = "id, hostname, display_name, description, tags, group_id, created_at, updated_at"
	host := &Host{}

	err := s.queryRow(
		"SELECT "+cols+" FROM hosts WHERE hostname = ?",
		identifier,
	).Scan(&host.ID, &host.Hostname, &host.DisplayName, &host.Description, &host.Tags, &host.GroupID, &host.CreatedAt, &host.UpdatedAt)
	if err == nil {
		return host, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("store: find host by hostname: %w", err)
	}

	err = s.queryRow(
		"SELECT "+cols+" FROM hosts WHERE LOWER(hostname) = LOWER(?)",
		identifier,
	).Scan(&host.ID, &host.Hostname, &host.DisplayName, &host.Description, &host.Tags, &host.GroupID, &host.CreatedAt, &host.UpdatedAt)
	if err == nil {
		return host, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("store: find host by hostname ci: %w", err)
	}

	err = s.queryRow(
		"SELECT "+cols+" FROM hosts WHERE LOWER(hostname) LIKE LOWER(?) || '.%' LIMIT 1",
		identifier,
	).Scan(&host.ID, &host.Hostname, &host.DisplayName, &host.Description, &host.Tags, &host.GroupID, &host.CreatedAt, &host.UpdatedAt)
	if err == nil {
		return host, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("store: find host by short hostname: %w", err)
	}

	err = s.queryRow(`
		SELECT h.id, h.hostname, h.display_name, h.description, h.tags, h.group_id, h.created_at, h.updated_at
		FROM hosts h
		JOIN host_aliases ha ON ha.host_id = h.id
		WHERE LOWER(ha.alias) = LOWER(?)
		LIMIT 1
	`, identifier).Scan(&host.ID, &host.Hostname, &host.DisplayName, &host.Description, &host.Tags, &host.GroupID, &host.CreatedAt, &host.UpdatedAt)
	if err == nil {
		return host, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("store: find host by alias: %w", err)
	}

	return nil, nil
}

func (s *PostgresStore) ListEnabledProviderServices() ([]ServiceDefinition, error) {
	rows, err := s.query(
		"SELECT id, name, type, category, group_id, display_name, config, enabled, mandatory, public, check_interval, created_at FROM service_definitions WHERE category = 'provider' AND enabled = true ORDER BY name",
	)
	if err != nil {
		return nil, fmt.Errorf("store: list enabled provider services: %w", err)
	}
	defer rows.Close()

	var services []ServiceDefinition
	for rows.Next() {
		var svc ServiceDefinition
		if err := rows.Scan(&svc.ID, &svc.Name, &svc.Type, &svc.Category, &svc.GroupID, &svc.DisplayName, &svc.Config, &svc.Enabled, &svc.Mandatory, &svc.Public, &svc.CheckInterval, &svc.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan provider service: %w", err)
		}
		services = append(services, svc)
	}
	return services, nil
}

func (s *PostgresStore) MarkHostsAbsentForService(serviceID int64, presentHostIDs []int64, checkedAt time.Time) (int64, error) {
	if len(presentHostIDs) == 0 {
		result, err := s.exec(`
			UPDATE check_latest SET present = false, checked_at = ?
			WHERE service_id = ? AND present = true
		`, checkedAt, serviceID)
		if err != nil {
			return 0, fmt.Errorf("store: mark all absent: %w", err)
		}
		n, _ := result.RowsAffected()
		return n, nil
	}

	placeholders := make([]string, len(presentHostIDs))
	args := []any{checkedAt, serviceID}
	for i, id := range presentHostIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query := fmt.Sprintf(`
		UPDATE check_latest SET present = false, checked_at = ?
		WHERE service_id = ? AND present = true
		AND host_id NOT IN (%s)
	`, strings.Join(placeholders, ","))

	result, err := s.exec(query, args...)
	if err != nil {
		return 0, fmt.Errorf("store: mark absent: %w", err)
	}
	n, _ := result.RowsAffected()
	return n, nil
}

func (s *PostgresStore) GetHostCheckSummaries() (map[int64]CheckSummary, error) {
	rows, err := s.query(`
		SELECT he.host_id,
			COUNT(DISTINCT he.service_id) AS expected,
			COUNT(DISTINCT CASE WHEN cl.present = true THEN cl.service_id END) AS present
		FROM host_expectations he
		LEFT JOIN check_latest cl ON cl.host_id = he.host_id AND cl.service_id = he.service_id
		WHERE he.expected = true
		GROUP BY he.host_id
	`)
	if err != nil {
		return nil, fmt.Errorf("store: get check summaries: %w", err)
	}
	defer rows.Close()

	summaries := make(map[int64]CheckSummary)
	for rows.Next() {
		var hostID int64
		var summary CheckSummary
		if err := rows.Scan(&hostID, &summary.Expected, &summary.Present); err != nil {
			return nil, fmt.Errorf("store: scan check summary: %w", err)
		}
		summaries[hostID] = summary
	}
	return summaries, nil
}

func (s *PostgresStore) GetDashboardSummary() (*DashboardSummary, error) {
	summary := &DashboardSummary{}

	_ = s.queryRow("SELECT COUNT(*) FROM hosts").Scan(&summary.TotalHosts)
	_ = s.queryRow("SELECT COUNT(*) FROM service_definitions").Scan(&summary.TotalServices)
	_ = s.queryRow("SELECT COUNT(*) FROM service_groups").Scan(&summary.TotalGroups)
	_ = s.queryRow("SELECT COUNT(*) FROM host_expectations WHERE expected = true").Scan(&summary.TotalExpectations)
	_ = s.queryRow("SELECT COUNT(*) FROM sentinels WHERE enabled = true").Scan(&summary.TotalSentinels)
	_ = s.queryRow("SELECT COUNT(*) FROM discovered_hosts WHERE dismissed = false").Scan(&summary.TotalDiscovered)
	_ = s.queryRow("SELECT COUNT(*) FROM active_check_latest WHERE success = false").Scan(&summary.FailingActive)
	_ = s.queryRow(`
		SELECT COUNT(*) FROM host_expectations he
		WHERE he.expected = true
		AND NOT EXISTS (
			SELECT 1 FROM check_latest cl
			WHERE cl.host_id = he.host_id AND cl.service_id = he.service_id AND cl.present = true
		)
	`).Scan(&summary.TotalGaps)

	rows, err := s.query(`
		SELECT sg.id, sg.name, COALESCE(sg.display_name,''), COALESCE(sg.description,''), COALESCE(sg.icon,''), sg.sort_order,
			(SELECT COUNT(*) FROM hosts h WHERE h.group_id = sg.id) AS host_count,
			COUNT(DISTINCT sd.id) AS service_count,
			(SELECT COUNT(*) FROM host_expectations he2
			 JOIN service_definitions sd2 ON sd2.id = he2.service_id
			 WHERE sd2.group_id = sg.id AND he2.expected = true
			 AND NOT EXISTS (
				 SELECT 1 FROM check_latest cl
				 WHERE cl.host_id = he2.host_id AND cl.service_id = he2.service_id AND cl.present = true
			 )) AS gap_count
		FROM service_groups sg
		LEFT JOIN service_definitions sd ON sd.group_id = sg.id
		GROUP BY sg.id
		ORDER BY sg.sort_order, sg.name
	`)
	if err != nil {
		return summary, nil
	}
	defer rows.Close()

	for rows.Next() {
		var group GroupSummary
		if err := rows.Scan(&group.ID, &group.Name, &group.DisplayName, &group.Description, &group.Icon, &group.SortOrder, &group.HostCount, &group.ServiceCount, &group.GapCount); err != nil {
			continue
		}
		summary.Groups = append(summary.Groups, group)
	}
	return summary, nil
}
