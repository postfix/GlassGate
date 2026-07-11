---
author: security-engineer
responsible: security-engineer
emitted_at: 2026-07-11T01:30:00.000Z
phase: 38
plan: null
artifact_kind: security-review
name: GlassGate v6.1 DOM-Transport Speed/Clipboard/Robustness — Milestone Security Review
milestone: v6.1
status: complete
security_relevant: true
gates_milestone_close: true
scope: v6.1 additive DOM surface (phases 35-38), branch anvil/phase-31-dom-transport-feasibility-gate (UNCOMMITTED)
verdict: tech_debt
parent_artifacts:
  - .planning/phases/35-asset-proxy-speed/35-SUMMARY.md
  - .planning/phases/36-dom-loading-ux-first-paint/36-SUMMARY.md
  - .planning/phases/37-clipboard-in-dom-mode/37-SUMMARY.md
  - .planning/phases/38-stream-robustness-additive-reverify/38-SUMMARY.md
---

# v6.1 Security Review — DOM-Transport Speed, Loading, Clipboard & Robustness (phases 35-38)

> **NO CRITICAL / HIGH FINDING.** The v6.1 additive DOM surface preserves the day-one isolation posture
> (INV-11 pixel-byte-identity + INPUT-02 / ASSET-02 / UI-02, and INV-07 clipboard-buffer isolation), the
> ASSET-03 per-hop redirect SSRF gap is genuinely CLOSED, and the ASSET-04 cache is structurally cross-user
> leak-safe. Two **MEDIUM** items are NEW client-driven / target-page-driven DoS levers that v6.1 introduced
> with **no server-side or client-side hard bound** — bounded to the attacker's OWN session, POC
> trusted-client model, on a tier that does **NOT merge to `main` this milestone**. Both are **tech_debt**
> whose home is the deferred DOM-tier merge-gate (D6.0-1 / D6.0-2, SPEC §22 rate-limit family); each is a
> **must-fix-before-merge** item there. **Verdict: `tech_debt`** — the v6.1 branch-experimental close is not
> blocked; the two MEDIUM items + the residuals are carried, tracked, and routed to the architect.

**Method.** Independent, read-only audit of the v6.1 diff (phases 35-38, all uncommitted together) against
code REALITY at HEAD — every file in scope read; SUMMARY/VERIFICATION prose used only to locate seams and
confirm the already-green qa suite, never trusted as the verdict. I threat-modeled the 7 surface items in the
review contract, ran a source→sink→sanitizer pass, ran `smtc` (0.1.0) taint/reachability where it raised the
tier, and re-confirmed the ADDITIVE-ONLY + preserve-posture subset. I **do not fix**; every finding routes UP
to the architect by severity. **The deferred merge-gate reviews — the full INV-10 reconstruction-attack-surface
review (D6.0-2) and the full v1–v5 INV-09 re-verify (D6.0-1) — are OUT OF SCOPE** and are NOT re-litigated
here; findings that belong to them are named and routed, not closed.

Files audited: `internal/server/{proxy,proxy_client,asset_cache,proxy_cookies,websocket}.go`,
`internal/dom/dom.go`, `web/{dom-client,client}.js`, `internal/session/clipboard.go`,
`internal/security/{privateip,urlcheck}.go`, `internal/config/config.go`. Supporting: the 4 phase SUMMARYs +
VERIFICATIONs, `.planning/REQUIREMENTS.md`, `31-SUMMARY.md` (INV-10 enumeration), `30-/26-SECURITY-REVIEW.md`
(carried residuals S30-1 / SPEC §22).

---

## 1. Threat model — the 7 v6.1 surface items

Grading key: critical / high / medium / low / info. Evidence tier: **HIGH** = SMTC- or test-grounded;
**MEDIUM** = grep/read-only (incl. a directly-observed *absence* of a bound). Trust boundaries: **TB-page**
(the hostile target page → the server serializer / the proxy egress), **TB-ws** (an untrusted WS client →
`readLoop`, the true trust boundary — the served client JS is defense, not a boundary).

