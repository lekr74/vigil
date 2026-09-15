package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	influxapi "github.com/influxdata/influxdb-client-go/v2/api"
	queryapi "github.com/influxdata/influxdb-client-go/v2/api/query"
	influxwrite "github.com/influxdata/influxdb-client-go/v2/api/write"
)

const (
	influxActiveCheckResultsMeasurement = "active_check_results"
	influxActiveCheckLatestMeasurement  = "active_check_latest"
	influxEpochStart                    = "1970-01-01T00:00:00Z"
)

type InfluxActiveCheckOptions struct {
	URL       string
	Token     string
	Org       string
	Bucket    string
	Timeout   time.Duration
	UserAgent string
}

type InfluxActiveCheckStore struct {
	client  influxdb2.Client
	writer  influxapi.WriteAPIBlocking
	query   influxapi.QueryAPI
	org     string
	bucket  string
	timeout time.Duration
}

type ActiveCheckResultWrite struct {
	Result *ActiveCheckResult
	Meta   ActiveCheckResultMeta
}

func OpenInfluxActiveChecks(opts InfluxActiveCheckOptions) (*InfluxActiveCheckStore, error) {
	if opts.URL == "" {
		return nil, fmt.Errorf("store: influxdb url is required")
	}
	if opts.Token == "" {
		return nil, fmt.Errorf("store: influxdb token is required")
	}
	if opts.Org == "" {
		return nil, fmt.Errorf("store: influxdb org is required")
	}
	if opts.Bucket == "" {
		return nil, fmt.Errorf("store: influxdb bucket is required")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 15 * time.Second
	}
	if opts.UserAgent == "" {
		opts.UserAgent = "vigil"
	}

	client := influxdb2.NewClientWithOptions(
		opts.URL,
		opts.Token,
		influxdb2.DefaultOptions().
			SetHTTPRequestTimeout(uint(opts.Timeout.Seconds())).
			SetApplicationName(opts.UserAgent),
	)

	ctx, cancel := context.WithTimeout(context.Background(), opts.Timeout)
	defer cancel()

	ok, err := client.Ping(ctx)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("store: ping influxdb: %w", err)
	}
	if !ok {
		client.Close()
		return nil, fmt.Errorf("store: influxdb ping returned not ready")
	}

	return &InfluxActiveCheckStore{
		client:  client,
		writer:  client.WriteAPIBlocking(opts.Org, opts.Bucket),
		query:   client.QueryAPI(opts.Org),
		org:     opts.Org,
		bucket:  opts.Bucket,
		timeout: opts.Timeout,
	}, nil
}

func (s *InfluxActiveCheckStore) Close() error {
	if s.client != nil {
		s.client.Close()
	}
	return nil
}

func (s *InfluxActiveCheckStore) HasData(ctx context.Context) (bool, error) {
	queryCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	result, err := s.query.Query(queryCtx, fmt.Sprintf(`
from(bucket: %s)
  |> range(start: %s)
  |> limit(n: 1)
`, influxFluxString(s.bucket), influxEpochStart))
	if err != nil {
		return false, fmt.Errorf("store: query influxdb bucket state: %w", err)
	}
	defer result.Close()

	hasData := result.Next()
	if err := result.Err(); err != nil {
		return false, fmt.Errorf("store: parse influxdb bucket state: %w", err)
	}
	return hasData, nil
}

func (s *InfluxActiveCheckStore) DeleteAll(ctx context.Context) error {
	deleteCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	if err := s.client.DeleteAPI().DeleteWithName(
		deleteCtx,
		s.org,
		s.bucket,
		time.Unix(0, 0).UTC(),
		time.Now().Add(24*time.Hour).UTC(),
		"",
	); err != nil {
		return fmt.Errorf("store: delete influxdb bucket data: %w", err)
	}
	return nil
}

