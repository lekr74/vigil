package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var hostnameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.\-]{0,252}$`)

func ValidateHostname(hostname string) error {
	if !hostnameRegex.MatchString(hostname) {
		return fmt.Errorf("invalid hostname: must be alphanumeric with hyphens and dots, max 253 chars")
	}
	return nil
}

func ValidateTags(tags string) error {
	if tags == "" {
		return nil
	}
	var arr []string
	if err := json.Unmarshal([]byte(tags), &arr); err != nil {
		return fmt.Errorf("invalid tags: must be a JSON array of strings")
	}
	return nil
}

func ValidateJSONObject(s string) error {
	if s == "" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(s), &obj); err != nil {
		return fmt.Errorf("invalid JSON object")
	}
	return nil
}

func ValidateTextField(s string, maxLen int) error {
	if len(s) > maxLen {
		return fmt.Errorf("text too long: max %d characters", maxLen)
	}
	return nil
}

// ============================================================
// HOSTS
// ============================================================

func CreateHost(db *sql.DB, h *Host) error {
	result, err := db.Exec(
		"INSERT INTO hosts (hostname, display_name, description, tags, group_id) VALUES (?, ?, ?, ?, ?)",
		h.Hostname, h.DisplayName, h.Description, h.Tags, h.GroupID,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: hostname already exists")
		}
		return fmt.Errorf("db: create host: %w", err)
	}
	h.ID, _ = result.LastInsertId()
	return nil
}

func GetHost(db *sql.DB, id int64) (*Host, error) {
	h := &Host{}
	err := db.QueryRow(
		"SELECT id, hostname, display_name, description, tags, group_id, created_at, updated_at FROM hosts WHERE id = ?", id,
	).Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db: get host: %w", err)
	}
	return h, nil
}

func ListHosts(db *sql.DB, tag, search, groupName string) ([]Host, error) {
	query := `SELECT DISTINCT h.id, h.hostname, h.display_name, h.description, h.tags, h.group_id, h.created_at, h.updated_at FROM hosts h`
	var conditions []string
	var args []any

	if groupName != "" {
		query += ` JOIN service_groups sg ON sg.id = h.group_id`
		conditions = append(conditions, "sg.name = ?")
		args = append(args, groupName)
	}

	if tag != "" {
		// Support key:value format for host_tags table
		if parts := strings.SplitN(tag, ":", 2); len(parts) == 2 {
			query += ` JOIN host_tags ht ON ht.host_id = h.id`
			conditions = append(conditions, "ht.key = ? AND ht.value = ?")
			args = append(args, parts[0], parts[1])
		} else {
			// Legacy: search in old JSON tags column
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

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("db: list hosts: %w", err)
	}
	defer rows.Close()

	var hosts []Host
	for rows.Next() {
		var h Host
		if err := rows.Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, fmt.Errorf("db: scan host: %w", err)
		}
		hosts = append(hosts, h)
	}
	return hosts, nil
}

func UpdateHost(db *sql.DB, h *Host) error {
	result, err := db.Exec(
		"UPDATE hosts SET hostname = ?, display_name = ?, description = ?, tags = ?, group_id = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		h.Hostname, h.DisplayName, h.Description, h.Tags, h.GroupID, h.ID,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: hostname already exists")
		}
		return fmt.Errorf("db: update host: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func DeleteHost(db *sql.DB, id int64) error {
	result, err := db.Exec("DELETE FROM hosts WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("db: delete host: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// ============================================================
// SERVICE GROUPS
// ============================================================

func CreateServiceGroup(db *sql.DB, g *ServiceGroup) error {
	result, err := db.Exec(
		"INSERT INTO service_groups (name, display_name, description, icon, sort_order) VALUES (?, ?, ?, ?, ?)",
		g.Name, g.DisplayName, g.Description, g.Icon, g.SortOrder,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: group name already exists")
		}
		return fmt.Errorf("db: create group: %w", err)
	}
	g.ID, _ = result.LastInsertId()
	return nil
}

func GetServiceGroup(db *sql.DB, id int64) (*ServiceGroup, error) {
	g := &ServiceGroup{}
	err := db.QueryRow(
		"SELECT id, name, display_name, description, icon, sort_order, public, created_at FROM service_groups WHERE id = ?", id,
	).Scan(&g.ID, &g.Name, &g.DisplayName, &g.Description, &g.Icon, &g.SortOrder, &g.Public, &g.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db: get group: %w", err)
	}
	return g, nil
}

func ListServiceGroups(db *sql.DB) ([]ServiceGroup, error) {
	rows, err := db.Query("SELECT id, name, display_name, description, icon, sort_order, public, created_at FROM service_groups ORDER BY sort_order, name")
	if err != nil {
		return nil, fmt.Errorf("db: list groups: %w", err)
	}
	defer rows.Close()

	var groups []ServiceGroup
	for rows.Next() {
		var g ServiceGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.DisplayName, &g.Description, &g.Icon, &g.SortOrder, &g.Public, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("db: scan group: %w", err)
		}
		groups = append(groups, g)
	}
	return groups, nil
}

func UpdateServiceGroup(db *sql.DB, g *ServiceGroup) error {
	result, err := db.Exec(
		"UPDATE service_groups SET name = ?, display_name = ?, description = ?, icon = ?, sort_order = ?, public = ? WHERE id = ?",
		g.Name, g.DisplayName, g.Description, g.Icon, g.SortOrder, g.Public, g.ID,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: group name already exists")
		}
		return fmt.Errorf("db: update group: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func DeleteServiceGroup(db *sql.DB, id int64) error {
	result, err := db.Exec("DELETE FROM service_groups WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("db: delete group: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// ============================================================
// SERVICE DEFINITIONS
// ============================================================

func CreateServiceDefinition(db *sql.DB, s *ServiceDefinition) error {
	result, err := db.Exec(
		"INSERT INTO service_definitions (name, type, category, group_id, display_name, config, enabled, mandatory, check_interval) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		s.Name, s.Type, s.Category, s.GroupID, s.DisplayName, s.Config, s.Enabled, s.Mandatory, s.CheckInterval,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: service name already exists")
		}
		return fmt.Errorf("db: create service: %w", err)
	}
	s.ID, _ = result.LastInsertId()
	return nil
}

func GetServiceDefinition(db *sql.DB, id int64) (*ServiceDefinition, error) {
	s := &ServiceDefinition{}
	err := db.QueryRow(
		"SELECT id, name, type, category, group_id, display_name, config, enabled, mandatory, public, check_interval, created_at FROM service_definitions WHERE id = ?", id,
	).Scan(&s.ID, &s.Name, &s.Type, &s.Category, &s.GroupID, &s.DisplayName, &s.Config, &s.Enabled, &s.Mandatory, &s.Public, &s.CheckInterval, &s.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db: get service: %w", err)
	}
	return s, nil
}

func ListServiceDefinitions(db *sql.DB, category string, groupID *int64) ([]ServiceDefinition, error) {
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

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("db: list services: %w", err)
	}
	defer rows.Close()

	var services []ServiceDefinition
	for rows.Next() {
		var s ServiceDefinition
		if err := rows.Scan(&s.ID, &s.Name, &s.Type, &s.Category, &s.GroupID, &s.DisplayName, &s.Config, &s.Enabled, &s.Mandatory, &s.Public, &s.CheckInterval, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("db: scan service: %w", err)
		}
		services = append(services, s)
	}
	return services, nil
}

func UpdateServiceDefinition(db *sql.DB, s *ServiceDefinition) error {
	result, err := db.Exec(
		"UPDATE service_definitions SET name = ?, type = ?, category = ?, group_id = ?, display_name = ?, config = ?, enabled = ?, mandatory = ?, public = ?, check_interval = ? WHERE id = ?",
		s.Name, s.Type, s.Category, s.GroupID, s.DisplayName, s.Config, s.Enabled, s.Mandatory, s.Public, s.CheckInterval, s.ID,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: service name already exists")
		}
		return fmt.Errorf("db: update service: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func DeleteServiceDefinition(db *sql.DB, id int64) error {
	result, err := db.Exec("DELETE FROM service_definitions WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("db: delete service: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// ============================================================
// HOST EXPECTATIONS
// ============================================================

func GetHostExpectations(db *sql.DB, hostID int64) ([]HostExpectation, error) {
	rows, err := db.Query("SELECT host_id, service_id, expected FROM host_expectations WHERE host_id = ?", hostID)
	if err != nil {
		return nil, fmt.Errorf("db: list expectations: %w", err)
	}
	defer rows.Close()

	var exps []HostExpectation
	for rows.Next() {
		var e HostExpectation
		if err := rows.Scan(&e.HostID, &e.ServiceID, &e.Expected); err != nil {
			return nil, fmt.Errorf("db: scan expectation: %w", err)
		}
		exps = append(exps, e)
	}
	return exps, nil
}

func SetHostExpectations(db *sql.DB, hostID int64, expectations []HostExpectation) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("db: begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM host_expectations WHERE host_id = ?", hostID); err != nil {
		return fmt.Errorf("db: delete old expectations: %w", err)
	}

	for _, e := range expectations {
		if _, err := tx.Exec(
			"INSERT INTO host_expectations (host_id, service_id, expected) VALUES (?, ?, ?)",
			hostID, e.ServiceID, e.Expected,
		); err != nil {
			return fmt.Errorf("db: insert expectation: %w", err)
		}
	}

	return tx.Commit()
}

// EnsureDefaultExpectations creates expected=true entries for a host on all
// provider services where no expectation row exists yet.
func EnsureDefaultExpectations(db *sql.DB, hostID int64) error {
	_, err := db.Exec(`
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
		return fmt.Errorf("db: ensure default expectations: %w", err)
	}
	return nil
}

