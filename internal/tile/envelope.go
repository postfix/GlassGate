package tile

import (
	"encoding/json"

	"github.com/postfix/GlassGate/internal/session"
)

// tileFrameMeta is the Phase-23 per-frame manifest (WIRE-01, D-01), marshaled to
// JSON and sent as the FrameEnvelope.Meta WebSocket-text message. It describes
// the N changed tiles packed into the FrameEnvelope.Payload binary body: each
// entry carries the tile's device-pixel rect (x,y,w,h), its per-tile encoder
// format ("png"/"jpeg"/"webp"), and the byte offset+length that slices its blob
// out of the concatenated Payload. Full marks a full-tile (keyframe-equivalent)
// frame — every tile present — so the client MAY clear+repaint; a delta frame
// (Full=false) carries only changed tiles and leaves untouched regions intact.
// Width/Height are the server frame's device dims, which the client pins its
// canvas backing store to 1:1 (tile offsets are raw device coords).
type tileFrameMeta struct {
	Type   string      `json:"type"`
	Seq    uint64      `json:"seq"`
	TS     int64       `json:"ts"`
	Width  int         `json:"w"`
	Height int         `json:"h"`
	Full   bool        `json:"full"`
	Tiles  []tileEntry `json:"tiles"`
}

// tileEntry is one tile's manifest record: its device-pixel rect, encoder format,
// and byte window into the Payload. Off/Len index the concatenated tile blobs;
// the client MUST bounds-check both against the Payload length before slicing
// (server-authored here, but the client treats the manifest as untrusted input).
type tileEntry struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	W      int    `json:"w"`
	H      int    `json:"h"`
	Format string `json:"format"`
	Off    int    `json:"off"`
	Len    int    `json:"len"`
}

// packEnvelope packs a frame's changed tiles into ONE session.FrameEnvelope
// (WIRE-01/WIRE-04, D-01/D-02): Meta is the JSON tile_frame manifest, Payload is
// the concatenation of the tiles' encoded blobs in manifest order (each tile's
// bytes at its Off/Len). ALL of a frame's tiles go in this single envelope so the
// capacity-1 latest-wins mailbox drops a whole frame atomically, never mid-frame.
// full marks a full-tile frame (empty baseline / periodic refresh / keyframe).
//
// No pump change is needed: the existing single-writer pump writes Meta as
// MessageText then Payload as MessageBinary back-to-back, exactly as it already
// does for the ws-binary frame_meta+payload pair. The Payload is raw binary (no
// base64 inflation); a full 1366x768 near-lossless frame's Payload stays under the
// 1 MiB wire budget (TestFullFrameEnvelopeWithinReadLimit), but a full frame's size
// scales with the viewport — at >=2560x1440 the worst-case Payload exceeds 1 MiB
// (finding O26-B, TestFullFrameEnvelopeWithinReadLimitLargeViewports). The shipping
// browser enforces no read limit, so this is a wire-budget/contract bound (the Go
// measurement clients + spec), not a hard client cap.
func packEnvelope(seq uint64, ts int64, w, h int, full bool, updates []tileUpdate) (session.FrameEnvelope, error) {
	meta := tileFrameMeta{
		Type:   "tile_frame",
		Seq:    seq,
		TS:     ts,
		Width:  w,
		Height: h,
		Full:   full,
		Tiles:  make([]tileEntry, 0, len(updates)),
	}
	// Pre-size the payload to the exact total so the concat is a single alloc.
	total := 0
	for _, u := range updates {
		total += len(u.Data)
	}
	payload := make([]byte, 0, total)
	off := 0
	for _, u := range updates {
		payload = append(payload, u.Data...)
		meta.Tiles = append(meta.Tiles, tileEntry{
			X:      u.Rect.Min.X,
			Y:      u.Rect.Min.Y,
			W:      u.Rect.Dx(),
			H:      u.Rect.Dy(),
			Format: u.Format,
			Off:    off,
			Len:    len(u.Data),
		})
		off += len(u.Data)
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return session.FrameEnvelope{}, err
	}
	return session.FrameEnvelope{Meta: metaBytes, Payload: payload}, nil
}
