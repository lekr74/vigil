package store

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestCompositeStoreInfluxActiveChecksIntegration(t *testing.T) {
	st := openInfluxCompositeIntegrationStore(t)

	resetInfluxIntegrationBucket(t, st)

	group := &ServiceGroup{
		Name:        "infra",
		DisplayName: "Infra",
	}
	if err := st.CreateServiceGroup(group); err != nil {
		t.Fatalf("CreateServiceGroup failed: %v", err)
	}

	host := &Host{
		Hostname: "influx-host-01",
		GroupID:  &group.ID,
	}
	if err := st.CreateHost(host); err != nil {
		t.Fatalf("CreateHost failed: %v", err)
	}

	check := &ActiveCheck{
		HostID:        host.ID,
		PluginType:    "http",
		Target:        "https://example.com/health",
		CheckInterval: 60,
		Timeout:       10,
		Enabled:       true,
	}
	if err := st.CreateActiveCheck(check); err != nil {
		t.Fatalf("CreateActiveCheck failed: %v", err)
	}

	serverDownAt := time.Now().UTC().Add(-3 * time.Minute)
	sentinelUpAt := serverDownAt.Add(time.Minute)
	serverUpAt := sentinelUpAt.Add(time.Minute)

	sentinelID := int64(17)
	conditionsMet := true
	if err := st.InsertActiveCheckResult(&ActiveCheckResult{
		CheckID:       check.ID,
		Status:        "down",
		Message:       "server failed",
		ConditionsMet: &conditionsMet,
		Timestamp:     serverDownAt,
	}); err != nil {
		t.Fatalf("InsertActiveCheckResult server down failed: %v", err)
	}
	if err := st.InsertActiveCheckResult(&ActiveCheckResult{
		CheckID:       check.ID,
		SentinelID:    &sentinelID,
		Status:        "up",
		Message:       "sentinel ok",
		ConditionsMet: &conditionsMet,
		Timestamp:     sentinelUpAt,
	}); err != nil {
		t.Fatalf("InsertActiveCheckResult sentinel up failed: %v", err)
	}
	latency := 42
	if err := st.InsertActiveCheckResult(&ActiveCheckResult{
		CheckID:       check.ID,
		Status:        "up",
		LatencyMs:     &latency,
		Message:       "server ok",
		ConditionsMet: &conditionsMet,
		Timestamp:     serverUpAt,
	}); err != nil {
		t.Fatalf("InsertActiveCheckResult server up failed: %v", err)
	}

	last, err := st.GetLastActiveCheckResult(check.ID)
	if err != nil {
		t.Fatalf("GetLastActiveCheckResult failed: %v", err)
	}
	if last == nil || last.Status != "up" || last.Message != "server ok" {
		t.Fatalf("unexpected last result: %+v", last)
	}

	results, err := st.ListActiveCheckResults(check.ID, 10)
	if err != nil {
		t.Fatalf("ListActiveCheckResults failed: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("unexpected results length: %d", len(results))
	}
	if results[0].Message != "server ok" || results[2].Message != "server failed" {
		t.Fatalf("unexpected result ordering: %+v", results)
	}

	perSource, err := st.GetLastActiveCheckResultPerSource(check.ID)
	if err != nil {
		t.Fatalf("GetLastActiveCheckResultPerSource failed: %v", err)
	}
	if len(perSource) != 2 {
		t.Fatalf("unexpected per-source results: %+v", perSource)
	}
	for _, result := range perSource {
		if result.Status != "up" {
			t.Fatalf("per-source status was lost: %+v", result)
		}
	}

	history, err := st.GetActiveCheckHistory(check.ID, serverDownAt.Add(-time.Minute))
	if err != nil {
		t.Fatalf("GetActiveCheckHistory failed: %v", err)
	}
	if len(history) != 3 {
		t.Fatalf("unexpected history length: %d", len(history))
	}
	if !history[0].Timestamp.Equal(serverDownAt) || !history[2].Timestamp.Equal(serverUpAt) {
		t.Fatalf("unexpected history ordering: %+v", history)
	}

	availability, err := st.GetServiceAvailability(serverDownAt.Add(-time.Minute))
	if err != nil {
		t.Fatalf("GetServiceAvailability failed: %v", err)
	}
	if len(availability) != 1 {
		t.Fatalf("unexpected availability length: %d", len(availability))
	}
	if availability[0].ServiceID != host.ID || availability[0].ServiceName != host.Hostname || availability[0].GroupName != group.Name {
		t.Fatalf("unexpected availability metadata: %+v", availability[0])
	}
	if availability[0].UptimePct != 66.67 {
		t.Fatalf("unexpected availability pct: %.2f", availability[0].UptimePct)
	}

	// Repeat a DOWN with latency followed by a DOWN without latency. Selecting
	// each field's last value independently must not resurrect the older latency,
	// even when the two results have the same status/tag series.
	serverFailedAt := serverUpAt.Add(15 * time.Second)
	latestFailedAt := serverFailedAt.Add(15 * time.Second)
	for _, result := range []ActiveCheckResult{
		{CheckID: check.ID, Status: "down", LatencyMs: &latency, Timestamp: serverFailedAt},
		{CheckID: check.ID, Status: "down", Timestamp: latestFailedAt},
		{CheckID: check.ID, SentinelID: &sentinelID, Status: "up", Timestamp: latestFailedAt.Add(time.Second)},
	} {
		if err := st.InsertActiveCheckResult(&result); err != nil {
			t.Fatal(err)
		}
	}
	perSource, err = st.GetLastActiveCheckResultPerSource(check.ID)
	if err != nil || len(perSource) != 2 {
		t.Fatalf("latest per source: %+v, %v", perSource, err)
	}
	for _, result := range perSource {
		if result.SentinelID == nil {
			if result.Status != "down" || result.LatencyMs != nil || !result.Timestamp.Equal(latestFailedAt) {
				t.Fatalf("failure mixed with older fields: %+v", result)
			}
		} else if *result.SentinelID != sentinelID || result.Status != "up" || result.LatencyMs != nil || !result.Timestamp.Equal(latestFailedAt.Add(time.Second)) {
			t.Fatalf("independent sentinel result corrupted: %+v", result)
		}
	}
	count, err := st.CountChecksRunSince(serverUpAt)
	if err != nil || count != 1 {
		t.Fatalf("count must deduplicate executions, statuses and sources: %d, %v", count, err)
	}
	count, err = st.CountChecksRunSince(time.Now().UTC().Add(-time.Second))
	if err != nil || count != 0 {
		t.Fatalf("empty window count: %d, %v", count, err)
	}
}

func openInfluxCompositeIntegrationStore(t *testing.T) *CompositeStore {
	t.Helper()

	if os.Getenv("VIGIL_RUN_INFLUX_INTEGRATION") != "1" {
		t.Skip("set VIGIL_RUN_INFLUX_INTEGRATION=1 to run InfluxDB integration tests")
	}

	url := os.Getenv("VIGIL_INFLUX_URL")
	token := os.Getenv("VIGIL_INFLUX_TOKEN")
	org := os.Getenv("VIGIL_INFLUX_ORG")
	bucket := os.Getenv("VIGIL_INFLUX_BUCKET")
	if url == "" || token == "" || org == "" || bucket == "" {
		t.Skip("set VIGIL_INFLUX_URL, VIGIL_INFLUX_TOKEN, VIGIL_INFLUX_ORG, and VIGIL_INFLUX_BUCKET to run InfluxDB integration tests")
	}

	var relational OpenedStore
	if os.Getenv("VIGIL_RUN_POSTGRES_INTEGRATION") == "1" {
		relational = openPostgresIntegrationStore(t)
	} else {
		relational = OpenSQLiteMemoryForTest(t)
	}
	influxStore, err := OpenInfluxActiveChecks(InfluxActiveCheckOptions{
		URL:       url,
		Token:     token,
		Org:       org,
		Bucket:    bucket,
		UserAgent: "vigil-integration-test",
	})
	if err != nil {
		t.Fatalf("OpenInfluxActiveChecks failed: %v", err)
	}

	composite := NewCompositeStore(relational, influxStore)
	t.Cleanup(func() { _ = composite.Close() })
	return composite
}

func resetInfluxIntegrationBucket(t *testing.T, st *CompositeStore) {
	t.Helper()

	influxStore, ok := st.activeCheckHistory.(*InfluxActiveCheckStore)
	if !ok {
		t.Fatalf("unexpected active check history backend type %T", st.activeCheckHistory)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	err := influxStore.client.DeleteAPI().DeleteWithName(
		ctx,
		influxStore.org,
		influxStore.bucket,
		time.Unix(0, 0).UTC(),
		time.Now().Add(24*time.Hour).UTC(),
		"",
	)
	if err != nil {
		t.Fatalf("failed to reset influx integration bucket: %v", err)
	}
}
