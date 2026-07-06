package browser

import (
	"testing"

	"github.com/go-rod/rod/lib/proto"
)

// TestToCookieParams pins the STATE-01 read→settable cookie conversion without a
// Chromium: a session cookie (Session:true) must yield a NetworkCookieParam with
// a ZERO Expires (an unset expiry == a session cookie), a persistent cookie
// (Session:false) must PRESERVE its Expires, and the fidelity fields
// Secure/SameSite/HTTPOnly (plus SourcePort's valid/-1 rule) must be copied
// through. Inputs are constructed directly, so this always runs.
func TestToCookieParams(t *testing.T) {
	const exp = proto.TimeSinceEpoch(1893456000) // fixed future instant (2030-01-01)
	sessPort := -1                               // unspecified source port -> dropped
	persistPort := 8443                          // valid source port -> preserved as pointer

	in := []*proto.NetworkCookie{
		{ // session cookie: Session=true, Expires present but MUST be dropped
			Name: "sess", Value: "s1", Domain: "example.com", Path: "/",
			Secure: true, HTTPOnly: true, SameSite: proto.NetworkCookieSameSiteStrict,
			Session: true, Expires: exp, SourcePort: sessPort,
		},
		{ // persistent cookie: Session=false, Expires + fidelity MUST be preserved
			Name: "persist", Value: "p1", Domain: "example.com", Path: "/app",
			Secure: false, HTTPOnly: false, SameSite: proto.NetworkCookieSameSiteLax,
			Session: false, Expires: exp, SourcePort: persistPort,
		},
		nil, // nil entries are skipped
	}

	out := toCookieParams(in)
	if len(out) != 2 {
		t.Fatalf("toCookieParams returned %d params, want 2 (nil dropped)", len(out))
	}

	// --- [0] session cookie ---
	s := out[0]
	if s.Name != "sess" || s.Value != "s1" || s.Domain != "example.com" || s.Path != "/" {
		t.Errorf("session cookie identity = {name:%q value:%q domain:%q path:%q}, want sess/s1/example.com//",
			s.Name, s.Value, s.Domain, s.Path)
	}
	if s.Expires != 0 {
		t.Errorf("session cookie Expires = %v, want 0 (Session=true must drop expiry)", s.Expires)
	}
	if !s.Secure || !s.HTTPOnly || s.SameSite != proto.NetworkCookieSameSiteStrict {
		t.Errorf("session cookie fidelity = {secure:%v httpOnly:%v sameSite:%q}, want true/true/Strict",
			s.Secure, s.HTTPOnly, s.SameSite)
	}
	if s.SourcePort != nil {
		t.Errorf("session cookie SourcePort = %v, want nil (-1 unspecified must be omitted)", *s.SourcePort)
	}

	// --- [1] persistent cookie ---
	p := out[1]
	if p.Name != "persist" || p.Value != "p1" || p.Domain != "example.com" || p.Path != "/app" {
		t.Errorf("persistent cookie identity = {name:%q value:%q domain:%q path:%q}, want persist/p1/example.com//app",
			p.Name, p.Value, p.Domain, p.Path)
	}
	if p.Expires != exp {
		t.Errorf("persistent cookie Expires = %v, want %v (Session=false must preserve expiry)", p.Expires, exp)
	}
	if p.Secure || p.HTTPOnly || p.SameSite != proto.NetworkCookieSameSiteLax {
		t.Errorf("persistent cookie fidelity = {secure:%v httpOnly:%v sameSite:%q}, want false/false/Lax",
			p.Secure, p.HTTPOnly, p.SameSite)
	}
	if p.SourcePort == nil || *p.SourcePort != persistPort {
		t.Errorf("persistent cookie SourcePort = %v, want %d (valid port preserved)", p.SourcePort, persistPort)
	}
}