| # | Surface | Trust boundary / asset | Mitigation present (file:line) | Holds? | Tier |
|---|---------|------------------------|-------------------------------|--------|------|
| 1 | **ASSET-03 per-hop redirect SSRF** | TB-ws/page → Go egress / private+metadata hosts (SSRF) | `proxyCheckRedirect` re-applies scheme allow-list (`proxy_client.go:57-62`) + `security.HostIsBlocked` (`:64-68`, honoring `AllowPrivateTargets`) + depth cap 5 (`:54-56`) on **every** hop; wired into the shared client's `CheckRedirect` (`:86-88`); initial target checked identically (`proxy.go:125-143`). | **YES** — gap CLOSED | HIGH |
| 2 | **ASSET-04 cross-user cache leak** | TB-page → global LRU / one user's authed bytes to another | Key = URL + `sha256(exact Cookie header)` (`asset_cache.go:34-37`), raw cookie never stored (entry has no cookie field, `:42-48`); bypass floor Set-Cookie/Vary/private/no-store/redirected (`:210-242`); store only fresh-or-revalidatable; `get` returns a per-call copy under mutex (`:87-97`). | **YES** (leak-safe) — 1 accepted residual → SEC-v6.1-3 | HIGH |
| 3 | **ASSET-03 sniff-and-restrict** | TB-page → sandboxed iframe / active-content pull-back | Present CT → `mediaTypeAllowed` (`proxy.go:53-63`) 415s html/js/xhtml before any body copy (`:256-273`); empty CT → `http.DetectContentType` + `sniffAllowed` (`:72-77`, octet-stream fallback REJECTED), else 415 (`:274-289`). | **YES** — html/js blocked; `text/css`+`image/svg+xml` relayable = INV-10 surface → SEC-v6.1-4 | HIGH |
| 4 | **LOAD-01 client decompression bomb** | TB-page → client heap (A3) / server mem (A2) | `inflateRaw` (`dom-client.js:382-386`) `new DecompressionStream('deflate-raw')` → **NO decompressed-size bound**; server snapshot marshal (`dom.go:173-206`) + `buildSnapshotFrame` (`:364-385`) have **NO payload size cap**; frame mailbox is cap-1 (count, not bytes). | **GAP** — v6.1 added a compression-amplification factor over a pre-existing unbounded-snapshot condition → SEC-v6.1-1 | MEDIUM |
| 5 | **REL-05 `dom_resnapshot` control msg** | TB-ws → server+browser CPU (A2) | Client debounce ≥1500ms + cap 4/30s (`dom-client.js:62-66,343-357`) is the ONLY bound; the SERVER case (`websocket.go:621-639`) runs `dom.Resync` **inline with no throttle**; `Resync`=resetDedup+`page.Eval` full re-serialization (`dom.go:291-300`). smtc: `readLoop→Resync` reachable. | **GAP** — server trusts the untrusted client's self-bound → SEC-v6.1-2 | MEDIUM |
| 6 | **CLIP-05 copy-out / CLIP-06 paste-in** | copy: page→local clipboard; paste: TB-ws→process-global buffer (INV-07) | copy-out reads the **inert** mirror selection (`client.js:568-581`, plain-text `getSelection().toString()`, no target JS runs — UI-02), gated on `__ggTransport==="dom"`, no server buffer; paste-in gated **server-side** on `ClipboardEffective` = `enabled && isolation=="process"` (`websocket.go:562-566`, `config.go:264-266`), a no-op (no seed) under `shared` — reuses v5.0 `ClipboardPaste` UNCHANGED (`session/clipboard.go:20-58`). | **YES** — airtight; copy-out safer than pixel path (no scriptable writeText) | HIGH |
| 7 | **INV-11 / INV-07 posture** | ADDITIVE-ONLY / isolation preservation | pixel path byte-unchanged (`38-VERIFICATION` mutation-proof + `TestTileBrowserPixelCorrectVsWSBinary` both legs; `dom_resnapshot` = 58 ins/0 del); INPUT-02 capture-suppress incl. CLIP-05 read-only gestures; UI-02 no-`allow-scripts` inert rebuild; INV-07 shared-inert paste (v5.0 CLIP-04 buffer isolation, unchanged). | **YES** — preserved | HIGH |

---

## 2. Source→sink→sanitizer detail

**(1) ASSET-03 per-hop redirect SSRF — CLOSED.** The pre-refactor handler set no `CheckRedirect`, so
`client.Do` followed redirects unchecked → a `302 → http://169.254.169.254/` bypassed the initial-target SSRF
check (folded red-team F4, obligation `O-v6.1-ssrf-per-hop`). The shared client (`newProxyClient`,
`proxy_client.go:78-90`) now carries `proxyCheckRedirect`, which re-runs the SAME boundary the initial target
passes — scheme allow-list + `HostIsBlocked` (unmapped-IP + DNS-resolution classification incl.
169.254.169.254, `privateip.go:12-91`) — on every hop, honors `AllowPrivateTargets`, and caps depth at 5. The
shared keep-alive pool cannot subvert it: `CheckRedirect` runs **before** the next hop's request is issued, so
a redirect to a blocked host never dials. smtc `understand` confirms 3 callee chains from `proxyCheckRedirect`
(scheme check, `HostIsBlocked`, sentinels), 2 callers (the client closure + the unit test); tier Decision(lsp).
Test-grounded by `TestProxyCheckRedirectBlocksSSRF` (unit: metadata/loopback/private + ftp + over-depth +
`AllowPrivateTargets`) and e2e `TestProxyAssetRedirect{SchemeBlocked,DepthCapped,AllowedFollows}`. **Ruling:
gap CLOSED; ASSET-02 egress preserved and hardened.** Carried residual: the DNS-rebinding TOCTOU (SEC-v6.1-5).

