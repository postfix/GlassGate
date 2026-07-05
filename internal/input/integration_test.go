package input_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/input"
	"github.com/postfix/GlassGate/internal/session"
)

// inputTestConfig builds a headless config with a temp root and loopback
// navigation permitted, mirroring the Phase 3/4 integration harnesses.
func inputTestConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Defaults()
	cfg.Sessions.RootDir = t.TempDir()
	cfg.Browser.Headless = true
	cfg.Security.AllowPrivateTargets = true
	cfg.Sessions.AbsoluteTimeout = config.Duration(5 * time.Minute)
	return cfg
}

func requireChromium(t *testing.T, cfg config.Config) {
	t.Helper()
	info, err := os.Stat(cfg.Browser.ChromiumPath)
	if err != nil || info.IsDir() {
		t.Skipf("chromium not available at %q; skipping input integration test", cfg.Browser.ChromiumPath)
	}
}

// newPage creates a session-backed Rod page for input integration tests and
// navigates it to srvURL. The manager is cleaned up at test end.
func newPage(t *testing.T, srvURL string) *session.Session {
	t.Helper()
	cfg := inputTestConfig(t)
	requireChromium(t, cfg)
	m := session.New(cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	t.Cleanup(func() {
		for _, s := range m.List() {
			m.Close(s.ID)
		}
		m.Shutdown()
	})
	s, err := m.Create()
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	s.Navigate(srvURL)
	// Drain the navigation events so they don't confuse later assertions; we
	// only care that the page landed.
	for {
		select {
		case <-s.Outbound():
		default:
			goto landed
		}
	}
landed:
	if s.Page == nil {
		t.Fatalf("session page is nil after create")
	}
	return s
}

// TestClickLands verifies 1:1 coordinate mapping: a button at a known position
// sets document.title when we dispatch Down+Up at its center.
func TestClickLands(t *testing.T) {
	const page = `<!doctype html><html><head><meta charset="utf-8"></head><body>
<button id="b" style="position:absolute;left:100px;top:100px;width:80px;height:40px"
  onclick="document.title='CLICKED'">go</button>
</body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	}))
	defer srv.Close()

	s := newPage(t, srv.URL)
	// Wait for the button to be present and clickable.
	if err := s.Page.WaitElementsMoreThan("button", 0); err != nil {
		t.Fatalf("wait button: %v", err)
	}
	// Center of the 80x40 button at (100,100) is (140, 120).
	if err := input.Down(s.Page, 140, 120, "left", 1); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if err := input.Up(s.Page, 140, 120, "left", 1); err != nil {
		t.Fatalf("Up: %v", err)
	}
	title := s.Page.MustEval("()=>document.title").String()
	if title != "CLICKED" {
		t.Errorf("click did not land: document.title=%q want %q", title, "CLICKED")
	}
}

// TestTyping verifies keyboard dispatch: clicking an input to focus it, then
// typing 'hello' via key events and a Backspace, leaves 'hell'. InsertText
// then writes a Cyrillic string and confirms non-US entry works.
func TestTyping(t *testing.T) {
	const page = `<!doctype html><html><head><meta charset="utf-8"></head><body>
<input id="i" style="position:absolute;left:50px;top:50px;width:200px;height:30px">
</body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	}))
	defer srv.Close()

	s := newPage(t, srv.URL)
	if err := s.Page.WaitElementsMoreThan("input", 0); err != nil {
		t.Fatalf("wait input: %v", err)
	}
	// Focus the input by clicking its center (50,50 + 100,15 = 150,65).
	if err := input.Down(s.Page, 150, 65, "left", 1); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if err := input.Up(s.Page, 150, 65, "left", 1); err != nil {
		t.Fatalf("Up: %v", err)
	}
	// Type 'hello' as key_down events for printable chars.
	for _, ch := range "hello" {
		key := string(ch)
		code := "Key" + strings.ToUpper(key)
		if err := input.KeyDown(s.Page, key, code, false, false, false, false); err != nil {
			t.Fatalf("KeyDown %q: %v", key, err)
		}
		if err := input.KeyUp(s.Page, key, code, false, false, false, false); err != nil {
			t.Fatalf("KeyUp %q: %v", key, err)
		}
	}
	// Backspace removes the trailing 'o'.
	if err := input.KeyDown(s.Page, "Backspace", "Backspace", false, false, false, false); err != nil {
		t.Fatalf("KeyDown Backspace: %v", err)
	}
	if err := input.KeyUp(s.Page, "Backspace", "Backspace", false, false, false, false); err != nil {
		t.Fatalf("KeyUp Backspace: %v", err)
	}
	val := s.Page.MustEval("()=>document.getElementById('i').value").String()
	if val != "hell" {
		t.Errorf("after typing 'hello'+Backspace: value=%q want %q", val, "hell")
	}

	// Non-US text via insert_text: clear and insert Cyrillic.
	s.Page.MustEval("()=>{document.getElementById('i').value='';}")
	if err := input.InsertText(s.Page, "Привіт"); err != nil {
		t.Fatalf("InsertText: %v", err)
	}
	val = s.Page.MustEval("()=>document.getElementById('i').value").String()
	if !strings.Contains(val, "Привіт") {
		t.Errorf("InsertText Cyrillic: value=%q want it to contain %q", val, "Привіт")
	}
}

// TestResize verifies Resize updates the remote viewport and that a click at a
// coordinate only valid in the new size lands.
func TestResize(t *testing.T) {
	// A button placed at (900, 700) — only clickable after we resize to
	// 1024x900. Initially the viewport is smaller, so the button is off-screen.
	const page = `<!doctype html><html><head><meta charset="utf-8"></head><body>
<button id="b" style="position:absolute;left:900px;top:700px;width:80px;height:40px"
  onclick="document.title='RESIZED_CLICK'">far</button>
</body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, page)
	}))
	defer srv.Close()

	s := newPage(t, srv.URL)
	if err := s.Page.WaitElementsMoreThan("button", 0); err != nil {
		t.Fatalf("wait button: %v", err)
	}
	// Resize to 1024x900.
	if err := input.Resize(s.Page, 1024, 900, 1); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	// innerWidth/innerHeight must reflect the new viewport.
	dims := s.Page.MustEval("()=>[innerWidth,innerHeight]")
	w := dims.Get("0").Int()
	h := dims.Get("1").Int()
	if w != 1024 || h != 900 {
		t.Errorf("after Resize(1024,900): innerWidth/Height=%d/%d want 1024/900", w, h)
	}
	// Now the button center (940, 720) is within the viewport; a click lands.
	if err := input.Down(s.Page, 940, 720, "left", 1); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if err := input.Up(s.Page, 940, 720, "left", 1); err != nil {
		t.Fatalf("Up: %v", err)
	}
	title := s.Page.MustEval("()=>document.title").String()
	if title != "RESIZED_CLICK" {
		t.Errorf("post-resize click did not land: title=%q want %q", title, "RESIZED_CLICK")
	}
}