func (s *InfluxActiveCheckStore) InsertActiveCheckResult(r *ActiveCheckResult, meta ActiveCheckResultMeta) error {
	points, err := s.activeCheckResultPoints(r, meta)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()

	if err := s.writer.WritePoint(ctx, points...); err != nil {
		return fmt.Errorf("store: write active check result to influxdb: %w", err)
	}
	return nil
}

func (s *InfluxActiveCheckStore) InsertActiveCheckResults(writes []ActiveCheckResultWrite) error {
	if len(writes) == 0 {
		return nil
	}

	points := make([]*influxwrite.Point, 0, len(writes))
	for _, write := range writes {
		resultPoints, err := s.activeCheckResultPoints(write.Result, write.Meta)
		if err != nil {
			return err
		}
		points = append(points, resultPoints...)
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()

	if err := s.writer.WritePoint(ctx, points...); err != nil {
		return fmt.Errorf("store: write active check result batch to influxdb: %w", err)
	}
	return nil
}

func (s *InfluxActiveCheckStore) activeCheckResultPoint(r *ActiveCheckResult, meta ActiveCheckResultMeta) (*influxwrite.Point, error) {
	if r == nil {
		return nil, fmt.Errorf("store: active check result is nil")
	}
	if r.Timestamp.IsZero() {
		r.Timestamp = time.Now().UTC()
	}
	if r.ID == 0 {
		r.ID = r.Timestamp.UnixNano()
	}

	historyTags := map[string]string{
		"check_id":    strconv.FormatInt(r.CheckID, 10),
		"host_id":     strconv.FormatInt(meta.HostID, 10),
		"sentinel_id": influxSentinelTag(r.SentinelID),
		"status":      r.Status,
	}
	fields := map[string]any{
		"result_id":           r.ID,
		"timestamp_unix_nano": r.Timestamp.UTC().UnixNano(),
		"message":             r.Message,
		"details":             string(r.Details),
		"up_value":            influxAvailabilityValue(r.Status),
	}
	if r.LatencyMs != nil {
		fields["latency_ms"] = int64(*r.LatencyMs)
	}
	if r.ConditionsMet != nil {
		fields["conditions_met"] = *r.ConditionsMet
	}

	point := influxdb2.NewPoint(influxActiveCheckResultsMeasurement, historyTags, fields, influxWriteTime(r.Timestamp.UTC(), r.ID))
	return point, nil
}

func (s *InfluxActiveCheckStore) activeCheckResultPoints(r *ActiveCheckResult, meta ActiveCheckResultMeta) ([]*influxwrite.Point, error) {
	historyPoint, err := s.activeCheckResultPoint(r, meta)
	if err != nil {
		return nil, err
	}

	latestPoint, err := s.activeCheckLatestPoint(r, meta)
	if err != nil {
		return nil, err
	}

	return []*influxwrite.Point{historyPoint, latestPoint}, nil
}

func (s *InfluxActiveCheckStore) activeCheckLatestPoint(r *ActiveCheckResult, meta ActiveCheckResultMeta) (*influxwrite.Point, error) {
	if r == nil {
		return nil, fmt.Errorf("store: active check result is nil")
	}

	tags := map[string]string{
		"check_id":    strconv.FormatInt(r.CheckID, 10),
		"host_id":     strconv.FormatInt(meta.HostID, 10),
		"sentinel_id": influxSentinelTag(r.SentinelID),
		"status":      r.Status,
	}
	fields := map[string]any{
		"result_id":           r.ID,
		"timestamp_unix_nano": r.Timestamp.UTC().UnixNano(),
	}
	if r.LatencyMs != nil {
		fields["latency_ms"] = int64(*r.LatencyMs)
	}

	return influxdb2.NewPoint(influxActiveCheckLatestMeasurement, tags, fields, influxWriteTime(r.Timestamp.UTC(), r.ID)), nil
}

func (s *InfluxActiveCheckStore) GetLastActiveCheckResult(checkID int64) (*ActiveCheckResult, error) {
	results, err := s.queryActiveCheckResults(s.lastHistoryResultFlux(checkID))
	if err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return nil, nil
	}
	return &results[0], nil
}