**(2) ASSET-04 cross-user cache leak — STRUCTURALLY SAFE.** The key binds the exact Cookie header via SHA-256
(`asset_cache.go:34-37`); two users with different cookies hash to different keys, so A's authed bytes can
never key-collide onto B's request. The raw cookie is **never** persisted — only its hash appears in the key
string; `assetEntry` stores body+CT+validators+expiry only. The store decision (`assetCacheDecision`,
`:210-242`) BYPASSES anything that could leak or go stale: non-200, `Set-Cookie`, any `Vary`, any redirect,
`Cache-Control: private|no-store`; it stores only a fresh (max-age/s-maxage) or revalidatable (ETag/
Last-Modified) response. `get` returns a mutex-taken **copy** so freshness reads never race the 304
`refreshExpiry` write. Cross-site is inherently keyed by the absolute URL. Test-grounded by
`TestProxyAssetCacheKeyCookieHash`, the full `TestAssetCacheDecision` bypass table, and the real-Chromium
`TestProxyCookieBrowserNoCrossUserLeakAndAmortize` (A's `gated-A` bytes are cached yet B gets a MISS →
`gated-B`). The one residual is the intended cross-session share of **no-cookie public** assets (SEC-v6.1-3).

**(3) ASSET-03 sniff-and-restrict — active content cannot return.** A present `Content-Type` must pass
`mediaTypeAllowed` (image/font/video/audio prefixes + a small exact set) or 415s **before any body copy**;
`text/html`, `application/xhtml+xml`, `application/javascript`, `text/javascript` are not in the set → 415
(`TestProxyAssetRejectsActiveContent`). An empty CT is buffered (≤512 B), `http.DetectContentType`-sniffed, and
relayed only on a positively-identified passive type — the `application/octet-stream` "unknown" fallback is
rejected (`sniffAllowed`, `proxy.go:72-77`; `TestProxyAssetSniffAndRestrict`). **Executable/markup/document
content cannot be pulled back.** The allow-list DOES relay `text/css` (`proxy.go:36`) and `image/svg+xml` (the
`image/` prefix) — both script-inert as `<img>`/stylesheet subresources but the vehicle for CSS/SVG scriptless
exfiltration in the reconstructed page. That is the enumerated, deferred **INV-10** reconstruction-attack-
surface (31-SUMMARY §"Residual … INV-10"), **unchanged by v6.1** (the allow-list is inherited from
v6.0/phase 31-32); routed as info SEC-v6.1-4, not a v6.1 regression.

**(4) LOAD-01 decompression amplification — the first priority gap.** `inflateRaw` pipes the payload through
`DecompressionStream('deflate-raw')` and reads the whole result with `new Response(stream).arrayBuffer()`
(`dom-client.js:382-386`) — **no cap on the inflated size**; `applyDecodedSnapshot` then holds the inflated
buffer + a `TextDecoder` string + the `JSON.parse` object graph (~3× peak, `:426-450`). The compressed payload
is server-produced (the DOM producer deflates its own rrweb serialization), so this is **not** an arbitrary-
ratio zip bomb — BUT the *hostile target page* controls the DOM, and a highly-compressible crafted DOM (e.g.
10^6 near-identical nodes) serializes to a large FullSnapshot that deflate shrinks ~1000:1, so a **few-MB wire
payload inflates to hundreds of MB of client heap** (tab OOM) and transiently the same on the server (marshal
+ deflate, `dom.go:173-206`, no size cap; cap-1 mailbox bounds *count* not bytes). The pre-existing
(v6.0/uncompressed) condition already had an unbounded snapshot; **LOAD-01 materially lowered the attacker's
cost** by adding the compression-amplification factor and moving the compression work server-side — so it is
in-scope to flag per the "materially changed exposure" test. Bounded to the attacker's own session /
client-tab, POC trusted-client model → **MEDIUM, tech_debt** (SEC-v6.1-1). Absence directly observed in code;
tier MEDIUM. (REL-04's storm test bounds a *mutation* storm to ~10 MB; a single giant initial snapshot is a
distinct, uncapped path.)

