# GlassGate — backlog / research items

Ideas surfaced during UAT that are out of scope for an immediate fix but worth
tracking. Not prioritized against the roadmap — this is a parking lot.

## Semantic DOM Transport — v6.0 feasibility POC finding (HYBRID-ONLY) + deferred productionization

**Investigated + measured (v6.0, 2026-07-10):** can GlassGate stream the server-rendered **DOM** (serialize
→ stream mutations → thin-client rebuild, rrweb-anchored) instead of pixels, transparently, for heavy
interactive SPAs? A gate-first feasibility POC (Phase 31) built a throwaway, branch-isolated end-to-end slice
and measured it against a pre-registered rubric on a fixture corpus + a live Wikipedia baseline.

**Answer: `HYBRID-ONLY`** (`.planning/phases/31-dom-transport-feasibility-gate/31-DECISION.md`):
- **DOM wins** (transparent + better than pixels): document / text / **dashboard** (≈17× less bandwidth than
  tile) / low-motion forms — crisp *selectable* text, find-in-page, correct interaction (click 102ms / type
  207ms / CJK 115ms).
- **DOM loses / can't:** `<canvas>`/WebGL + `<video>` are **structural walls** (not DOM-serializable);
  mutation-storm (63% server CPU) + very-heavy-framework churn (5.5× tile bytes) are losses. "Transparent for
  *heavy interactive* SPAs" was **falsified** (as the red-team predicted).
- **Load-bearing surprise:** the feared ordered-stream-vs-lossy-mailbox desync did NOT occur — rrweb coalesces
  to ~60 events/s, so GlassGate's mailbox never overflows (60s storm stayed steady, 0 drift). Periodic
  re-snapshot (REL-01) is sufficient; a dedicated reliable channel (REL-02) is NOT needed.

**Where it lives:** the throwaway spike is on the **unmerged** branch
`anvil/phase-31-dom-transport-feasibility-gate` (rrweb 2.1.0 vendored, `internal/dom` producer, `caps.Dom` +
`--transport dom`, `web/dom-client.js`, a bare `/proxy` asset route, a `perf/domgate` harness). `main`'s
pixel path is untouched. Full research: `.planning/research/v6.0/`.

**Deferred to a future "DOM-transport productionization" milestone** (the co-driver stopped at the gate once
the question was answered): Phase 32 (productionize the DOM tier for the GO/HYBRID classes — watertight input
suppression, hardened cookie-bearing asset proxy, client-side IME composition capture, initial-snapshot
slimming) + Phase 33 (a NEW DOM content-type detector routing canvas/video/storm subtrees to the shipped
tile/VP8 path, coexistence, full invariant re-verification, and closing the enumerated reconstruction attack
surface — INV-10 in `31-SUMMARY.md`). The seed branch + `31-DECISION.md` decision→phase table are the hand-off.

## Adaptive/quality-driven VP8 rate control (from KasmVNC research)

**Motivation:** UAT (2026-07-07) found real quantization artifacts under
sustained scroll motion at the 2000kbps CBR default (QP ~70→~98, see
`docs/best-practices.md`). Fixed for now by raising the default to 6000kbps —
a blunt, bandwidth-costly fix (3× bandwidth at idle-adjacent moments too,
since CBR reserves the ceiling even when not fully used). Investigated
[KasmVNC](https://github.com/kasmtech/KasmVNC) (a mature, widely-deployed
browser-based remote desktop project explicitly optimized for image quality +
transport speed) for a more principled alternative — not benchmarked or
implemented, just researched from their README.

**What KasmVNC does differently (source: their README's `encoding:` config
block + "New Features" list):**

1. **Quality-target rate control, not fixed CBR.** Their
   `video_streaming_mode.quality: 17` config is a quality target, not a
   bitrate ceiling — the encoder spends however many bits are needed to hit
   that quality, rather than quantizing harder when a fixed ceiling is
   exceeded. libvpx (what we already use for VP8) supports this natively:
   `vpx_codec_enc_cfg.rc_end_usage` can be `VPX_VBR` (variable bitrate) or
   `VPX_CQ` (constant quality), not just the `VPX_CBR` we currently hardcode
   (`internal/vp8/vp8.go:79`). **Actionable, low-effort investigation:** swap
   `rc_end_usage` to `VPX_CQ` (or `VPX_VBR` with a generous ceiling) and
   re-run the exact QP-under-scroll measurement from this UAT session
   (idle vs. active-scroll `qpSum`/`framesDecoded` delta) to see whether it
   holds QP steady across motion levels at a LOWER average bitrate than our
   blunt 6000kbps fix — likely the more correct fix, not just a bigger number.