// EnsureDefaultExpectationsForService creates expected=true entries for a
// provider service on all hosts where no expectation row exists yet.
// EnsureDefaultExpectationsForService creates expected=true entries for a
// mandatory provider service on all hosts where no expectation row exists yet.
// Only applies if the service is mandatory.
func EnsureDefaultExpectationsForService(db *sql.DB, serviceID int64) error {
	_, err := db.Exec(`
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
		return fmt.Errorf("db: ensure default expectations for service: %w", err)
	}
	return nil
}

// EnsureAllDefaultExpectations creates expected=true entries for every
// (host, provider service) pair where no expectation row exists yet.
// Called at startup to backfill expectations for existing data.
func EnsureAllDefaultExpectations(db *sql.DB) (int64, error) {
	result, err := db.Exec(`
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
		return 0, fmt.Errorf("db: ensure all default expectations: %w", err)
	}
	n, _ := result.RowsAffected()
	return n, nil
}

// EnsureDefaultPingCheck creates a default "ping" active check for a host
// if one does not already exist. Deprecated: use EnsureDefaultPingChecks.
func EnsureDefaultPingCheck(db *sql.DB, hostID int64, hostname string) error {
	_, err := db.Exec(`
		INSERT INTO active_checks (host_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, notify_down_threshold, notify_up_threshold)
		SELECT ?, 'ping', ?, '{"count":3}', 'PacketLoss == 0 && Latency < 50', 300, 10, true, 3, 1
		WHERE NOT EXISTS (
			SELECT 1 FROM active_checks WHERE host_id = ? AND plugin_type = 'ping'
		)
	`, hostID, hostname, hostID)
	if err != nil {
		return fmt.Errorf("db: ensure default ping check: %w", err)
	}
	return nil
}

// EnsureDefaultPingChecks creates default "ping4" and "ping6" active checks
// for a host if they do not already exist. Called automatically on host creation.
func EnsureDefaultPingChecks(db *sql.DB, hostID int64, hostname string) error {
	for _, pluginType := range []string{"ping4", "ping6"} {
		_, err := db.Exec(`
			INSERT INTO active_checks (host_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, notify_down_threshold, notify_up_threshold)
			SELECT ?, ?, ?, '{"count":3}', 'PacketLoss == 0 && Latency < 50', 300, 10, true, 3, 1
			WHERE NOT EXISTS (
				SELECT 1 FROM active_checks WHERE host_id = ? AND plugin_type = ?
			)
		`, hostID, pluginType, hostname, hostID, pluginType)
		if err != nil {
			return fmt.Errorf("db: ensure default %s check: %w", pluginType, err)
		}
	}
	return nil
}

// ============================================================
// HOST ALIASES
// ============================================================

func ListHostAliases(db *sql.DB, hostID int64) ([]HostAlias, error) {
	rows, err := db.Query("SELECT id, host_id, alias, source FROM host_aliases WHERE host_id = ?", hostID)
	if err != nil {
		return nil, fmt.Errorf("db: list aliases: %w", err)
	}
	defer rows.Close()

	var aliases []HostAlias
	for rows.Next() {
		var a HostAlias
		if err := rows.Scan(&a.ID, &a.HostID, &a.Alias, &a.Source); err != nil {
			return nil, fmt.Errorf("db: scan alias: %w", err)
		}
		aliases = append(aliases, a)
	}
	return aliases, nil
}

func CreateHostAlias(db *sql.DB, a *HostAlias) error {
	result, err := db.Exec(
		"INSERT INTO host_aliases (host_id, alias, source) VALUES (?, ?, ?)",
		a.HostID, a.Alias, a.Source,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: alias already exists for this source")
		}
		return fmt.Errorf("db: create alias: %w", err)
	}
	a.ID, _ = result.LastInsertId()
	return nil
}