**(5) REL-05 `dom_resnapshot` server-side rate-limit — the second priority gap.** The `readLoop` case is
literally `if dom.Resync(sess) { log }` (`websocket.go:621-639`) — **no server-side debounce, cap, or
throttle**. `Resync` (`dom.go:291-300`) resets the REL-01 dedup and `page.Eval`s the recorder bootstrap → a
full rrweb re-serialization of the whole DOM (browser CPU) + JSON marshal + deflate (server CPU) + a CDP
round-trip, per request. The ONLY bound is the *client's* debounce (≥1500ms) + cap (4/30s) in `dom-client.js`
— but the WS is the trust boundary (TB-ws): a client that ignores the served JS and drives the socket directly
can spam `{"type":"dom_resnapshot"}` and force unbounded back-to-back full re-snapshots. smtc confirms the
`readLoop → Resync` path is reachable. This is a **NEW** client-controllable server/browser-CPU lever that
v6.1 (Phase 38) added while relying entirely on client self-policing — the exact "server must not trust the
client" anti-pattern. Blast radius is the attacker's own session (per-session producer; `Resync` no-ops on
every other session), and the frame mailbox caps the *wire* to one in-flight; but the CPU/CDP/serialization
work is uncapped and, on a multi-tenant host, spikes shared CPU. It is the DOM analog of the carried SPEC §22
**PLI-flood rate-limit** debt → **MEDIUM, tech_debt** (SEC-v6.1-2).

**(6) CLIP-05 copy-out / CLIP-06 paste-in — both airtight.** Copy-out (`copyMirrorSelection`,
`client.js:568-581`) reads the programmatic selection of the **inert** mirror via `getSelectionText()` (plain
text; no `allow-scripts`, so the page cannot run JS to override the selection or call `writeText` itself),
normalizes (LF/C0-strip) + truncates (256 KiB), and writes the local clipboard — gated only on
`__ggTransport==="dom"` (correct: no server buffer touched, safe under either isolation). It is **native-copy-
equivalent and strictly safer than the pixel-path copy hook** (no scriptable in-page `writeText`), so it does
not even carry the S30-1 pastejacking residual in the copy-out direction. Paste-in reuses the v5.0
`ClipboardPaste` UNCHANGED and is gated **server-side** on `ClipboardEffective` (`websocket.go:562-566`): a
`clipboard_paste` arriving under `shared` isolation (or with clipboard disabled) is a logged no-op — **no seed
ever reaches the process-global buffer**, so INV-07 holds even against a malicious client (the client gate is
mere defense-in-depth; the server predicate is authoritative). Test-grounded:
`TestDOMClipboardCopyOutE2E` (both isolations, byte-exact incl. `café 中文 🚀`, empty=no-op),
`TestDOMClipboardPasteInProcessModeE2E` (isTrusted, exactly once), `TestDOMClipboardPasteInSharedModeInertE2E`
(count stays 0), `TestClipboardEffectiveRule`. **Ruling: no leak beyond native equivalence; the process-only
gate is airtight and server-enforced.**

**(7) INV-11 / INV-07 posture — preserved.** Phase-38's `dom_resnapshot` case is 58 insertions / 0 deletions;
no pixel/`FrameEnvelope`/`writePump`/`internal/session` mailbox change; `Resync` no-ops on every pixel/nil-page
session. LOAD-01 compresses payload-only inside the DOM producer (never the shared envelope/pump — the
`D-v6.1-compress-payload-only` lock). The qa gate proved non-vacuity by mutation (neutralize
`bootstrap.go:37` top-frame-only guard → 1→396 snapshots, restore byte-exact → PASS) and ran the real-Chromium
pixel smoke green on BOTH legs. INPUT-02 capture-phase suppression is intact and the CLIP-05 overlay listeners
are read-only (no `preventDefault`/`stopPropagation`). UI-02: the mirror is `allow-same-origin` with NO
`allow-scripts`; the LOAD-01 decode + loading overlay + clipboard glue live in the TRUSTED top document, never
as target JS. INV-07: shared-mode paste is inert (v5.0 CLIP-04 buffer isolation, unchanged). **Ruling: the
ADDITIVE-ONLY + preserve-posture SUBSET holds.** (INV-09 full v1–v5 re-verify + INV-10 full recon-surface
review remain the deferred merge-gate, D6.0-1/D6.0-2 — correctly out of scope.)

---

## 3. Findings (severity + disposition — route to architect)

