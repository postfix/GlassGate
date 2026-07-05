package security

import (
	"errors"
	"net/netip"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	tests := []struct {
		ip   string
		want bool
	}{
		// SPEC §15 blocked ranges — one representative per range.
		{"127.0.0.1", true}, // 127.0.0.0/8 loopback
		{"127.255.255.255", true},
		{"10.0.0.1", true}, // 10.0.0.0/8
		{"10.255.255.254", true},
		{"172.16.0.1", true}, // 172.16.0.0/12
		{"172.31.255.254", true},
		{"192.168.1.1", true},     // 192.168.0.0/16
		{"169.254.0.1", true},     // 169.254.0.0/16 link-local
		{"169.254.169.254", true}, // cloud metadata IP
		{"::1", true},             // ::1/128 loopback
		{"fc00::1", true},         // fc00::/7 ULA
		{"fd12:3456::1", true},    // within fc00::/7
		{"fe80::1", true},         // fe80::/10 link-local

		// v4-in-v6 mapped loopback must still classify against the v4 prefix.
		{"::ffff:127.0.0.1", true},

		// Public addresses pass.
		{"8.8.8.8", false},
		{"93.184.216.34", false},
		{"1.1.1.1", false},
		{"172.32.0.1", false}, // just outside 172.16.0.0/12
		{"2606:2800:220:1:248:1893:25c8:1946", false},
	}
	for _, tc := range tests {
		t.Run(tc.ip, func(t *testing.T) {
			addr, err := netip.ParseAddr(tc.ip)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.ip, err)
			}
			if got := IsBlockedIP(addr); got != tc.want {
				t.Errorf("IsBlockedIP(%s) = %v, want %v", tc.ip, got, tc.want)
			}
		})
	}
}

func TestIsBlockedIPInvalid(t *testing.T) {
	if IsBlockedIP(netip.Addr{}) {
		t.Error("invalid addr must not be blocked")
	}
}

func TestHostIsBlockedLiteral(t *testing.T) {
	tests := []struct {
		host string
		want bool
	}{
		{"127.0.0.1", true},
		{"10.1.2.3", true},
		{"169.254.169.254", true},
		{"::1", true},
		{"8.8.8.8", false},
		{"93.184.216.34", false},
		{"", false},
	}
	for _, tc := range tests {
		t.Run(tc.host, func(t *testing.T) {
			got, reason := HostIsBlocked(tc.host)
			if got != tc.want {
				t.Errorf("HostIsBlocked(%q) = %v (%q), want %v", tc.host, got, reason, tc.want)
			}
			if got && reason == "" {
				t.Errorf("HostIsBlocked(%q) blocked but empty reason", tc.host)
			}
		})
	}
}

func TestHostIsBlockedResolution(t *testing.T) {
	// Inject a deterministic resolver (the resolver seam) so the test is
	// hermetic and does not touch DNS.
	orig := lookupIPAddrs
	t.Cleanup(func() { lookupIPAddrs = orig })

	table := map[string][]string{
		"evil.example":        {"1.2.3.4", "127.0.0.1"}, // ANY blocked -> blocked
		"metadata.example":    {"169.254.169.254"},
		"public.example":      {"8.8.8.8", "1.1.1.1"},
		"rebind-safe.example": {"93.184.216.34"},
	}
	lookupIPAddrs = func(host string) ([]netip.Addr, error) {
		ips, ok := table[host]
		if !ok {
			return nil, errors.New("no such host")
		}
		addrs := make([]netip.Addr, 0, len(ips))
		for _, s := range ips {
			addrs = append(addrs, netip.MustParseAddr(s))
		}
		return addrs, nil
	}

	tests := []struct {
		host string
		want bool
	}{
		{"evil.example", true},     // resolves partly to loopback
		{"metadata.example", true}, // resolves to metadata IP
		{"public.example", false},  // all public
		{"rebind-safe.example", false},
		{"unresolvable.example", false}, // lookup error -> not blocked (let browser fail)
	}
	for _, tc := range tests {
		t.Run(tc.host, func(t *testing.T) {
			got, reason := HostIsBlocked(tc.host)
			if got != tc.want {
				t.Errorf("HostIsBlocked(%q) = %v (%q), want %v", tc.host, got, reason, tc.want)
			}
		})
	}
}