2. **Adaptive encoding-mode switching based on actual screen-change
   characteristics**, not a single fixed pipeline:
   `video_encoding_mode.enter_video_encoding_mode: { time_threshold: 5,
   area_threshold: 45% }` / `exit_video_encoding_mode: { time_threshold: 3 }`
   — KasmVNC stays on cheap tile/rect-based JPEG/WebP encoding for typical
   desktop use, and only switches to video-codec streaming mode when it
   detects SUSTAINED, LARGE-AREA change (i.e., real motion/video playback),
   switching back once things settle. GlassGate currently runs one fixed
   pipeline (WebRTC/VP8 always-on when negotiated) regardless of actual
   content behavior. A GlassGate equivalent would mean: stay on ws-binary
   (now cheap post-fix, see the client-decode entry in `docs/benches.md`) for
   normal browsing, and only hand off to the WebRTC/VP8 path when the
   screencast frame-production rate sustains near the FPS cap for some
   window — bigger lift than (1), needs real design work (where does the
   "area changed" signal come from — CDP screencast doesn't expose dirty
   rects directly, would need frame-diffing).

3. **Region/tile-based dirty-rect updates**, the classic RFB/VNC model:
   encode only CHANGED rectangles at their own quality, not the whole frame
   every time. GlassGate's CDP `Page.startScreencast` gives full frames only
   (no dirty-rect granularity) — adopting this would mean a different capture
   strategy entirely (e.g. `Page.captureScreenshot` + our own diffing, or a
   CDP domain that exposes damage regions if one exists). Biggest lift of the
   three, but potentially the biggest bandwidth win for typical desktop-like
   usage (most of the screen is static most of the time) — has NOT been
   scoped, just noted as a real technique worth understanding before
   dismissing.

