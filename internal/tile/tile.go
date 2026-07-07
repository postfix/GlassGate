// Package tile owns GlassGate's coexisting adaptive tile transport: a pure-Go
// dirty-tile session.FrameSink (Phase 22, TILE-01..04, CAP-01). Instead of
// re-encoding a whole frame like the WS/WebRTC sinks, it decodes each
// near-lossless CDP frame once, splits it into fixed 256x256 tiles, hashes each
// tile (FNV-1a-64), diffs against the previous frame's per-attach baseline, and
// (re)encodes ONLY the changed tiles — routing each changed tile through a
// content classifier (<=256 unique colours -> lossless PNG for crisp text; else
// lossy JPEG-q70 for photos) with a bounded per-session content-addressed dedup
// cache reusing encoded bytes for recurring content.
//
// It mirrors internal/webrtc's package separation from internal/stream: it
// implements the Phase-9 session.FrameSink seam (SendFrame) plus the optional
// keyframeForcer (ForceKeyframe), and imports internal/session but never the
// reverse (no import cycle). The Phase-22/23 boundary is deliberate: this
// package proves the changed-tile SET is correct (unit + corpus tests) and
// exposes it through Sink.buildFrame; the per-frame wire envelope, the client
// canvas compositor, and caps negotiation are Phase 23 and are NOT built here.
//
// The parameters are the Phase-21 measurement gate's validated values (tile
// 256x256, colour threshold 256, mixed stdlib PNG/JPEG-q70 encode, near-lossless
// PNG capture) — not tunables this phase. See perf/tile-measurement-gate.md.
package tile

import (
	"hash/fnv"
	"image"
)

const (
	// TileSize is the fixed tile edge in pixels — the Phase-21 validated 256x256.
	// Edge tiles are clipped to the frame bounds (partial tiles). A 1366x768
	// frame is ceil(1366/256)=6 x ceil(768/256)=3 = 18 tiles.
	TileSize = 256

	// ColourThreshold is the <=256-colour lossless/lossy classifier boundary —
	// KasmVNC's fixed palette cap (EncodeManagerBPP.cxx), not a tunable this
	// phase. A changed tile with <= this many unique RGB colours is PNG-lossless
	// (crisp text/UI); more is JPEG-lossy (photos).
	ColourThreshold = 256

	// jpegQuality is the lossy tile JPEG quality — the Phase-21 validated q70.
	jpegQuality = 70
)

// tileRects returns the tiles covering a w x h frame at TileSize. Right/bottom
// edge tiles are clipped to the frame bounds (partial tiles). The order is
// row-major (y outer, x inner); it is stable for a fixed w,h so the per-attach
// baseline diff and the Phase-23 envelope agree on tile identity.
func tileRects(w, h int) []image.Rectangle {
	out := make([]image.Rectangle, 0, ((w+TileSize-1)/TileSize)*((h+TileSize-1)/TileSize))
	for y := 0; y < h; y += TileSize {
		for x := 0; x < w; x += TileSize {
			out = append(out, image.Rect(x, y, min(x+TileSize, w), min(y+TileSize, h)))
		}
	}
	return out
}

// tileCount returns how many tiles cover a w x h frame at TileSize — the
// denominator of the Phase-24 changed-tile-AREA fraction (ADAPT-01, D-04),
// computed without allocating the rectangle slice tileRects builds.
func tileCount(w, h int) int {
	if w <= 0 || h <= 0 {
		return 0
	}
	return ((w + TileSize - 1) / TileSize) * ((h + TileSize - 1) / TileSize)
}

// tileHash is the FNV-1a 64-bit hash of a tile's RGBA pixels, row by row
// (TILE-01, D-04). A change in any tile pixel flips the hash, so a diff against
// the previous frame's per-tile hashes flags exactly the changed tiles. The
// 64-bit width is the collision guard: a collision would be a silently-stale
// tile (persistent visual corruption), so it is justified against
// tiles-per-session and covered by an adversarial same-region/different-content
// test (D-05). Alpha is included (opaque screencast frames, so it is constant,
// but hashing it keeps the hash a faithful function of the exact tile bytes).
func tileHash(img *image.RGBA, r image.Rectangle) uint64 {
	h := fnv.New64a()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Max.X, y)]
		_, _ = h.Write(row)
	}
	return h.Sum64()
}

// tileColourCount counts unique RGB colours in a tile with an EARLY-EXIT at
// `threshold` — the EncodeManagerBPP.cxx classifier (TILE-02, D-06). As soon as
// more than `threshold` distinct colours are inserted it stops and returns
// (threshold+1, true). When exceeded is false, count is the exact unique-colour
// count (<= threshold); when true, count is threshold+1 (exact value unknown,
// > threshold). Alpha is ignored (opaque screencast frames). It operates on the
// CAP-01 near-lossless decoded pixels — on q70-precompressed capture the DCT
// ringing inflates the count and misroutes text to lossy, which is exactly why
// the tile transport couples to near-lossless capture.
func tileColourCount(img *image.RGBA, r image.Rectangle, threshold int) (count int, exceeded bool) {
	seen := make(map[uint32]struct{}, threshold+1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Max.X, y)]
		for i := 0; i+4 <= len(row); i += 4 {
			key := uint32(row[i])<<16 | uint32(row[i+1])<<8 | uint32(row[i+2])
			if _, ok := seen[key]; !ok {
				seen[key] = struct{}{}
				if len(seen) > threshold {
					return threshold + 1, true
				}
			}
		}
	}
	return len(seen), false
}
