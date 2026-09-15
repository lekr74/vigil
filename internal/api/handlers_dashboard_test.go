package api

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
	"github.com/asrinfopro/vigil/internal/store"
)

type dashboardLiveFixture struct {
	store.Store
	countErr, logsErr error
}

func (f dashboardLiveFixture) CountChecksRunSince(time.Time) (int, error) { return 12, f.countErr }
func (f dashboardLiveFixture) ListAuditLog(string, string, string, string) ([]db.AuditLogEntry, error) {
	return []db.AuditLogEntry{{ID: 1, Action: "test"}}, f.logsErr
}

func TestDashboardLiveReportsIndependentAvailability(t *testing.T) {
	for _, tc := range []struct{ countFailure, logsFailure bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		fixture := dashboardLiveFixture{}
		if tc.countFailure {
			fixture.countErr = errors.New("count unavailable")
		}
		if tc.logsFailure {
			fixture.logsErr = errors.New("logs unavailable")
		}
		s := &Server{Store: fixture}
		w := httptest.NewRecorder()
		s.GetDashboardLive(w, httptest.NewRequest("GET", "/api/v1/dashboard/live", nil))
		var payload struct {
			ChecksAvailable bool               `json:"checks_available"`
			LogsAvailable   bool               `json:"logs_available"`
			Logs            []db.AuditLogEntry `json:"logs"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.ChecksAvailable == tc.countFailure || payload.LogsAvailable == tc.logsFailure {
			t.Fatalf("failed reads must not look successful: %+v", payload)
		}
		if !tc.logsFailure && len(payload.Logs) != 1 {
			t.Fatal("count failure must preserve audit events")
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("live data must not be cached")
		}
	}
}
