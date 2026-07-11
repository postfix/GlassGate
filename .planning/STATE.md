---
gsd_state_version: 1.0
status: active
stopped_at: "CHECKPOINT 2026-07-11 — v6.1 CLOSED (branch-experimental). All five phases (34 baseline + 35-38 build) built AND independently qa-verified (G-34/35/36/37/38 all pass); each phase engineer-built then handed to a fresh-context qa gate that re-ran the FULL suite on BOTH legs. The milestone CLOSE is authored: 38-SECURITY-REVIEW.md (G-v6.1-security = tech_debt, no CRITICAL/HIGH — core posture holds; 2 MEDIUM new-surface DoS levers SEC-v6.1-1/2 tracked as merge-gate debt), docs/ARCHITECTURE.md + .planning/codebase/MAP.md refreshed, MILESTONE-AUDIT.md (verdict complete) + MILESTONES.md v6.1 entry + ROADMAP all-[x]. ADDITIVE-ONLY held milestone-wide (zero pixel-path production file touched; pixel smoke + both legs green throughout); DOM tier stays on branch anvil/phase-31-dom-transport-feasibility-gate, NOT merged to main. EVERYTHING UNCOMMITTED (co-driver drives commits). NEXT (co-driver-gated): (1) commit the v6.1 branch work; (2) decide the next milestone (or merge-gate hardening: INV-09/INV-10 + SEC-v6.1-1/2). NOTE: .smtc-cache/ is a new benign stray (SMTC daemon cache) — never commit."
last_updated: "2026-07-11T01:15:00.000Z"
last_activity: "2026-07-11 — v7.0 DOM-Tier Merge-Gate Hardening STARTED (SUPERSEDES the v6.1-close stopped_at checkpoint above). anvil-new-milestone: co-driver locked DOM merge-gate hardening / v7.0 (merge-to-main) / proceed-on-dirty-tree / Approve-and-run. Requirements (11) + ROADMAP (phases 39-43) authored in-band; independent roadmap red-team G-v7.0-roadmap-redteam = approve-with-folds (10 findings, all folded — incl. the VERIFIED F1 merge-premise correction: main=590be32 not v5.0, 6 .planning/*.md conflicts take-branch, code clean, not-ff, commit-first; and the F4 verify-gate/merge split). PROJECT + STATE updated. Now: anvil-autonomous driving phases 39->43. UNCOMMITTED (co-driver drives commits/merges)."
progress:
  total_phases: 5
  completed_phases: 5
  total_plans: 5
  completed_plans: 5
  percent: 100
---

# Project State

## Project Reference

See: .planning/PROJECT.md (updated 2026-07-09)

**Core value:** A user browses a JS-heavy site through the thin client while the target site's code,
storage, and downloads stay entirely inside server-side Chromium — the local endpoint only sees rendered
pixels and sends input. **(The v6.0/v6.1 DOM tier explores an ALTERNATIVE local surface — a reconstructed
inert DOM instead of pixels — additive + experimental, branch-only; it does NOT replace the pixel path.)**
**Current focus:** **v6.1 CLOSED (branch-experimental) — awaiting co-driver commit + next-milestone
direction.** All five phases built + independently qa-verified; the close (security review + docs refresh +
MILESTONE-AUDIT + MILESTONES) is authored and UNCOMMITTED. The branch DOM tier is now usable for its
GO/HYBRID classes (fast/safe assets, compressed snapshots + smooth first-paint, bidirectional clipboard,
regression-locked robustness). ADDITIVE-ONLY held; pixel path byte-identical (INV-11); NOT merged to `main`.
Merge remains gated on the deferred hardening (INV-09/INV-10 + SEC-v6.1-1/2).

## Current Position

