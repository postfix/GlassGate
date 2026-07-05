---
phase: "06"
plan: "01"
name: "Downloads"
author: engineer
responsible: engineer
artifact_kind: summary
status: locked
parent_artifacts:
  - .planning/phases/06-downloads/06-01-PLAN.md
---

# Phase 6 Summary — Downloads

## Delivered

Chromium downloads intercepted on the **Browser CDP domain**; quarantined server-side
(`allowAndName`) or blocked (`Deny`); the client receives metadata-only
`download_captured`/`download_blocked` events — **file content never reaches the client**.

**New:**
- `internal/download/metadata.go` — `Download` struct (SPEC §14.6); statuses `blocked|downloading|quarantined|failed`.
- `internal/download/manager.go` — per-session `Manager` with `SendFunc` callback (avoids the browser↔download↔session import cycle — download imports neither browser nor session); `HandleWillBegin` (assigns `dl_`+ULID, emits `download_captured{...,status:downloading}` / `download_blocked` in block mode), `HandleProgress` (on Completed: renames GUID-file → suggested filename, sets Size + `status:quarantined`; on Canceled: `download_blocked`; MaxFileSizeMB enforcement via `BrowserCancelDownload`), `SetClient` for the cancel path.
- `internal/browser/downloads.go` — `downloadBehavior()` + `wireDownloads()`: sets `BrowserSetDownloadBehavior{AllowAndName|Deny, DownloadPath, EventsEnabled}` via `.Call(b)` **before** subscribing `browser.EachEvent(DownloadWillBegin, DownloadProgress)`.
- `internal/browser/downloads_integration_test.go` — quarantine + block integration tests (real headless Chromium, httptest + allow-private, Content-Disposition: attachment + auto-click `<a download>`).

**Modified:**
- `internal/browser/launcher.go` — `Launched.DownloadMgr` + `downloadStop`; `wireDownloads` called in `Launch`; `DownloadStop()` accessor.
- `internal/session/{session.go,manager.go}` — `SetDownloadStop` + `downloadStop` called in `Close` before browser kill; `DownloadMgr.Send = s.Send` wired in `Create`.
- `web/client.js` — `download_captured`/`download_blocked` rendered in `#downloads` panel; no file content received.

## Requirements: DL-01, DL-02, DL-03 — delivered.

## Evidence
- Quarantine: triggered download lands ONLY in the server download dir (renamed to suggested filename); client mailbox got `download_captured{status:quarantined}`; nothing outside the server dir (1.26s).
- Block: with `mode=block`, download canceled; client got `download_blocked{reason}`; no file in download dir (1.72s).
- No-auto-forward: no HTTP route serves download file content; only WS metadata.

## Note
A first engineer agent was cancelled mid-implementation (it correctly designed the SendFunc-callback to avoid an import cycle but stalled rewriting files). The architect diagnosed the remaining failure — `SetDownloadBehavior` was built but never `.Call(b)`'d, so Browser-domain events never fired — and applied the one-line fix + the missing `SetClient(b)` for oversize cancellation.