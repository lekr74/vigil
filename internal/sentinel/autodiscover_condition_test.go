package sentinel

import (
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
	"github.com/asrinfopro/vigil/internal/activechecks/conditions"
)

func TestAutodiscoverConditionRequiresValidatedSettings(t *testing.T) {
	expression := "AutodiscoverValid == true && ResponseTime < 1000"
	if err := conditions.Validate(expression); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{true, false, nil, "true"} {
		result := &activechecks.CheckResult{Latency: 100 * time.Millisecond, Details: map[string]any{"Status": 200, "AutodiscoverValid": value}}
		ctx := buildEvalContext(result)
		ok, err := conditions.Evaluate(expression, ctx)
		if err != nil {
			t.Fatal(err)
		}
		if ok != (value == true) {
			t.Fatalf("HTTP200 with validation=%v evaluated to %t", value, ok)
		}
	}
}
