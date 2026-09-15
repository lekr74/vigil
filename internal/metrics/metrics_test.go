package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/store"
)

type hostMetricsStore struct {
	store.Store
	metrics []store.HostMetric
}

func (s *hostMetricsStore) ListHosts(_, _, _ string) ([]store.Host, error) {
	return []store.Host{{ID: 1, Hostname: "exchange-test"}}, nil
}

func (s *hostMetricsStore) GetHostMetrics(_ int64) ([]store.HostMetric, error) {
	return s.metrics, nil
}

func TestHostMetricResourcesPreserveIdentityAndUpdates(t *testing.T) {
	st := &hostMetricsStore{metrics: []store.HostMetric{
		{ID: 101, MetricName: "mailbox_usage_percent", MetricValue: 96, Unit: "percent", Status: "critical", UpdatedAt: time.Unix(1700000000, 0), Labels: map[string]string{"user": "private-one@example.test"}},
		{ID: 102, MetricName: "mailbox_usage_percent", MetricValue: 20, Unit: "percent", Status: "ok", UpdatedAt: time.Unix(1700000030, 0), Labels: map[string]string{"user": "private-two@example.test"}},
	}}
	m := New(st)
	m.refreshHostMetrics()
	assertResourceSamples(t, m, map[string]float64{
		"vigil_host_metric_resource/101":                   96,
		"vigil_host_metric_resource/102":                   20,
		"vigil_host_metric_resource_status/101/critical":   1,
		"vigil_host_metric_resource_status/102/ok":         1,
		"vigil_host_metric_resource_updated_timestamp/101": 1700000000,
		"vigil_host_metric_resource_updated_timestamp/102": 1700000030,
	})

	st.metrics[0].Status = "ok"
	st.metrics[0].MetricValue = 30
	st.metrics[0].UpdatedAt = time.Unix(1700000060, 0)
	m.refreshHostMetrics()
	assertResourceSamples(t, m, map[string]float64{
		"vigil_host_metric_resource/101":                   30,
		"vigil_host_metric_resource/102":                   20,
		"vigil_host_metric_resource_status/101/ok":         1,
		"vigil_host_metric_resource_status/102/ok":         1,
		"vigil_host_metric_resource_updated_timestamp/101": 1700000060,
		"vigil_host_metric_resource_updated_timestamp/102": 1700000030,
	})

	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if strings.Contains(w.Body.String(), "@example.test") {
		t.Fatal("private mailbox labels leaked into metrics endpoint")
	}
	if !strings.Contains(w.Body.String(), "vigil_host_metric{") || !strings.Contains(w.Body.String(), "vigil_host_metric_status{") {
		t.Fatal("legacy metric families must remain available")
	}
}

func assertResourceSamples(t *testing.T, m *Metrics, want map[string]float64) {
	t.Helper()
	families, err := m.registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]float64)
	for _, family := range families {
		if !strings.HasPrefix(family.GetName(), "vigil_host_metric_resource") {
			continue
		}
		for _, metric := range family.Metric {
			labels := make(map[string]string)
			for _, label := range metric.Label {
				labels[label.GetName()] = label.GetValue()
			}
			if labels["hostname"] != "exchange-test" || labels["metric"] != "mailbox_usage_percent" {
				t.Fatalf("unexpected labels: %v", labels)
			}
			key := family.GetName() + "/" + labels["resource_id"]
			if status, ok := labels["status"]; ok {
				key += "/" + status
			}
			got[key] = metric.GetGauge().GetValue()
		}
	}
	if len(got) != len(want) {
		t.Fatalf("unexpected resource series: got %v, want %v", got, want)
	}
	for key, expected := range want {
		if actual, ok := got[key]; !ok || actual != expected {
			t.Errorf("%s: got %v (present=%v), want %v", key, actual, ok, expected)
		}
	}
}
