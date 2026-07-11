package dom

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestRewriteAssetURLs locks the ASSET-01 server-side URL rewrite: absolute
// http(s) resource URLs in a serialized rrweb node are rewritten to the
// per-session /proxy route; data:/relative/non-URL values are left untouched;
// srcset and CSS url() are handled; and a URL-free event short-circuits verbatim.
func TestRewriteAssetURLs(t *testing.T) {
	const sid = "sess123"

	t.Run("img src + href rewritten", func(t *testing.T) {
		ev := json.RawMessage(`{"type":2,"data":{"node":{"type":2,"tagName":"img","attributes":{"src":"https://cdn.example.com/a.png","alt":"x"},"childNodes":[],"id":5}}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if !strings.Contains(out, "/proxy/sess123?u=https%3A%2F%2Fcdn.example.com%2Fa.png") {
			t.Fatalf("src not rewritten to proxy: %s", out)
		}
		if !strings.Contains(out, `"alt":"x"`) {
			t.Fatalf("non-URL attribute mangled: %s", out)
		}
	})

	t.Run("srcset each url rewritten", func(t *testing.T) {
		ev := json.RawMessage(`{"attributes":{"srcset":"https://x.io/a.png 1x, https://x.io/b.png 2x"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Count(out, "/proxy/sess123") != 2 {
			t.Fatalf("expected 2 proxied srcset urls: %s", out)
		}
	})

	t.Run("css url() in style attribute", func(t *testing.T) {
		ev := json.RawMessage(`{"attributes":{"style":"background:url('https://x.io/bg.jpg') no-repeat"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if !strings.Contains(out, "/proxy/sess123?u=https%3A%2F%2Fx.io%2Fbg.jpg") {
			t.Fatalf("css url() not rewritten: %s", out)
		}
	})

	t.Run("data and relative urls untouched", func(t *testing.T) {
		ev := json.RawMessage(`{"attributes":{"src":"data:image/png;base64,AAAA","href":"/local/path"}}`)
		out := string(rewriteAssetURLs(ev, sid))
		if strings.Contains(out, "/proxy/") {
			t.Fatalf("data/relative URL wrongly proxied: %s", out)
		}
	})

	t.Run("url-free event short-circuits verbatim", func(t *testing.T) {
		ev := json.RawMessage(`{"type":3,"data":{"source":0,"texts":[{"id":9,"value":"hello"}]}}`)
		out := rewriteAssetURLs(ev, sid)
		if string(out) != string(ev) {
			t.Fatalf("url-free event should be verbatim: got %s", out)
		}
	})
}

// TestEventType extracts the numeric rrweb EventType without a full decode.
func TestEventType(t *testing.T) {
	cases := map[string]int{
		`{"type":2,"data":{}}`: evtFullSnapshot,
		`{"type":3,"data":{}}`: evtIncrementalSnapshot,
		`{"type":4,"data":{}}`: evtMeta,
		`{"bad":true}`:         0,
		`not json`:             -1,
	}
	for in, want := range cases {
		if got := eventType(json.RawMessage(in)); got != want {
			t.Errorf("eventType(%q) = %d, want %d", in, got, want)
		}
	}
}
