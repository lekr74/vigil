package sentinel

import (
	"net"
	"time"
)

// checkIPv6Connectivity attempts TCP6 connections to well-known public DNS
// servers to determine if the host has IPv6 connectivity.
func checkIPv6Connectivity() bool {
	targets := []string{
		"[2001:4860:4860::8888]:53", // Google Public DNS
		"[2606:4700:4700::1111]:53", // Cloudflare DNS
		"[2620:fe::fe]:53",          // Quad9 DNS
	}

	for _, target := range targets {
		conn, err := net.DialTimeout("tcp6", target, 3*time.Second)
		if err == nil {
			conn.Close()
			return true
		}
	}
	return false
}
