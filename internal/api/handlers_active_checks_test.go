package api

import "testing"

func TestValidateTargetSOCKS5RequiresHostPort(t *testing.T) {
	if err := validateTarget("socks5", "not-a-host-port"); err == nil {
		t.Fatal("expected socks5 target validation to require host:port")
	}
	if err := validateTarget("socks5", "proxy.example.com:1080"); err != nil {
		t.Fatalf("expected valid socks5 target, got %v", err)
	}
}
