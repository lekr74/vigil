package plugins

import "github.com/asrinfopro/vigil/internal/activechecks"

func init() {
	activechecks.Register(NewHTTPPlugin())
	activechecks.Register(NewTCPPlugin())
	activechecks.Register(NewPingPlugin())
	activechecks.Register(NewDNSPlugin())
	activechecks.Register(NewTLSPlugin())
	activechecks.Register(NewExchangePlugin())
}
