---
phase: "27"
plan: "27-02"
name: Clipboard Channel + Local→Remote Paste — CLIP-04 pre-build gate + design-fork halt
subsystem: clipboard-channel / browser-isolation
tags:
  - CLIP-04
  - design-fork
  - BLOCKER-2
  - clipboard
  - shared-isolation
  - pre-build-gate
author: engineer
responsible: architect
artifact_kind: summary
status: locked
completed: 2026-07-09
parent_artifacts:
  - .planning/phases/27-clipboard-channel-paste/27-CONTEXT.md
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/STACK.md
---

# Phase 27 — SUMMARY (CLIP-04 pre-build gate → design_fork)

**Verdict: DESIGN_FORK.** The mandatory CLIP-04 pre-build buffer-isolation gate was run FIRST, before any
seed-path code, exactly as the fork protocol requires. **The gate FIRED:** in shared isolation (the DEFAULT,
`browser.isolation=shared`) two incognito `BrowserContext`s in one Chromium process share ONE process-global
clipboard buffer — a paste seeded into session A's context is readable and overwritable from session B's
context. This is a cross-session leak of the clipboard **buffer** (INV-07 / invariant #5), so the seed-based
paste (PASTE-02) is **unsafe under the default isolation**. Per protocol the build was **halted**: the seed
path was NOT implemented; no channel/config/caps/client code was written. Routed UP to the architect; the
resolution (one of three options) is a co-driver decision (discuss-phase-27), not one this phase picks.

## What was done (gate-first, then STOP)

### CLIP-04 gate (roadmap plan 27-02) — DONE, verdict FORK
`internal/browser/clipboard_isolation_test.go` (**new**, `package browser`, `requireChromium` skip-guarded) —
a durable MEASUREMENT gate (Phase-11/21 measure-first precedent), the twin of the production grant PASTE-02
would perform:

- **`TestClipboardBufferIsolationAcrossSharedContexts`** — one shared process (`browser.NewShared`), two
  incognito contexts (`Shared.NewSession` ×2; asserts distinct non-empty `BrowserContextID`s = the isolation
  boundary), a blank **secure-context** page on loopback `127.0.0.1` (`httptest`; `AllowPrivateTargets` for the
  probe only), per-context clipboard grant (`Browser.setPermission{clipboard-read,clipboard-write,
  BrowserContextID}`), focus emulation on both pages, then DISTINCT `writeText` seeds A=`GG-SECRET-A`,
  B=`GG-SECRET-B` and a `readText` of each. **Result: A reads B's value ⇒ process-global buffer ⇒ FORK.**
- **`TestClipboardBufferIsolationProcessMode`** — complementary measurement for fork option 1: two dedicated
  Chromium **processes** (`browser.Launch` ×2). **Result: ISOLATED** (each process reads its own value) ⇒
  confining clipboard to `browser.isolation=process` is empirically viable.

The gate RECORDS its GO/FORK verdict via `t.Logf` and stays green (it hard-fails only on a broken probe), so
the suite is not left red while the fork is unresolved — the measure-first discipline. It is the durable
regression guard the chosen resolution and INV-07 (Phase 30) will build on.

### Discuss artifact — `27-CONTEXT.md`
Authored with `phase_type: implementation`, `hard_bar: true`, `security_relevant: true`, `design_fork: true`.
States the six-criterion phase contract, cites the preserved invariants (#1 single-writer, #3 SSRF, #4 DL,
#5 isolation incl. the buffer, #7 UI-01, #11 persistence, the wire budget), grounds every centerpiece seam
symbol against HEAD, records the CLIP-04 gate result + evidence, and documents the three fork options WITHOUT
picking one. Carries the `gate_result: design_fork` record.

### NOT done (correctly — the fork halts the build)
Per the CLIP-04 fork protocol ("STOP. Do NOT implement the seed path."): **no** `clipboard_paste`/
`clipboard_content` wire pair, **no** `Session.ClipboardPaste` seam, **no** `clipboard.enabled` config/CLI/caps
flag, **no** dedicated-Ctrl+V dispatch, **no** `web/client.js` capture/sole-driver changes, **no** paste E2E.
Roadmap plans **27-01** (channel foundation) and **27-03** (client+server paste + E2E) are **BLOCKED**: the
seed path is the exact code the fork forbids under shared isolation, and 27-01's caps-advertise rule + the
seam's grant behavior depend on the chosen resolution. They resume after the fork is resolved.

## Evidence (exact commands + results)

```
$ go test -run TestClipboardBufferIsolation -v -p 1 ./internal/browser/
--- PASS: TestClipboardBufferIsolationAcrossSharedContexts (1.26s)
    CLIP-04 RESULT: process-global-FORK — context A read context B's value "GG-SECRET-B" after A
    seeded "GG-SECRET-A"; the shared-mode process has a SINGLE clipboard buffer shared across
    incognito contexts (a cross-session leak for the seed-based paste).
--- PASS: TestClipboardBufferIsolationProcessMode (2.42s)
    CLIP-04 process-mode: ISOLATED — dedicated Chromium processes have independent clipboard
    buffers ... Fork option 1 (confine clipboard to browser.isolation=process) is empirically viable.
ok  github.com/postfix/GlassGate/internal/browser
```
- `gofmt -l internal/browser/clipboard_isolation_test.go` → clean (no output).
- `go vet ./internal/browser/` → OK; `CGO_ENABLED=0 go vet ./internal/browser/` → OK (pure-CDP, both legs).

## Files changed
- **`internal/browser/clipboard_isolation_test.go`** (new) — the CLIP-04 durable gate (2 tests + 3 helpers).
- **`.planning/phases/27-clipboard-channel-paste/27-CONTEXT.md`** (new) — discuss artifact + fork record.
- **`.planning/phases/27-clipboard-channel-paste/27-01-SUMMARY.md`** (new) — this summary.
- No production code touched; no commit (co-driver drives commits).

## The design fork (routed to the architect — NOT decided here)

1. **Confine clipboard to `browser.isolation=process`; degrade/refuse (advertise `clipboard:false`, no-op seed)
   in shared.** Empirically viable (process-mode probe ISOLATED). Cost: the DEFAULT shared deployment loses
   clipboard (contradicts "transparent, on by default"); couples v5.0 to the v3.0 isolation choice.
2. **Clear + re-seed the buffer around each paste under a per-process clipboard mutex.** Keeps clipboard on in
   shared mode IF the race is provably closed. Cost: hot-path critical section; a concurrent copy racing the
   paste window needs full serialization + a `-race`/concurrency proof; "clear" has no ordering guarantee vs the
   site's async `readText`.
3. **Partition the buffer per session via a CDP/profile mechanism.** Cleanest if it exists — but NOT
   demonstrated in Chromium 149 (the shared-buffer result suggests none is exposed via CDP); highest research
   risk; may collapse into option 1/2.

INV-07 (Phase 30) will assert whichever guarantee is chosen (buffer partition AND per-context permission
scoping) explicitly.

## Proposed typed gate_result

```yaml
gate_result:
  phase: "27"
  plan: "27-02"          # the CLIP-04 gate plan; the build plans (27-01/27-03) are blocked
  verdict: design_fork
  basis: >
    CLIP-04 pre-build gate run first (measure-first): shared-mode incognito BrowserContexts share ONE
    process-global clipboard buffer (context A read context B's seeded value) -> cross-session buffer leak
    -> the seed-based paste is unsafe under the DEFAULT (shared) isolation. Process-mode is isolated (option
    1 viable). Build halted per protocol; seed path NOT implemented. Three resolution options documented,
    none chosen. Requires an architect/co-driver design decision before the phase resumes.
  finding: F-27-1  # shared-mode process-global clipboard buffer (see 27-CONTEXT gate_result)
  decision: deferred_to_architect
```

*Phase: 27-clipboard-channel-paste*
