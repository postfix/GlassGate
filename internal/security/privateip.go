package security

import (
	"fmt"
	"net"
	"net/netip"
)

// blockedPrefixes are the SPEC §15 SSRF-blocked ranges: IPv4 loopback/private/
// link-local and IPv6 loopback/ULA/link-local. 169.254.0.0/16 covers the cloud
// metadata IP 169.254.169.254.
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

// lookupIPAddrs is the DNS-resolution seam. Production resolves via the system
// resolver; tests swap it for deterministic resolution (no network, no flakes).
// It returns unmapped netip.Addr values so an IPv4-in-IPv6 form (::ffff:127.0.0.1)
// is classified against the IPv4 prefixes.
var lookupIPAddrs = func(host string) ([]netip.Addr, error) {
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, err
	}
	addrs := make([]netip.Addr, 0, len(ips))
	for _, ip := range ips {
		if a, ok := netip.AddrFromSlice(ip); ok {
			addrs = append(addrs, a.Unmap())
		}
	}
	return addrs, nil
}

// IsBlockedIP reports whether addr falls in any SPEC §15 blocked range. Invalid
// addresses are not blocked (nothing to classify). The addr is unmapped first so
// a v4-in-v6 form matches the v4 prefixes.
func IsBlockedIP(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// HostIsBlocked classifies a URL host (a bare hostname or IP literal, e.g. from
// url.URL.Hostname() — pass no port). A literal IP is classified directly
// (defeating a raw private-IP target). A hostname is resolved and blocked if ANY
// resolved address is in a blocked range — this defeats hostname→private
// indirection and the metadata IP 169.254.169.254. On resolution failure it
// returns (false, "") so the browser's own resolution proceeds and fails
// naturally; blocking transient DNS errors would break normal browsing.
//
// KNOWN POC LIMITATION (accepted; SPEC §22 future): a DNS-rebinding TOCTOU
// remains — Chromium re-resolves the host at connect time and may reach a
// different IP than this check saw. Fully closing it needs a resolve-and-dial
// proxy or a network namespace. The hijack still blocks the common vectors
// (literal private IP, hostname→private, metadata, redirect-to-private, private
// sub-resource), which is the POC's security posture (SPEC §7).
func HostIsBlocked(host string) (bool, string) {
	if host == "" {
		return false, ""
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if IsBlockedIP(addr) {
			return true, fmt.Sprintf("blocked IP %s", addr)
		}
		return false, ""
	}
	addrs, err := lookupIPAddrs(host)
	if err != nil {
		return false, ""
	}
	for _, addr := range addrs {
		if IsBlockedIP(addr) {
			return true, fmt.Sprintf("host %s resolves to blocked IP %s", host, addr)
		}
	}
	return false, ""
}