func DeleteHostAlias(db *sql.DB, hostID, aliasID int64) error {
	result, err := db.Exec("DELETE FROM host_aliases WHERE id = ? AND host_id = ?", aliasID, hostID)
	if err != nil {
		return fmt.Errorf("db: delete alias: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// ============================================================
// CHECK LATEST
// ============================================================

func GetCheckLatestForHost(db *sql.DB, hostID int64) ([]CheckLatest, error) {
	rows, err := db.Query("SELECT host_id, service_id, present, metadata, checked_at FROM check_latest WHERE host_id = ?", hostID)
	if err != nil {
		return nil, fmt.Errorf("db: list check_latest: %w", err)
	}
	defer rows.Close()

	var checks []CheckLatest
	for rows.Next() {
		var c CheckLatest
		if err := rows.Scan(&c.HostID, &c.ServiceID, &c.Present, &c.Metadata, &c.CheckedAt); err != nil {
			return nil, fmt.Errorf("db: scan check_latest: %w", err)
		}
		checks = append(checks, c)
	}
	return checks, nil
}

func GetAllCheckLatest(db *sql.DB) ([]CheckLatest, error) {
	rows, err := db.Query("SELECT host_id, service_id, present, metadata, checked_at FROM check_latest")
	if err != nil {
		return nil, fmt.Errorf("db: list all check_latest: %w", err)
	}
	defer rows.Close()

	var checks []CheckLatest
	for rows.Next() {
		var c CheckLatest
		if err := rows.Scan(&c.HostID, &c.ServiceID, &c.Present, &c.Metadata, &c.CheckedAt); err != nil {
			return nil, fmt.Errorf("db: scan check_latest: %w", err)
		}
		checks = append(checks, c)
	}
	return checks, nil
}

// ============================================================
// GAPS
// ============================================================

type GapEntry struct {
	HostID      int64  `json:"host_id"`
	Hostname    string `json:"hostname"`
	ServiceID   int64  `json:"service_id"`
	ServiceName string `json:"service_name"`
	GroupName   string `json:"group_name,omitempty"`
}

func GetGaps(db *sql.DB) ([]GapEntry, error) {
	rows, err := db.Query(`
		SELECT h.id, h.hostname, sd.id, sd.name, COALESCE(sg.name, '') as group_name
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
		return nil, fmt.Errorf("db: get gaps: %w", err)
	}
	defer rows.Close()

	var gaps []GapEntry
	for rows.Next() {
		var g GapEntry
		if err := rows.Scan(&g.HostID, &g.Hostname, &g.ServiceID, &g.ServiceName, &g.GroupName); err != nil {
			return nil, fmt.Errorf("db: scan gap: %w", err)
		}
		gaps = append(gaps, g)
	}
	return gaps, nil
}

// ============================================================
// ACTIVE CHECK LATEST
// ============================================================

func GetActiveCheckLatestForHost(db *sql.DB, hostID int64) ([]ActiveCheckLatest, error) {
	rows, err := db.Query(
		"SELECT host_id, service_id, sentinel_id, success, latency_ms, message, metadata, checked_at FROM active_check_latest WHERE host_id = ?", hostID,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list active_check_latest: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheckLatest
	for rows.Next() {
		var c ActiveCheckLatest
		if err := rows.Scan(&c.HostID, &c.ServiceID, &c.SentinelID, &c.Success, &c.LatencyMs, &c.Message, &c.Metadata, &c.CheckedAt); err != nil {
			return nil, fmt.Errorf("db: scan active_check_latest: %w", err)
		}
		checks = append(checks, c)
	}
	return checks, nil
}

func GetAllActiveCheckLatest(db *sql.DB) ([]ActiveCheckLatest, error) {
	rows, err := db.Query("SELECT host_id, service_id, sentinel_id, success, latency_ms, message, metadata, checked_at FROM active_check_latest")
	if err != nil {
		return nil, fmt.Errorf("db: list all active_check_latest: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheckLatest
	for rows.Next() {
		var c ActiveCheckLatest
		if err := rows.Scan(&c.HostID, &c.ServiceID, &c.SentinelID, &c.Success, &c.LatencyMs, &c.Message, &c.Metadata, &c.CheckedAt); err != nil {
			return nil, fmt.Errorf("db: scan active_check_latest: %w", err)
		}
		checks = append(checks, c)
	}
	return checks, nil
}

func GetFailingActiveChecks(db *sql.DB) ([]ActiveCheckLatest, error) {
	rows, err := db.Query("SELECT host_id, service_id, sentinel_id, success, latency_ms, message, metadata, checked_at FROM active_check_latest WHERE success = false")
	if err != nil {
		return nil, fmt.Errorf("db: list failing active checks: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheckLatest
	for rows.Next() {
		var c ActiveCheckLatest
		if err := rows.Scan(&c.HostID, &c.ServiceID, &c.SentinelID, &c.Success, &c.LatencyMs, &c.Message, &c.Metadata, &c.CheckedAt); err != nil {
			return nil, fmt.Errorf("db: scan failing active check: %w", err)
		}
		checks = append(checks, c)
	}
	return checks, nil
}

// CountChecksRunSince returns the number of active checks whose latest
// result is more recent than `since`. Approximates the per-minute check
// throughput for the dashboard "live ops" counter without paying the
// cost of querying the time-series backend (Influx).
//
// Note: under-counts if a check has an interval shorter than the window
// (it can have multiple results in the window but only the latest is
// kept in active_check_latest). For default 60s+ intervals this matches
// the actual rate.
func CountChecksRunSince(db *sql.DB, since time.Time) (int, error) {
	var n int
	err := db.QueryRow(`SELECT COUNT(*) FROM active_check_latest WHERE checked_at >= ?`, since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("db: count checks run since: %w", err)
	}
	return n, nil
}

// ============================================================
// SENTINELS
// ============================================================

func CreateSentinel(db *sql.DB, s *Sentinel) error {
	result, err := db.Exec(
		"INSERT INTO sentinels (name, display_name, location, ip, ssh_user, arch, deploy_token, auth_token, username, enabled) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		s.Name, s.DisplayName, s.Location, s.IP, s.SSHUser, s.Arch, s.DeployToken, s.AuthToken, s.Username, s.Enabled,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: sentinel name already exists")
		}
		return fmt.Errorf("db: create sentinel: %w", err)
	}
	s.ID, _ = result.LastInsertId()
	return nil
}

const sentinelCols = "id, name, display_name, location, ip, ssh_user, arch, deploy_token, auth_token, username, has_ipv6, last_seen, enabled, created_at"

func scanSentinel(row interface{ Scan(...any) error }) (*Sentinel, error) {
	s := &Sentinel{}
	err := row.Scan(&s.ID, &s.Name, &s.DisplayName, &s.Location, &s.IP, &s.SSHUser, &s.Arch, &s.DeployToken, &s.AuthToken, &s.Username, &s.HasIPv6, &s.LastSeen, &s.Enabled, &s.CreatedAt)
	return s, err
}

func GetSentinel(db *sql.DB, id int64) (*Sentinel, error) {
	s, err := scanSentinel(db.QueryRow("SELECT "+sentinelCols+" FROM sentinels WHERE id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db: get sentinel: %w", err)
	}
	return s, nil
}

func GetSentinelByName(db *sql.DB, name string) (*Sentinel, error) {
	s, err := scanSentinel(db.QueryRow("SELECT "+sentinelCols+" FROM sentinels WHERE name = ?", name))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db: get sentinel by name: %w", err)
	}
	return s, nil
}

func ListSentinels(db *sql.DB) ([]Sentinel, error) {
	rows, err := db.Query("SELECT " + sentinelCols + " FROM sentinels ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("db: list sentinels: %w", err)
	}
	defer rows.Close()

	var sentinels []Sentinel
	for rows.Next() {
		s, err := scanSentinel(rows)
		if err != nil {
			return nil, fmt.Errorf("db: scan sentinel: %w", err)
		}
		sentinels = append(sentinels, *s)
	}
	return sentinels, nil
}

func ListDeployableSentinels(db *sql.DB) ([]Sentinel, error) {
	rows, err := db.Query("SELECT "+sentinelCols+" FROM sentinels WHERE enabled = true AND ip != '' AND deploy_token != '' ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("db: list deployable sentinels: %w", err)
	}
	defer rows.Close()

	var sentinels []Sentinel
	for rows.Next() {
		s, err := scanSentinel(rows)
		if err != nil {
			return nil, fmt.Errorf("db: scan sentinel: %w", err)
		}
		sentinels = append(sentinels, *s)
	}
	return sentinels, nil
}

func UpdateSentinel(db *sql.DB, s *Sentinel) error {
	result, err := db.Exec(
		"UPDATE sentinels SET name = ?, display_name = ?, location = ?, ip = ?, ssh_user = ?, arch = ?, enabled = ? WHERE id = ?",
		s.Name, s.DisplayName, s.Location, s.IP, s.SSHUser, s.Arch, s.Enabled, s.ID,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: sentinel name already exists")
		}
		return fmt.Errorf("db: update sentinel: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func UpdateSentinelDeployToken(db *sql.DB, id int64, encryptedToken string) error {
	_, err := db.Exec("UPDATE sentinels SET deploy_token = ? WHERE id = ?", encryptedToken, id)
	if err != nil {
		return fmt.Errorf("db: update sentinel deploy_token: %w", err)
	}
	return nil
}

func DeleteSentinel(db *sql.DB, id int64) error {
	result, err := db.Exec("DELETE FROM sentinels WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("db: delete sentinel: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func UpdateSentinelLastSeen(db *sql.DB, id int64) error {
	_, err := db.Exec("UPDATE sentinels SET last_seen = CURRENT_TIMESTAMP WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("db: update sentinel last_seen: %w", err)
	}
	return nil
}

func UpdateSentinelIPv6(db *sql.DB, id int64, hasIPv6 bool) error {
	_, err := db.Exec("UPDATE sentinels SET has_ipv6 = ? WHERE id = ?", hasIPv6, id)
	if err != nil {
		return fmt.Errorf("db: update sentinel has_ipv6: %w", err)
	}
	return nil
}

// ============================================================
// SETTINGS (key-value store)
// ============================================================

func GetSetting(db *sql.DB, key string) (string, error) {
	var value string
	err := db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("db: get setting: %w", err)
	}
	return value, nil
}

func SetSetting(db *sql.DB, key, value string) error {
	_, err := db.Exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	if err != nil {
		return fmt.Errorf("db: set setting: %w", err)
	}
	return nil
}

// ============================================================
// SENTINEL EXCLUSIONS
// ============================================================

func ListSentinelExclusions(db *sql.DB, sentinelID int64) ([]int64, error) {
	rows, err := db.Query("SELECT check_id FROM sentinel_exclusions WHERE sentinel_id = ?", sentinelID)
	if err != nil {
		return nil, fmt.Errorf("db: list sentinel exclusions: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("db: scan sentinel exclusion: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func CreateSentinelExclusion(db *sql.DB, sentinelID, checkID int64) error {
	_, err := db.Exec("INSERT OR IGNORE INTO sentinel_exclusions (sentinel_id, check_id) VALUES (?, ?)", sentinelID, checkID)
	if err != nil {
		return fmt.Errorf("db: create sentinel exclusion: %w", err)
	}
	return nil
}

func DeleteSentinelExclusion(db *sql.DB, sentinelID, checkID int64) error {
	result, err := db.Exec("DELETE FROM sentinel_exclusions WHERE sentinel_id = ? AND check_id = ?", sentinelID, checkID)
	if err != nil {
		return fmt.Errorf("db: delete sentinel exclusion: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func ListActiveChecksForSentinel(db *sql.DB, sentinelID int64) ([]ActiveCheck, error) {
	rows, err := db.Query(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks
		 WHERE enabled = true
		 AND id NOT IN (SELECT check_id FROM sentinel_exclusions WHERE sentinel_id = ?)
		 ORDER BY id`, sentinelID,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list active checks for sentinel: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var c ActiveCheck
		var configStr string
		if err := rows.Scan(&c.ID, &c.HostID, &c.ServiceID, &c.PluginType, &c.Target, &configStr, &c.Conditions, &c.CheckInterval, &c.Timeout, &c.Enabled, &c.NextRunAt, &c.CreatedAt, &c.UpdatedAt, &c.NotifyURLs, &c.NotifyDownThreshold, &c.NotifyUpThreshold); err != nil {
			return nil, fmt.Errorf("db: scan active check for sentinel: %w", err)
		}
		c.Config = json.RawMessage(configStr)
		checks = append(checks, c)
	}
	return checks, nil
}

// ============================================================
// DISCOVERED HOSTS
// ============================================================

func ListDiscoveredHosts(db *sql.DB) ([]DiscoveredHost, error) {
	rows, err := db.Query("SELECT id, identifier, service_id, metadata, first_seen, dismissed FROM discovered_hosts WHERE dismissed = false ORDER BY first_seen DESC")
	if err != nil {
		return nil, fmt.Errorf("db: list discovered: %w", err)
	}
	defer rows.Close()

	var hosts []DiscoveredHost
	for rows.Next() {
		var h DiscoveredHost
		if err := rows.Scan(&h.ID, &h.Identifier, &h.ServiceID, &h.Metadata, &h.FirstSeen, &h.Dismissed); err != nil {
			return nil, fmt.Errorf("db: scan discovered: %w", err)
		}
		hosts = append(hosts, h)
	}
	return hosts, nil
}

func DismissDiscoveredHost(db *sql.DB, id int64) error {
	result, err := db.Exec("UPDATE discovered_hosts SET dismissed = true WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("db: dismiss discovered: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func GetDiscoveredHost(db *sql.DB, id int64) (*DiscoveredHost, error) {
	h := &DiscoveredHost{}
	err := db.QueryRow(
		"SELECT id, identifier, service_id, metadata, first_seen, dismissed FROM discovered_hosts WHERE id = ?", id,
	).Scan(&h.ID, &h.Identifier, &h.ServiceID, &h.Metadata, &h.FirstSeen, &h.Dismissed)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db: get discovered: %w", err)
	}
	return h, nil
}

// ============================================================
// AUDIT LOG
// ============================================================

func CreateAuditLog(db *sql.DB, entry *AuditLogEntry) error {
	_, err := db.Exec(
		"INSERT INTO audit_log (username, action, target, details) VALUES (?, ?, ?, ?)",
		entry.Username, entry.Action, entry.Target, entry.Details,
	)
	if err != nil {
		return fmt.Errorf("db: create audit log: %w", err)
	}
	return nil
}

func ListAuditLog(db *sql.DB, username, action, since, until string) ([]AuditLogEntry, error) {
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

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("db: list audit: %w", err)
	}
	defer rows.Close()

	var entries []AuditLogEntry
	for rows.Next() {
		var e AuditLogEntry
		if err := rows.Scan(&e.ID, &e.Username, &e.Action, &e.Target, &e.Details, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("db: scan audit: %w", err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// ============================================================
// PROVIDER FUNCTIONS
// ============================================================

func UpsertCheckLatest(db *sql.DB, hostID, serviceID int64, present bool, metadata string) error {
	_, err := db.Exec(`
		INSERT INTO check_latest (host_id, service_id, present, metadata, checked_at)
		VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT (host_id, service_id) DO UPDATE SET
			present = excluded.present,
			metadata = excluded.metadata,
			checked_at = excluded.checked_at
	`, hostID, serviceID, present, metadata)
	if err != nil {
		return fmt.Errorf("db: upsert check_latest: %w", err)
	}
	return nil
}

func UpsertDiscoveredHost(db *sql.DB, identifier string, serviceID int64, metadata string) error {
	_, err := db.Exec(`
		INSERT INTO discovered_hosts (identifier, service_id, metadata, first_seen, dismissed)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP, false)
		ON CONFLICT (identifier, service_id) DO UPDATE SET
			metadata = excluded.metadata
	`, identifier, serviceID, metadata)
	if err != nil {
		return fmt.Errorf("db: upsert discovered_host: %w", err)
	}
	return nil
}

func FindHostByIdentifier(db *sql.DB, identifier string) (*Host, error) {
	const cols = "id, hostname, display_name, description, tags, group_id, created_at, updated_at"

	// Try exact hostname match first
	h := &Host{}
	err := db.QueryRow(
		"SELECT "+cols+" FROM hosts WHERE hostname = ?", identifier,
	).Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt)
	if err == nil {
		return h, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("db: find host by hostname: %w", err)
	}

	// Try case-insensitive hostname match (e.g. "EX2" → "ex2.monmailpro.lu")
	err = db.QueryRow(
		"SELECT "+cols+" FROM hosts WHERE LOWER(hostname) = LOWER(?)", identifier,
	).Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt)
	if err == nil {
		return h, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("db: find host by hostname ci: %w", err)
	}

	// Try short hostname prefix match (e.g. "EX2" matches "ex2.monmailpro.lu")
	err = db.QueryRow(
		"SELECT "+cols+" FROM hosts WHERE LOWER(hostname) LIKE LOWER(?) || '.%' LIMIT 1", identifier,
	).Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt)
	if err == nil {
		return h, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("db: find host by short hostname: %w", err)
	}

	// Try alias match (case-insensitive)
	err = db.QueryRow(`
		SELECT h.id, h.hostname, h.display_name, h.description, h.tags, h.group_id, h.created_at, h.updated_at
		FROM hosts h
		JOIN host_aliases ha ON ha.host_id = h.id
		WHERE LOWER(ha.alias) = LOWER(?)
		LIMIT 1
	`, identifier).Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt)
	if err == nil {
		return h, nil
	}
	if err != sql.ErrNoRows {
		return nil, fmt.Errorf("db: find host by alias: %w", err)
	}

	return nil, nil
}

func ListEnabledProviderServices(db *sql.DB) ([]ServiceDefinition, error) {
	rows, err := db.Query(
		"SELECT id, name, type, category, group_id, display_name, config, enabled, mandatory, public, check_interval, created_at FROM service_definitions WHERE category = 'provider' AND enabled = true ORDER BY name",
	)
	if err != nil {
		return nil, fmt.Errorf("db: list enabled provider services: %w", err)
	}
	defer rows.Close()

	var services []ServiceDefinition
	for rows.Next() {
		var s ServiceDefinition
		if err := rows.Scan(&s.ID, &s.Name, &s.Type, &s.Category, &s.GroupID, &s.DisplayName, &s.Config, &s.Enabled, &s.Mandatory, &s.Public, &s.CheckInterval, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("db: scan provider service: %w", err)
		}
		services = append(services, s)
	}
	return services, nil
}

func MarkHostsAbsentForService(db *sql.DB, serviceID int64, presentHostIDs []int64, checkedAt time.Time) (int64, error) {
	if len(presentHostIDs) == 0 {
		// No hosts present → mark all as absent for this service
		result, err := db.Exec(`
			UPDATE check_latest SET present = false, checked_at = ?
			WHERE service_id = ? AND present = true
		`, checkedAt, serviceID)
		if err != nil {
			return 0, fmt.Errorf("db: mark all absent: %w", err)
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

	result, err := db.Exec(query, args...)
	if err != nil {
		return 0, fmt.Errorf("db: mark absent: %w", err)
	}
	n, _ := result.RowsAffected()
	return n, nil
}

// ============================================================
// HOST CHECK SUMMARIES
// ============================================================

type CheckSummary struct {
	Expected int
	Present  int
}

func GetHostCheckSummaries(db *sql.DB) (map[int64]CheckSummary, error) {
	rows, err := db.Query(`
		SELECT he.host_id,
			COUNT(DISTINCT he.service_id) as expected,
			COUNT(DISTINCT CASE WHEN cl.present = true THEN cl.service_id END) as present
		FROM host_expectations he
		LEFT JOIN check_latest cl ON cl.host_id = he.host_id AND cl.service_id = he.service_id
		WHERE he.expected = true
		GROUP BY he.host_id
	`)
	if err != nil {
		return nil, fmt.Errorf("db: get check summaries: %w", err)
	}
	defer rows.Close()

	summaries := make(map[int64]CheckSummary)
	for rows.Next() {
		var hostID int64
		var s CheckSummary
		if err := rows.Scan(&hostID, &s.Expected, &s.Present); err != nil {
			return nil, fmt.Errorf("db: scan check summary: %w", err)
		}
		summaries[hostID] = s
	}
	return summaries, nil
}

// ============================================================
// DASHBOARD SUMMARY
// ============================================================

type DashboardSummary struct {
	TotalHosts      int `json:"total_hosts"`
	TotalServices   int `json:"total_services"`
	TotalGroups     int `json:"total_groups"`
	TotalGaps       int `json:"total_gaps"`
	TotalSentinels  int `json:"total_sentinels"`
	TotalDiscovered int `json:"total_discovered"`
	TotalExpectations int `json:"total_expectations"`
	FailingActive   int `json:"failing_active_checks"`
	Groups          []GroupSummary `json:"groups"`
}

type GroupSummary struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	DisplayName  string `json:"display_name"`
	Description  string `json:"description"`
	Icon         string `json:"icon"`
	SortOrder    int    `json:"sort_order"`
	HostCount    int    `json:"host_count"`
	GapCount     int    `json:"gap_count"`
	ServiceCount int    `json:"service_count"`
}

func GetDashboardSummary(db *sql.DB) (*DashboardSummary, error) {
	s := &DashboardSummary{}

	db.QueryRow("SELECT COUNT(*) FROM hosts").Scan(&s.TotalHosts)
	db.QueryRow("SELECT COUNT(*) FROM service_definitions").Scan(&s.TotalServices)
	db.QueryRow("SELECT COUNT(*) FROM service_groups").Scan(&s.TotalGroups)
	db.QueryRow("SELECT COUNT(*) FROM host_expectations WHERE expected = true").Scan(&s.TotalExpectations)
	db.QueryRow("SELECT COUNT(*) FROM sentinels WHERE enabled = true").Scan(&s.TotalSentinels)
	db.QueryRow("SELECT COUNT(*) FROM discovered_hosts WHERE dismissed = false").Scan(&s.TotalDiscovered)
	db.QueryRow("SELECT COUNT(*) FROM active_check_latest WHERE success = false").Scan(&s.FailingActive)

	db.QueryRow(`
		SELECT COUNT(*) FROM host_expectations he
		WHERE he.expected = true
		AND NOT EXISTS (
			SELECT 1 FROM check_latest cl
			WHERE cl.host_id = he.host_id AND cl.service_id = he.service_id AND cl.present = true
		)
	`).Scan(&s.TotalGaps)

	rows, err := db.Query(`
		SELECT sg.id, sg.name, COALESCE(sg.display_name,''), COALESCE(sg.description,''), COALESCE(sg.icon,''), sg.sort_order,
			(SELECT COUNT(*) FROM hosts h WHERE h.group_id = sg.id) as host_count,
			COUNT(DISTINCT sd.id) as service_count,
			(SELECT COUNT(*) FROM host_expectations he2
			 JOIN service_definitions sd2 ON sd2.id = he2.service_id
			 WHERE sd2.group_id = sg.id AND he2.expected = true
			 AND NOT EXISTS (
				 SELECT 1 FROM check_latest cl
				 WHERE cl.host_id = he2.host_id AND cl.service_id = he2.service_id AND cl.present = true
			 )) as gap_count
		FROM service_groups sg
		LEFT JOIN service_definitions sd ON sd.group_id = sg.id
		GROUP BY sg.id
		ORDER BY sg.sort_order, sg.name
	`)
	if err != nil {
		return s, nil
	}
	defer rows.Close()

	for rows.Next() {
		var g GroupSummary
		if err := rows.Scan(&g.ID, &g.Name, &g.DisplayName, &g.Description, &g.Icon, &g.SortOrder, &g.HostCount, &g.ServiceCount, &g.GapCount); err != nil {
			continue
		}
		s.Groups = append(s.Groups, g)
	}

	return s, nil
}

// ============================================================
// ACTIVE CHECKS
// ============================================================

func CreateActiveCheck(db *sql.DB, ac *ActiveCheck) error {
	result, err := db.Exec(
		`INSERT INTO active_checks (host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, notify_urls, notify_down_threshold, notify_up_threshold)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ac.HostID, ac.ServiceID, ac.PluginType, ac.Target, string(ac.Config), ac.Conditions, ac.CheckInterval, ac.Timeout, ac.Enabled,
		ac.NotifyURLs, ac.NotifyDownThreshold, ac.NotifyUpThreshold,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: active check already exists for this host/plugin/target combination")
		}
		return fmt.Errorf("db: create active check: %w", err)
	}
	ac.ID, _ = result.LastInsertId()
	return nil
}

func GetActiveCheck(db *sql.DB, id int64) (*ActiveCheck, error) {
	ac := &ActiveCheck{}
	var configStr string
	err := db.QueryRow(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks WHERE id = ?`, id,
	).Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db: get active check: %w", err)
	}
	ac.Config = json.RawMessage(configStr)
	return ac, nil
}

func ListActiveChecks(db *sql.DB) ([]ActiveCheck, error) {
	rows, err := db.Query(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks ORDER BY id`,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list active checks: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var ac ActiveCheck
		var configStr string
		if err := rows.Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold); err != nil {
			return nil, fmt.Errorf("db: scan active check: %w", err)
		}
		ac.Config = json.RawMessage(configStr)
		checks = append(checks, ac)
	}
	return checks, nil
}

func ListActiveChecksByHost(db *sql.DB, hostID int64) ([]ActiveCheck, error) {
	rows, err := db.Query(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks WHERE host_id = ? ORDER BY id`, hostID,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list active checks by host: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var ac ActiveCheck
		var configStr string
		if err := rows.Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold); err != nil {
			return nil, fmt.Errorf("db: scan active check: %w", err)
		}
		ac.Config = json.RawMessage(configStr)
		checks = append(checks, ac)
	}
	return checks, nil
}

func ListActiveChecksByService(db *sql.DB, serviceID int64) ([]ActiveCheck, error) {
	rows, err := db.Query(
		`SELECT id, host_id, service_id, plugin_type, target, config, conditions, check_interval, timeout, enabled, next_run_at, created_at, updated_at, notify_urls, notify_down_threshold, notify_up_threshold
		 FROM active_checks WHERE service_id = ? ORDER BY id`, serviceID,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list active checks by service: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var ac ActiveCheck
		var configStr string
		if err := rows.Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold); err != nil {
			return nil, fmt.Errorf("db: scan active check: %w", err)
		}
		ac.Config = json.RawMessage(configStr)
		checks = append(checks, ac)
	}
	return checks, nil
}

func ListDueActiveChecks(db *sql.DB) ([]ActiveCheck, error) {
	rows, err := db.Query(
		`SELECT ac.id, ac.host_id, ac.service_id, ac.plugin_type, ac.target, ac.config, ac.conditions, ac.check_interval, ac.timeout, ac.enabled, ac.next_run_at, ac.created_at, ac.updated_at, ac.notify_urls, ac.notify_down_threshold, ac.notify_up_threshold, h.hostname
		 FROM active_checks ac
		 JOIN hosts h ON h.id = ac.host_id
		 WHERE ac.enabled = true AND ac.next_run_at <= datetime('now') ORDER BY ac.next_run_at`,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list due active checks: %w", err)
	}
	defer rows.Close()

	var checks []ActiveCheck
	for rows.Next() {
		var ac ActiveCheck
		var configStr string
		if err := rows.Scan(&ac.ID, &ac.HostID, &ac.ServiceID, &ac.PluginType, &ac.Target, &configStr, &ac.Conditions, &ac.CheckInterval, &ac.Timeout, &ac.Enabled, &ac.NextRunAt, &ac.CreatedAt, &ac.UpdatedAt, &ac.NotifyURLs, &ac.NotifyDownThreshold, &ac.NotifyUpThreshold, &ac.Hostname); err != nil {
			return nil, fmt.Errorf("db: scan due active check: %w", err)
		}
		ac.Config = json.RawMessage(configStr)
		checks = append(checks, ac)
	}
	return checks, nil
}

func UpdateActiveCheck(db *sql.DB, ac *ActiveCheck) error {
	result, err := db.Exec(
		`UPDATE active_checks SET host_id = ?, service_id = ?, plugin_type = ?, target = ?, config = ?, conditions = ?, check_interval = ?, timeout = ?, enabled = ?, notify_urls = ?, notify_down_threshold = ?, notify_up_threshold = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		ac.HostID, ac.ServiceID, ac.PluginType, ac.Target, string(ac.Config), ac.Conditions, ac.CheckInterval, ac.Timeout, ac.Enabled, ac.NotifyURLs, ac.NotifyDownThreshold, ac.NotifyUpThreshold, ac.ID,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: active check already exists for this host/plugin/target combination")
		}
		return fmt.Errorf("db: update active check: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func DeleteActiveCheck(db *sql.DB, id int64) error {
	result, err := db.Exec("DELETE FROM active_checks WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("db: delete active check: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func UpdateNextRunAt(db *sql.DB, id int64, intervalSec int) error {
	_, err := db.Exec(
		`UPDATE active_checks SET next_run_at = datetime('now', ? || ' seconds') WHERE id = ?`,
		fmt.Sprintf("+%d", intervalSec), id,
	)
	if err != nil {
		return fmt.Errorf("db: update next_run_at: %w", err)
	}
	return nil
}

// ============================================================
// ACTIVE CHECK RESULTS
// ============================================================

func InsertActiveCheckResult(db *sql.DB, r *ActiveCheckResult) error {
	result, err := db.Exec(
		`INSERT INTO active_check_results (check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met)
		 VALUES (?, ?, CURRENT_TIMESTAMP, ?, ?, ?, ?, ?)`,
		r.CheckID, r.SentinelID, r.Status, r.LatencyMs, r.Message, string(r.Details), r.ConditionsMet,
	)
	if err != nil {
		return fmt.Errorf("db: insert active check result: %w", err)
	}
	r.ID, _ = result.LastInsertId()
	return nil
}

func GetLastActiveCheckResult(db *sql.DB, checkID int64) (*ActiveCheckResult, error) {
	r := &ActiveCheckResult{}
	var detailsStr *string
	err := db.QueryRow(
		`SELECT id, check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met
		 FROM active_check_results WHERE check_id = ? ORDER BY timestamp DESC LIMIT 1`, checkID,
	).Scan(&r.ID, &r.CheckID, &r.SentinelID, &r.Timestamp, &r.Status, &r.LatencyMs, &r.Message, &detailsStr, &r.ConditionsMet)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("db: get last active check result: %w", err)
	}
	if detailsStr != nil {
		r.Details = json.RawMessage(*detailsStr)
	}
	return r, nil
}

func ListActiveCheckResults(db *sql.DB, checkID int64, limit int) ([]ActiveCheckResult, error) {
	rows, err := db.Query(
		`SELECT id, check_id, sentinel_id, timestamp, status, latency_ms, message, details, conditions_met
		 FROM active_check_results WHERE check_id = ? ORDER BY timestamp DESC LIMIT ?`, checkID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list active check results: %w", err)
	}
	defer rows.Close()

	var results []ActiveCheckResult
	for rows.Next() {
		var r ActiveCheckResult
		var detailsStr *string
		if err := rows.Scan(&r.ID, &r.CheckID, &r.SentinelID, &r.Timestamp, &r.Status, &r.LatencyMs, &r.Message, &detailsStr, &r.ConditionsMet); err != nil {
			return nil, fmt.Errorf("db: scan active check result: %w", err)
		}
		if detailsStr != nil {
			r.Details = json.RawMessage(*detailsStr)
		}
		results = append(results, r)
	}
	return results, nil
}

// GetLastActiveCheckResultPerSource returns the latest result per source (server + each sentinel) for a check.
func GetLastActiveCheckResultPerSource(db *sql.DB, checkID int64) ([]ActiveCheckResult, error) {
	rows, err := db.Query(
		`SELECT r.id, r.check_id, r.sentinel_id, r.timestamp, r.status, r.latency_ms, r.message, r.details, r.conditions_met
		 FROM active_check_results r
		 INNER JOIN (
		     SELECT COALESCE(sentinel_id, 0) AS src, MAX(id) AS max_id
		     FROM active_check_results
		     WHERE check_id = ?
		     GROUP BY COALESCE(sentinel_id, 0)
		 ) latest ON r.id = latest.max_id
		 ORDER BY r.sentinel_id NULLS FIRST`, checkID,
	)
	if err != nil {
		return nil, fmt.Errorf("db: get last results per source: %w", err)
	}
	defer rows.Close()

	var results []ActiveCheckResult
	for rows.Next() {
		var r ActiveCheckResult
		var detailsStr *string
		if err := rows.Scan(&r.ID, &r.CheckID, &r.SentinelID, &r.Timestamp, &r.Status, &r.LatencyMs, &r.Message, &detailsStr, &r.ConditionsMet); err != nil {
			return nil, fmt.Errorf("db: scan result per source: %w", err)
		}
		if detailsStr != nil {
			r.Details = json.RawMessage(*detailsStr)
		}
		results = append(results, r)
	}
	return results, nil
}

func PurgeOldActiveCheckResults(db *sql.DB, days, batchSize int) (int64, error) {
	var totalDeleted int64
	for {
		result, err := db.Exec(`DELETE FROM active_check_results WHERE id IN (
			SELECT id FROM active_check_results WHERE timestamp < datetime('now', ? || ' days') LIMIT ?
		)`, fmt.Sprintf("-%d", days), batchSize)
		if err != nil {
			return totalDeleted, fmt.Errorf("db: purge old active check results: %w", err)
		}
		rows, _ := result.RowsAffected()
		totalDeleted += rows
		if rows < int64(batchSize) {
			break
		}
	}
	return totalDeleted, nil
}

// ---------------------------------------------------------------------------
// API Tokens
// ---------------------------------------------------------------------------

func CreateAPIToken(database *sql.DB, name, tokenHash, username string, expiresAt *time.Time) (int64, error) {
	result, err := database.Exec(
		`INSERT INTO api_tokens (name, token_hash, username, expires_at) VALUES (?, ?, ?, ?)`,
		name, tokenHash, username, expiresAt,
	)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func ListAPITokens(database *sql.DB, username string) ([]APIToken, error) {
	rows, err := database.Query(
		`SELECT id, name, username, enabled, last_used, created_at, expires_at
		 FROM api_tokens WHERE username = ? ORDER BY created_at DESC`, username,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tokens []APIToken
	for rows.Next() {
		var t APIToken
		if err := rows.Scan(&t.ID, &t.Name, &t.Username, &t.Enabled, &t.LastUsed, &t.CreatedAt, &t.ExpiresAt); err != nil {
			return nil, err
		}
		tokens = append(tokens, t)
	}
	return tokens, nil
}

func GetAPITokenByHash(database *sql.DB, tokenHash string) (*APIToken, error) {
	var t APIToken
	err := database.QueryRow(
		`SELECT id, name, username, enabled, last_used, created_at, expires_at
		 FROM api_tokens WHERE token_hash = ? AND enabled = true`, tokenHash,
	).Scan(&t.ID, &t.Name, &t.Username, &t.Enabled, &t.LastUsed, &t.CreatedAt, &t.ExpiresAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Check expiration
	if t.ExpiresAt != nil && t.ExpiresAt.Before(time.Now()) {
		return nil, nil
	}
	return &t, nil
}

func UpdateAPITokenLastUsed(database *sql.DB, id int64) error {
	_, err := database.Exec(`UPDATE api_tokens SET last_used = ? WHERE id = ?`, time.Now(), id)
	return err
}

func DeleteAPIToken(database *sql.DB, id int64, username string) error {
	result, err := database.Exec(`DELETE FROM api_tokens WHERE id = ? AND username = ?`, id, username)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

// ── Notification Channels ───────────────────────────────────────────

func CreateNotificationChannel(database *sql.DB, nc *NotificationChannel) error {
	result, err := database.Exec(
		`INSERT INTO notification_channels (name, type, url, enabled, username) VALUES (?, ?, ?, ?, ?)`,
		nc.Name, nc.Type, nc.URL, nc.Enabled, nc.Username,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
			return fmt.Errorf("conflict: channel name already exists")
		}
		return err
	}
	nc.ID, _ = result.LastInsertId()
	return nil
}

func GetNotificationChannel(database *sql.DB, id int64) (*NotificationChannel, error) {
	nc := &NotificationChannel{}
	err := database.QueryRow(
		`SELECT id, name, type, url, enabled, username, created_at FROM notification_channels WHERE id = ?`, id,
	).Scan(&nc.ID, &nc.Name, &nc.Type, &nc.URL, &nc.Enabled, &nc.Username, &nc.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return nc, err
}

func ListNotificationChannels(database *sql.DB, username string) ([]NotificationChannel, error) {
	rows, err := database.Query(
		`SELECT id, name, type, url, enabled, username, created_at FROM notification_channels WHERE username = ? ORDER BY name`, username,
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

func UpdateNotificationChannel(database *sql.DB, nc *NotificationChannel) error {
	result, err := database.Exec(
		`UPDATE notification_channels SET name = ?, type = ?, url = ?, enabled = ? WHERE id = ? AND username = ?`,
		nc.Name, nc.Type, nc.URL, nc.Enabled, nc.ID, nc.Username,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint") {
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

func DeleteNotificationChannel(database *sql.DB, id int64, username string) error {
	result, err := database.Exec(`DELETE FROM notification_channels WHERE id = ? AND username = ?`, id, username)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("not found")
	}
	return nil
}

func SetHostChannels(database *sql.DB, hostID int64, channelIDs []int64) error {
	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM host_channels WHERE host_id = ?`, hostID); err != nil {
		return err
	}
	for _, chID := range channelIDs {
		if _, err := tx.Exec(`INSERT INTO host_channels (host_id, channel_id) VALUES (?, ?)`, hostID, chID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func ListHostChannelIDs(database *sql.DB, hostID int64) ([]int64, error) {
	rows, err := database.Query(`SELECT channel_id FROM host_channels WHERE host_id = ?`, hostID)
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

// ListChannelURLsForHost returns the encrypted URLs for all enabled channels linked to a host.
func ListChannelURLsForHost(database *sql.DB, hostID int64) ([]string, error) {
	rows, err := database.Query(
		`SELECT nc.url FROM host_channels hc
		 JOIN notification_channels nc ON nc.id = hc.channel_id
		 WHERE hc.host_id = ? AND nc.enabled = true`, hostID,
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

// ============================================================
// INCIDENTS
// ============================================================

func OpenIncident(database *sql.DB, inc *Incident) error {
	result, err := database.Exec(
		`INSERT INTO incidents (type, check_id, host_id, service_id, status, title, message) VALUES (?, ?, ?, ?, 'open', ?, ?)`,
		inc.Type, inc.CheckID, inc.HostID, inc.ServiceID, inc.Title, inc.Message,
	)
	if err != nil {
		return fmt.Errorf("db: open incident: %w", err)
	}
	inc.ID, _ = result.LastInsertId()
	return nil
}

func ResolveIncidents(database *sql.DB, checkID int64) error {
	_, err := database.Exec(
		`UPDATE incidents SET status = 'resolved', resolved_at = CURRENT_TIMESTAMP WHERE check_id = ? AND status = 'open'`,
		checkID,
	)
	if err != nil {
		return fmt.Errorf("db: resolve incidents: %w", err)
	}
	return nil
}

func GetOpenIncidents(database *sql.DB) ([]Incident, error) {
	rows, err := database.Query(
		`SELECT id, type, check_id, host_id, service_id, status, title, message, started_at, resolved_at
		 FROM incidents WHERE status = 'open' ORDER BY started_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("db: get open incidents: %w", err)
	}
	defer rows.Close()
	return scanIncidents(rows)
}

func ListIncidents(database *sql.DB, since time.Time, status string) ([]Incident, error) {
	query := `SELECT id, type, check_id, host_id, service_id, status, title, message, started_at, resolved_at
		FROM incidents WHERE started_at >= ?`
	args := []any{since}
	if status != "" {
		query += " AND status = ?"
		args = append(args, status)
	}
	query += " ORDER BY started_at DESC LIMIT 100"
	rows, err := database.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("db: list incidents: %w", err)
	}
	defer rows.Close()
	return scanIncidents(rows)
}

func scanIncidents(rows *sql.Rows) ([]Incident, error) {
	var incidents []Incident
	for rows.Next() {
		var inc Incident
		if err := rows.Scan(&inc.ID, &inc.Type, &inc.CheckID, &inc.HostID, &inc.ServiceID, &inc.Status, &inc.Title, &inc.Message, &inc.StartedAt, &inc.ResolvedAt); err != nil {
			return nil, fmt.Errorf("db: scan incident: %w", err)
		}
		incidents = append(incidents, inc)
	}
	return incidents, nil
}

// ============================================================
// HISTORICAL DATA & AVAILABILITY
// ============================================================

func GetActiveCheckHistory(database *sql.DB, checkID int64, since time.Time) ([]ActiveCheckHistoryPoint, error) {
	rows, err := database.Query(
		`SELECT timestamp, status, latency_ms FROM active_check_results
		 WHERE check_id = ? AND timestamp >= ? ORDER BY timestamp ASC LIMIT 500`,
		checkID, since,
	)
	if err != nil {
		return nil, fmt.Errorf("db: get active check history: %w", err)
	}
	defer rows.Close()

	var points []ActiveCheckHistoryPoint
	for rows.Next() {
		var p ActiveCheckHistoryPoint
		if err := rows.Scan(&p.Timestamp, &p.Status, &p.LatencyMs); err != nil {
			return nil, fmt.Errorf("db: scan history point: %w", err)
		}
		points = append(points, p)
	}
	return points, nil
}

func GetServiceAvailability(database *sql.DB, since time.Time) ([]ServiceAvailability, error) {
	rows, err := database.Query(`
		SELECT ac.host_id, COALESCE(h.hostname, ''), COALESCE(sg.name, ''),
			ROUND(100.0 * SUM(CASE WHEN r.status = 'up' THEN 1 ELSE 0 END) / COUNT(*), 2)
		FROM active_check_results r
		JOIN active_checks ac ON ac.id = r.check_id
		JOIN hosts h ON h.id = ac.host_id
		LEFT JOIN service_groups sg ON sg.id = h.group_id
		WHERE r.timestamp >= ? AND ac.enabled = true
		GROUP BY ac.host_id
		ORDER BY h.hostname
	`, since)
	if err != nil {
		return nil, fmt.Errorf("db: get service availability: %w", err)
	}
	defer rows.Close()

	var avail []ServiceAvailability
	for rows.Next() {
		var sa ServiceAvailability
		if err := rows.Scan(&sa.ServiceID, &sa.ServiceName, &sa.GroupName, &sa.UptimePct); err != nil {
			return nil, fmt.Errorf("db: scan availability: %w", err)
		}
		avail = append(avail, sa)
	}
	return avail, nil
}

// ============================================================
// PUBLIC STATUS PAGE
// ============================================================

// ============================================================
// HOST TAGS
// ============================================================

func SetHostTags(database *sql.DB, hostID int64, tags []Tag) error {
	tx, err := database.Begin()
	if err != nil {
		return fmt.Errorf("db: begin tx: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM host_tags WHERE host_id = ?`, hostID); err != nil {
		return fmt.Errorf("db: delete host tags: %w", err)
	}
	for _, t := range tags {
		if t.Key == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO host_tags (host_id, key, value) VALUES (?, ?, ?)`, hostID, t.Key, t.Value); err != nil {
			return fmt.Errorf("db: insert host tag: %w", err)
		}
	}
	return tx.Commit()
}

func GetHostTags(database *sql.DB, hostID int64) ([]Tag, error) {
	rows, err := database.Query(`SELECT key, value FROM host_tags WHERE host_id = ? ORDER BY key, value`, hostID)
	if err != nil {
		return nil, fmt.Errorf("db: get host tags: %w", err)
	}
	defer rows.Close()

	var tags []Tag
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.Key, &t.Value); err != nil {
			return nil, fmt.Errorf("db: scan host tag: %w", err)
		}
		tags = append(tags, t)
	}
	return tags, nil
}

func ListHostsByTag(database *sql.DB, key, value string) ([]Host, error) {
	rows, err := database.Query(`
		SELECT h.id, h.hostname, h.display_name, h.description, h.tags, h.group_id, h.created_at, h.updated_at
		FROM hosts h
		JOIN host_tags ht ON ht.host_id = h.id
		WHERE ht.key = ? AND ht.value = ?
		ORDER BY h.hostname`, key, value)
	if err != nil {
		return nil, fmt.Errorf("db: list hosts by tag: %w", err)
	}
	defer rows.Close()

	var hosts []Host
	for rows.Next() {
		var h Host
		if err := rows.Scan(&h.ID, &h.Hostname, &h.DisplayName, &h.Description, &h.Tags, &h.GroupID, &h.CreatedAt, &h.UpdatedAt); err != nil {
			return nil, fmt.Errorf("db: scan host by tag: %w", err)
		}
		hosts = append(hosts, h)
	}
	return hosts, nil
}

func ListTagKeys(database *sql.DB) ([]string, error) {
	rows, err := database.Query(`SELECT DISTINCT key FROM host_tags ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("db: list tag keys: %w", err)
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, fmt.Errorf("db: scan tag key: %w", err)
		}
		keys = append(keys, k)
	}
	return keys, nil
}

func ListTagValues(database *sql.DB, key string) ([]string, error) {
	rows, err := database.Query(`SELECT DISTINCT value FROM host_tags WHERE key = ? ORDER BY value`, key)
	if err != nil {
		return nil, fmt.Errorf("db: list tag values: %w", err)
	}
	defer rows.Close()

	var values []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("db: scan tag value: %w", err)
		}
		values = append(values, v)
	}
	return values, nil
}

// ============================================================
// HOST METRICS
// ============================================================

func UpsertHostMetric(database *sql.DB, hostID int64, m *HostMetric) error {
	labelsJSON, err := json.Marshal(m.Labels)
	if err != nil {
		return fmt.Errorf("db: marshal metric labels: %w", err)
	}
	_, err = database.Exec(`
		INSERT INTO host_metrics (host_id, metric_name, metric_value, unit, labels, status, message, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(host_id, metric_name, labels)
		DO UPDATE SET metric_value = excluded.metric_value, unit = excluded.unit,
			status = excluded.status, message = excluded.message, updated_at = CURRENT_TIMESTAMP`,
		hostID, m.MetricName, m.MetricValue, m.Unit, string(labelsJSON), m.Status, m.Message)
	if err != nil {
		return fmt.Errorf("db: upsert host metric: %w", err)
	}
	return nil
}

func UpsertHostMetrics(database *sql.DB, hostID int64, metrics []HostMetric) error {
	tx, err := database.Begin()
	if err != nil {
		return fmt.Errorf("db: begin tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO host_metrics (host_id, metric_name, metric_value, unit, labels, status, message, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(host_id, metric_name, labels)
		DO UPDATE SET metric_value = excluded.metric_value, unit = excluded.unit,
			status = excluded.status, message = excluded.message, updated_at = CURRENT_TIMESTAMP`)
	if err != nil {
		return fmt.Errorf("db: prepare upsert: %w", err)
	}
	defer stmt.Close()

	for _, m := range metrics {
		labelsJSON, err := json.Marshal(m.Labels)
		if err != nil {
			return fmt.Errorf("db: marshal metric labels: %w", err)
		}
		if _, err := stmt.Exec(hostID, m.MetricName, m.MetricValue, m.Unit, string(labelsJSON), m.Status, m.Message); err != nil {
			return fmt.Errorf("db: upsert host metric %q: %w", m.MetricName, err)
		}
	}
	return tx.Commit()
}

func GetHostMetrics(database *sql.DB, hostID int64) ([]HostMetric, error) {
	return queryHostMetrics(database, `
		SELECT id, host_id, metric_name, metric_value, unit, labels, status, message, updated_at
		FROM host_metrics WHERE host_id = ? ORDER BY metric_name, labels`, hostID)
}

func GetHostMetricsByName(database *sql.DB, hostID int64, name string) ([]HostMetric, error) {
	return queryHostMetrics(database, `
		SELECT id, host_id, metric_name, metric_value, unit, labels, status, message, updated_at
		FROM host_metrics WHERE host_id = ? AND metric_name = ? ORDER BY labels`, hostID, name)
}

func ListMetricNames(database *sql.DB) ([]string, error) {
	rows, err := database.Query(`SELECT DISTINCT metric_name FROM host_metrics ORDER BY metric_name`)
	if err != nil {
		return nil, fmt.Errorf("db: list metric names: %w", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("db: scan metric name: %w", err)
		}
		names = append(names, n)
	}
	return names, nil
}

func ListMetricsInStatus(database *sql.DB, status string) ([]HostMetric, error) {
	return queryHostMetrics(database, `
		SELECT hm.id, hm.host_id, hm.metric_name, hm.metric_value, hm.unit, hm.labels, hm.status, hm.message, hm.updated_at
		FROM host_metrics hm WHERE hm.status = ? ORDER BY hm.updated_at DESC`, status)
}

func ListMetricAlerts(database *sql.DB) ([]HostMetric, error) {
	rows, err := database.Query(`
		SELECT hm.id, hm.host_id, hm.metric_name, hm.metric_value, hm.unit, hm.labels, hm.status, hm.message, hm.updated_at, h.hostname
		FROM host_metrics hm
		JOIN hosts h ON h.id = hm.host_id
		WHERE hm.status IN ('warning', 'critical')
		ORDER BY CASE hm.status WHEN 'critical' THEN 0 ELSE 1 END, hm.updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("db: list metric alerts: %w", err)
	}
	defer rows.Close()

	var metrics []HostMetric
	for rows.Next() {
		var m HostMetric
		var labelsJSON string
		if err := rows.Scan(&m.ID, &m.HostID, &m.MetricName, &m.MetricValue, &m.Unit, &labelsJSON, &m.Status, &m.Message, &m.UpdatedAt, &m.Hostname); err != nil {
			return nil, fmt.Errorf("db: scan metric alert: %w", err)
		}
		if err := json.Unmarshal([]byte(labelsJSON), &m.Labels); err != nil {
			m.Labels = map[string]string{}
		}
		metrics = append(metrics, m)
	}
	return metrics, nil
}

func DeleteStaleMetrics(database *sql.DB, olderThan time.Duration) (int64, error) {
	cutoff := time.Now().Add(-olderThan)
	result, err := database.Exec(`DELETE FROM host_metrics WHERE updated_at < ?`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("db: delete stale metrics: %w", err)
	}
	count, _ := result.RowsAffected()
	return count, nil
}

func queryHostMetrics(database *sql.DB, query string, args ...any) ([]HostMetric, error) {
	rows, err := database.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("db: query host metrics: %w", err)
	}
	defer rows.Close()

	var metrics []HostMetric
	for rows.Next() {
		var m HostMetric
		var labelsJSON string
		if err := rows.Scan(&m.ID, &m.HostID, &m.MetricName, &m.MetricValue, &m.Unit, &labelsJSON, &m.Status, &m.Message, &m.UpdatedAt); err != nil {
			return nil, fmt.Errorf("db: scan host metric: %w", err)
		}
		if err := json.Unmarshal([]byte(labelsJSON), &m.Labels); err != nil {
			m.Labels = map[string]string{}
		}
		metrics = append(metrics, m)
	}
	return metrics, nil
}

// ============================================================
// PUBLIC STATUS PAGE
// ============================================================

func ListPublicGroups(database *sql.DB) ([]ServiceGroup, error) {
	rows, err := database.Query(
		"SELECT id, name, display_name, description, icon, sort_order, public, created_at FROM service_groups WHERE public = true ORDER BY sort_order, name",
	)
	if err != nil {
		return nil, fmt.Errorf("db: list public groups: %w", err)
	}
	defer rows.Close()

	var groups []ServiceGroup
	for rows.Next() {
		var g ServiceGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.DisplayName, &g.Description, &g.Icon, &g.SortOrder, &g.Public, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("db: scan public group: %w", err)
		}
		groups = append(groups, g)
	}
	return groups, nil
}