func (s *InfluxActiveCheckStore) ListActiveCheckResults(checkID int64, limit int) ([]ActiveCheckResult, error) {
	if limit <= 0 {
		limit = 50
	}
	return s.queryActiveCheckResults(s.listResultsFlux(checkID, limit))
}

func (s *InfluxActiveCheckStore) GetLastActiveCheckResultPerSource(checkID int64) ([]ActiveCheckResult, error) {
	return s.queryActiveCheckResults(s.latestPerSourceFlux(checkID))
}

// CountChecksRunSince counts distinct checks with a result in the window, not
// executions or sources. Both successful and failed results count as activity.
func (s *InfluxActiveCheckStore) CountChecksRunSince(since time.Time) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	result, err := s.query.Query(ctx, s.countChecksRunSinceFlux(since))
	if err != nil {
		return 0, fmt.Errorf("store: query recent active check count from influxdb: %w", err)
	}
	defer result.Close()
	count := 0
	for result.Next() {
		n, ok := influxInt(result.Record().Value())
		if !ok || n < 0 {
			return 0, fmt.Errorf("store: invalid recent active check count from influxdb")
		}
		count += n
	}
	if err := result.Err(); err != nil {
		return 0, fmt.Errorf("store: parse recent active check count from influxdb: %w", err)
	}
	return count, nil
}

func (s *InfluxActiveCheckStore) PurgeOldActiveCheckResults(days, batchSize int) (int64, error) {
	return 0, nil
}

func (s *InfluxActiveCheckStore) GetActiveCheckHistory(checkID int64, since time.Time) ([]ActiveCheckHistoryPoint, error) {
	results, err := s.queryActiveCheckResults(s.historyFlux(checkID, since, 500))
	if err != nil {
		return nil, err
	}

	points := make([]ActiveCheckHistoryPoint, 0, len(results))
	for _, result := range results {
		points = append(points, ActiveCheckHistoryPoint{
			Timestamp: result.Timestamp,
			Status:    result.Status,
			LatencyMs: result.LatencyMs,
		})
	}
	return points, nil
}

