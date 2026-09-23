package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
)

func TestAutodiscoverNotificationDefaultsAndExplicitThresholds(t *testing.T) {
	ts, srv := setupTestServer(t)
	host := &db.Host{Hostname: "autodiscover.test"}
	if err := db.CreateHost(srv.DB, host); err != nil {
		t.Fatal(err)
	}
	for _, plugin := range []string{"autodiscover", "autodiscover4", "autodiscover6", "exchange4"} {
		body := map[string]any{"host_id": host.ID, "plugin_type": plugin, "target": "mail.example.test", "enabled": false, "config": map[string]any{"username": "fixture", "password": "synthetic", "email": "fixture@example.test", "auth_method": "basic", "timeout_seconds": 60}}
		resp, err := doJSON(http.MethodPost, ts.URL+"/api/v1/active-checks", body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusCreated {
			resp.Body.Close()
			t.Fatalf("%s create status%d", plugin, resp.StatusCode)
		}
		var created db.ActiveCheck
		if err := decodeJSON(resp, &created); err != nil {
			t.Fatal(err)
		}
		wantTimeout := 60
		if plugin == "exchange4" {
			wantTimeout = 10
		}
		if created.Timeout != wantTimeout {
			t.Fatalf("%s default execution timeout %d, want %d", plugin, created.Timeout, wantTimeout)
		}
		wantUp := 2
		if plugin == "exchange4" {
			wantUp = 1
		}
		if created.NotifyDownThreshold != 3 || created.NotifyUpThreshold != wantUp {
			t.Fatalf("%s thresholds %d/%d", plugin, created.NotifyDownThreshold, created.NotifyUpThreshold)
		}
		body["notify_down_threshold"] = 5
		body["notify_up_threshold"] = 4
		resp, err = doJSON(http.MethodPut, fmt.Sprintf("%s/api/v1/active-checks/%d", ts.URL, created.ID), body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			t.Fatalf("update status%d", resp.StatusCode)
		}
		resp.Body.Close()
		stored, err := db.GetActiveCheck(srv.DB, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.Timeout != wantTimeout {
			t.Fatalf("update timeout %d, want %d", stored.Timeout, wantTimeout)
		}
		if stored.NotifyDownThreshold != 5 || stored.NotifyUpThreshold != 4 {
			t.Fatal("explicit thresholds overwritten")
		}
	}
}

func TestActiveCheckUpdatePreservesOmittedServiceAndEncryptedNotifyURLs(t *testing.T) {
	ts, srv := setupTestServer(t)
	srv.Config.EncryptionKey = strings.Repeat("ab", 32)
	host := &db.Host{Hostname: "preserve.test"}
	if err := db.CreateHost(srv.DB, host); err != nil {
		t.Fatal(err)
	}
	service := &db.ServiceDefinition{Name: "fixture-service", Type: "http", Enabled: true}
	if err := db.CreateServiceDefinition(srv.DB, service); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"host_id": host.ID, "service_id": service.ID, "plugin_type": "http", "target": "https://example.test", "config": map[string]any{}, "enabled": false, "notify_urls": "smtp://synthetic-password@relay.test/?to=fixture@example.test"}
	resp, err := doJSON(http.MethodPost, ts.URL+"/api/v1/active-checks", body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		resp.Body.Close()
		t.Fatalf("create status%d", resp.StatusCode)
	}
	var created db.ActiveCheck
	if err := decodeJSON(resp, &created); err != nil {
		t.Fatal(err)
	}
	before, err := db.GetActiveCheck(srv.DB, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(before.NotifyURLs, "enc:") {
		t.Fatal("fixture URL not encrypted")
	}
	delete(body, "notify_urls")
	delete(body, "service_id")
	update := func() *db.ActiveCheck {
		t.Helper()
		resp, err := doJSON(http.MethodPut, fmt.Sprintf("%s/api/v1/active-checks/%d", ts.URL, created.ID), body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("update status%d", resp.StatusCode)
		}
		got, err := db.GetActiveCheck(srv.DB, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	after := update()
	if after.ServiceID == nil || *after.ServiceID != service.ID || after.NotifyURLs != before.NotifyURLs {
		t.Fatal("omitted fields were changed")
	}
	plain, err := crypto.Decrypt(after.NotifyURLs, srv.Config.EncryptionKey)
	if err != nil || plain != "smtp://synthetic-password@relay.test/?to=fixture@example.test" {
		t.Fatal("preserved URL was double-encrypted")
	}
	body["service_id"] = nil
	body["notify_urls"] = ""
	cleared := update()
	if cleared.ServiceID != nil || cleared.NotifyURLs != "" {
		t.Fatal("explicit clear was ignored")
	}
	body["notify_urls"] = "smtp://replacement@relay.test/"
	replaced := update()
	plain, err = crypto.Decrypt(replaced.NotifyURLs, srv.Config.EncryptionKey)
	if err != nil || plain != "smtp://replacement@relay.test/" {
		t.Fatal("replacement URL not encrypted once")
	}
}

func TestDefaultAutodiscoverTimeout(t *testing.T) {
	for _, plugin := range []string{"autodiscover", "autodiscover4", "autodiscover6"} {
		if got := defaultActiveCheckTimeout(plugin, []byte(`{}`)); got != 30 {
			t.Fatalf("%s timeout%d", plugin, got)
		}
	}
	if got := defaultActiveCheckTimeout("http", []byte(`{"timeout_seconds":60}`)); got != 10 {
		t.Fatal("unrelated plugin changed")
	}
}
