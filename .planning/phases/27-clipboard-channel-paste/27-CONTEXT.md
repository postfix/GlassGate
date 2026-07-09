---
author: architect
responsible: architect
emitted_at: 2026-07-09T18:00:00.000Z
phase: 27
artifact_kind: context
status: active
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/REQUIREMENTS.md
  - .planning/research/STACK.md
  - .planning/research/ARCHITECTURE.md
  - .planning/research/PITFALLS.md
  - .planning/codebase/MAP.md
  - docs/ARCHITECTURE.md
  - .planning/phases/26-invariant-reverification-leak-audit/26-VERIFICATION.md
phase_type: implementation
hard_bar: true
security_relevant: true
design_fork: true
---

# Phase 27: Clipboard Channel + Local→Remote Paste — Context

**Gathered:** 2026-07-09 (in-band, autonomous phase-runner). Requirements **CLIP-01, CLIP-02, CLIP-03,
CLIP-04, PASTE-01, PASTE-02**. The first v5.0 vertical slice: an additive `clipboard_paste`/`clipboard_content`
control-message pair + payload bound + `clipboard.enabled` config/caps flag + the `Session.ClipboardPaste`
seam, landing together with the local→remote paste a user can SEE (pasting local text into the isolated site
fires the site's OWN `paste` handler, `isTrusted:true`).

**This phase carries a mandatory PRE-BUILD design-fork gate (CLIP-04, folded red-team BLOCKER-2).** The
seed-based paste mechanism is empirically proven for a *single* browser context (`STACK.md`), but the
load-bearing assumption it never exercised — that **shared-mode** incognito `BrowserContext`s (the DEFAULT
isolation: N contexts in one Chromium process) have **independent clipboard buffers** — was verified in-band
BEFORE any seed-path code was written. **The gate FIRED: the shared-mode process has a single, process-global
clipboard buffer.** Per the fork protocol this halts the build; the seed path MUST NOT ship under shared
isolation until the architect resolves the fork. See **§ CLIP-04 gate result** below.

<domain>
## Phase Boundary

This phase adds a bidirectional-*capable* channel and the local→remote paste direction only (copy is Phase 28).
It rides the three existing input seams — client capture (`web/client.js`), the WS control channel
(`internal/server/websocket.go`), and the CDP dispatch boundary (`internal/input` / `internal/browser`) — and
introduces no new subsystem (`.planning/research/ARCHITECTURE.md`). It is `security_relevant` (touches CDP
permissions, script/keystroke injection, the WS write path, per-session state) and a `hard_bar` phase.

## The phase contract (what must be TRUE)

1. **CLIP-01 — additive control-message pair + caps flag.** `clipboard_paste{text}` (C→S) decoded in the
   `readLoop` `switch` and dispatched INLINE (never writes the socket); `clipboard_content{text}` (S→C) pushed
   via `session.Send` through the single write pump (invariant #1 holds under `-race`). No protocol bump
   (unknown-type tolerance preserved). The `caps` handshake advertises an additive `clipboard` bool and the
   client **gates ALL local-clipboard access on it** (folded MINOR-3).
2. **CLIP-02 — payload bound, both directions, ≤ `SetReadLimit(1<<20)`.** A hard cap (pinned at plan-time,
   e.g. 256 KiB) enforced client-side before send AND server-side on the push; over-cap truncates/drops with a
   log, never wedges the socket.
3. **CLIP-03 — `clipboard.enabled` config/CLI knob, default true.** Disabled ⇒ no grant, no hook, no clipboard
   message honored, `clipboard:false` in caps — the v1–v4 no-clipboard posture is byte-for-byte unchanged. No
   per-transfer UI in either state.
4. **CLIP-04 — shared-mode clipboard-buffer isolation gate (PRE-BUILD).** Confirmed two incognito contexts in one
   shared-mode process share ONE process-global clipboard buffer. **← GATE FIRED → RESOLVED (co-driver Option 1, § Fork resolution): clipboard active only under `browser.isolation=process`; inert + `clipboard:false` under shared.**
5. **PASTE-01 — client capture, gesture-driven, SOLE paste driver (folded BLOCKER-1).** `web/client.js` captures
   the paste gesture, `readText()`s the local clipboard, sends one `clipboard_paste{text}`; event-driven only;
   gated on `caps.clipboard`; asserts `isSecureContext` + `navigator.clipboard` and degrades loudly. When
   clipboard is enabled the keydown handler SUPPRESSES the forwarded `key_down` for the paste combo (Ctrl/Cmd+V)
   so the page sees ONLY the server's post-seed Ctrl+V — and it MUST NOT suppress Ctrl+C.
6. **PASTE-02 — server injects a REAL, dedicated paste.** `Session.ClipboardPaste(text)` (mirror of
   `Session.Input`, nil/closed-safe, never touches the socket) → `Browser.setPermission` clipboard-read+write
   scoped to the session's `BrowserContextID` → `Runtime.evaluate`→`writeText` seed → a **dedicated Ctrl+V**
   (`WindowsVirtualKeyCode=0x56`, `Code="KeyV"`, **NO `Text`** on the ctrl-modified keydown, Control-down→V-down
   +keyups) — NOT the printable-key `KeyDown` path (folded MAJOR-2). The E2E clicks-to-focus a paste-intercepting
   target (contenteditable/SPA) first (folded MINOR-4): one client Ctrl+V ⇒ exactly ONE page `paste`
   (`isTrusted:true`) carrying the seeded text. `Input.insertText` is the documented editable-field fallback.

## Invariants that MUST be preserved (re-verified, not assumed)

- **#1 single-writer WS** (`docs/ARCHITECTURE.md`): C→S runs inline in `readLoop` (no write); S→C serializes
  through the one `writePump` via `session.Send` (`-race`).
- **#5 per-session isolation** (shared vs process) — **including the clipboard *buffer* itself (CLIP-04):** no
  session may observe another's seeded clipboard. **This is exactly the invariant the gate found VIOLATED under
  the default (shared) isolation.**
- **#7 UI-01 no target HTML in the client DOM:** the client writes received clipboard via `writeText` only,
  never `innerHTML`/DOM.
- **#3 SSRF guard / #4 download quarantine:** clipboard adds no navigation/fetch and is text-only + size-capped
  → not a file-exfil path.
- **#11 encrypted persistence unchanged:** clipboard text is ephemeral — never captured into the store, never
  logged.
- **Wire budget** (O26-B context): every payload obeys the CLIP-02 cap within the 1 MiB `SetReadLimit(1<<20)`
  contract, both directions. **Both build legs** (`go build` + `CGO_ENABLED=0 go build`) compile + run the
  pure-CDP path.

### Grounded seam facts (verified against HEAD, 2026-07-09 — re-confirm any symbol you edit)

- **Caps handshake:** `internal/server/websocket.go` `type caps struct` (`:33-43`; fields `Binary/Base64/WebRTC/
  Tile`) advertised on connect via `sess.Send(caps{…})` in `handleWS` (`:101-107`), BEFORE the status message.
  Adding `Clipboard bool` is additive/forward-compatible (same discipline as `Tile`).
- **Control decode + dispatch:** `type controlMessage struct` (`:318-356`, already carries `Text string`);
  `readLoop` `switch msg.Type` (`:383-459`); input cases dispatch inline (`:397-429`) and never write the socket.
- **Session send + seam:** `Session.Send(v any)` (`internal/session/session.go:222-243`) enqueues onto the
  single-writer mailbox. `Session.Input(ev)` (`internal/session/input.go:12-27`) is the mirror to replicate for
  `Session.ClipboardPaste` — `s.Touch()`, nil-page no-op, forwards to `internal/input`, never touches the WS.
- **Context scoping for the grant:** `Session.Browser` is the incognito `*rod.Browser` in shared mode;
  `Session.Browser.BrowserContextID` is the per-session context id (`""` in process mode = default context).
  Mirror `internal/browser/downloads.go` `downloadBehaviorCtx` (`:27-41`) which scopes `BrowserContextID` on the
  CDP call — the exact pattern PASTE-02's grant must follow.
- **Dedicated Ctrl+V:** `internal/input/keyboard.go` `KeyDown` (`:59-73`) sets `Text = key` for printable keys
  (`isPrintable`, `:96-105`) and `WindowsVirtualKeyCode = vkForCode(code)` (0 for unknown codes). A printable
  `'v'` therefore inserts a literal character, NOT the paste accelerator (folded MAJOR-2) — PASTE-02 needs a
  NEW dispatch helper setting `WindowsVirtualKeyCode=0x56`, `Code="KeyV"`, `Modifiers=Ctrl(2)`, **no `Text`**.
- **Grant symbols (go-rod v0.116.2):** `proto.BrowserSetPermission{Permission:*BrowserPermissionDescriptor{Name},
  Setting:BrowserPermissionSettingGranted, BrowserContextID}` (`lib/proto/browser.go:222-243,160-182,146-158`);
  `page.Eval(js, args…)` awaits the promise + returns by value (`page_eval.go:118`); `proto.
  EmulationSetFocusEmulationEnabled{Enabled}` (`emulation.go:307`) is optional focus hardening.
- **Client seams:** `send()` (`web/client.js:778`), `ws.onmessage`→`handleMessage` `switch` (`:177-214`),
  `handleCaps` (`:274-305`), `document` `keydown`/`keyup` forwarding (`:866-889`). No read limit on the browser
  WS (`ws.binaryType="arraybuffer"`, uncapped — MAP.md O26-B), so the server caps its push explicitly.
- **Config:** `internal/config/config.go` `Config` (`:43-55`) + `Defaults()` (`:247-345`) + `Load` flag/YAML
  overlay (`:352-561`); the `UIConfig`/`MetricsConfig` bool pattern + `fs.Bool` + `fs.Visit` overlay is the
  model for a default-true `clipboard.enabled`.

## § CLIP-04 gate result — **process-global-FORK** (measured, not assumed)

**Verdict: FORK.** In shared isolation the Chromium process exposes ONE clipboard buffer to ALL incognito
`BrowserContext`s: a paste seeded into session A's context is readable — and is *overwritten* — from session B's
context. This is a direct cross-session leak of the clipboard **buffer** (INV-07 / invariant #5), so the
seed-based paste is unsafe under the DEFAULT isolation.

**Method (durable gate, `requireChromium` skip-guarded):**
`internal/browser/clipboard_isolation_test.go` — one shared-mode process (`browser.NewShared`), two incognito
contexts (`Shared.NewSession` ×2, verified distinct non-empty `BrowserContextID`s), a blank secure-context page
served on loopback `127.0.0.1` (`httptest`, `AllowPrivateTargets` for the probe only), per-context clipboard
grant (`Browser.setPermission{clipboard-read,clipboard-write, BrowserContextID}`), focus emulation on both pages,
then DISTINCT `writeText` seeds A=`GG-SECRET-A`, B=`GG-SECRET-B`, and a `readText` of each.

**Evidence (executed on this host, headless Chromium 149.0.7827.196, 2026-07-09):**
```
$ go test -run TestClipboardBufferIsolation -v -p 1 ./internal/browser/
--- PASS: TestClipboardBufferIsolationAcrossSharedContexts (1.26s)
    CLIP-04 RESULT: process-global-FORK — context A read context B's value "GG-SECRET-B" after A
    seeded "GG-SECRET-A"; the shared-mode process has a SINGLE clipboard buffer shared across
    incognito contexts (a cross-session leak for the seed-based paste).
--- PASS: TestClipboardBufferIsolationProcessMode (2.42s)
    CLIP-04 process-mode: ISOLATED — dedicated Chromium processes have independent clipboard
    buffers (process A read its own "GG-PROC-A" after B seeded "GG-PROC-B"). Fork option 1
    (confine clipboard to browser.isolation=process) is empirically viable.
```
(The gate is a MEASUREMENT gate — Phase-11/21 precedent — so it RECORDS the verdict via `t.Logf` and stays green;
it hard-fails only on a broken probe. It is the durable regression guard the resolution + INV-07 will build on.)

**Interpretation.** The buffer is the headless in-process clipboard (`ui::Clipboard`), which Chromium does NOT
partition by `BrowserContext` (confirms red-team B2). Origin is irrelevant (the OS clipboard is system-global by
design; both probe pages were same-origin, but a cross-origin variant would behave identically). Separate OS
processes DO get independent in-process clipboards (process-mode probe: ISOLATED), which is the empirical basis
of fork option 1.

## The design fork (architect decision — this phase does NOT pick one)

Per the CLIP-04 contract, a process-global result triggers a fork resolved in discuss-phase-27. The three options
(and their measured bearing):

1. **Confine clipboard to `browser.isolation=process`; degrade/refuse in shared.** Advertise `clipboard:true`
   only when `browser.isolation == "process"` (or when a single session is live); in shared mode advertise
   `clipboard:false` and no-op the seed. **Empirically viable** — the process-mode probe proved dedicated
   processes have independent buffers. *Cost:* the DEFAULT (shared) deployment loses clipboard, contradicting
   "transparent, on by default"; couples a v5.0 feature to a v3.0 isolation choice; the co-driver would decide
   whether to flip the default isolation to `process` for clipboard users (raising the shared-mode crash-blast
   trade-off again).
2. **Clear + re-seed the buffer around each paste (serialize under a per-process clipboard mutex).** Treat the
   single buffer as a shared resource: take a process-wide lock, seed → dispatch Ctrl+V → (optionally) clear,
   release — so no other session observes the transient seed. *Cost:* a genuinely concurrent copy in session B
   racing A's paste window is still exposed unless fully serialized; adds a per-process critical section on a hot
   path; "clear" has no ordering guarantee vs the site's async `readText`; correctness under `-race` +
   concurrency needs its own proof. Keeps clipboard on in shared mode (preserves transparency) if the race is
   provably closed.
3. **Partition the buffer per session (find a CDP/profile mechanism that isolates the async clipboard per
   context).** Investigate whether a per-context flag, a per-context `Storage`/permission scoping, or a
   different capture point avoids the shared `ui::Clipboard` entirely. *Cost:* NOT demonstrated to exist in
   Chromium 149 (the shared-buffer result suggests none is exposed via CDP today); highest research risk; may
   collapse back into option 1 or 2.

**Not to be decided here.** Each option changes the milestone's transparency contract and/or the isolation model
differently; the choice is the co-driver's (mirrors the v3.0 isolation-fork resolution). INV-07 (Phase 30) will
assert whichever guarantee is chosen — buffer partition AND per-context permission scoping — explicitly.

## Fork resolution (co-driver, 2026-07-09) — Option 1: clipboard = process-isolation only

**Ratified: Option 1.** Clipboard is active **only when `browser.isolation == "process"`** (dedicated Chromium
process per session → independent clipboard buffers, empirically proven ISOLATED by the process-mode probe). Under
the DEFAULT `shared` isolation (kept as the default) — or when `clipboard.enabled=false` — clipboard is **inert**:
`caps.clipboard=false`, NO `Browser.setPermission` grant, NO seed, NO paste dispatch, and (Phase 28) NO copy hook,
so the client never touches `navigator.clipboard`. This provably preserves INV-07 (no seed ever enters the shared
process-global buffer). Options 2 (clear+re-seed) and 3 (partition) were rejected: option 2 cannot close the leak
against a malicious co-tenant page polling its OWN `readText` during the seed→Ctrl+V window (our mutex cannot lock
the pages' JS reads); option 3 is not demonstrated to exist in Chromium 149.

**Effective clipboard = `clipboard.enabled && browser.isolation == "process"`.** Concretely for the build:
- **Caps:** advertise `clipboard:true` iff effective-clipboard; else `clipboard:false`.
- **CLIP-03:** `clipboard.enabled` (default true) remains the operator knob, GATED by the isolation mode. On
  startup, if `clipboard.enabled && isolation=="shared"`, log a clear one-line notice that clipboard is disabled
  under shared isolation (process-global buffer / INV-07) and how to enable it (`browser.isolation: process`).
  No per-transfer UI either way.
- **PASTE-02 / server:** the grant + seed + dedicated Ctrl+V run only when effective-clipboard; a `clipboard_paste`
  arriving while ineffective is a logged no-op (defensive — the caps flag already stops a conformant client).
- **INV-07 (Phase 30):** asserts (a) process mode = isolated buffers (the existing process-mode probe), and (b)
  shared mode = clipboard inert (no grant/hook/message honored → nothing to leak). The CLIP-04 gate test stays as
  the durable regression guard.
- **Default isolation stays `shared`** (co-driver: not flipped) — so clipboard is OFF out-of-the-box; an operator
  opts in via `browser.isolation: process`. Honest, documented tradeoff (resource-efficient shared vs
  clipboard-capable process), recorded for the milestone audit + the INV-08 security note.

## In scope (3 plans — UNBLOCKED, fork resolved: Option 1)

- **27-01** channel foundation (`clipboard_paste`/`clipboard_content` pair + `Session.ClipboardPaste` seam +
  `clipboard.enabled` config default-on + `clipboard` caps flag + payload bound; single-writer preserved; both
  legs). The caps-advertise rule encodes effective-clipboard (`clipboard.enabled && isolation=="process"`).
- **27-02** the CLIP-04 gate + its recorded result — **DONE** (this CONTEXT + the probe test; verdict FORK, resolved Option 1).
- **27-03** client SOLE-paste-driver + server per-context grant + seed + dedicated Ctrl+V + E2E — **UNBLOCKED under
  Option 1:** the seed path runs only under process isolation; the E2E uses `browser.isolation=process`. A
  shared-mode session advertises `clipboard:false` and the client never seeds/pastes.

## Out of scope
- Copy direction (COPY-01/02, Phase 28); normalization + echo guard (NORM, Phase 29); the milestone security
  gate + pastejacking-residual record (INV-07/08, Phase 30).
- Rich-HTML / image clipboard, DLP/policy, confirmation dialogs, OS-clipboard binaries, polling (all milestone
  Out of Scope).
- **Picking the fork resolution** — architect/co-driver decision (discuss-phase-27).

## The bar (hard)
- CLIP-04 empirically settled BEFORE the seed path ships — **met** (FORK recorded, seed path not built).
- On GO the six criteria above all TRUE with real code + tests, both build legs green, touched-package `-race`
  green, the `requireChromium` paste E2E green — **not reached** (fork halted the build).
- Every preserved invariant (#1/#3/#4/#5/#7/#11 + wire budget + no-echo seam) re-verified, not assumed.
- A typed `gate_result` (design_fork) recorded (below); the resolution feeds INV-07.
</domain>

## Records

```yaml
gate_result:
  record_author: engineer
  accountable_owner: architect
  id: G-27-clip04-buffer-isolation
  kind: pre_build_design_gate
  gates_subject: phase-27-clipboard-seed-path-under-shared-isolation
  evaluator: internal/browser/clipboard_isolation_test.go (requireChromium, headless Chromium 149.0.7827.196)
  verdict: design_fork
  status: resolved
  method:
    - "shared mode: NewShared -> 2 incognito BrowserContexts (distinct non-empty BrowserContextIDs) -> per-context Browser.setPermission clipboard-read+write -> writeText A=GG-SECRET-A, B=GG-SECRET-B -> readText each"
    - "RESULT process-global-FORK: context A read B's value (GG-SECRET-B) -> ONE process-global clipboard buffer shared across incognito contexts -> cross-session buffer leak; seed-based paste UNSAFE under default (shared) isolation (confirms red-team B2)"
    - "process mode control: 2 dedicated Chromium processes -> ISOLATED (A read its own value) -> fork option 1 (confine to browser.isolation=process) is empirically viable"
  finding:
    id: F-27-1
    requirement: CLIP-04
    severity: blocker
    title: Shared-mode incognito BrowserContexts share ONE process-global clipboard buffer
    detail: >
      Headless Chromium 149 does not partition its in-process clipboard (ui::Clipboard) by BrowserContext.
      A paste seeded into session A's context is readable and overwritable from session B's context in the
      same shared process. The seed-based paste (PASTE-02) would leak/expose one session's clipboard to
      another under the DEFAULT (shared) isolation.
  resolution_options:  # architect/co-driver decision; this phase does NOT pick
    - "confine clipboard to browser.isolation=process; advertise clipboard:false + no-op seed in shared (option 1, empirically viable)"
    - "clear+re-seed the buffer around each paste under a per-process clipboard mutex (option 2, needs a race-closure proof)"
    - "partition the buffer per session via a CDP/profile mechanism (option 3, not demonstrated to exist in Chromium 149)"
  decision: option-1-process-isolation-only
```

```yaml
decision:
  record_author: architect
  accountable_owner: architect
  id: D-27-clip04-fork
  gates_subject: G-27-clip04-buffer-isolation
  evaluator: co-driver
  decided_at: 2026-07-09T18:30:00.000Z
  choice: option-1-process-isolation-only
  statement: >
    Clipboard is active only when browser.isolation == "process" (independent per-process buffers, proven
    ISOLATED). Under the default shared isolation (kept default) or clipboard.enabled=false, clipboard is inert:
    caps.clipboard=false, no grant, no seed, no paste, no copy hook — provably preserving INV-07. Options 2/3
    rejected (option 2 cannot lock a malicious page's own readText; option 3 not demonstrated in Chromium 149).
  effective_rule: clipboard.enabled && browser.isolation == "process"
  consequences:
    - "shared mode (default) advertises clipboard:false; operator opts in via browser.isolation: process"
    - "startup logs a notice when clipboard.enabled && isolation==shared"
    - "INV-07 asserts process=isolated + shared=inert; documented tradeoff for the milestone audit + INV-08"
```

*Phase: 27-clipboard-channel-paste*
