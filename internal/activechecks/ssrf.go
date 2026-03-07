package activechecks

import (
	"fmt"
	"net"
)

// AllowPrivateTargets controls whether checks can target private/internal IPs.
// Set to true in config.yaml if you need to monitor internal infrastructure.
var AllowPrivateTargets bool

var blockedNetworks []*net.IPNet

func init() {
	cidrs := []string{
		"127.0.0.0/8",    // Loopback
		"10.0.0.0/8",     // RFC1918
		"172.16.0.0/12",  // RFC1918
		"192.168.0.0/16", // RFC1918
		"169.254.0.0/16", // Link-local / cloud metadata
		"::1/128",        // IPv6 loopback
		"fe80::/10",      // IPv6 link-local
		"fc00::/7",       // IPv6 ULA
	}
	for _, cidr := range cidrs {
		_, network, _ := net.ParseCIDR(cidr)
		blockedNetworks = append(blockedNetworks, network)
	}
}

// IsAllowedTarget checks whether the given host resolves to a public IP.
// Returns nil if allowed, an error if the target is blocked.
func IsAllowedTarget(host string) error {
	if AllowPrivateTargets {
		return nil
	}

	ips, err := net.LookupIP(host)
	if err != nil {
		ip := net.ParseIP(host)
		if ip == nil {
			return nil // will fail at connection time
		}
		ips = []net.IP{ip}
	}

	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return fmt.Errorf("target resolves to blocked IP: %s", ip)
		}
		for _, network := range blockedNetworks {
			if network.Contains(ip) {
				return fmt.Errorf("target resolves to blocked network: %s (%s)", ip, network)
			}
		}
	}

	return nil
}