**Milestone: v7.0 DOM-Tier Merge-Gate Hardening** — **COMPLETE (MERGE-READY) 2026-07-11.** All 5 phases
(39–43) built + INDEPENDENTLY qa-verified (`G-39/40/41/42/43-verify` pass); all 11 requirements MET. The
branch DOM tier is hardened to merge-quality + graduated to shipped-opt-in; the one remaining act is the
**co-driver-gated `git merge` to `main`** (`43-MERGE-RECIPE.md`). `ws-binary` stays the default; pixel path
byte-identical (INV-11 held milestone-wide). Everything UNCOMMITTED (co-driver drives commits/merges).

**What shipped (per phase, all qa-verified):**
- **39** HYBRID-01/02/03 — CDP-divergence NO-GO detector (pierces closed shadow DOM), F2-safe mid-session
  DOM→pixel swap, signal-agnostic hysteresis; 0 false-pos/0 false-neg (`G-39-verify`).
- **40** DOS-01/02 + FIX-01/02/03 — 8 MiB decompression cap (over-cap→pixel), non-blocking `dom_resnapshot`
  limiter, `CloseAll` on exit, IME UAT, SW `/proxy` REJECT (`G-40-verify`).
- **41** INV-10 — independent reconstruction review; 2 HIGH exfil vectors MITIGATED (load-bearing DOM CSP +
  producer sanitization, clientHits 1→0); F-39 fixed; no unmitigated HIGH/CRITICAL (`G-41-verify`).
- **42** INV-09 — full v1–v6 invariant suite re-verified with the DOM tier present, both legs; six-trigger
  leak matrix clean; SPEC §20 no regression (`G-42-verify`; **INV-09 GREEN**).
- **43** MERGE-01 — package framing reconciled to shipped-opt-in; docs/flag updated; merge recipe
  git-reconfirmed (6 `.planning/*.md` take-branch + code clean + not-ff) (`G-43-verify`).

**Verdict:** COMPLETE — MERGE-READY (`MILESTONE-AUDIT.md`, verdict `complete_merge_ready`). Security: no
unmitigated HIGH/CRITICAL (INV-10 done; SEC-v6.1-1/2 closed by DOS-01/02). INV-11 held (no pixel-transport
file changed; only the 2 sanctioned safety edits `hijack.go`/`main.go`; pixel smoke PASS both legs).

**Independent red-team:** `G-v7.0-roadmap-redteam` = approve-with-folds (10 findings, all folded — F1 merge
premise corrected+verified, F4 verify/merge split, F2 swap-teardown, F3 CDP-shadow detection, F6 concrete cap).

## ▶ Next Up — v7.0 COMPLETE (MERGE-READY); awaiting the co-driver merge

**v7.0 is complete + independently verified (UNCOMMITTED).** The autonomous run drove phases 39→43 (each a
fresh build span → independent qa gate re-running the FULL suite both legs) + the milestone close
(MILESTONE-AUDIT + MILESTONES). The independent roadmap red-team + the qa spine did real work — the CSP was
proven load-bearing by an independent clean-room experiment, the F1 merge-premise was corrected + verified,
and INV-09 was re-derived from a full both-legs re-run. No design forks or blockers required a pause.

**Awaiting the co-driver (the remaining gated act):**
1. **Merge to `main`** per `43-MERGE-RECIPE.md`: (a) commit the branch work (v6.1 close + all v7.0; exclude
   the strays); (b) merge branch→`main` resolving the **6 `.planning/*.md` conflicts take-branch**
   (MILESTONE-AUDIT/MILESTONES/PROJECT/REQUIREMENTS/ROADMAP/STATE) — CODE auto-resolves clean (main=590be32,
   not a fast-forward); (c) post-merge: both legs + pixel smoke green on `main`.
2. **Next milestone direction** after the merge.

**Non-blocking residuals (trivial merge-time cleanup, none affects behavior):** `F-QA-41-1` (CSP-off
regression-lock), `F-QA-42-1` (DOM-named reap test), `F-QA-43-1` (`dom.go:271` log string "(EXPERIMENTAL
spike)"), `F-QA-43-2` (stale throwaway comments incl. `web/vendor/rrweb/PROVENANCE.md`) + pre-existing gofmt
on 2 unchanged test files.

