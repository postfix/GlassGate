package dom

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestSanitizeEventVectors locks the INV-10 (v7.0) producer-side sanitization: the
// residual reconstruction-attack-surface vectors that survive the no-allow-scripts
// sandbox in the SERIALIZED passive DOM are neutralized at the producer (defense-in-
// depth under the mirror CSP). Each subtest is a serialized rrweb node carrying one
// vector; the assertion is that the shipped bytes no longer carry the raw attacker
// payload. These are the "residual-vector fixtures that FIRED before now do NOT" at
// the producer layer (the E2E proves the CSP network-egress closure end-to-end).
func TestSanitizeEventVectors(t *testing.T) {
	const sid = "sessX"
	evil := "http://attacker.example/beacon"

	t.Run("on* handler attributes stripped", func(t *testing.T) {
		ev := json.RawMessage(`{"attributes":{"onerror":"steal()","onload":"beacon()","onclick":"x()","class":"c"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		for _, h := range []string{"onerror", "onload", "onclick", "steal", "beacon"} {
			if strings.Contains(out, h) {
				t.Fatalf("handler %q survived sanitization: %s", h, out)
			}
		}
		if !strings.Contains(out, `"class":"c"`) {
			t.Fatalf("benign attribute wrongly dropped: %s", out)
		}
	})

	t.Run("javascript: scheme neutralized in url attrs", func(t *testing.T) {
		ev := json.RawMessage(`{"attributes":{"href":"javascript:alert(document.cookie)"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Contains(out, "javascript:") || strings.Contains(out, "alert") {
			t.Fatalf("javascript: URL survived: %s", out)
		}
		if !strings.Contains(out, `"href":"#"`) {
			t.Fatalf("javascript: href not neutralized to #: %s", out)
		}
	})

	t.Run("obfuscated javascript scheme neutralized", func(t *testing.T) {
		// Embedded tab + leading spaces — browsers ignore these when parsing the scheme.
		ev := json.RawMessage(`{"attributes":{"src":"  java\tscript:evil()"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Contains(out, "evil") || strings.Contains(out, "script:") {
			t.Fatalf("obfuscated javascript: survived: %s", out)
		}
	})

	t.Run("meta http-equiv=refresh neutralized", func(t *testing.T) {
		ev := json.RawMessage(`{"type":2,"tagName":"meta","attributes":{"http-equiv":"refresh","content":"0;url=` + evil + `"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Contains(out, "refresh") || strings.Contains(out, "attacker.example") {
			t.Fatalf("meta refresh survived: %s", out)
		}
	})

	t.Run("base href dropped", func(t *testing.T) {
		ev := json.RawMessage(`{"tagName":"base","attributes":{"href":"` + evil + `/"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Contains(out, "attacker.example") {
			t.Fatalf("base href survived: %s", out)
		}
	})

	t.Run("bare @import string routed to proxy", func(t *testing.T) {
		ev := json.RawMessage(`{"tagName":"style","textContent":"@import \"` + evil + `/x.css\"; body{color:red}"}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Contains(out, `"http://attacker.example/x.css"`) {
			t.Fatalf("bare @import string not rewritten (direct attacker fetch): %s", out)
		}
		if !strings.Contains(out, "/proxy/sessX?u=http") {
			t.Fatalf("bare @import not routed through /proxy: %s", out)
		}
	})

	t.Run("@import url() form routed to proxy", func(t *testing.T) {
		ev := json.RawMessage(`{"tagName":"style","textContent":"@import url(` + evil + `/y.css);"}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Contains(out, "attacker.example/y.css)") && !strings.Contains(out, "/proxy/") {
			t.Fatalf("@import url() not rewritten: %s", out)
		}
		if !strings.Contains(out, "/proxy/sessX?u=http") {
			t.Fatalf("@import url() not routed through /proxy: %s", out)
		}
	})

	t.Run("_cssText inlined stylesheet url() routed to proxy", func(t *testing.T) {
		// rrweb inlines an external stylesheet's text into _cssText; a background
		// beacon inside it must be routed through /proxy, not fetched directly.
		ev := json.RawMessage(`{"tagName":"link","attributes":{"rel":"stylesheet","_cssText":".a{background:url(` + evil + `/leak)}"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Contains(out, "attacker.example/leak)") && !strings.Contains(out, "/proxy/") {
			t.Fatalf("_cssText url() not rewritten (direct attacker fetch): %s", out)
		}
		if !strings.Contains(out, "/proxy/sessX?u=http") {
			t.Fatalf("_cssText url() not routed through /proxy: %s", out)
		}
	})

	t.Run("data: image attr preserved (fidelity, no egress)", func(t *testing.T) {
		ev := json.RawMessage(`{"attributes":{"src":"data:image/png;base64,AAAA"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if !strings.Contains(out, "data:image/png") {
			t.Fatalf("data: image wrongly stripped (fidelity regression): %s", out)
		}
		if strings.Contains(out, "/proxy/") {
			t.Fatalf("data: image wrongly proxied: %s", out)
		}
	})

	t.Run("legit absolute asset still proxied (fidelity)", func(t *testing.T) {
		ev := json.RawMessage(`{"tagName":"img","attributes":{"src":"https://cdn.example.com/logo.png","alt":"logo"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if !strings.Contains(out, "/proxy/sessX?u=https%3A%2F%2Fcdn.example.com%2Flogo.png") {
			t.Fatalf("legit asset not proxied (fidelity regression): %s", out)
		}
		if !strings.Contains(out, `"alt":"logo"`) {
			t.Fatalf("benign attribute mangled: %s", out)
		}
	})
}

// TestDangerousURLScheme locks the scheme classifier used by sanitizeURLAttr.
func TestDangerousURLScheme(t *testing.T) {
	dangerous := []string{
		"javascript:alert(1)", "JavaScript:x", "  javascript:x", "java\tscript:x",
		"vbscript:msgbox", "\njavascript:x",
	}
	for _, u := range dangerous {
		if !dangerousURLScheme(u) {
			t.Errorf("dangerousURLScheme(%q) = false, want true", u)
		}
	}
	safe := []string{
		"https://x.io/a", "http://x.io/a", "/rel/path", "data:image/png;base64,AA",
		"#frag", "mailto:a@b.c", "", "//cdn.example/a.png", "?q=1",
	}
	for _, u := range safe {
		if dangerousURLScheme(u) {
			t.Errorf("dangerousURLScheme(%q) = true, want false", u)
		}
	}
}