4. **Multi-threaded image encoding** ("for smoother frame rate for servers
   with more cores") — our current VP8 encoder is explicitly single-threaded
   (`internal/vp8/vp8.go`: "Single-threaded so wall≈CPU time"). Worth
   revisiting for session DENSITY (many concurrent sessions on a many-core
   host) rather than single-session latency — the Phase-11 gate's concurrent
   cap (4 sessions) was set against single-threaded encode CPU; a
   multi-threaded encoder could raise that cap on beefier hardware.

5. **Modern codecs (H.264/H.265/AV1 via WebCodecs)** — potentially better
   quality-per-bit than VP8, especially AV1. Real trade-off: AV1 encode is
   typically much slower than VP8 at matched effort settings; would need its
   own CPU-budget gate (like Phase 11's VP8 gate) before considering it, and
   browser/hardware encode support varies.

**Not investigated / explicitly out of scope for this backlog entry:**
KasmVNC's ~~clipboard~~ (transparent plain-text clipboard **shipped in v5.0**, 2026-07-09 — see `docs/ARCHITECTURE.md` invariant #14) / DLP features (content inspection/allow/block + audit — the pastejacking residual's mitigation home, still backlog), multi-user/API surface, X11-specific
integration (KasmVNC wraps a real Xorg session; GlassGate wraps Chromium via
CDP — the capture mechanisms are fundamentally different, so not everything
transfers). This entry is scoped to the encoding/transport pipeline only,
which is what this UAT session's findings were about.

**Priority suggestion, cheapest-to-most-expensive:** (1) VP8 rate-control mode
swap (hours, testable with the exact QP methodology already in
`docs/benches.md`) → (4) multi-threaded encode (moderate, self-contained) →
(2) adaptive mode-switching (design work, touches the transport-negotiation
architecture) → (3) dirty-rect capture (biggest lift, likely needs a capture
strategy beyond CDP screencast) → (5) modern codecs (needs its own perf gate
like Phase 11's, mirroring the existing methodology).

## KasmVNC deep-dive (source-level) — the real lesson + a GlassGate-shaped proposal

Deeper research past the README (DeepWiki source analysis of KasmVNC
`common/rfb/EncodeManager.cxx`, `TightJPEGEncoder.cxx` @ commit e170785a). This
reframes the WS-vs-WebRTC finding we keep hitting in UAT.

**Core insight: KasmVNC does NOT use a video codec for document/desktop
content.** It uses **content-classified, dirty-rectangle tile encoding**, and
switches to a video codec (H.264/H.265) ONLY when it detects sustained,
large-area motion (real video playback). GlassGate does the inverse — VP8 video
always-on as the primary negotiated path — which is exactly why UAT keeps
finding (a) blurry text (VP8's DCT + chroma subsampling smears sharp text edges;
JPEG q70 measured SSIM ~1.0 on the same content) and (b) intermittent
navigation freezes (VP8 inter-frame prediction: stall/lose one keyframe and the
decoder holds the last good frame until PLI recovery; JPEG stills / independent
tiles have NO such dependency). WS-binary "wins" in our UAT because JPEG stills
are the *right tool* for this workload — not because WebRTC is misconfigured.

**What KasmVNC actually does (source-verified):**
1. **Per-rectangle content classification** (`EncodeManager::analyseRect()`):
   counts unique colours + detects RLE runs per rect, classifies
   solid / bitmap(RLE) / indexed(RLE) / fullColour, routes each to the best of
   8 encoders (Raw, RRE, Hextile, Tight, TightJPEG, TightWEBP, TightQOI, ZRLE).
   Text/UI (few colours) → palette/Tight or lossless QOI; photos (many colours)
   → lossy JPEG/WebP. **Text never goes through a lossy codec** — the clarity win.
2. **Dirty-rectangle updates** (classic RFB): only *changed* rects are encoded +
   sent. On a mostly-static document, a large bandwidth + latency win.
3. **Per-region dynamic quality** (`qualityList` + TightJPEGEncoder's 0-9 →
   {JPEG quality, chroma subsampling} table): frequently-changing regions get
   lower quality (motion hides detail); static regions stay crisp.
4. **Rectangle dedup cache** (`EncCache`): hash a rect, reuse its encoded bytes
   when identical content recurs (toolbars, backgrounds, scroll-back).
5. **Multi-threaded encode** (Intel TBB, `rectThreads`): parallel per-rect.

**The hard constraint that makes GlassGate != KasmVNC:** KasmVNC captures a real
Xorg framebuffer → native damage/dirty regions + raw pixels for free. GlassGate
captures via CDP `Page.startScreencast` → **full-frame JPEG stills only**, no
dirty-rect granularity, no raw framebuffer. So the damage signal has to be
*reconstructed server-side*; KasmVNC's pipeline can't be lifted directly.

**A GlassGate-shaped adaptation (fits existing seams, no architecture change):**
a "dirty-tile" Sink alongside the current WS/WebRTC sinks — same
`session.FrameSink` interface (the Phase-9 seam):
- The screencast producer already hands each frame's JPEG to the active Sink,
  and the WebRTC path already `jpeg.Decode`s it to `image.Image`. A dirty-tile
  Sink decodes once, splits into fixed tiles (e.g. 128x128), hashes each, diffs
  against the previous frame's tile hashes.
- Only **changed** tiles are (re)encoded + sent, each classified KasmVNC-style:
  few-colour tile → PNG/lossless (crisp text); photographic tile → JPEG/WebP
  q~70 (reuse the Phase-10 codec seam). A per-tile dedup cache
  (hash -> last-encoded bytes) covers scroll-back/repeat.
- Wire format: extend the Phase-9 binary envelope to carry a tile rect + payload;
  the client composites each tile onto the canvas at its offset (it already
  draws decoded images to the canvas). **No keyframe concept -> structurally
  cannot freeze** the way VP8 does; a late tile just updates next frame.
- Reserve the VP8/WebRTC path for KasmVNC-style *detected video* (sustained
  near-cap production over a large changed area) — mirrors their video-mode
  switch and the adaptive-mode idea in item (2) of the entry above.

**Why this shape:** same measure-first, coexisting-transport discipline the
project already uses (add a tier, keep the fallbacks); targets the exact failure
modes UAT found (text blur + nav freeze); plays to CDP's actual output (full
frames we diff) instead of fighting it.

**Cost / risk, honestly:** per-tile hashing every frame is new server CPU
(cheaper than VP8 encode, not free); the client compositor is more complex than
"draw one image"; and the bandwidth/clarity win is *asserted from KasmVNC's
design, NOT yet measured on GlassGate's own content*. Per the project's
measure-first rule the correct FIRST step is a **measurement PoC**: capture
consecutive real CDP frames (bbc.com: idle / scroll / navigate), tile + hash
them, report (a) % tiles changed per frame in each regime and (b) the
few-colour-vs-photographic split. That quantifies real headroom before
committing to the encoder. Expected: idle ~0% changed, scroll high,
navigate ~100%; large few-colour fraction on news text. Only if the numbers
hold does the dirty-tile Sink earn its complexity.

### Source-verified algorithm parameters (from a full clone, `common/rfb/`)

Read directly, not paraphrased — these are the concrete constants a GlassGate
port would reuse:

- **Subrect sizing** (`EncodeManager.cxx`): `SubRectMaxArea = 65536` (i.e. up to
  256x256), `SubRectMaxWidth = 2048`; solid-colour search on `SolidSearchBlock =
  16` (16x16), `SolidBlockMinArea = 2048`. → a tile of ~256x256 is the natural
  classification unit; 16x16 is the solid-fill granularity.
- **The entire content classifier** (`getEncoderType` + `analyseRect` /
  `EncodeManagerBPP.cxx`): build a palette by inserting unique colours, **bail
  the moment the palette exceeds `maxColours` (256)**. Then branch purely on
  palette size:
  - `0` (>256 colours) → `encoderFullColour` → **lossy** JPEG / WebP / QOI (photos)
  - `1` → `encoderSolid` (single-colour fill)
  - `2` → `encoderBitmap[RLE]` → **lossless** (classic fg/bg text — the crisp case)
  - `3..256` → `encoderIndexed[RLE]` → **lossless** palette (UI, few-colour text/icons)
  **This one threshold — ≤256 unique colours per tile ⇒ lossless, else lossy —
  IS the whole text-clarity mechanism.** Nothing more exotic. Body text on a
  page is 2-colour (or a handful with anti-aliasing) per tile → always lossless;
  a photo tile blows past 256 → JPEG. Trivially portable: Go's `image` gives us
  pixels; a `map[uint32]struct{}` with an early-exit at 256 is the classifier.
- **Lossy quality table** (`TightJPEGEncoder.cxx`, from VirtualGL research):
  level 9=q100/no-subsample (lossless-ish) · 8=q92 · 7=q86 · 6=q79 (all no
  subsample) · 5=q77/4:2:2 · 4=q62/4:2:2 · 3=q42/4:2:2 · 2=q41/4:2:0 ·
  1=q29/4:2:0 · 0=q15/4:2:0. GlassGate already defaults JPEG q70 ≈ their level 6.
- **Dynamic per-region quality** (`updateQualities`/`trackRectQuality`): a
  per-rect score decays by `score/16` each pass and the entry is dropped after
  5s idle → frequently-repainting regions get downgraded (motion hides detail),
  static regions ride at full quality. Cheap to mirror.
- **Full-colour rect dedup** (`EncCache`): hash a full-colour rect, reuse its
  encoded bytes on recurrence (scroll-back, toolbars). Maps directly to the
  per-tile hash we'd already compute for dirty-diffing — the hash does double
  duty (change-detect + cache key).
- **Downscale-then-high-quality** (`scaledpb`/`scaledrect` in `getEncoderType`):
  their wiki's "best quality/bandwidth" combo is scale the image DOWN but keep
  JPEG/WebP quality HIGH — a lever orthogonal to the classifier, worth noting.

Net: the port is smaller than it looks. The clarity fix is one colour-count
threshold; the bandwidth fix is per-tile hash-diff (which also serves as the
dedup key); the quality knob is a 10-row table we mostly already have.

## Per-session isolated process + temporary profile (revisit shared-incognito isolation) — for per-user resolution, security, and a container path

**Motivation (co-driver, 2026-07-08):** the current default isolation model is
`shared` — one Chromium process with a per-session **incognito `BrowserContext`**
(chosen in discuss-phase-15 for resource efficiency; see PROJECT.md "Key
Decisions" v3.0 dual-mode isolation). Proposal: switch the default to spinning up
a **completely isolated Chromium process per session, each with its own separate,
temporary profile** (the v1/v2 `process` model, i.e. the earlier "forking"
approach), and make it the primary path.

**Why it matters — three wins:**
1. **Per-session resolution matching the user's own desktop (the killer UX gap).**
   Serving each user the SAME resolution they have on their own desktop is a
   headline experience feature that is MISSING now and that the earlier
   fork/process model provided. Incognito `BrowserContext`s share one Chromium
   process and its window/screen metrics, so per-session custom resolution is not
   cleanly achievable in the shared model; a dedicated process per session can be
   launched with the client's reported resolution (window size + device-scale)
   from the start.
2. **Stronger security.** A separate OS process + separate temporary profile per
   session is a harder isolation boundary than N incognito contexts sharing one
   process (the crash-blast-radius + shared-process risk documented under the v3.0
   `shared` decision is also mitigated).
3. **A path to container isolation.** Per-session process-with-profile is the
   natural stepping stone to per-session **containers / microVMs** later
   (currently an explicit out-of-scope item, PROJECT.md / SPEC §3, §22).

**What this revisits (be honest):** this reopens the **locked v3.0 dual-mode
isolation decision** (default `shared` incognito contexts, chosen for resource
efficiency over the `process` model). `process` isolation already exists in the
config (`browser.isolation: process`) — the ask is to make it the default/primary
and wire per-session resolution through it. The tradeoff that originally drove
`shared` — **server resource cost** (one full Chromium process per session vs. N
cheap contexts in one process) — is the real cost to weigh; per-session resolution
plumbing (client reports its desktop resolution → launch/size the session's
process accordingly, resize → viewport/tile refresh) is the new build surface.
Not scoped or measured yet — a design revisit for a future milestone, parked here.

## First-open viewport resolution still wrong on the FIRST connect (partial fix landed)

**Status:** partially fixed 2026-07-09; residual parked here for a proper fix.

**Symptom (UAT 2026-07-09):** opening the client link the **first** time renders the page at the wrong
resolution (cut off / partial layout). Opening the link a **second** time (or refresh / manual window
resize) renders correctly. So the wrong-size state is specific to the **first connect to a fresh session**
and self-corrects on a subsequent connect.

**What landed (helped, did not fully fix):** the kiosk navigation is now DEFERRED until the client's first
`resize` is applied, so the page should lay out at the real window size from the first paint
(`internal/server/websocket.go`: per-connection `firstResize` signal from `readLoop` → `handleWS` nav
goroutine; regression `TestKioskNavWaitsForClientViewport`). This made the deterministic "page loads at the
client viewport" case pass, but the user still sees a wrong FIRST-open render in practice — so something
else contributes on the cold path.

**Leading hypotheses to investigate:**
1. **Screencast started at the default viewport before the deferred nav.** `handleWS` starts the CDP
   screencast (on `about:blank`, default 1366×768) BEFORE the nav is deferred; the first frames + the
   canvas backing store may lock to the default dims, and the grow-only client canvas
   (`web/client.js drawFrame`, resize only when a frame is *larger*) plus a screencast that stops emitting
   once the page is static could leave a stale/default-sized frame until a second connect forces a fresh
   full repaint. Consider: (re)apply the viewport/screencast sizing AFTER the first resize, or force a full
   repaint/keyframe on the first post-resize frame for the WS/JPEG path (the tile path already
   force-keyframes on resize, `internal/session/input.go`).
2. **`setDeviceMetricsOverride` timing vs. the cold Chromium launch.** On a fresh session the browser is
   cold; the first `resize` may apply before the renderer is fully ready, so the override doesn't "stick"
   for the first layout. A second connect hits a warm page where the override is already in effect.
3. **Client canvas init.** `web/client.js` sets `canvas.width/height` to the initial CSS viewport and only
   grows; a first frame at the default (smaller) size is drawn stretched rather than triggering a correct
   re-fit. Revisit the grow-only policy for the initial frame.

**Reproduce:** open `http://127.0.0.1:<port>/` fresh (cold session) in a maximized window; observe the
first render vs. after reopening the link / refresh / resize.

**Workaround (works today):** refresh, resize the window, or reopen the link — any of these forces a
correct-size reflow.

**Fix approach (when picked up):** likely (1) above — after the first client resize, re-seed the screencast
at the new dims and deliver a guaranteed full repaint so the cold first-connect frame is correct without a
second connect. Add a real-browser regression that asserts the FIRST-connect delivered frame dims match the
client viewport (not just the page's `window.innerWidth`).
