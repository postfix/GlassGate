---
phase: close
name: v1.0 POC Security Review
author: security-engineer
responsible: security-engineer
artifact_kind: security-report
status: locked
verdict: pass_with_debt
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/phases/03-navigation-ssrf-safety/03-VERIFICATION.md
  - .planning/phases/06-downloads/06-VERIFICATION.md
  - SPEC.md
---

# Milestone Security Review — GlassGate v1.0 POC

**Verdict: PASS_WITH_DEBT.** The POC meets its stated security posture (SPEC §4:
localhost/trusted-network, anonymous sessions, not a production boundary). One
accepted, documented residual (SSRF rebinding TOCTOU) tracked as security debt for
future hardening (SPEC §22).

## Findings

### F1: SSRF rebinding TOCTOU — ACCEPTED DEBT (medium)
**What:** The browser-path SSRF guard (Rod HijackRequests, Phase 3) resolves the host
and blocks private/metadata IPs, but Chromium re-resolves at connect time and may
reach a different IP (DNS rebinding). Common vectors (literal private IP, hostname→
private, metadata, redirect-to-private, private sub-resource) are blocked — proven
adversarially.
**Risk:** medium (a determined adversary with a rebinding DNS setup could reach a
private target from the server-side browser).
**Disposition:** accepted — SPEC §7 explicitly states the POC is not a production
security boundary; SPEC §22 lists container/netns isolation as future work.
**Remediation (future):** resolve-and-dial proxy or per-session netns (SPEC §22).

### F2: WebSocket origin check disabled — ACCEPTED (low)
**What:** `websocket.AcceptOptions{InsecureSkipVerify: true}` — no Origin check.
**Risk:** low (localhost/trusted-network POC; SPEC §4).
**Disposition:** accepted — documented as not-for-production.
**Remediation (future):** enforce Origin when a deployment surface is defined.

### F3: /debug/sessions exposes profile_dir path — ACCEPTED (low)
**What:** `GET /debug/sessions` returns `profile_dir` (a filesystem path).
**Risk:** low (dev-only endpoint, localhost, no auth per SPEC §14.1).
**Disposition:** accepted — SPEC §14.1 defines /debug as a development endpoint.
**Remediation (future):** omit `profile_dir` or gate /debug behind auth when deployed.

## Invariants verified (no findings)

- **Downloads no-auto-forward (DL-01..03):** no HTTP route serves download file content; only WS metadata (`download_captured`/`download_blocked`); quarantine/block proven (Phase 6 integration). ✓
- **Chromium sandbox ON by default** (SPEC §8); `--no-sandbox` is a dev flag. ✓
- **Session IDs:** ULID with `crypto/rand` entropy (unpredictable). ✓
- **Client HTML injection (UI-01):** `textContent` only, no `innerHTML`/`document.write`/`insertAdjacentHTML` — remote page HTML never enters the client DOM. ✓
- **URL safety (NAV/SEC):** Normalize rejects empty/control chars/non-http(s) schemes; belt-and-suspenders pre-nav + hijack guard. ✓
- **Per-session isolation:** ephemeral profile, deleted on close, no cross-session state. ✓
- **Process cleanup:** Leakless ON + kill-on-close + startup orphan sweep — no orphaned Chromium. ✓

## Records

```yaml
finding:
  record_author: security-engineer
  accountable_owner: security-engineer
  id: F-close-1
  subject_ref: SEC-01
  finder: security-engineer
  kind: security_finding
  severity: medium
  statement: "SSRF rebinding TOCTOU residual — browser may re-resolve to a different IP than the guard's check"
  disposition: accepted
  evidence_refs:
    - E3-1
```

```yaml
gate_result:
  record_author: security-engineer
  accountable_owner: security-engineer
  id: G-close-security
  kind: security_review
  gates_subject: milestone-v1.0
  evaluator: security-engineer
  verdict: pass_with_debt
  status: accepted
  method:
    - "cross-cutting review: SSRF guard, download no-auto-forward, sandbox, session IDs, WS origin, client HTML injection, /debug exposure"
    - "adversarial Phase 3 evidence + Phase 6 no-auto-forward confirmed"
  pass_with_debt_details: "F1 (SSRF rebinding TOCTOU, medium, accepted — SPEC §7/§22 future); F2 (WS origin, low, accepted); F3 (/debug profile_dir, low, accepted)"
  remediation_owner: security-engineer
  evidence_refs:
    - E3-1
    - E6-1
```