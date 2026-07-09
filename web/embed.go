// Package web bundles the thin-client assets (SPEC §10) into the binary via
// go:embed so ssbp ships as a single static binary. The client renders image
// frames and status only; it never injects remote page HTML (UI-01).
package web

import "embed"

//go:embed index.html browser.html client.js dom-client.js style.css debug.html vendor/rrweb/record.min.js vendor/rrweb/replay.min.js vendor/rrweb/replay.min.css
var FS embed.FS
