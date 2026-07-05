---
phase: "06"
name: "Downloads"
created: 2026-07-05
author: architect
responsible: architect
artifact_kind: context
status: locked
phase_type: implementation
hard_bar: false
security_relevant: true
design_fork: false
parent_artifacts:
  - .planning/ROADMAP.md
  - .planning/research/STACK.md
  - .planning/research/PITFALLS.md
  - SPEC.md
---

# Phase 6: Downloads - Context

**Goal:** Downloads triggered in the remote page are captured or blocked entirely
server-side and never reach the local machine; the client is notified with metadata
only.

**Contract (Hoare):**
`{P: session owns a live guarded page (Phases 2-5); download dir exists at {RootDir}/{id}/downloads}` →
`{Q: Chromium download behavior is set to allowAndName (quarantine) or Deny (block) on the session's browser context; Browser-domain download events are observed; in quarantine the file lands ONLY in the server download dir + the client gets download_captured{filename,status}; in block the client gets download_blocked{url,reason}; nothing ever auto-reaches the client.}`

**Requirements delivered:** DL-01, DL-02, DL-03.

## Decisions

- **CDP domain (STACK finding):** downloads are on the **Browser** domain — `proto.BrowserDownloadWillBegin{GUID, URL, SuggestedFilename}` + `proto.BrowserDownloadProgress{GUID, ReceivedBytes, TotalBytes, State ∈ {inProgress,Completed,Canceled}}` — observed via `browser.EachEvent` (NOT Page domain; Page-level download events are absent in this CDP rev). Subscribe on the session's `*rod.Browser`, its own goroutine, bound to the session context.
- **Behavior (`internal/browser` or `internal/download`):** `proto.BrowserSetDownloadBehavior{Behavior: BrowserSetDownloadBehaviorBehaviorAllowAndName, DownloadPath: downloadDir}` for quarantine mode; `Behavior: BrowserSetDownloadBehaviorBehaviorDeny` for block mode. Set during launch (Phase 2 `Launch`) or on first navigation — set in `Launch` honoring `cfg.Downloads.Mode` (`quarantine` default, `block`).
- **Download Manager (`internal/download/manager.go`):** per-session map `guid -> Download{ID, SessionID, URL, Filename, Path, Size, CreatedAt, Status}` (SPEC §14.6 struct). On `DownloadWillBegin`: assign a `dl_`+ULID, record metadata, emit `download_captured{download_id, filename, status:"quarantined"|"downloading"}` to the client. On `Progress` completed: finalize (rename GUID-named file to `SuggestedFilename` under the download dir, record `Size`, `Status:"quarantined"`). On `Canceled`/`Failed`: `Status` accordingly. In **block** mode the `Deny` behavior cancels before the file lands; emit `download_blocked{url, reason:"download policy"}`.
- **Client notification (`internal/session`):** `download_captured` / `download_blocked` events via `session.Send` (SPEC §13.5/§13.6). The client's `#downloads` panel renders them (filename + status); **no file content is ever sent**.
- **Config:** `cfg.Downloads.Mode` (`quarantine`|`block`), `cfg.Downloads.MaxFileSizeMB` (enforce: cancel + mark `failed`/`blocked` if exceeded). Wire the mode into the session (Phase 2 `Launch` already creates the download dir; this phase sets the behavior + events).
- **Lifecycle:** unsubscribe the Browser-domain event goroutine on Close; the download dir is already `RemoveAll`'d by Phase 2/7 `Close`.

## Discretion Areas
- GUID→final-path rename timing (on Completed vs. on WillBegin).
- MaxFileSize enforcement mechanism (cancel via `BrowserCancelDownload{GUID}` on oversize).
- Whether `download_captured` fires on WillBegin or on Completed (WillBegin gives earlier client feedback; a second `status:"quarantined"` update on Completed is cleaner — pick one, document).
- Internal/download vs. internal/browser split (recommend `internal/download` for the manager + metadata, browser package sets the behavior).

## Deferred Ideas
- Download release-to-client workflow → out of scope (SPEC §5: no release endpoint in first POC).
- Malware scanning → SPEC §3/§22 future.

## Verification (QA, real Chromium headless)
- `go build/vet/test -race` clean; browser tests skip-if-absent + time-bounded.
- **Quarantine integration test:** serve a local test page (httptest + allow-private) with a link to a downloadable file; navigate + click the link; assert the file lands ONLY in the session's server download dir (GUID-named then renamed to the suggested filename), the client received a `download_captured` event, and NOTHING was written outside the server dir.
- **Block integration test:** with `cfg.Downloads.Mode = block`, the same download is canceled (Deny); the client received `download_blocked`; no file exists in the download dir.
- **No-auto-forward invariant:** confirm no HTTP route serves download file content to the client (grep routes; only metadata flows over WS).