| ID | Sev | Disposition | Surface | Where | Owner (home) |
|----|-----|-------------|---------|-------|--------------|
| **SEC-v6.1-1** | medium | tech_debt (must-fix-before-merge) | LOAD-01 decompression amplification | `web/dom-client.js:382-386`; `internal/dom/dom.go:173-206` | DOM-tier merge-gate (D6.0-1/D6.0-2); relate REL-04/HYBRID pixel-fallback |
| **SEC-v6.1-2** | medium | tech_debt (must-fix-before-merge) | REL-05 `dom_resnapshot` no server-side rate-limit | `internal/server/websocket.go:621-639`; `internal/dom/dom.go:291-300` | DOM-tier merge-gate; SPEC §22 PLI-flood rate-limit family |
| **SEC-v6.1-3** | low | accepted residual | ASSET-04 global cache shares public no-cookie assets cross-session | `internal/server/asset_cache.go:34-37,210-242` | native-equivalent to any shared proxy/CDN; documented |
| **SEC-v6.1-4** | info | deferred (INV-10) | `text/css` + `image/svg+xml` relayable → CSS/SVG scriptless-exfil carried inert | `internal/server/proxy.go:35-45` | INV-10 recon-attack-surface review (D6.0-2); unchanged by v6.1 |
| **SEC-v6.1-5** | info | carried (SPEC §22) | `/proxy` egress DNS-rebinding TOCTOU (HostIsBlocked resolve vs Go dial), incl. redirect hops | `internal/security/privateip.go:65-70` | SPEC §22 (resolve-and-dial / netns); not materially changed by v6.1 |

**Disposition note for the architect.** SEC-v6.1-1 and SEC-v6.1-2 are `tech_debt` **for this milestone only
because v6.1 is explicitly branch-experimental and does NOT merge to `main`** (`D-v6.1-ux-branch-experimental`).
Both are new client/page-driven DoS levers bounded to the attacker's own session under the POC trusted-client
model, so neither blocks the v6.1 close. **If a merge to `main` is ever put on the table, both become
`gaps_found` (must-fix)** — a client-side decompressed-size cap + a server-side snapshot-payload cap (degrade
over-cap DOMs to the pixel-fallback class), and a server-side per-session `dom_resnapshot` rate-limit
(mirroring the client debounce, since the client is untrusted). Recording them as merge-gate tech_debt is the
honest disposition and is consistent with the 26-review `pass_with_debt` precedent.

**No new regression of the carried residuals.** SPEC §22 (WS Origin `InsecureSkipVerify`, `SetReadLimit`
uplink-only, ICE disclosure) is unchanged; the new `dom_resnapshot`/clipboard control messages inherit — but do
not widen — the pre-existing WS-Origin posture (self-session-scoped, need a valid session id). The S30-1 copy-out
pastejacking residual is not amplified (DOM copy-out is plain-text, inert-source, and non-scriptable — safer
than the pixel path).

---

## 4. INV-11 / INV-07 posture verdict

**PRESERVED (PASS).** The v6.1 additive DOM surface is pixel-byte-identical (INV-11): no pixel-path package
touched, the shared `FrameEnvelope`/`writePump` and `internal/session` mailbox semantics unchanged, the
real-Chromium `TestTileBrowserPixelCorrectVsWSBinary` green on both build legs, the iframe-flood lock proven
non-vacuous by mutation. INPUT-02 (capture-phase native-nav suppression incl. the read-only CLIP-05 gestures),
UI-02 (sandboxed no-`allow-scripts` inert rebuild; decode/clipboard glue in the trusted top document only), and
INV-07 (shared-isolation paste inert; process-only per-buffer isolation, v5.0 CLIP-04 unchanged) all hold. This
is the ADDITIVE-ONLY + preserve-existing-posture SUBSET; the full INV-09 re-verify and full INV-10 recon-surface
review remain the deferred merge-gate (D6.0-1/D6.0-2), out of scope and NOT silently claimed done.

---

## 5. Verdict

**`tech_debt`.** No CRITICAL/HIGH finding. The ASSET-03 per-hop redirect SSRF gap is closed, the ASSET-04
cache is cross-user leak-safe, sniff-and-restrict blocks active-content pull-back, the DOM clipboard gates are
airtight (paste server-enforced process-only; copy-out inert/native-equivalent), and INV-11/INV-07 hold. Two
MEDIUM new-surface DoS levers (LOAD-01 decompression amplification; REL-05 unbounded `dom_resnapshot`) are
carried as merge-gate tech_debt with named homes and remediations; three low/info residuals are documented and
routed. The v6.1 branch-experimental close is **not blocked**; the tracked items are the architect's to carry
into the DOM-tier merge-gate.

---

## Records

