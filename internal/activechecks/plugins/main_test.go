package plugins

import (
	"os"
	"testing"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func TestMain(m *testing.M) {
	// Allow private/localhost targets in tests (mock servers bind to 127.0.0.1)
	activechecks.AllowPrivateTargets = true
	os.Exit(m.Run())
}
