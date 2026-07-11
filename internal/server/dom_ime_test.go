package server

// FIX-02 (D6.0-3): a synthetic composition-event browser UAT proving the DOM-mode
// IME round-trip that was previously CODE-verified only. An input method editor
// (CJK/accents/emoji) commits its composed string via a compositionend event, NOT
// per-keystroke key_down (those are suppressed by the isComposing/229 guard). The
// client's compositionend handler forwards the committed text once through the
// existing insert_text path; the server inserts it (CDP Input.insertText) into its
// focused element. This drives that whole path on real Chromium and asserts the
// composed text ROUND-TRIPS to the server page.
//
// Self-contained fixture (no subresources) → avoids the pre-existing
// F-39-hijack-nil-url panic. Serial browser, requireChromium.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDOMIMECompositionRoundTrip(t *testing.T) {
	// A focusable text input on the server page. autofocus + an explicit server-side
	// focus below makes the round-trip deterministic (insert_text targets the
	// focused element). Self-contained.
	fixture := `<!doctype html><html><head><meta charset="utf-8"></head>` +
		`<body style="margin:0"><input id="box" type="text" autofocus ` +
		`style="position:absolute;top:20px;left:20px;width:300px;font-size:24px"></body></html>`
	ts, mgr, cfg := newDOMTransportServer(t, "shared", fixture)
	sess, err := mgr.Create()
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	br := clientBrowser(t, cfg.Browser.ChromiumPath)
	page := openClient(t, br, ts.URL+"/browser/"+sess.ID, "dom")

	// Wait for the SERVER page's input to exist, then focus it deterministically
	// (the insert_text CDP call inserts into the focused element).
	focusDeadline := time.Now().Add(20 * time.Second)
	for {
		res, evalErr := sess.Page.Timeout(5 * time.Second).Eval(
			`() => { const i = document.getElementById("box"); if (!i) return false; i.focus(); i.value=""; return document.activeElement === i; }`)
		if evalErr == nil && res.Value.Bool() {
			break
		}
		if time.Now().After(focusDeadline) {
			t.Fatalf("server input #box never became focusable")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Synthesize an IME composition on the CLIENT document: start → update → end
	// with a committed multi-byte string. The client listens on `document`, so a
	// bubbling event from body reaches it; compositionend(data) → insert_text.
	const composed = "café 中文 🚀"
	if _, err := page.Timeout(10*time.Second).Eval(`(text) => {
		const t = document.body;
		t.dispatchEvent(new CompositionEvent("compositionstart", { data: "", bubbles: true }));
		t.dispatchEvent(new CompositionEvent("compositionupdate", { data: text, bubbles: true }));
		t.dispatchEvent(new CompositionEvent("compositionend", { data: text, bubbles: true }));
	}`, composed); err != nil {
		t.Fatalf("synthesize composition eval: %v", err)
	}

	// The client counter advanced (the compositionstart + compositionend handlers ran).
	var ime struct {
		Compositions int `json:"compositions"`
		Inserted     int `json:"inserted"`
	}
	imeRes, err := page.Timeout(5 * time.Second).Eval(`() => JSON.stringify(window.__ggIme || {})`)
	if err != nil {
		t.Fatalf("read __ggIme: %v", err)
	}
	if err := json.Unmarshal([]byte(imeRes.Value.Str()), &ime); err != nil {
		t.Fatalf("decode __ggIme %q: %v", imeRes.Value.Str(), err)
	}
	if ime.Inserted < 1 {
		t.Errorf("__ggIme.inserted = %d, want >= 1 (compositionend must forward insert_text)", ime.Inserted)
	}
	if ime.Compositions < 1 {
		t.Errorf("__ggIme.compositions = %d, want >= 1 (compositionstart must fire)", ime.Compositions)
	}

	// The composed text ROUND-TRIPS: insert_text reached the server and landed in the
	// focused input's value.
	deadline := time.Now().Add(10 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		res, evalErr := sess.Page.Timeout(5 * time.Second).Eval(
			`() => (document.getElementById("box") || {}).value || ""`)
		if evalErr == nil {
			got = res.Value.Str()
			if strings.Contains(got, composed) {
				return // round-trip proven
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("server input value = %q, want it to contain the composed IME text %q (compositionend→insert_text did not round-trip)", got, composed)
}
