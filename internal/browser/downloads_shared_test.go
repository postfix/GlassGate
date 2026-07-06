package browser

import (
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/download"
)

// The shared-isolation download pump subscribes ONE connection-wide Browser
// download event stream (all incognito contexts share a single CDP connection)
// and the downloadRouter demultiplexes it to per-session download.Managers by
// frame ownership. The sharpest security risk of a shared process is a
// cross-session leak: session A must NEVER receive session B's download events.
// These tests drive the router methods directly and observe WHICH Manager saw
// each event by injecting a capturing Send on each (download.Manager.emit calls
// Send for every client-facing event). No Chromium is required.

// sendCapture records the `type` of every metadata event a download.Manager
// emits through its Send hook. Guarded by a mutex for -race cleanliness even
// though the router drives events synchronously from the test goroutine.
type sendCapture struct {
	mu     sync.Mutex
	events []string
}

func (c *sendCapture) sendFunc() download.SendFunc {
	return func(v any) {
		c.mu.Lock()
		defer c.mu.Unlock()
		typ := ""
		if m, ok := v.(map[string]any); ok {
			if s, ok := m["type"].(string); ok {
				typ = s
			}
		}
		c.events = append(c.events, typ)
	}
}

func (c *sendCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.events)
}

func (c *sendCapture) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = nil
}

// newCapturingManager builds a real per-session download.Manager (quarantine
// mode default, its own temp download dir, discard logger) whose Send is wired
// to a sendCapture — so a routed event is observable, and an unrouted one is
// provably absent.
func newCapturingManager(t *testing.T) (*download.Manager, *sendCapture) {
	t.Helper()
	cfg := config.Defaults() // Downloads.Mode == "quarantine" -> WillBegin emits download_captured
	mgr := download.New(cfg, t.TempDir(), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	cap := &sendCapture{}
	mgr.Send = cap.sendFunc()
	return mgr, cap
}

// TestDownloadRouterRoutesByFrameNoCrossSessionLeak is the core security
// invariant: a WillBegin for frame fA reaches ONLY the Manager registered for
// fA, never the Manager registered for fB — and vice-versa. A cross-session
// download-event leak would surface as the wrong Manager's capture being
// non-empty.
func TestDownloadRouterRoutesByFrameNoCrossSessionLeak(t *testing.T) {
	r := newDownloadRouter()
	mgrA, capA := newCapturingManager(t)
	mgrB, capB := newCapturingManager(t)
	fA := proto.PageFrameID("fA")
	fB := proto.PageFrameID("fB")
	r.register(fA, mgrA)
	r.register(fB, mgrB)

	// Session A's download (frame fA) must reach ONLY mgrA.
	r.onWillBegin(&proto.BrowserDownloadWillBegin{
		FrameID: fA, GUID: "g1", SuggestedFilename: "a.bin", URL: "https://a.example/a.bin",
	})
	if capA.count() != 1 {
		t.Fatalf("mgrA saw %d events for its own frame fA, want 1", capA.count())
	}
	if capB.count() != 0 {
		t.Fatalf("SECURITY: mgrB saw %d events for session A's download — cross-session leak, want 0", capB.count())
	}

	// Session B's download (frame fB) must reach ONLY mgrB. mgrA's count must
	// stay at its own single event — isolation holds in both directions.
	r.onWillBegin(&proto.BrowserDownloadWillBegin{
		FrameID: fB, GUID: "g2", SuggestedFilename: "b.bin", URL: "https://b.example/b.bin",
	})
	if capB.count() != 1 {
		t.Fatalf("mgrB saw %d events for its own frame fB, want 1", capB.count())
	}
	if capA.count() != 1 {
		t.Fatalf("SECURITY: mgrA saw %d events after session B's download — cross-session leak, want 1 (its own only)", capA.count())
	}
}

// TestDownloadRouterProgressRoutesByGUID proves Progress events — which carry
// only a GUID, no frame id — route to the Manager that saw that GUID's WillBegin
// (the byGUID mapping), never to another session; and a Progress for a GUID no
// session ever began is dropped.
func TestDownloadRouterProgressRoutesByGUID(t *testing.T) {
	r := newDownloadRouter()
	mgrA, capA := newCapturingManager(t)
	mgrB, capB := newCapturingManager(t)
	r.register(proto.PageFrameID("fA"), mgrA)
	r.register(proto.PageFrameID("fB"), mgrB)

	// WillBegin on fA establishes byGUID["g1"] = mgrA.
	r.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: proto.PageFrameID("fA"), GUID: "g1", SuggestedFilename: "a.bin"})
	capA.reset()
	capB.reset()

	// Progress for g1 must route to mgrA (via byGUID), not mgrB.
	r.onProgress(&proto.BrowserDownloadProgress{GUID: "g1", State: proto.BrowserDownloadProgressStateCanceled})
	if capA.count() != 1 {
		t.Fatalf("mgrA saw %d progress events for its own GUID g1, want 1", capA.count())
	}
	if capB.count() != 0 {
		t.Fatalf("SECURITY: mgrB saw %d progress events for session A's GUID g1 — cross-session leak, want 0", capB.count())
	}

	// Progress for a GUID no session ever began routes to nobody (dropped).
	capA.reset()
	r.onProgress(&proto.BrowserDownloadProgress{GUID: "ghost", State: proto.BrowserDownloadProgressStateCanceled})
	if capA.count() != 0 || capB.count() != 0 {
		t.Fatalf("progress for an unknown GUID was routed: mgrA=%d mgrB=%d, want 0/0", capA.count(), capB.count())
	}
}

