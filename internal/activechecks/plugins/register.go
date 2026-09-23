package plugins

import "github.com/asrinfopro/vigil/internal/activechecks"

func init() {
	activechecks.Register(NewHTTPPlugin())
	activechecks.Register(NewHTTP4Plugin())
	activechecks.Register(NewHTTP6Plugin())
	activechecks.Register(NewTCPPlugin())
	activechecks.Register(NewPingPlugin())
	activechecks.Register(NewPing4Plugin())
	activechecks.Register(NewPing6Plugin())
	activechecks.Register(NewDNSPlugin())
	activechecks.Register(NewTLSPlugin())
	activechecks.Register(NewExchangePlugin())
	activechecks.Register(NewExchange4Plugin())
	activechecks.Register(NewExchange6Plugin())
	activechecks.Register(NewAutodiscoverPlugin())
	activechecks.Register(NewAutodiscover4Plugin())
	activechecks.Register(NewAutodiscover6Plugin())
	activechecks.Register(NewSOCKS5Plugin())
}
