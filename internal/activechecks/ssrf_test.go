package activechecks

import (
	"testing"
)

func TestIsAllowedTarget_Localhost(t *testing.T) {
	AllowPrivateTargets = false
	if err := IsAllowedTarget("127.0.0.1"); err == nil {
		t.Error("expected 127.0.0.1 to be blocked")
	}
}

func TestIsAllowedTarget_Metadata(t *testing.T) {
	AllowPrivateTargets = false
	if err := IsAllowedTarget("169.254.169.254"); err == nil {
		t.Error("expected 169.254.169.254 to be blocked")
	}
}

func TestIsAllowedTarget_RFC1918(t *testing.T) {
	AllowPrivateTargets = false
	for _, ip := range []string{"10.0.0.1", "172.16.0.1", "192.168.1.1"} {
		if err := IsAllowedTarget(ip); err == nil {
			t.Errorf("expected %s to be blocked", ip)
		}
	}
}

func TestIsAllowedTarget_PublicIP(t *testing.T) {
	AllowPrivateTargets = false
	if err := IsAllowedTarget("8.8.8.8"); err != nil {
		t.Errorf("expected 8.8.8.8 to be allowed, got: %v", err)
	}
}

func TestIsAllowedTarget_IPv6Loopback(t *testing.T) {
	AllowPrivateTargets = false
	if err := IsAllowedTarget("::1"); err == nil {
		t.Error("expected ::1 to be blocked")
	}
}

func TestIsAllowedTarget_AllowPrivateTargets(t *testing.T) {
	AllowPrivateTargets = true
	defer func() { AllowPrivateTargets = false }()
	if err := IsAllowedTarget("127.0.0.1"); err != nil {
		t.Errorf("expected 127.0.0.1 to be allowed with AllowPrivateTargets=true, got: %v", err)
	}
}
