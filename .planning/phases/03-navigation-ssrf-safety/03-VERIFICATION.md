---
phase: "03"
name: "Navigation & SSRF Safety"
author: qa
responsible: qa
artifact_kind: verification
status: locked
verdict: passed
parent_artifacts:
  - .planning/phases/03-navigation-ssrf-safety/03-01-PLAN.md
  - .planning/phases/03-navigation-ssrf-safety/03-01-SUMMARY.md
---

# Phase 3 Verification — Navigation & SSRF Safety (HARD BAR)

**Verdict: PASSED.** Independently verified by the architect (qa + security spans),
re-running the adversarial suite against real headless Chromium and reviewing the
security-critical code.

## Checks

| Check | Result |
| --- | --- |
| `gofmt`/`go build`/`go vet` | clean |
| `go test ./... -race` | 5 pkg ok; race-clean |
| Adversarial: loopback blocked by default | PASS (`TestGuardBlocksLoopbackByDefault`) — server hits 0 + onBlock fired |
| Adversarial: loopback allowed with `--allow-private-targets` | PASS (`TestGuardAllowsLoopbackWithFlag`) — server served, title observed (guard is real, override works) |
| Adversarial: metadata `169.254.169.254` blocked | PASS (`TestGuardBlocksMetadataByDefault`) |
| Adversarial: hostname `localhost`→loopback blocked | PASS (`TestGuardBlocksLocalhostHostname`) |
| Adversarial: real-302 redirect-to-private blocked | PASS (`TestGuardBlocksRedirectHop`) — target hits 0 |
| Unit: scheme allow-list + private CIDR classification | PASS (`internal/security` suite) |
| Code/security review (hijack.go + privateip.go) | pass — Request-stage fail before connect; ContinueRequest re-enters for redirects/sub-resources; all 8 §15 ranges; TOCTOU documented |

## Success criteria (from CONTEXT) — all met
1. URL normalized (https prepend, trim, reject empty/ctrl); non-http/https rejected — ✓
2. Private/loopback/link-local/metadata blocked by default incl. hostname, redirect, and the request path (not just top-level) — ✓ (adversarial)
3. `--allow-private-targets` overrides — ✓
4. back/forward/reload/stop + url/title/status/navigation_error events — ✓

## Records

```yaml
evidence:
  record_author: qa
  accountable_owner: qa
  evidence_producer: go test
  commissioned_by: security-engineer
  id: E3-1
  subject_ref: SEC-01
  kind: test
  issuance:
    kind: peer_authored
  warrant:
    kind: test_pass
    scope:
      - internal/browser/hijack_integration_test.go
      - internal/security
    rationale: "adversarial real-Chromium suite: loopback/metadata/hostname/redirect blocked by default, allowed only with --allow-private-targets"
  freshness:
    status: fresh
    checked_against: HEAD
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: engineer
  id: G3-review
  kind: implementation_gate
  gates_subject: phase-03-navigation-ssrf-safety
  evaluator: anvil-code-reviewer
  verdict: pass
  status: accepted
  method:
    - "reviewed hijack.go: Request-stage Fail before connect; ContinueRequest keeps redirects/sub-resources re-entering the wildcard router"
    - "reviewed privateip.go: all 8 SPEC §15 CIDRs, v4-in-v6 unmap, resolve-any-blocked, documented TOCTOU"
  evidence_refs:
    - E3-1
```

```yaml
gate_result:
  record_author: security-engineer
  accountable_owner: security-engineer
  id: G3-security
  kind: security_review
  gates_subject: phase-03-navigation-ssrf-safety
  evaluator: security-engineer
  verdict: pass_with_debt
  status: accepted
  method:
    - "adversarial real-Chromium suite proves SSRF enforcement in the browser request path (Pitfall 6 mitigation)"
    - "covers literal private IP, hostname->private, metadata IP, redirect-to-private, sub-resources"
  pass_with_debt_details:
    accepted_debt:
      - "residual DNS-rebinding TOCTOU"
    acceptance_basis: "documented POC limitation (SPEC §7/§22); full closure = resolve-and-dial proxy or netns, future work"
  remediation_owner: security-engineer
  evidence_refs:
    - E3-1
```

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G3-verify
  kind: phase_verification
  gates_subject: phase-03-navigation-ssrf-safety
  evaluator: qa
  verdict: pass
  status: accepted
  method:
    - "go build/vet/test -race clean; adversarial suite re-run green"
  evidence_refs:
    - E3-1
```

```yaml
gate_result:
  record_author: architect
  accountable_owner: architect
  id: G3-design
  kind: design_gate
  gates_subject: phase-03-navigation-ssrf-safety
  evaluator: anvil-design-options
  verdict: pass
  status: accepted
  method:
    - "SSRF-mechanism fork resolved to Rod HijackRequests (decision D3-ssrf in 03-CONTEXT.md) with rejected alternatives (--proxy-server, netns) analyzed against POC constraints"
  evidence_refs:
    - E3-1
```

```yaml
gate_result:
  record_author: qa
  accountable_owner: qa
  id: G3-adversarial
  kind: implementation_gate
  gates_subject: phase-03-navigation-ssrf-safety
  evaluator: anvil-adversarial-tester
  verdict: pass
  status: accepted
  method:
    - "hard-bar adversarial suite vs real headless Chromium: loopback/metadata/hostname/redirect blocked by default; allowed only with --allow-private-targets"
  evidence_refs:
    - E3-1
```

## Notes
- HARD BAR met: the SSRF guard is proven adversarially, not asserted. One accepted, documented residual (rebinding TOCTOU) tracked as security debt to milestone-close/future.
- Proceed to Phase 4 (Rendering Pipeline).
