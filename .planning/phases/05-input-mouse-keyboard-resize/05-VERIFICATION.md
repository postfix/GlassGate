---
phase: "05"
name: "Input (Mouse, Keyboard, Resize)"
author: qa
responsible: qa
artifact_kind: verification
status: locked
verdict: passed
parent_artifacts:
  - .planning/phases/05-input-mouse-keyboard-resize/05-01-PLAN.md
  - .planning/phases/05-input-mouse-keyboard-resize/05-01-SUMMARY.md
---

# Phase 5 Verification — Input (Mouse, Keyboard, Resize)

**Verdict: PASSED.** Independently verified by the architect (qa span) — re-ran the
integration tests against real headless Chromium.

## Checks

| Check | Result |
| --- | --- |
| `gofmt`/`go build`/`go vet` | clean |
| `go test ./... -race` | 7 pkg ok; race-clean |
| Click-lands (1:1 coords + mouse dispatch) | PASS `TestClickLands` — Down+Up at button coords → `document.title=="CLICKED"` |
| Typing (key events + Backspace) | PASS `TestTyping` — `"hello"`+Backspace → `"hell"` |
| Non-US text (insert_text) | PASS `TestTyping` — `InsertText("Привіт")` → value contains Cyrillic |
| Resize (viewport update + coord correctness) | PASS `TestResize` — `Resize(1024,900)` → innerWidth/Height 1024/900; post-resize click lands |
| Ctrl+L intercept (client.js) | confirmed by inspection — preventDefault + urlbar.focus+select on both keydown & keyup; not forwarded |
| Code review (keyboard.go) | pass — codeToVK map, modifier bitfield (Alt=1/Ctrl=2/Meta=4/Shift=8), Text for printables, InsertText for non-US, isPrintable guard |

## Success criteria (from CONTEXT) — all met
1. Click links/buttons + scroll via wheel, 1:1 coords — ✓
2. Type into fields; Enter/Backspace work; non-US via insert_text — ✓
3. Ctrl+L focuses local URL bar, not remote — ✓
4. Resize follows client size; coords correct after resize — ✓

## Records

```yaml
evidence:
  record_author: qa
  accountable_owner: qa
  evidence_producer: go test
  commissioned_by: qa
  id: E5-1
  subject_ref: phase-05-input-mouse-keyboard-resize
  kind: test
  issuance:
    kind: peer_authored
  warrant:
    kind: test_pass
    scope:
      - internal/input/integration_test.go
      - internal/input/input_test.go
    rationale: "real-Chromium click-lands + typing (incl. Cyrillic insert_text) + resize integration tests pass"
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: engineer
  id: G5-review
  kind: implementation_gate
  gates_subject: phase-05-input-mouse-keyboard-resize
  evaluator: anvil-code-reviewer
  verdict: pass
  status: accepted
  method:
    - "reviewed keyboard.go: codeToVK + modifier bitfield + Text-for-printables + InsertText for non-US"
    - "confirmed raw CDP proto (not page.Mouse/Keyboard) for 1:1 coords; DSF pinned to 1 on resize"
  evidence_refs:
    - E5-1
```

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G5-verify
  kind: phase_verification
  gates_subject: phase-05-input-mouse-keyboard-resize
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "go build/vet/test -race clean; click/typing/resize integration re-run green"
  evidence_refs:
    - E5-1
```

## Notes
- No gaps. Proceed to Phase 6 (Downloads).
- Process note: the first Phase 5 engineer subagent stalled re-reading code and was re-delegated with an action-forcing assignment; the retry delivered in 4m40s. Lesson logged for future delegations.