// TestDownloadRouterUnmappedFrameDropped proves the fail-safe: a WillBegin for a
// frame owned by no session (e.g. a sub-frame, or a stale target) is dropped —
// no panic, no misroute — and it does NOT create a byGUID mapping, so a later
// Progress for that GUID is likewise dropped. The file still quarantines via the
// context-scoped download behavior; only the client notification is skipped.
func TestDownloadRouterUnmappedFrameDropped(t *testing.T) {
	r := newDownloadRouter()
	mgrA, capA := newCapturingManager(t)
	r.register(proto.PageFrameID("fA"), mgrA)

	r.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: proto.PageFrameID("fZ"), GUID: "gz", SuggestedFilename: "z.bin"})
	if capA.count() != 0 {
		t.Fatalf("mgrA saw %d events for an unmapped frame, want 0", capA.count())
	}

	// No byGUID entry was created for the unmapped download, so its Progress
	// reaches nobody either.
	r.onProgress(&proto.BrowserDownloadProgress{GUID: "gz", State: proto.BrowserDownloadProgressStateCompleted})
	if capA.count() != 0 {
		t.Fatalf("mgrA saw %d progress events for an unmapped-frame GUID, want 0", capA.count())
	}
}

// TestDownloadRouterUnregisterStopsEvents proves a closing session's Manager
// receives no further events: after unregister, a fresh download on the (now
// unmapped) frame and a terminal Progress for the session's still-in-flight GUID
// both route to nobody. unregister must drop BOTH the frame mapping and any of
// the Manager's still-active byGUID entries.
func TestDownloadRouterUnregisterStopsEvents(t *testing.T) {
	r := newDownloadRouter()
	mgrA, capA := newCapturingManager(t)
	fA := proto.PageFrameID("fA")
	r.register(fA, mgrA)

	// Session A begins a download that is still in flight (byGUID["g1"]=mgrA).
	r.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: fA, GUID: "g1", SuggestedFilename: "a.bin"})
	capA.reset()

	// Session A closes.
	r.unregister(fA, mgrA)

	// A new download on the now-unmapped frame reaches nobody.
	r.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: fA, GUID: "g2", SuggestedFilename: "a2.bin"})
	// A terminal Progress for the in-flight g1 (whose transfer outlived the
	// context dispose) also reaches nobody — Canceled emits download_blocked if
	// it were (wrongly) still routed, so this assertion is observable.
	r.onProgress(&proto.BrowserDownloadProgress{GUID: "g1", State: proto.BrowserDownloadProgressStateCanceled})

	if capA.count() != 0 {
		t.Fatalf("a closed session's Manager saw %d events after unregister, want 0", capA.count())
	}
}

