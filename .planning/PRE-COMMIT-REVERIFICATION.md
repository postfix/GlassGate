---
author: qa
responsible: qa
artifact_kind: verification
scope: pre-commit-reverification
subject: uncommitted working tree (Phase 25 + Phase 26 + v4.0 close artifacts)
emitted_at: 2026-07-08T17:10:00.000Z
status: passed_with_debt
verdict: pass_with_debt
parent_artifacts:
  - .planning/phases/25-measured-comparison-default-decision/25-VERIFICATION.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-VERIFICATION.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-01-SUMMARY.md
  - .planning/phases/25-measured-comparison-default-decision/25-01-SUMMARY.md
  - .planning/phases/25-measured-comparison-default-decision/25-02-SUMMARY.md
---

# Pre-commit re-verification — uncommitted tree (Phase 25 + 26)

**Verdict: PASS_WITH_DEBT.** Independent re-verification requested by the co-driver before committing
the v4.0 working tree. I re-ran the full suite from a clean cache on this machine (did NOT trust the
prior VERIFICATIONs or SUMMARYs), reproduced the one residual finding bit-for-bit, and spot-confirmed
the load-bearing claims at source. The uncommitted tree is green, correct, and safe to commit. The single
residual — **O26-B** — remains accepted v4.1 tracked debt (unchanged); this re-verification **corroborates**
the prior `G-26-verify` (pass_with_debt), it does not supersede or overturn it.

## Scope re-verified (git-scoped code, not planning noise)

Code/test deliverables in the uncommitted tree:
- **Phase 25** — `perf/cmd/tilecompare/` harness + committed baseline `perf/tile-comparison.{json,md}`;
  tile-as-default flip in `internal/config/config.go` + `configs/ssbp.yaml` + `cmd/ssbp/main.go`; 6
  reconciled test files (transport pins).
- **Phase 26 (A–E)** — new: `internal/session/invariant_reverify_tile_test.go`,
  `internal/server/video_mode_reap_test.go`, `internal/session/leak_matrix_tile_test.go`,
  `internal/server/video_mode_client_test.go`; modified: `internal/tile/envelope_test.go` (+`envelope.go`),
  `internal/session/spec20_regression_test.go`, `web/client.js` (`__ggVideoMode` telemetry).
- Other modified non-test code: `internal/browser/navigation.go`, `internal/persistence/sqlite.go`,
  `internal/server/websocket.go`, `internal/tile/envelope.go` — all exercised by the green suite.
- Excluded from concern (per RESUME conventions): `ssbp` (build artifact, always dirty), `log/`,
  `rod-cli.yaml` (unrelated untracked).

## Acceptance handshake — PASS
Inputs complete and consistent: a SUMMARY exists for every PLAN (25-01, 25-02, 26-01); PLAN↔SUMMARY
consistent; every SUMMARY-claimed new test symbol exists on disk with a real body
(`TestFullFrameEnvelopeWithinReadLimitLargeViewports`, `TestVideoModeDetectorGoroutineReaped`,
`TestTileSessionChromiumReclamation`, `TestInvariantReverifyTile{SingleWriterMailbox,FullFrameReadLimit,WebRTCHandoffPreservesWSFallback}`,
`TestSpec20RegressionTileDefault`, `TestVideoModeClientDisplaySwitch`). No phantom claims.

## Re-run evidence (commands I ran this session; clean cache)

```
$ go clean -testcache && go test -race -p 1 ./...        # CGO LEG
  → 18 packages ok, 11 no tests; 0 FAIL, 0 DATA RACE, 0 panic (362s wall incl. nocgo+builds)
    real browser runs executed (not skipped): internal/tile 75.5s, internal/session 60.2s,
    internal/server 25.9s, internal/browser 10.8s, internal/webrtc 7.2s
$ CGO_ENABLED=0 go test -p 1 ./...                        # NOCGO LEG
  → 17 packages ok, 12 no tests (one fewer = internal/vp8, cgo-gated); tile 5.6s cgo-free stream
$ go build ./... && CGO_ENABLED=0 go build ./...          # BOTH LEGS
  → BUILD_OK
```
Package tails match the prior 26-VERIFICATION within run-to-run timing variance; deterministic
outputs (bytes/SSIM/O26-B numbers) match exactly.