**Commit note:** everything UNCOMMITTED on the dirty tree; benign strays never committed:
`ssbp` / `domgate` / `log/` / `rod-cli.yaml` / `rod/` / `.smtc-cache/`.

## Shipped Milestones
- **v1.0 POC** — SHIPPED 2026-07-05 (phases 1–7).
- **v2.0 Streaming Performance & WebRTC** — SHIPPED 2026-07-06 (phases 8–14).
- **v3.0 Session Persistence via Isolated Contexts** — SHIPPED 2026-07-07 (phases 15–20).
- **v4.0 Adaptive Tile Streaming (KasmVNC-inspired)** — SHIPPED 2026-07-08 (phases 21–26). 1 accepted v4.1
  debt (O26-B). See `MILESTONE-AUDIT.md`.
- **v5.0 Transparent Clipboard Sync** — SHIPPED 2026-07-09 (phases 27–30), COMMITTED `2d4138f`. 1 accepted
  residual (S30-1 pastejacking → future DLP milestone). See `MILESTONE-AUDIT.md`.
- **v6.0 Semantic DOM Transport (Feasibility POC)** — CONCLUDED AS POC 2026-07-10 (phases 31–32 built +
  committed on branch `698163f`; Phase 33 deferred as accepted debt D6.0-1/D6.0-2). Gate verdict HYBRID-ONLY;
  DOM tier branch-only, NOT merged to `main`.
- **v6.1 DOM Transport — Speed, Robustness & Clipboard** — COMPLETE (branch-experimental) 2026-07-11 (phases
  34–38, all qa-verified; verdict `complete`). DOM tier usable for GO/HYBRID; ADDITIVE-ONLY, NOT merged to
  `main`. Security `tech_debt` (2 MEDIUM DoS levers SEC-v6.1-1/2 → merge-gate). UNCOMMITTED (co-driver commits).
  See `MILESTONE-AUDIT.md`.

## Tracked debts / carry-forward (non-blocking)
- **O26-B (v4.1 tracked debt).** Worst-case full-frame tile envelope Payload breaches the 1 MiB
  `SetReadLimit` at ≥2560×1440; shipping browser sets no read limit → no desync. Fix v4.1: chunked manifest.
  Details: `26-SECURITY-REVIEW.md`, `MILESTONE-AUDIT.md`.
- **v6.1 security tech_debt — DOM-tier merge-gate (`38-SECURITY-REVIEW.md`, `G-v6.1-security`).**
  **SEC-v6.1-1 (MEDIUM):** LOAD-01 decompression amplification — client `inflateRaw` (`web/dom-client.js`) +
  server snapshot (`internal/dom/dom.go`) are both size-unbounded; a hostile compressible target DOM can
  amplify a few-MB wire payload into a hundreds-MB client heap. **SEC-v6.1-2 (MEDIUM):** `dom_resnapshot`
  runs `dom.Resync` inline in the readLoop (`internal/server/websocket.go`) with NO server-side rate-limit
  (only the untrusted client debounces) — DOM analog of the §22 PLI-flood family. Both bounded to the
  attacker's own session, must-fix-**before-merge**. Plus SEC-v6.1-3 (low, accepted: public-asset cross-
  session cache share = native CDN-equivalent), SEC-v6.1-4/5 (info: text/css+svg = deferred INV-10; `/proxy`
  DNS-rebind TOCTOU = §22; unchanged by v6.1).
