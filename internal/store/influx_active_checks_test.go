package store

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	influxapi "github.com/influxdata/influxdb-client-go/v2/api"
)

// Guard the query's semantic ordering: selecting individual optional fields
// after regrouping can resurrect an old latency and lose the status tag.
func TestLatestPerSourceFluxKeepsPointIdentity(t *testing.T) {
	s := &InfluxActiveCheckStore{bucket: "test-bucket"}
	flux := s.latestPerSourceFlux(42)
	ordered := []string{
		`r._measurement == "active_check_latest" and r.check_id == "42"`,
		`|> last()`,
		`|> group()`,
		`|> pivot(rowKey: ["check_id", "host_id", "sentinel_id", "status", "_time"]`,
		`|> filter(fn: (r) => exists r.result_id and exists r.timestamp_unix_nano)`,
		`|> group(columns: ["sentinel_id"])`,
		`|> sort(columns: ["timestamp_unix_nano", "result_id"], desc: true)`,
		`|> limit(n: 1)`,
	}
	rest := flux
	for _, fragment := range ordered {
		index := strings.Index(rest, fragment)
		if index < 0 {
			t.Fatalf("missing or out-of-order %q in query:\n%s", fragment, flux)
		}
		rest = rest[index+len(fragment):]
	}
	if strings.Contains(flux[:strings.Index(flux, "|> last()")], "|> group(") {
		t.Fatal("last selector must run on native field/tag series")
	}
	if strings.Contains(flux, `"active_check_results"`) {
		t.Fatal("overview must not read full historical bodies")
	}
}

type influxQueryFixture struct {
	influxapi.QueryAPI
	csv      string
	err      error
	flux     string
	deadline bool
}

func (f *influxQueryFixture) Query(ctx context.Context, flux string) (*influxapi.QueryTableResult, error) {
	f.flux = flux
	_, f.deadline = ctx.Deadline()
	if f.err != nil {
		return nil, f.err
	}
	return influxapi.NewQueryTableResult(io.NopCloser(strings.NewReader(f.csv))), nil
}

func TestLatestPerSourceDecodePreservesDownWithoutLatency(t *testing.T) {
	fixture := &influxQueryFixture{csv: `#datatype,string,long,dateTime:RFC3339,string,string,string,string,long,long,long
#group,false,false,false,false,false,false,false,false,false,false
#default,_result,,,,,,,,,
,result,table,_time,check_id,host_id,sentinel_id,status,result_id,timestamp_unix_nano,latency_ms
,,0,2026-09-15T12:00:00Z,42,7,0,down,13,1789473600000000000,
,,0,2026-09-15T11:59:00Z,42,7,17,up,12,1789473540000000000,42
`}
	s := &InfluxActiveCheckStore{query: fixture, bucket: "test", timeout: time.Second}
	got, err := s.GetLastActiveCheckResultPerSource(42)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0].Status != "down" || got[0].LatencyMs != nil || got[0].ID != 13 || got[0].SentinelID != nil || got[0].CheckID != 42 {
		t.Fatalf("incorrect latest failure: %+v", got[0])
	}
	if got[1].Status != "up" || got[1].LatencyMs == nil || *got[1].LatencyMs != 42 || got[1].SentinelID == nil || *got[1].SentinelID != 17 {
		t.Fatalf("incorrect independent source: %+v", got[1])
	}
	if !fixture.deadline {
		t.Fatal("query is unbounded")
	}
}

func TestCountChecksRunSinceInflux(t *testing.T) {
	since := time.Date(2026, 9, 15, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, csv string
		err       error
		want      int
		wantErr   bool
	}{
		{name: "distinct checks", csv: "#datatype,string,long,long\n#group,false,false,false\n#default,_result,,\n,result,table,_value\n,,0,7\n", want: 7},
		{name: "empty", csv: ""},
		{name: "query failure", err: errors.New("query unavailable"), wantErr: true},
		{name: "parse failure", csv: "#datatype,string,long,long\n#group,false,false,false\n#default,_result,,\n,result,table,_value\n,,0,invalid\n", wantErr: true},
		{name: "negative count", csv: "#datatype,string,long,long\n#group,false,false,false\n#default,_result,,\n,result,table,_value\n,,0,-1\n", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &influxQueryFixture{csv: tc.csv, err: tc.err}
			s := &InfluxActiveCheckStore{query: fixture, bucket: "test", timeout: time.Second}
			got, err := s.CountChecksRunSince(since)
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("got %d, %v", got, err)
			}
			if !fixture.deadline {
				t.Fatal("query is unbounded")
			}
			for _, fragment := range []string{`range(start: 2026-09-15T12:00:00Z)`, `r._field == "up_value"`, `distinct(column: "check_id")`, `|> count()`} {
				if !strings.Contains(fixture.flux, fragment) {
					t.Fatalf("missing %q: %s", fragment, fixture.flux)
				}
			}
			if strings.Contains(fixture.flux, "r.status") || strings.Contains(fixture.flux, influxEpochStart) {
				t.Fatal("activity must include failures and be bounded to requested window")
			}
		})
	}
}

type countHistoryFixture struct {
	ActiveCheckHistoryBackend
	since time.Time
	count int
	err   error
}

func (f *countHistoryFixture) CountChecksRunSince(since time.Time) (int, error) {
	f.since = since
	return f.count, f.err
}

func TestCompositeCountUsesHistoryBackend(t *testing.T) {
	since := time.Now()
	failure := errors.New("history unavailable")
	for _, backendErr := range []error{nil, failure} {
		backend := &countHistoryFixture{count: 4, err: backendErr}
		s := NewCompositeStore(nil, backend)
		got, err := s.CountChecksRunSince(since)
		if got != 4 || err != backendErr || !backend.since.Equal(since) {
			t.Fatalf("incorrect delegation: %d %v", got, err)
		}
	}
	// An unsupported backend must not silently consult the embedded relational
	// store (which is stale when results are written only to Influx).
	s := NewCompositeStore(nil, struct{ ActiveCheckHistoryBackend }{})
	if _, err := s.CountChecksRunSince(since); err == nil {
		t.Fatal("unsupported backend silently succeeded")
	}
}
