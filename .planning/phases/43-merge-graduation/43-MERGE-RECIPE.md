---
author: engineer
responsible: engineer
emitted_at: 2026-07-11T12:20:00.000Z
phase: 43
artifact_kind: merge-recipe
milestone: v7.0
hard_bar: true
security_relevant: true
gates_milestone_close: true
status: complete
parent_artifacts:
  - .planning/phases/43-merge-graduation/43-CONTEXT.md
  - .planning/phases/43-merge-graduation/43-PLAN.md
  - .planning/REQUIREMENTS.md
---

# Phase 43 — MERGE RECIPE (MERGE-01) — FOR THE CO-DRIVER

> **This recipe is NOT executed by the agent.** The `git commit` / `git merge` / `git push` are the
> co-driver's button-press (standing "co-driver drives commits/merges" convention). Every command below was
> either RECONFIRMED read-only (rev-parse / merge-base / diff / `merge-tree` / `add -n` dry-run) or is a
> write step for the co-driver to run. INV-09 is GREEN (`G-42-verify`; `O-v7.0-inv09-before-merge`
> discharged) — the merge gate is open.

## 0. Ground truth (RECONFIRMED read-only, 2026-07-11)

```
$ git branch --show-current
anvil/phase-31-dom-transport-feasibility-gate
$ git rev-parse HEAD                      # branch tip (committed)
354f089042ccc544c37700df30224a2881182fc2
$ git rev-parse main
590be320c48ef848d5836d125d2c2c2c49d58770
$ git merge-base main HEAD
72ac7cb33fbcf795fad9a3e89b93c1ba234e9a1f
```

`main` (590be32) diverged from the branch at `72ac7cb`. `main` since the fork carries only 3 `.planning/*`
v6.0-close doc commits and **no code**:

```
$ git log --oneline 72ac7cb..main
590be32 v6.0 milestone close: SHIPPED as feasibility POC (HYBRID-ONLY, closed at gate; 32/33 deferred)
93e94d2 docs(phase-31): STATE — feasibility gate resolved HYBRID-ONLY; at the co-driver gate pause
1a510f6 docs(phase-31): feasibility gate record on main (HYBRID-ONLY) — rubric/results/decision/verification

$ git diff --name-only 72ac7cb main | grep -v '^\.planning/'
docs/BACKLOG.md
```

The ONLY non-`.planning` file `main` changed since the fork is `docs/BACKLOG.md` (+30, one-sided). It is NOT
modified on the branch's uncommitted tree, so it auto-merges (no 7th conflict). The `.planning/phases/31-*`
files `main` added also auto-merge. `.planning/codebase/MAP.md` + `docs/ARCHITECTURE.md` were changed on the
branch ONLY → clean.

## 1. Merge-tree reconfirmation (RECONFIRMED read-only) — EXACTLY 6 `.planning/*.md` conflicts, code clean

```
$ git merge-tree --write-tree main HEAD ; echo "exit: $?"
ee7e989b1d601dd2e17ab6e037fa1f4103e24408
100644 163eff35…  1  .planning/MILESTONE-AUDIT.md
100644 ca9fd509…  2  .planning/MILESTONE-AUDIT.md
100644 766e87aa…  3  .planning/MILESTONE-AUDIT.md
100644 1cf72156…  1  .planning/MILESTONES.md
100644 0990c954…  2  .planning/MILESTONES.md
100644 19b8025b…  3  .planning/MILESTONES.md
100644 6040b9f3…  1  .planning/PROJECT.md
100644 ac9f0662…  2  .planning/PROJECT.md
100644 eb6e1e36…  3  .planning/PROJECT.md
100644 208463cd…  1  .planning/REQUIREMENTS.md
100644 4025b912…  2  .planning/REQUIREMENTS.md
100644 de9be648…  3  .planning/REQUIREMENTS.md
100644 228317a3…  1  .planning/ROADMAP.md
100644 bd774b71…  2  .planning/ROADMAP.md
100644 93dfc825…  3  .planning/ROADMAP.md
100644 111a3951…  1  .planning/STATE.md
100644 d825401f…  2  .planning/STATE.md
100644 379c9523…  3  .planning/STATE.md

Auto-merging .planning/MILESTONE-AUDIT.md
CONFLICT (content): Merge conflict in .planning/MILESTONE-AUDIT.md
Auto-merging .planning/MILESTONES.md
CONFLICT (content): Merge conflict in .planning/MILESTONES.md
Auto-merging .planning/PROJECT.md
CONFLICT (content): Merge conflict in .planning/PROJECT.md
Auto-merging .planning/REQUIREMENTS.md
CONFLICT (content): Merge conflict in .planning/REQUIREMENTS.md
Auto-merging .planning/ROADMAP.md
CONFLICT (content): Merge conflict in .planning/ROADMAP.md
Auto-merging .planning/STATE.md
CONFLICT (content): Merge conflict in .planning/STATE.md
exit: 1
```

**Result matches the expected shape exactly: 6 `.planning/*.md` content conflicts + CODE clean (0 code
conflicts, 0 add/add conflicts on `docs/BACKLOG.md` or `31-*`), exit 1 (conflicts present, NOT a
fast-forward).** No `blocked` condition.