- **v6.1 Phase-36 residuals (info, non-blocking → DOM-hardening milestone).** F-QA-36-1: (a) client-JS async-ordering + reveal-on-blank logic covered only E2E (no JS unit harness); (b) *theoretical* snapshot-vs-snapshot ordering across two concurrent in-flight `DecompressionStream` inflates has no seq guard in `applyDecodedSnapshot` — NOT reachable under real snapshot cadence (≫ sub-ms inflate) + REL-01 drift oracle self-heals → tracked, not fixed (avoids an unfalsifiable guard on unreachable JS). F-QA-36-2: no `36-PLAN.md` (CONTEXT D-36-1..5 = plan-of-record). See `36-VERIFICATION.md`.
- **v6.1 Phase-37/38 residuals (info, non-blocking → DOM-hardening milestone).** F-QA-38-1: REL-05 drift rolling-window CAP path (≤4/30s) lacks automated coverage — only the debounce path is exercised (a synchronous burst coalesces to 1 request); the debounce (the storm-preventing property) IS locked + the cap is unit-obvious defense-in-depth; a cheap pure-JS spaced-timestamp unit test would close it (blocked on the absent JS unit harness). F-QA-38-2: pre-existing gofmt drift in two committed, v6.1-untouched files (`internal/browser/dialogs_test.go`, `internal/session/clipboard_norm_test.go`) — same class as D32-3; left per the no-unrelated-churn convention. See `38-VERIFICATION.md`.
- **S30-1 pastejacking residual (v5.0, accepted → future DLP milestone).** A malicious isolated page can put
  text on the local clipboard on copy. Native-equivalent, text/plain-only, CLIP-02-capped, logged. Mitigation
  home: the deferred DLP/content-policy milestone.
- **v6.0 DOM-tier deferred hardening (accepted → future DOM-hardening milestone).** D6.0-1: Phase 33 —
  automatic pixel-fallback (canvas/WebGL/`<video>`/cross-origin-iframe/closed-shadow-DOM detector) + `caps`
  coexistence + full v1–v5 invariant re-verification (INV-09). D6.0-2: the reconstruction-attack-surface
  milestone security review (INV-10; surface enumerated in `31-SUMMARY.md`). D6.0-3: client IME composition-
  forward browser UAT (code-verified). D6.0-4: `cmd/ssbp/main.go` doesn't close live sessions on exit
  (orphans browsers under non-default `--isolation process`; one-line fix). D6.0-5: Service-Worker `/proxy`
  interception design option. **Prerequisite before the DOM tier could merge to `main`** (now joined by
  SEC-v6.1-1/2). See `MILESTONE-AUDIT.md`.
