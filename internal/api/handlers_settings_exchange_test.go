package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/store"
)

func TestExchangeSettingsValidationPreservesPreviousConfiguration(t *testing.T) {
	ts, srv := setupTestServer(t)
	srv.Config.EncryptionKey = strings.Repeat("a", 64)
	host := store.Host{Hostname: "exchange.test"}
	if err := srv.Store.CreateHost(&host); err != nil {
		t.Fatal(err)
	}
	channel := store.NotificationChannel{Name: "Exchange", Username: "dev", Enabled: true,
		URL: "smtp://relay.test:26/?from=vigil@example.test&to=operator@example.test&auth=None&encryption=StartTLS"}
	var err error
	channel.URL, err = crypto.EncryptIfKey(channel.URL, srv.Config.EncryptionKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.CreateNotificationChannel(&channel); err != nil {
		t.Fatal(err)
	}
	valid := fmt.Sprintf(`{"enabled":true,"channel_id":%d,"metric_hosts":["exchange.test"]}`, channel.ID)
	resp, err := doJSON(http.MethodPut, ts.URL+"/api/v1/settings/exchange_monitor_config", map[string]string{"value": valid})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("valid config: status %d", resp.StatusCode)
	}
	previous, err := srv.Store.GetSetting("exchange_monitor_config")
	if err != nil {
		t.Fatal(err)
	}
	if previous == valid {
		t.Fatal("configuration stored without encryption")
	}
	decoded, err := crypto.DecryptIfNeeded(previous, srv.Config.EncryptionKey)
	if err != nil || decoded != valid {
		t.Fatalf("encrypted roundtrip failed: %v", err)
	}
	for _, invalid := range []string{
		`{`, `{"enabled":true}`, `{"enabled":false,"stale_after_seconds":1}`,
		`{"enabled":false,"stale_after_second":180}`, `{} {}`,
		`{"enabled":true,"channel_id":99999}`,
		fmt.Sprintf(`{"enabled":true,"channel_id":%d,"metric_hosts":["missing.test"]}`, channel.ID),
	} {
		resp, err := doJSON(http.MethodPut, ts.URL+"/api/v1/settings/exchange_monitor_config", map[string]string{"value": invalid})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("invalid %s: status %d", invalid, resp.StatusCode)
		}
		got, err := srv.Store.GetSetting("exchange_monitor_config")
		if err != nil || got != previous {
			t.Fatalf("invalid config replaced previous value: %v", err)
		}
	}
}

func TestExchangeSettingsRejectsUnusableChannelAndInternalStateWrites(t *testing.T) {
	ts, srv := setupTestServer(t)
	for i, channel := range []store.NotificationChannel{
		{Enabled: false, URL: "smtp://relay.test:26/?from=a@example.test&to=b@example.test"},
		{Enabled: true, URL: "https://webhook.test/private"},
		{Enabled: true, URL: "smtp://relay.test:26/?from=a@example.test&to=b@example.test&encryption=typo"},
	} {
		channel.Name, channel.Username = fmt.Sprintf("channel%d", i), "dev"
		if err := srv.Store.CreateNotificationChannel(&channel); err != nil {
			t.Fatal(err)
		}
		value := fmt.Sprintf(`{"enabled":true,"channel_id":%d}`, channel.ID)
		resp, err := doJSON(http.MethodPut, ts.URL+"/api/v1/settings/exchange_monitor_config", map[string]string{"value": value})
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("channel%d: status %d", i, resp.StatusCode)
		}
	}
	if err := srv.Store.SetSetting("exchange_monitor_state_v1", `{"preserved":true}`); err != nil {
		t.Fatal(err)
	}
	resp, err := doJSON(http.MethodPut, ts.URL+"/api/v1/settings/exchange_monitor_state_v1", map[string]string{"value": "{}"})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("internal state: status %d", resp.StatusCode)
	}
	got, err := srv.Store.GetSetting("exchange_monitor_state_v1")
	if err != nil || got != `{"preserved":true}` {
		t.Fatalf("internal state changed: %v", err)
	}
}
