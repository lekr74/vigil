package sentinel

import "testing"

func TestCheckIPv6Connectivity(t *testing.T) {
	// This test is informational — it does not fail in environments without IPv6.
	result := checkIPv6Connectivity()
	if result {
		t.Log("IPv6 connectivity: available")
	} else {
		t.Log("IPv6 connectivity: not available (this is expected in many CI environments)")
	}
}
