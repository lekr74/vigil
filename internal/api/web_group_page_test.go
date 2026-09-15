package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/asrinfopro/vigil/internal/db"
)

func TestGroupPageShowsPeerMatrixWithoutServices(t *testing.T) {
	ts, srv := setupTestServer(t)
	group := &db.ServiceGroup{Name: "peer-cluster"}
	if err := srv.Store.CreateServiceGroup(group); err != nil {
		t.Fatal(err)
	}
	var hosts []*db.Host
	for i := 1; i <= 5; i++ {
		host := &db.Host{Hostname: fmt.Sprintf("ex%d.example.test", i), GroupID: &group.ID, Tags: "[]"}
		if err := srv.Store.CreateHost(host); err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, host)
	}
	for i, status := range []string{"ok", "critical"} {
		value := float64(1 - i)
		metric := db.HostMetric{MetricName: "exchange_peer_reachable", MetricValue: value, Status: status,
			Labels: map[string]string{"peer": hosts[1-i].Hostname}, Message: `<img src=x onerror="alert(1)">`}
		if err := srv.Store.UpsertHostMetric(hosts[i].ID, &metric); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("%s/groups/%d", ts.URL, group.ID))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("group status: %d", resp.StatusCode)
		}
		return string(body)
	}
	body := read()
	for _, expected := range []string{"Servers in this group", "Connectivity between servers", "1 / 20 responding", ">OK</span>", ">Down</span>", ">No data</span>", "/static/group-monitoring.js"} {
		if !strings.Contains(body, expected) {
			t.Fatalf("group page missing %q", expected)
		}
	}
	for _, host := range hosts {
		if !strings.Contains(body, fmt.Sprintf(`href="/hosts/%d"`, host.ID)) {
			t.Fatalf("host %s not linked", host.Hostname)
		}
	}
	if strings.Contains(body, `<img src=x`) {
		t.Fatal("metric message was rendered as HTML")
	}
	if _, err := srv.DB.Exec("UPDATE host_metrics SET updated_at=datetime('now','-5 minutes') WHERE host_id=?", hosts[0].ID); err != nil {
		t.Fatal(err)
	}
	body = read()
	if !strings.Contains(body, "0 / 20 responding") || !strings.Contains(body, ">Stale</span>") || strings.Contains(body, ">OK</span>") {
		t.Fatal("old successful measurement must not remain green in the group page")
	}
}