```yaml
gate_result:
  record_author: security-engineer
  accountable_owner: architect
  id: G-v6.1-security
  kind: security_review
  gates_subject: v6.1-dom-transport-speed-clipboard-robustness (phases 35-38)
  evaluator: security-engineer
  verdict: tech_debt
  status: proposed
  remediation_owner: architect
  method:
    - "Independent read-only audit at HEAD (no source/test edits): threat-modeled the 7 contract surface items across TB-page (hostile target page -> serializer/proxy) and TB-ws (untrusted WS client -> readLoop), ran source->sink->sanitizer, corroborated with smtc 0.1.0 + the already-green qa suite"
    - "ASSET-03 SSRF: proxyCheckRedirect re-applies scheme allow-list + security.HostIsBlocked + depth cap 5 on EVERY hop (proxy_client.go:53-70), wired into the shared client CheckRedirect (:86-88), honors AllowPrivateTargets; gap CLOSED (O-v6.1-ssrf-per-hop). Test-grounded (TestProxyCheckRedirectBlocksSSRF + e2e Redirect{SchemeBlocked,DepthCapped,AllowedFollows}); smtc understand confirms HostIsBlocked callee"
    - "ASSET-04 cache: key=URL+sha256(exact Cookie), raw cookie never stored (asset_cache.go:34-37); bypass floor Set-Cookie/Vary/private/no-store/redirected + fresh-or-revalidatable store (:210-242); get returns a mutex copy. Structurally cross-user leak-safe (TestProxyAssetCacheKeyCookieHash + TestAssetCacheDecision + real-Chromium TestProxyCookieBrowserNoCrossUserLeakAndAmortize)"
    - "ASSET-03 sniff: present CT 415s html/js/xhtml before body copy (proxy.go:256-273); empty CT DetectContentType+sniffAllowed rejects octet-stream fallback (:72-77,:274-289) -> active/markup cannot return (TestProxyAssetSniffAndRestrict). text/css + image/svg+xml relayable = deferred INV-10 surface, unchanged by v6.1"
    - "LOAD-01: inflateRaw has NO decompressed-size bound (dom-client.js:382-386) and the server snapshot payload has NO size cap (dom.go:173-206) -> a hostile highly-compressible target DOM amplifies a few-MB wire payload into a large client heap (v6.1 compression newly lowered the attacker cost over the pre-existing unbounded-snapshot condition). MEDIUM tech_debt (SEC-v6.1-1)"
    - "REL-05: the dom_resnapshot readLoop case runs dom.Resync inline with NO server-side throttle (websocket.go:621-639); the only bound is the untrusted client's debounce/cap. A client driving the WS directly forces unbounded full re-snapshots (server+browser CPU); smtc confirms readLoop->Resync reachable. DOM analog of the carried SPEC §22 PLI-flood rate-limit. MEDIUM tech_debt (SEC-v6.1-2)"
    - "CLIP-05/06: copy-out reads the inert mirror selection (plain-text, no target JS, gated on __ggTransport==dom, no server buffer) - native-equivalent and safer than the pixel copy hook; paste-in gated SERVER-SIDE on ClipboardEffective (websocket.go:562-566, config.go:264-266), inert no-op under shared -> no seed to the process-global buffer (INV-07). Reuses v5.0 ClipboardPaste unchanged. Airtight (TestDOMClipboard* + TestClipboardEffectiveRule)"
    - "INV-11/INV-07 PRESERVED: dom_resnapshot 58 ins/0 del, no pixel/FrameEnvelope/writePump/session change, pixel smoke green both legs + iframe-flood non-vacuity mutation proof; INPUT-02 capture-suppress + read-only CLIP-05 gestures; UI-02 no-allow-scripts inert rebuild, decode/clipboard glue in trusted top doc; INV-07 shared-inert paste"
  pass_with_debt_details:
    accepted_debt:
      - "SEC-v6.1-1 (medium): LOAD-01 client decompression + server snapshot both unbounded -> compression-amplified client-heap/server-mem DoS from a hostile target DOM; bounded to the attacker's own session; must-fix-before-merge; home = DOM-tier merge-gate + REL-04/HYBRID pixel-fallback"
      - "SEC-v6.1-2 (medium): dom_resnapshot has no server-side rate-limit -> client-controllable server/browser re-snapshot DoS; bounded to own session; must-fix-before-merge; home = DOM-tier merge-gate + SPEC §22 PLI-flood rate-limit family"
      - "SEC-v6.1-3 (low): ASSET-04 global cache shares no-cookie public assets cross-session; a mis-declared-public user-specific response could be shared; native-equivalent to any shared proxy/CDN; accepted residual"
      - "SEC-v6.1-4 (info): text/css + image/svg+xml relayable through /proxy = CSS/SVG scriptless-exfil surface carried inert; deferred INV-10 (D6.0-2); unchanged by v6.1"
      - "SEC-v6.1-5 (info): /proxy egress DNS-rebinding TOCTOU (HostIsBlocked resolve vs Go http.Client dial) on initial + redirect hops; carried SPEC §22; not materially changed by v6.1"
    acceptance_basis: >
      No CRITICAL/HIGH finding. The 7 contract surface items hold except two MEDIUM new-surface DoS levers
      (LOAD-01 decompression amplification, REL-05 unbounded dom_resnapshot), both bounded to the attacker's
      own session under the POC trusted-client model on a tier that does NOT merge to main this milestone
      (D-v6.1-ux-branch-experimental). They are must-fix-before-merge and routed as tech_debt to the deferred
      DOM-tier merge-gate; the v6.1 branch-experimental close is not blocked. INV-11/INV-07 preserved.
  evidence_refs:
    - internal/server/proxy_client.go:53-90
    - internal/server/proxy.go:53-77,125-143,256-289
    - internal/server/asset_cache.go:34-37,210-242
    - internal/server/websocket.go:562-566,621-639
    - internal/dom/dom.go:173-206,291-300
    - web/dom-client.js:382-386,343-357
    - web/client.js:568-581
    - internal/session/clipboard.go:20-58
    - internal/config/config.go:264-266
    - internal/security/privateip.go:65-91
    - .planning/phases/38-stream-robustness-additive-reverify/38-VERIFICATION.md
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: SEC-v6.1-1
  subject_ref: web/dom-client.js
  finder: security-engineer
  kind: security_finding
  severity: medium
  statement: >
    LOAD-01 decompression amplification (client-heap / server-memory DoS). inflateRaw (dom-client.js:382-386)
    reads the whole DecompressionStream('deflate-raw') output via new Response(stream).arrayBuffer() with NO
    decompressed-size bound, and applyDecodedSnapshot then holds the inflated buffer + TextDecoder string +
    JSON.parse object graph (~3x peak). The server DOM producer marshals + deflates the snapshot payload with
    NO size cap (dom.go:173-206); the frame mailbox is cap-1 by COUNT, not bytes. The compressed payload is
    server-produced, so this is not an arbitrary-ratio zip bomb, BUT the hostile target page controls the DOM:
    a highly-compressible crafted DOM (e.g. 10^6 near-identical nodes) serializes large and deflates ~1000:1,
    so a few-MB wire payload inflates to hundreds of MB of client heap (tab OOM) and transiently the same on
    the server. The pre-v6.1 (uncompressed) path already had an unbounded snapshot; LOAD-01 materially LOWERED
    the attacker's cost by adding the compression-amplification factor. Bounded to the attacker's own session /
    client tab, POC trusted-client model. Directly observed absence of a bound (tier MEDIUM).
  disposition: tech_debt
  recommendation: >
    Client: cap the inflated size in inflateRaw (stream-read with a running byte counter; abort + count a decode
    error past a ceiling, e.g. 32-64 MiB) instead of buffering the whole arrayBuffer. Server: cap the
    dom_snapshot payload size in the producer and degrade an over-cap DOM to the pixel-fallback class
    (HYBRID-01/02). Must-fix before any merge of the DOM tier to main.
  evidence_refs:
    - web/dom-client.js:382-386
    - web/dom-client.js:393-450
    - internal/dom/dom.go:173-206
    - internal/dom/dom.go:364-385
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: SEC-v6.1-2
  subject_ref: internal/server/websocket.go
  finder: security-engineer
  kind: security_finding
  severity: medium
  statement: >
    REL-05 dom_resnapshot has NO server-side rate-limit. The readLoop case (websocket.go:621-639) runs
    dom.Resync(sess) inline with no debounce/cap/throttle; Resync (dom.go:291-300) resets the REL-01 dedup and
    page.Eval's the recorder bootstrap -> a full rrweb re-serialization of the whole DOM (browser CPU) + JSON
    marshal + deflate (server CPU) + a CDP round-trip, per request. The ONLY bound is the served client's
    debounce (>=1500ms) + cap (4/30s) in dom-client.js, but the WS is the trust boundary: a client that ignores
    the served JS and drives the socket directly can spam {"type":"dom_resnapshot"} and force unbounded
    back-to-back full re-snapshots. smtc confirms readLoop->Resync is reachable. This is a NEW client-
    controllable server/browser-CPU lever added in Phase 38 that trusts the client's self-imposed bound - the
    exact "server must not trust the client" anti-pattern; it is the DOM analog of the carried SPEC §22
    PLI-flood rate-limit debt. Blast radius is the attacker's own session (per-session producer; Resync no-ops
    elsewhere) and the frame mailbox caps the wire to one in-flight, but the CPU/CDP/serialization work is
    uncapped and spikes shared host CPU on a multi-tenant deployment.
  disposition: tech_debt
  recommendation: >
    Add a server-side per-session dom_resnapshot rate-limit (mirror the client debounce/cap, e.g. a token
    bucket keyed on sess.ID applied before dom.Resync) so a client that bypasses the JS bound cannot storm the
    server. Must-fix before any merge of the DOM tier to main; fold into the SPEC §22 control-message
    rate-limit family.
  evidence_refs:
    - internal/server/websocket.go:621-639
    - internal/dom/dom.go:291-300
    - web/dom-client.js:343-357
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: SEC-v6.1-3
  subject_ref: internal/server/asset_cache.go
  finder: security-engineer
  kind: security_finding
  severity: low
  statement: >
    The process-wide ASSET-04 cache shares no-cookie (public) assets across ALL sessions/users (empty-cookie
    hash -> one key, asset_cache.go:34-37) - the intended cross-session warm-cache win. A response served
    WITHOUT a cookie that is nonetheless user/IP-specific yet mis-declared publicly cacheable (max-age, no
    private/Vary/Set-Cookie) would be stored once and served to other users. This requires the origin to
    mis-declare a user-specific response as publicly cacheable and is native-equivalent to the behavior of any
    shared forward proxy / CDN; the store guards (assetCacheDecision, :210-242) already bypass every
    per-user/uncacheable signal an honest origin emits. The raw cookie is never stored, so this is a
    stale/over-shared-content risk, not a secret leak.
  disposition: accepted
  acceptance_basis: >
    Native-equivalent to any shared proxy/CDN; bounded by the cache byte cap; no secret stored; the
    cache-correctness-over-hit-rate bypass floor already covers every honest per-user signal. Accepted,
    documented residual (not a v6.1 gap).
  evidence_refs:
    - internal/server/asset_cache.go:34-37
    - internal/server/asset_cache.go:210-242
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: SEC-v6.1-4
  subject_ref: internal/server/proxy.go
  finder: security-engineer
  kind: security_finding
  severity: info
  statement: >
    The /proxy MIME allow-list relays text/css (proxy.go:36) and image/svg+xml (via the image/ prefix,
    proxy.go:45). Both are script-inert as <img>/stylesheet subresources (html/js/xhtml are correctly 415'd),
    but they are the vehicle for CSS-based scriptless exfiltration (attribute-selector background:url() beacons,
    @import, @font-face, content leaks) and SVG active content in the reconstructed page - the enumerated,
    deferred INV-10 reconstruction attack surface (31-SUMMARY). The allow-list is inherited from v6.0/phase
    31-32 and is UNCHANGED by v6.1, so this is not a v6.1 regression.
  disposition: deferred
  recommendation: >
    Home is the deferred INV-10 reconstruction-attack-surface milestone review (D6.0-2): CSP on the
    reconstruction iframe, CSS/SVG sanitization, /proxy origin allow-listing. No v6.1 action.
  evidence_refs:
    - internal/server/proxy.go:35-45
    - .planning/phases/31-dom-transport-feasibility-gate/31-SUMMARY.md
```