// TestDownloadRouterTerminalProgressPurgesGUID proves a terminal Progress
// (Completed or Canceled) purges the byGUID entry, so a later Progress with the
// same GUID is dropped — no duplicate or late routing to a Manager for a
// download that already finished.
func TestDownloadRouterTerminalProgressPurgesGUID(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state proto.BrowserDownloadProgressState
	}{
		{"completed", proto.BrowserDownloadProgressStateCompleted},
		{"canceled", proto.BrowserDownloadProgressStateCanceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDownloadRouter()
			mgrA, capA := newCapturingManager(t)
			fA := proto.PageFrameID("fA")
			r.register(fA, mgrA)

			r.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: fA, GUID: "g1", SuggestedFilename: "a.bin"})
			capA.reset()

			// First terminal Progress routes to mgrA and purges byGUID["g1"].
			r.onProgress(&proto.BrowserDownloadProgress{GUID: "g1", State: tc.state})
			if capA.count() != 1 {
				t.Fatalf("mgrA saw %d events for the first terminal progress, want 1", capA.count())
			}

			// A duplicate/late Progress for the same GUID is dropped — the byGUID
			// entry was purged, so it does not route again.
			r.onProgress(&proto.BrowserDownloadProgress{GUID: "g1", State: tc.state})
			if capA.count() != 1 {
				t.Fatalf("mgrA saw %d events after a duplicate terminal progress, want 1 (byGUID not purged)", capA.count())
			}
		})
	}
}

// TestDownloadRouterOrphanSizeCapEnforced proves the MED-1 fix: a download whose
// frame is owned by NO session (a sub-frame / iframe, unmapped) is still
// size-capped in shared mode — the MaxFileSizeMB disk-fill control holds at
// parity with process mode even though no session Manager owns the download and
// no client notification is sent. Under-cap orphans and an unlimited (maxBytes==0)
// config are left alone; an OWNED download never takes the orphan-cancel path.
func TestDownloadRouterOrphanSizeCapEnforced(t *testing.T) {
	const maxBytes = int64(10)

	var mu sync.Mutex
	var canceled []string
	cancel := func(guid string) {
		mu.Lock()
		defer mu.Unlock()
		canceled = append(canceled, guid)
	}
	canceledGUIDs := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), canceled...)
	}

	r := newDownloadRouter()
	r.configure(maxBytes, cancel)

	// An oversize orphan (unmapped-frame) download must be canceled.
	r.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: "orphan-frame", GUID: "g-big"})
	r.onProgress(&proto.BrowserDownloadProgress{GUID: "g-big", State: proto.BrowserDownloadProgressStateInProgress, TotalBytes: float64(maxBytes + 1)})
	if got := canceledGUIDs(); len(got) != 1 || got[0] != "g-big" {
		t.Fatalf("oversize orphan download not canceled: canceled=%v", got)
	}

	// A later Progress for the same GUID must not re-cancel (orphan purged).
	r.onProgress(&proto.BrowserDownloadProgress{GUID: "g-big", State: proto.BrowserDownloadProgressStateCanceled, TotalBytes: float64(maxBytes + 1)})
	if got := canceledGUIDs(); len(got) != 1 {
		t.Errorf("orphan re-canceled after purge: canceled=%v", got)
	}

	// An under-cap orphan download must NOT be canceled.
	r.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: "orphan-frame", GUID: "g-small"})
	r.onProgress(&proto.BrowserDownloadProgress{GUID: "g-small", State: proto.BrowserDownloadProgressStateInProgress, TotalBytes: float64(maxBytes - 1)})
	if got := canceledGUIDs(); len(got) != 1 {
		t.Errorf("under-cap orphan wrongly canceled: canceled=%v", got)
	}

	// A MAPPED (owned) oversize download routes to its Manager, never the orphan
	// cancel path (the Manager enforces the cap via its own client).
	mgr, _ := newCapturingManager(t)
	r.register("main-frame", mgr)
	r.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: "main-frame", GUID: "g-owned"})
	r.onProgress(&proto.BrowserDownloadProgress{GUID: "g-owned", State: proto.BrowserDownloadProgressStateInProgress, TotalBytes: float64(maxBytes + 100)})
	if got := canceledGUIDs(); len(got) != 1 {
		t.Errorf("owned download took the orphan cancel path: canceled=%v", got)
	}

	// With no cap configured (maxBytes==0 = unlimited), an oversize orphan is left alone.
	r2 := newDownloadRouter()
	r2.configure(0, cancel)
	r2.onWillBegin(&proto.BrowserDownloadWillBegin{FrameID: "orphan-frame", GUID: "g-nocap"})
	r2.onProgress(&proto.BrowserDownloadProgress{GUID: "g-nocap", State: proto.BrowserDownloadProgressStateInProgress, TotalBytes: 1 << 30})
	for _, g := range canceledGUIDs() {
		if g == "g-nocap" {
			t.Errorf("orphan canceled despite maxBytes==0 (no limit)")
		}
	}
}