## O26-B reproduced bit-for-bit (my run)
```
$ go test -run TestFullFrameEnvelopeWithinReadLimitLargeViewports -v ./internal/tile/
  1366x768 : 18 tiles, payload=319.1 KiB   ✅
  1920x1080: 40 tiles, payload=632.4 KiB   ✅
  2560x1440: 60 tiles, payload=1113.8 KiB  → BREACH +89.8 KiB   (FINDING O26-B)
  3840x2160: 135 tiles, payload=2506.4 KiB → BREACH +1482.4 KiB (FINDING O26-B)
--- PASS (0.62s)
```

## Independent source confirmations (goal-backward, not SUMMARY-trusted)
- **Config flip real** — `internal/config/config.go:274` `Transport: "tile"` is the shipped default;
  `configs/ssbp.yaml` agrees. `TestSpec20RegressionTileDefault:139` fatal-guards this.
- **O26-B crux (the SUMMARY's one overstatement) confirmed** — `websocket.go:78` `SetReadLimit(1<<20)`
  is the SERVER's cap on **uplink** messages read FROM the client (comment `:77`), not a downlink frame
  cap. The shipping browser (`web/client.js:133` `new WebSocket`, `arraybuffer`) sets no application read
  limit. So the breach binds only the Go test-client/spec contract — the browser does NOT desync. Prior qa
  already caught this and routed the wording correction UP; I independently confirm it at source.
- **B test non-vacuous** — `envelope_test.go:306-317` hard-`Errorf`s Meta at every viewport and Payload
  ≤1080p; `:323-329` records the >1080p breach via loud `t.Logf` (measure + route, no force-green, no cap).
- **E hook UI-01-safe** — `client.js:530-531` `__ggVideoMode` is bounded scalars, no DOM injection.

## Correlation vs SUMMARY claims
All claims correlate. The only discrepancy is the already-known, already-routed one: 26-01-SUMMARY's
finding `impact` says "the client Read fails and the connection desyncs" — overstated; corrected by the
prior 26-VERIFICATION §O26-B and STATE tracked item #2. Not a new gap; a documentation-wording correction
carried to O26-B remediation. No code defect.

## Carried, non-blocking (unchanged by this re-verification)
- **O26-B** — accepted v4.1 tracked debt (chunked-manifest remediation preferred). Real INV-05 wire-budget
  breach ≥1440p; not a shipping-browser functional break.
- Two doc-wording corrections tied to O26-B (finding `impact`; `websocket.go:71-74` / `envelope.go:53-54`
  comment imprecision) — cosmetic, fix when O26-B is addressed.

## Records

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G-v4.0-precommit-reverify
  kind: phase_verification
  gates_subject: uncommitted-working-tree-phase-25-26
  evaluator: qa
  verdict: pass_with_debt
  status: accepted
  remediation_owner: architect
  method:
    - "go clean -testcache && go test -race -p 1 ./... -> 18 pkgs ok, 0 FAIL/RACE/panic; real browser tests executed"
    - "CGO_ENABLED=0 go test -p 1 ./... -> 17 pkgs ok (vp8 cgo-gated); cgo-free tile stream green"
    - "both build legs BUILD_OK"
    - "O26-B reproduced bit-for-bit (319/632/1114/2506 KiB @ 768p/1080p/1440p/2160p)"
    - "config tile-default, SetReadLimit-is-uplink crux, __ggVideoMode UI-01 safety, all claimed test symbols confirmed at source"
```

```yaml
finding:
  record_author: qa
  accountable_owner: architect
  id: O26-B
  subject_ref: internal/tile/envelope.go
  finder: qa
  kind: implementation_defect
  severity: medium
  statement: >
    Worst-case full-frame tile envelope breaches the client SetReadLimit(1<<20) at >=2560x1440 —
    re-confirmed bit-for-bit this session: Payload 1113.8 KiB (2560x1440, +89.8) / 2506.4 KiB
    (3840x2160, +1482.4); fits <=1920x1080 (632.4 KiB). Binds the Go test-client/spec contract only;
    the shipping browser (web/client.js:133) sets no read limit and composites without desync.
    Accepted v4.1 tracked debt; preferred remediation is a chunked multi-envelope manifest.
  disposition: accepted
```

*Pre-commit re-verification of the v4.0 uncommitted tree — qa, 2026-07-08.*
