package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/asrinfopro/vigil/internal/db"
)

func TestWebMailboxShowsWorstMetricStatus(t *testing.T) {
	for _, tc := range []struct {
		name, sizeStatus, usageStatus, wantStatus, wantMessage string
	}{
		{"quota critical", "ok", "critical", "critical", "quota explanation"},
		{"size critical", "critical", "warning", "critical", "size explanation"},
		{"quota warning", "ok", "warning", "warning", "quota explanation"},
		{"healthy", "ok", "ok", "ok", "size explanation"},
		{"quota only", "", "critical", "critical", "quota explanation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, srv := setupTestServer(t)
			host := &db.Host{Hostname: "exchange-test", Tags: "[]"}
			if err := srv.Store.CreateHost(host); err != nil {
				t.Fatal(err)
			}
			metrics := []db.HostMetric{{
				MetricName: "mailbox_usage_percent", MetricValue: 96, Unit: "percent",
				Status: tc.usageStatus, Message: "quota explanation", Labels: map[string]string{"user": "mailbox@example.test"},
			}}
			if tc.sizeStatus != "" {
				metrics = append(metrics, db.HostMetric{
					MetricName: "mailbox_size_bytes", MetricValue: 1000, Unit: "bytes",
					Status: tc.sizeStatus, Message: "size explanation", Labels: map[string]string{"user": "mailbox@example.test"},
				})
			}
			if err := srv.Store.UpsertHostMetrics(host.ID, metrics); err != nil {
				t.Fatal(err)
			}
			resp, err := http.Get(fmt.Sprintf("%s/hosts/%d", ts.URL, host.ID))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("host page status %d: %s", resp.StatusCode, body)
			}
			// Inspect the mailbox row, rather than unrelated badges elsewhere on the page.
			_, row, found := strings.Cut(string(body), "<code>mailbox@example.test</code>")
			if !found {
				t.Fatal("mailbox row missing")
			}
			row, _, _ = strings.Cut(row, "</tr>")
			if !strings.Contains(row, ">"+tc.wantStatus+"</span>") || !strings.Contains(row, tc.wantMessage) {
				t.Fatalf("mailbox row should show %s and %q: %s", tc.wantStatus, tc.wantMessage, row)
			}
		})
	}
}
