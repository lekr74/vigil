package plugins

import (
	"testing"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func TestPluginMeta(t *testing.T) {
	tests := []struct {
		name string
		got  func() activechecks.PluginMeta
		want activechecks.PluginMeta
	}{
		{"http", func() activechecks.PluginMeta { return NewHTTPPlugin().Meta() }, activechecks.PluginMeta{DisplayName: "HTTP", Placeholder: "https://example.com/health", ConditionHint: "Status == 200 && ResponseTime < 500"}},
		{"http4", func() activechecks.PluginMeta { return NewHTTP4Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "HTTP (IPv4)", Placeholder: "https://example.com/health", ConditionHint: "Status == 200 && ResponseTime < 500"}},
		{"http6", func() activechecks.PluginMeta { return NewHTTP6Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "HTTP (IPv6)", Placeholder: "https://example.com/health", ConditionHint: "Status == 200 && ResponseTime < 500"}},
		{"tcp", func() activechecks.PluginMeta { return NewTCPPlugin().Meta() }, activechecks.PluginMeta{DisplayName: "TCP", Placeholder: "host:port", ConditionHint: "Connected == true && ResponseTime < 100"}},
		{"ping", func() activechecks.PluginMeta { return NewPingPlugin().Meta() }, activechecks.PluginMeta{DisplayName: "Ping", Placeholder: "hostname or IP", ConditionHint: "PacketLoss == 0 && Latency < 50"}},
		{"ping4", func() activechecks.PluginMeta { return NewPing4Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "Ping (IPv4)", Placeholder: "hostname or IPv4 address", ConditionHint: "PacketLoss == 0 && Latency < 50"}},
		{"ping6", func() activechecks.PluginMeta { return NewPing6Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "Ping (IPv6)", Placeholder: "hostname or IPv6 address", ConditionHint: "PacketLoss == 0 && Latency < 50"}},
		{"dns", func() activechecks.PluginMeta { return NewDNSPlugin().Meta() }, activechecks.PluginMeta{DisplayName: "DNS", Placeholder: "example.com", ConditionHint: `DNSRCode == "NOERROR"`}},
		{"tls", func() activechecks.PluginMeta { return NewTLSPlugin().Meta() }, activechecks.PluginMeta{DisplayName: "TLS", Placeholder: "host:443", ConditionHint: "CertificateExpirationHours > 168"}},
		{"exchange", func() activechecks.PluginMeta { return NewExchangePlugin().Meta() }, activechecks.PluginMeta{DisplayName: "Exchange", Placeholder: "mail.example.com", ConditionHint: "Status == 200 && ResponseTime < 1000"}},
		{"exchange4", func() activechecks.PluginMeta { return NewExchange4Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "Exchange (IPv4)", Placeholder: "mail.example.com", ConditionHint: "Status == 200 && ResponseTime < 1000"}},
		{"exchange6", func() activechecks.PluginMeta { return NewExchange6Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "Exchange (IPv6)", Placeholder: "mail.example.com", ConditionHint: "Status == 200 && ResponseTime < 1000"}},
		{"autodiscover", func() activechecks.PluginMeta { return NewAutodiscoverPlugin().Meta() }, activechecks.PluginMeta{DisplayName: "Exchange Autodiscover", Placeholder: "mail.example.com", ConditionHint: "AutodiscoverValid == true"}},
		{"autodiscover4", func() activechecks.PluginMeta { return NewAutodiscover4Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "Exchange Autodiscover (IPv4)", Placeholder: "mail.example.com", ConditionHint: "AutodiscoverValid == true"}},
		{"autodiscover6", func() activechecks.PluginMeta { return NewAutodiscover6Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "Exchange Autodiscover (IPv6)", Placeholder: "mail.example.com", ConditionHint: "AutodiscoverValid == true"}},
		{"socks5", func() activechecks.PluginMeta { return NewSOCKS5Plugin().Meta() }, activechecks.PluginMeta{DisplayName: "SOCKS5 Proxy", Placeholder: "154.41.95.130:30052", ConditionHint: "Connected == true && ResponseTime < 5000"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			meta := tt.got()
			if meta != tt.want {
				t.Fatalf("meta = %#v, want %#v", meta, tt.want)
			}
		})
	}
}