func (s *InfluxActiveCheckStore) GetServiceAvailability(since time.Time, enabledCheckIDs []int64) ([]ActiveCheckAvailability, error) {
	if len(enabledCheckIDs) == 0 {
		return []ActiveCheckAvailability{}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()

	result, err := s.query.Query(ctx, s.availabilityFlux(since, enabledCheckIDs))
	if err != nil {
		return nil, fmt.Errorf("store: query active check availability from influxdb: %w", err)
	}
	defer result.Close()

	availability := make([]ActiveCheckAvailability, 0)
	for result.Next() {
		record := result.Record()

		hostID, ok := influxInt64(record.ValueByKey("host_id"))
		if !ok {
			continue
		}

		value, ok := influxFloat64(record.Value())
		if !ok {
			continue
		}

		availability = append(availability, ActiveCheckAvailability{
			HostID:    hostID,
			UptimePct: math.Round(value*10000) / 100,
		})
	}
	if err := result.Err(); err != nil {
		return nil, fmt.Errorf("store: parse active check availability from influxdb: %w", err)
	}
	return availability, nil
}

func (s *InfluxActiveCheckStore) queryActiveCheckResults(flux string) ([]ActiveCheckResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()

	result, err := s.query.Query(ctx, flux)
	if err != nil {
		return nil, fmt.Errorf("store: query active check results from influxdb: %w", err)
	}
	defer result.Close()

	results := make([]ActiveCheckResult, 0)
	for result.Next() {
		record := result.Record()
		results = append(results, influxActiveCheckResult(record))
	}
	if err := result.Err(); err != nil {
		return nil, fmt.Errorf("store: parse active check results from influxdb: %w", err)
	}
	return results, nil
}

func (s *InfluxActiveCheckStore) baseResultsFlux(checkID int64, start string) string {
	return fmt.Sprintf(`
from(bucket: %s)
  |> range(start: %s)
  |> filter(fn: (r) => r._measurement == %s and r.check_id == %s)
  |> pivot(rowKey: ["_time"], columnKey: ["_field"], valueColumn: "_value")
`,
		influxFluxString(s.bucket),
		start,
		influxFluxString(influxActiveCheckResultsMeasurement),
		influxFluxString(strconv.FormatInt(checkID, 10)),
	)
}

func (s *InfluxActiveCheckStore) baseLatestResultsFlux(checkID int64) string {
	return fmt.Sprintf(`
from(bucket: %s)
  |> range(start: %s)
  |> filter(fn: (r) => r._measurement == %s and r.check_id == %s)
`,
		influxFluxString(s.bucket),
		influxEpochStart,
		influxFluxString(influxActiveCheckLatestMeasurement),
		influxFluxString(strconv.FormatInt(checkID, 10)),
	)
}

func (s *InfluxActiveCheckStore) lastLatestResultFlux(checkID int64) string {
	return s.latestPerSourceFlux(checkID) + `
  |> group()
  |> sort(columns: ["timestamp_unix_nano", "result_id"], desc: true)
  |> limit(n: 1)
`
}

func (s *InfluxActiveCheckStore) lastHistoryResultFlux(checkID int64) string {
	return s.baseResultsFlux(checkID, influxEpochStart) + `
  |> group()
  |> sort(columns: ["_time", "result_id"], desc: true)
  |> limit(n: 1)
`
}

func (s *InfluxActiveCheckStore) listResultsFlux(checkID int64, limit int) string {
	return s.baseResultsFlux(checkID, influxEpochStart) + fmt.Sprintf(`
  |> group()
  |> sort(columns: ["_time", "result_id"], desc: true)
  |> limit(n: %d)
`, limit)
}

func (s *InfluxActiveCheckStore) latestPerSourceFlux(checkID int64) string {
	// Select the last value in each native field/tag series before pivoting, so
	// Influx can use its selector pushdown instead of materializing all history.
	// Keep status and physical point time in the pivot identity. Optional fields
	// can have an older last value: discard those orphan rows using the mandatory
	// result fields, then select one complete point per source across statuses.
	return s.baseLatestResultsFlux(checkID) + `
  |> last()
  |> group()
  |> pivot(rowKey: ["check_id", "host_id", "sentinel_id", "status", "_time"], columnKey: ["_field"], valueColumn: "_value")
  |> filter(fn: (r) => exists r.result_id and exists r.timestamp_unix_nano)
  |> group(columns: ["sentinel_id"])
  |> sort(columns: ["timestamp_unix_nano", "result_id"], desc: true)
  |> limit(n: 1)
  |> group()
  |> sort(columns: ["sentinel_id"])
`
}

func (s *InfluxActiveCheckStore) countChecksRunSinceFlux(since time.Time) string {
	return fmt.Sprintf(`
from(bucket: %s)
  |> range(start: %s)
  |> filter(fn: (r) => r._measurement == %s and r._field == "up_value")
  |> last()
  |> group()
  |> distinct(column: "check_id")
  |> count()
`, influxFluxString(s.bucket), influxFluxTime(since), influxFluxString(influxActiveCheckResultsMeasurement))
}

func (s *InfluxActiveCheckStore) historyFlux(checkID int64, since time.Time, limit int) string {
	return s.baseResultsFlux(checkID, influxFluxTime(since)) + fmt.Sprintf(`
  |> group()
  |> sort(columns: ["_time", "result_id"])
  |> limit(n: %d)
`, limit)
}

func (s *InfluxActiveCheckStore) availabilityFlux(since time.Time, enabledCheckIDs []int64) string {
	filters := make([]string, 0, len(enabledCheckIDs))
	for _, checkID := range enabledCheckIDs {
		filters = append(filters, fmt.Sprintf("r.check_id == %s", influxFluxString(strconv.FormatInt(checkID, 10))))
	}

	return fmt.Sprintf(`
from(bucket: %s)
  |> range(start: %s)
  |> filter(fn: (r) => r._measurement == %s and r._field == "up_value")
  |> filter(fn: (r) => %s)
  |> group(columns: ["host_id"])
  |> mean()
  |> group()
`,
		influxFluxString(s.bucket),
		influxFluxTime(since),
		influxFluxString(influxActiveCheckResultsMeasurement),
		strings.Join(filters, " or "),
	)
}

func influxActiveCheckResult(record *queryapi.FluxRecord) ActiveCheckResult {
	result := ActiveCheckResult{
		ID:        influxResultIDValue(record),
		CheckID:   influxInt64Default(record.ValueByKey("check_id"), 0),
		Timestamp: influxResultTimestamp(record),
		Status:    influxString(record.ValueByKey("status")),
		Message:   influxString(record.ValueByKey("message")),
	}

	if latency, ok := influxInt(record.ValueByKey("latency_ms")); ok {
		result.LatencyMs = &latency
	}
	if sentinelID, ok := influxInt64(record.ValueByKey("sentinel_id")); ok && sentinelID != 0 {
		result.SentinelID = &sentinelID
	}
	if conditionsMet, ok := influxBool(record.ValueByKey("conditions_met")); ok {
		result.ConditionsMet = &conditionsMet
	}
	if details := influxString(record.ValueByKey("details")); details != "" {
		result.Details = json.RawMessage(details)
	}

	return result
}

func influxSentinelTag(sentinelID *int64) string {
	if sentinelID == nil {
		return "0"
	}
	return strconv.FormatInt(*sentinelID, 10)
}

func influxResultIDValue(record *queryapi.FluxRecord) int64 {
	if value, ok := influxInt64(record.ValueByKey("result_id")); ok {
		return value
	}
	return record.Time().UnixNano()
}

func influxResultTimestamp(record *queryapi.FluxRecord) time.Time {
	if value, ok := influxInt64(record.ValueByKey("timestamp_unix_nano")); ok && value > 0 {
		return time.Unix(0, value).UTC()
	}
	return record.Time()
}

func influxWriteTime(timestamp time.Time, resultID int64) time.Time {
	const maxOffset = int64(1_000_000)

	offset := resultID % maxOffset
	if offset < 0 {
		offset += maxOffset
	}
	return timestamp.Add(time.Duration(offset) * time.Nanosecond)
}

func influxAvailabilityValue(status string) float64 {
	if status == "up" {
		return 1
	}
	return 0
}

func influxFluxString(value string) string {
	replacer := strings.NewReplacer(
		"\\", "\\\\",
		"\"", "\\\"",
		"\n", "\\n",
		"\r", "\\r",
	)
	return `"` + replacer.Replace(value) + `"`
}

func influxFluxTime(value time.Time) string {
	if value.IsZero() {
		return influxEpochStart
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func influxString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}

func influxInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		n, err := strconv.Atoi(v)
		return n, err == nil
	default:
		return 0, false
	}
}

func influxInt64(value any) (int64, bool) {
	switch v := value.(type) {
	case int64:
		return v, true
	case int:
		return int64(v), true
	case float64:
		return int64(v), true
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func influxInt64Default(value any, fallback int64) int64 {
	if n, ok := influxInt64(value); ok {
		return n
	}
	return fallback
}

func influxFloat64(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int64:
		return float64(v), true
	case int:
		return float64(v), true
	case string:
		n, err := strconv.ParseFloat(v, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func influxBool(value any) (bool, bool) {
	switch v := value.(type) {
	case bool:
		return v, true
	case string:
		n, err := strconv.ParseBool(v)
		return n, err == nil
	default:
		return false, false
	}
}
