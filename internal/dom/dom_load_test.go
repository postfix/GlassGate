package dom

import (
	"bytes"
	"compress/flate"
	crand "crypto/rand"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

// compressiblePayload builds a realistic-shaped, highly-compressible serialized
// [Meta,FullSnapshot] JSON blob comfortably above the domDeflateMinBytes floor —
// the article/heavy-app snapshot shape LOAD-01 actually targets.
func compressiblePayload() []byte {
	body := strings.Repeat(`{"type":2,"tagName":"p","attributes":{"class":"para"},"childNodes":[{"type":3,"textContent":"the quick brown fox jumps over the lazy dog "}]},`, 64)
	return []byte(`[{"type":4,"data":{"href":"https://x/","width":1200,"height":800}},{"type":2,"data":{"node":[` + strings.TrimRight(body, ",") + `]}}]`)
}

// inflateRawGo inflates a raw-DEFLATE buffer with the stdlib (the format the
// client's DecompressionStream('deflate-raw') consumes) — proving the producer
// emits valid raw DEFLATE that round-trips to the exact original bytes.
func inflateRawGo(t *testing.T, b []byte) []byte {
	t.Helper()
	r := flate.NewReader(bytes.NewReader(b))
	defer r.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("flate inflate: %v", err)
	}
	return out
}

// TestDeflateRawRoundTrip locks LOAD-01's codec contract: deflateRaw emits valid
// raw DEFLATE (no zlib/gzip wrapper — flate.NewReader consumes it) that inflates
// byte-for-byte to the original, and it actually shrinks a compressible payload.
func TestDeflateRawRoundTrip(t *testing.T) {
	payload := compressiblePayload()
	cz, err := deflateRaw(payload)
	if err != nil {
		t.Fatalf("deflateRaw: %v", err)
	}
	if len(cz) >= len(payload) {
		t.Fatalf("compressed %d not smaller than raw %d", len(cz), len(payload))
	}
	if got := inflateRawGo(t, cz); !bytes.Equal(got, payload) {
		t.Fatalf("round-trip mismatch: got %d bytes, want %d", len(got), len(payload))
	}
}

// metaEnc unmarshals a snapshot meta and returns its enc field.
func metaEnc(t *testing.T, meta []byte) string {
	t.Helper()
	var m domSnapshotMeta
	if err := json.Unmarshal(meta, &m); err != nil {
		t.Fatalf("unmarshal meta: %v; raw=%s", err, meta)
	}
	if m.Type != "dom_snapshot" {
		t.Fatalf("meta type = %q, want dom_snapshot", m.Type)
	}
	return m.Enc
}

// TestBuildSnapshotFrameCompressesWhenNegotiated proves the LOAD-01 happy path:
// a negotiated client + an above-threshold compressible payload → the payload is
// raw-DEFLATE compressed (smaller wire), meta.enc="deflate-raw", and the wire
// inflates back to the exact original group. The rawLen return is the
// pre-compression size (the wire-byte-ratio denominator).
func TestBuildSnapshotFrameCompressesWhenNegotiated(t *testing.T) {
	payload := compressiblePayload()
	env, enc, rawLen := buildSnapshotFrame(7, payload, true)
	if enc != "deflate-raw" {
		t.Fatalf("enc = %q, want deflate-raw", enc)
	}
	if metaEnc(t, env.Meta) != "deflate-raw" {
		t.Fatalf("meta.enc not set to deflate-raw: %s", env.Meta)
	}
	if len(env.Payload) >= len(payload) {
		t.Fatalf("wire payload %d not smaller than raw %d", len(env.Payload), len(payload))
	}
	if rawLen != len(payload) {
		t.Fatalf("rawLen = %d, want %d", rawLen, len(payload))
	}
	if got := inflateRawGo(t, env.Payload); !bytes.Equal(got, payload) {
		t.Fatalf("wire payload did not inflate to the original group")
	}
}

// TestBuildSnapshotFrameOldClientUncompressed proves the INV-11 backward-compat
// contract: a client that never negotiated caps.domDeflate (negotiated=false) is
// sent the payload VERBATIM with no enc, even for a large compressible payload.
func TestBuildSnapshotFrameOldClientUncompressed(t *testing.T) {
	payload := compressiblePayload()
	env, enc, _ := buildSnapshotFrame(1, payload, false)
	if enc != "" {
		t.Fatalf("enc = %q, want empty (old client is never sent compressed)", enc)
	}
	if metaEnc(t, env.Meta) != "" {
		t.Fatalf("meta.enc = %q, want empty; raw=%s", metaEnc(t, env.Meta), env.Meta)
	}
	if !bytes.Equal(env.Payload, payload) {
		t.Fatalf("payload mutated for an un-negotiated client")
	}
}

// TestBuildSnapshotFrameThreshold proves D-36-3: a payload below domDeflateMinBytes
// is sent verbatim (the raw-DEFLATE minimum overhead is not worth the CPU) even
// when the client negotiated deflate.
func TestBuildSnapshotFrameThreshold(t *testing.T) {
	small := []byte(`[{"type":4,"data":{"href":"https://x/"}}]`)
	if len(small) >= domDeflateMinBytes {
		t.Fatalf("test fixture %d not below the %d threshold", len(small), domDeflateMinBytes)
	}
	env, enc, _ := buildSnapshotFrame(2, small, true)
	if enc != "" {
		t.Fatalf("enc = %q, want empty (below threshold)", enc)
	}
	if !bytes.Equal(env.Payload, small) {
		t.Fatalf("below-threshold payload mutated")
	}
}

// TestBuildSnapshotFrameNeverInflatesWire proves D-36-3's second guard: an
// incompressible above-threshold payload (random high-entropy bytes) is sent
// verbatim rather than a LARGER raw-DEFLATE wire — compression only ever shrinks.
func TestBuildSnapshotFrameNeverInflatesWire(t *testing.T) {
	blob := make([]byte, 4096)
	if _, err := crand.Read(blob); err != nil {
		t.Fatalf("rand: %v", err)
	}
	env, enc, _ := buildSnapshotFrame(3, blob, true)
	if enc != "" {
		t.Fatalf("enc = %q, want empty (raw DEFLATE would not shrink random bytes)", enc)
	}
	if !bytes.Equal(env.Payload, blob) {
		t.Fatalf("incompressible payload mutated")
	}
}

// TestDeflateNegotiatedFlag proves the per-session negotiation flag the server
// gates compression on: default false (an old/unseen session), settable both
// ways, per-session isolated.
func TestDeflateNegotiatedFlag(t *testing.T) {
	const a, b = "sess-A", "sess-B"
	defer func() { domDeflateNegotiated.Delete(a); domDeflateNegotiated.Delete(b) }()

	if DeflateNegotiatedFor(a) {
		t.Fatal("default flag should be false for an unseen session")
	}
	SetDeflateNegotiated(a, true)
	if !DeflateNegotiatedFor(a) {
		t.Fatal("flag not set true after SetDeflateNegotiated(true)")
	}
	if DeflateNegotiatedFor(b) {
		t.Fatal("session B leaked session A's flag")
	}
	SetDeflateNegotiated(a, false) // reset-on-connect semantics
	if DeflateNegotiatedFor(a) {
		t.Fatal("flag not reset to false")
	}
}