```yaml
finding:
  record_author: security-engineer
  accountable_owner: architect
  id: SEC-v6.1-5
  subject_ref: internal/security/privateip.go
  finder: security-engineer
  kind: security_finding
  severity: info
  statement: >
    The /proxy egress carries a DNS-rebinding TOCTOU: HostIsBlocked resolves host->IPs and checks them
    (privateip.go:71-91), then the Go http.Client re-resolves and dials at connect time, so a rebinding origin
    can return a public IP to the check and a private/metadata IP to the dial. The per-hop redirect re-check
    (ASSET-03) inherits the same per-check TOCTOU. This is the pre-existing SPEC §22 debt (documented at
    privateip.go:65-70) and is NOT materially changed by v6.1 - the /proxy path already used HostIsBlocked in
    v6.0; v6.1 only added strictly-more checking (the per-hop redirect closure).
  disposition: tech_debt
  recommendation: >
    SPEC §22 home: a resolve-and-dial proxy (pin the checked IP into the dial) or a network namespace closes
    it. No v6.1 action; flagged for completeness because /proxy is a Go-side egress (the TOCTOU is
    resolve-vs-Go-dial, distinct from the Chromium-side note).
  evidence_refs:
    - internal/security/privateip.go:65-91
    - internal/server/proxy_client.go:64-68
```

*Reviewed 2026-07-11 (security-engineer). Read-only audit; work uncommitted on
`anvil/phase-31-dom-transport-feasibility-gate` — the co-driver drives commits. Findings route UP to the
architect by severity; I fix nothing.*