- **anvil-cc derivation residual (co-driver directive: don't reconcile).** The anvil-cc STATE derivation is
  scoped/skewed for this project (excludes archived v1.0; reads stale ROADMAP phase markers) — e.g. it still
  reports v5.0 `verifying` though v5.0 is CLOSED + committed. Trust the authored artifacts (STATE/PROJECT/
  MILESTONE-AUDIT) over the derived command. Resolvable by an anvil-cc derivation fix (harness).
- **Carried SPEC §22 debt:** SSRF rebinding TOCTOU · WS Origin check · WebRTC ICE local-IP disclosure ·
  PLI-flood rate limiting · live Chromium-crash watcher · off-host/KMS key mgmt · real auth/accounts ·
  sessionStorage/IndexedDB persistence · shared-mode crash blast radius.

## Test / build conventions (so a fresh phase-runner doesn't rediscover)
- `go test -race -p 1 ./...` on BOTH the cgo and `CGO_ENABLED=0` legs (serialize `-p 1` — a busy machine OOMs
  with many parallel browser tests). `-race` needs cgo; the nocgo leg runs without it.
- **NEVER run parallel browser tests / multiple `domgate` runs / many `--transport dom` sessions at once** —
  each spawns Chromium; run browser work SERIALLY, then `pkill -9 -f chromium` + confirm `pgrep -fc chromium`==0.
- Toolchain: Go 1.26, go-rod v0.116.2, cgo (cc/gcc/pkg-config), libwebp 1.5.0, libvpx 1.15.0,
  pion/webrtc/v4. Chromium at `/usr/bin/chromium` (v149, `--headless=new`). `requireChromium(t, cfg)`
  skip-guards browser tests. `xclip`/`xsel`/`Xvfb` present; `wl-copy` ABSENT.
- Servers bind EPHEMERAL loopback ports, NEVER `:8080` (occupied). Client on localhost = secure context. The
  tracked `ssbp` binary is always git-dirty (benign, never commit); `log/` + `rod-cli.yaml` + `rod/` +
  **`.smtc-cache/`** (SMTC daemon cache) are unrelated untracked files — never commit them.
- Transport/streaming seams: the v2 Phase-9 `stream.Sink` interface + the v4 `caps` negotiation are where a
  transport tier plugs in; `internal/server/websocket.go` (single-writer pump, `controlMessage`/`readLoop`/
  `writePump`; the DOM `caps.Dom`/`caps.DomDeflate` + `case "dom"`/`dom_resnapshot` forks), `internal/session`
  (`Session.Input`/`Send`/`SendFrameEnvelope`), `internal/input` (CDP `proto.Input*`), `web/client.js` +
  `web/dom-client.js`. The v6.1 DOM tier lives in `internal/dom/` + the `/proxy` egress files
  (`internal/server/{proxy,proxy_client,asset_cache,proxy_cookies,proxy_metrics}.go`) + `perf/domgate/`.
  Injected-JS mechanism: `Page.addScriptToEvaluateOnNewDocument` + go-rod `page.Expose`. Invariants +
  the Experimental DOM Transport narrative in `docs/ARCHITECTURE.md`; the navigational map in
  `.planning/codebase/MAP.md`.
- **v6.0/v6.1 rule: ADDITIVE-ONLY.** The DOM tier is added alongside the pixel Sinks; the pixel path stays the
  unchanged default; the DOM tier is branch-only and NOT merged to `main` until the merge-gate hardening lands.

## Session Continuity
Session 2026-07-09: ran anvil-new-milestone for v6.0. Committed the v5.0 ship (`2d4138f`). Co-driver chose a
**DOM-streaming feasibility POC** (serialize server-rendered DOM → inert HTML/CSS → stream mutations →
thin-client rebuild). Framing: rrweb-anchored, ADDITIVE-ONLY, fidelity-first / isolation-hardening deferred.

Session 2026-07-10 (v6.0 close + v6.1 kickoff): closed v6.0 early as a feasibility POC (HYBRID-ONLY; Phase 33
deferred as D6.0-1/D6.0-2). Then kicked off v6.1 (Speed, Robustness & Clipboard): REQUIREMENTS (14 reqs) +
ROADMAP (phases 34–38) + folded roadmap red-team. Phase 34 baseline built + committed (`1107fa6`); Phase 35
CONTEXT gathered + committed (`354f089`).

Session 2026-07-10/11 (anvil-autonomous — v6.1 phases 35–38 + close): the architect ran the autonomous driver
loop — per phase, an engineer build span (spawned fresh, context-isolated) then an INDEPENDENT fresh-context
qa gate that re-ran the FULL suite on BOTH build legs and adversarially re-derived the verdict from code.
All four build phases passed (`G-35/36/37/38-verify`). The qa spine caught three real bugs the build would
otherwise have shipped — F-35 (asset-cache revalidate `-race` data race), F-37 (DOM caps rung returned early
→ silently-dead DOM paste-in), F-38 (drift-recovery early-debounce dead path); the two correctness defects
(F-35, F-37) were driver-routed gap-closures with defending tests, the theoretical/low-value gaps (F-QA-36-1,
F-QA-38-1) consciously tracked not gold-plated. Measurement stayed loopback-valid + honest (qa mutation-proved
the REL-03 lock non-vacuous; sign-flip-proved the LOAD-03 loopback first-paint delta is noise). Milestone
close (co-driver said "run the full close"): independent security review (`tech_debt`, no CRITICAL/HIGH; 2
MEDIUM DoS levers → merge-gate), docs/ARCHITECTURE.md + MAP.md refresh, MILESTONE-AUDIT (verdict `complete`) +
MILESTONES v6.1 entry + ROADMAP all-[x]. Everything UNCOMMITTED. NEXT: co-driver commit + next-milestone
direction (new milestone, or the DOM-tier merge-gate hardening = INV-09/INV-10 + SEC-v6.1-1/2 + D6.0-1).
