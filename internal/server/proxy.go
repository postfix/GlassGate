package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/postfix/GlassGate/internal/security"
)

// proxyMaxBytes is the per-asset size cap on the EXPERIMENTAL Phase-31 DOM
// asset proxy (ASSET-01/ASSET-02), matching the 1 MiB-class budget used
// elsewhere in the POC (the WS uplink SetReadLimit). Throwaway: enough that
// real page images/fonts render for the gate's fidelity screenshot without
// letting a crafted URL stream an unbounded body into the server.
const proxyMaxBytes = 1 << 20 // 1 MiB

// proxyFetchTimeout bounds one subresource fetch so a slow/hostile origin
// never wedges a proxy request goroutine.
const proxyFetchTimeout = 10 * time.Second

// handleProxyAsset is the bare-Go asset-proxy fallback for the DOM transport
// (ARCHITECTURE §4.3 option B). The reconstructed DOM's subresource URLs were
// rewritten server-side to /proxy/{session_id}?u=<abs-url> (internal/dom), so
// the sandboxed-iframe client fetches images/fonts THROUGH GlassGate and never
// contacts the target origin directly.
//
// THROWAWAY POC posture (measurement-sufficient, NOT hardened — Phase 32 owns
// hardening): because this is a NEW server-side egress path that BYPASSES the
// browser hijack guard (unlike the browser-mediated option A), it INDEPENDENTLY
// re-applies the SSRF boundary — the scheme allow-list + security.HostIsBlocked
// (private/loopback/metadata IP block, DNS-resolution check) + a size cap. It
// does NOT ride session cookies (so cookie-gated subresources will not load —
// an enumerated fidelity gap, not a bug), and its wider abuse surface
// (cache-poisoning, header leakage, response splitting) is enumerated as
// accepted-and-deferred in 31-SUMMARY.md.
func (s *Server) handleProxyAsset(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	if _, ok := s.mgr.Get(sid); !ok {
		http.NotFound(w, r)
		return
	}
	raw := r.URL.Query().Get("u")
	if raw == "" {
		http.Error(w, "missing u", http.StatusBadRequest)
		return
	}
	target, err := url.Parse(raw)
	if err != nil || !target.IsAbs() {
		http.Error(w, "bad url", http.StatusBadRequest)
		return
	}
	// Scheme allow-list (mirror the hijack guard's policy the browser-mediated
	// path would inherit).
	allowed := s.cfg.Security.AllowedSchemes
	if len(allowed) == 0 {
		allowed = []string{"http", "https"}
	}
	if !slices.Contains(allowed, target.Scheme) {
		http.Error(w, "scheme not allowed", http.StatusForbidden)
		return
	}
	// SSRF boundary: block private/loopback/metadata targets independently of the
	// browser guard (this path never enters the browser). AllowPrivateTargets
	// opens loopback for the localhost fixture corpus, exactly like the pixel
	// path's navigation pre-check.
	if !s.cfg.Security.AllowPrivateTargets {
		if blocked, reason := security.HostIsBlocked(target.Hostname()); blocked {
			s.log.Debug("dom proxy blocked target", slog.String("session_id", sid), slog.String("reason", reason))
			http.Error(w, "target blocked", http.StatusForbidden)
			return
		}
	}

	ctx := r.Context()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadGateway)
		return
	}
	req.Header.Set("User-Agent", "GlassGate-DOM-proxy/0.1 (Phase-31 spike)")
	client := &http.Client{Timeout: proxyFetchTimeout}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "fetch failed", http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	// Let the reconstructed page cache subresources briefly (throwaway; keeps the
	// storm/scroll harness from re-fetching the same asset every re-snapshot).
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(w, io.LimitReader(resp.Body, proxyMaxBytes)); err != nil {
		s.log.Debug("dom proxy copy truncated/failed", slog.String("session_id", sid), slog.String("err", err.Error()))
	}
}