> Note: this `merge-tree` ran at the CURRENT committed branch tip (354f089). The uncommitted v6.1/v7.0 work
> (step 2a) modifies the SAME 6 `.planning/*.md` files, so committing it changes the branch-side CONTENT of
> those conflicts but not the SET of conflicting files. The CODE stays clean regardless because `main` has a
> ZERO code delta from the merge-base (`git diff 72ac7cb main` = only `.planning/*` + `docs/BACKLOG.md`), so
> every branch code file merges one-sided.

## 2. The recipe (co-driver executes)

### (a) Commit the outstanding branch work (v6.1 close + all v7.0) — EXCLUDE the strays

Everything is UNCOMMITTED on the dirty tree. Stage the work by PATH SCOPE, which structurally excludes the
benign strays (`ssbp` binary, `domgate`, `rod-cli.yaml`, `rod/`, `log/`, `.smtc-cache/` — all repo-root, none
under the scoped dirs):

```
git add internal/ web/ docs/ cmd/ perf/domgate/ .planning/
```

RECONFIRMED via dry-run (`git add -n …`, does not stage): **92 work paths** would be staged; the only `ssbp`
match is the intended `cmd/ssbp/main.go` (FIX-01); the root strays are NOT in scope:

```
$ git status --short -- ssbp domgate rod-cli.yaml rod/ log/ .smtc-cache/
 M ssbp
?? .smtc-cache/
?? domgate
?? log/
?? rod-cli.yaml
?? rod/
```

Sanity-check nothing stray slipped in, then commit:

```
git status --short              # should show the strays STILL unstaged (untracked/modified), nothing else
git commit -m "v7.0 DOM-Tier Merge-Gate Hardening: graduate DOM tier to opt-in (phases 34-43); v6.1 close"
```

> The v6.1-close and the v7.0 work share the working tree; both go into this one commit (separable by path if
> the co-driver prefers two commits — v6.1 close = phases 34-38 artifacts + their code; v7.0 = phases 39-43).
> The strays must NEVER be committed.

### (b) Merge branch → `main` (NOT a fast-forward; resolve the 6 conflicts TAKE-BRANCH)

```
git checkout main                                  # main = 590be32
git merge --no-ff anvil/phase-31-dom-transport-feasibility-gate
# → 6 CONFLICT (content) in .planning/{MILESTONE-AUDIT,MILESTONES,PROJECT,REQUIREMENTS,ROADMAP,STATE}.md
#   CODE auto-resolves clean (no code conflicts).
# Resolve all 6 TAKE-BRANCH (the branch history is the strict superset — it contains the v6.0 close AND
# v6.1 + v7.0):
git checkout --theirs .planning/MILESTONE-AUDIT.md .planning/MILESTONES.md .planning/PROJECT.md \
                      .planning/REQUIREMENTS.md .planning/ROADMAP.md .planning/STATE.md
git add           .planning/MILESTONE-AUDIT.md .planning/MILESTONES.md .planning/PROJECT.md \
                  .planning/REQUIREMENTS.md .planning/ROADMAP.md .planning/STATE.md
git commit --no-edit                               # completes the merge commit
```

> In a `git merge`, `--theirs` = the branch being merged IN (the DOM branch) = TAKE-BRANCH. Verify the
> resolved files carry the v7.0 content (e.g. `grep -c 'v7.0' .planning/STATE.md` > 0) before committing.
> Confirm no `<<<<<<<`/`=======`/`>>>>>>>` markers remain: `git grep -nE '^(<<<<<<<|=======|>>>>>>>)' -- .planning/`.

### (c) Post-merge verification ON `main`

```
pkill -9 -f chromium; sleep 1; pgrep -fc chromium          # expect 0 before
go test -race -p 1 ./...                                    # cgo leg — expect ok, exit 0
CGO_ENABLED=0 go test -p 1 ./...                            # nocgo leg — expect ok, exit 0
go test -race -p 1 -run '^TestTileBrowserPixelCorrectVsWSBinary$' ./internal/server    # pixel smoke (cgo)
CGO_ENABLED=0 go test -p 1 -run '^TestTileBrowserPixelCorrectVsWSBinary$' ./internal/server  # pixel smoke (nocgo)
pkill -9 -f chromium; sleep 1; pgrep -fc chromium          # expect 0 after (browser tests are SERIAL)
gofmt -l internal/ cmd/ perf/ ; go vet ./... ; CGO_ENABLED=0 go vet ./...
```

All of the above were run GREEN on the branch pre-merge this phase (both legs `ok`/exit 0; pixel smoke PASS
both legs; gofmt+vet clean; chromium==0). Because the code merges one-sided clean (main has no code delta from
the fork), `main` post-merge is byte-identical to the branch tip for all code — the same green result holds.
INV-11: the pixel path is byte-for-byte unchanged (no pixel-transport production file touched by v7.0).

## 3. Expected end state

- `main` advances to a NON-fast-forward merge commit carrying the full DOM tier (opt-in `--transport dom`),
  `ws-binary` still the default, pixel path byte-identical.
- The 6 `.planning/*.md` files reflect the branch (v7.0) history.
- Both legs green + pixel smoke PASS on `main`; strays never committed.

## 4. If the reconfirmation had deviated (it did NOT)

Per the Phase-43 contract, any result OTHER than exactly 6 `.planning/*.md` conflicts + clean code would be
`blocked` and reported. The reconfirmation in §1 matched exactly → proceed.
