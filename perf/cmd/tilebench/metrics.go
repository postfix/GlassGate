package main

// Pure, hermetic tile metric primitives for the Phase-21 measurement gate. No
// browser, no network, no port bind: everything here operates on decoded pixels
// from the committed perf/corpus-tiles/ corpus. Imports are stdlib only
// (image/png, image/jpeg, hash/fnv) so both build legs compile identically.

import (
	"bytes"
	"hash/fnv"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
)

// toRGBA normalizes a decoded image to a 0-origin *image.RGBA for uniform,
// fast pixel access (png/jpeg fast paths type-assert to *image.RGBA).
func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok && r.Bounds().Min == (image.Point{}) {
		return r
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

// decodeImage decodes PNG or JPEG bytes into a 0-origin *image.RGBA. The blank
// registrations come free from importing image/png and image/jpeg above.
func decodeImage(b []byte) (*image.RGBA, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return toRGBA(img), nil
}

// tileRects returns the tiles covering a w×h image at the given tile size.
// Right/bottom edge tiles are clipped to the image bounds (partial tiles).
func tileRects(w, h, tile int) []image.Rectangle {
	var out []image.Rectangle
	for y := 0; y < h; y += tile {
		for x := 0; x < w; x += tile {
			out = append(out, image.Rect(x, y, min(x+tile, w), min(y+tile, h)))
		}
	}
	return out
}

// tileColourCount counts unique RGB colours in a tile with an EARLY-EXIT at
// `threshold` — the EncodeManagerBPP.cxx classifier port (D-05). As soon as more
// than `threshold` distinct colours are inserted it stops and returns
// (threshold+1, true). When exceeded is false, count is the exact unique-colour
// count (≤ threshold); when true, count is threshold+1 (exact value unknown,
// > threshold). Alpha is ignored (opaque screencast frames).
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

// tileHash is the stdlib hash/fnv FNV-1a 64-bit hash of a tile's pixels (D-06,
// TILE-01). It hashes the RGBA bytes row by row; a change in any tile pixel
// flips the hash, so a diff against the previous frame's hashes flags exactly the
// changed tiles.
func tileHash(img *image.RGBA, r image.Rectangle) uint64 {
	h := fnv.New64a()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Max.X, y)]
		_, _ = h.Write(row)
	}
	return h.Sum64()
}

// encodeTilePNG encodes a single tile losslessly via stdlib image/png (TILE-04
// lossless path). SubImage is a zero-copy *image.RGBA view, so png hits its fast
// path.
func encodeTilePNG(img *image.RGBA, r image.Rectangle) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img.SubImage(r)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeTileJPEG encodes a single tile via stdlib image/jpeg (TILE-04 lossy
// path).
func encodeTileJPEG(img *image.RGBA, r image.Rectangle, q int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img.SubImage(r), &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeFullJPEGLen is the full-frame JPEG re-encode at quality q — the honest
// "what ws-binary sends today" bandwidth denominator (D-10).
func encodeFullJPEGLen(img *image.RGBA, q int) (int, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		return 0, err
	}
	return buf.Len(), nil
}

// bandwidthFraction is the changed-tile-bytes fraction of the full-frame
// baseline (D-10). A zero denominator yields 0.
func bandwidthFraction(changedBytes, fullFrameBytes int) float64 {
	if fullFrameBytes <= 0 {
		return 0
	}
	return float64(changedBytes) / float64(fullFrameBytes)
}

// encMode selects the tile encoder for the changed-tile (re)encode work:
// encMixed = the classifier (PNG if ≤threshold colours else JPEG), encPNG = the
// all-lossless path, encJPEG = the all-lossy path (TILE-04's two pure-Go
// encoders, exercised for the MEAS-02 PNG-path-vs-JPEG-path CPU breakdown).
type encMode int

const (
	encMixed encMode = iota
	encPNG
	encJPEG
)

// encodeChangedWork encodes every tile whose hash changed between prev and cur
// under the given mode and returns the summed encoded bytes. prev==nil means a
// keyframe (every tile changed). It is the shared engine for both the bandwidth
// numerator (encMixed) and the CPU re-encode passes.
func encodeChangedWork(cur *image.RGBA, rects []image.Rectangle, prev, curHashes []uint64, threshold, jpegQ int, mode encMode) (int, error) {
	total := 0
	for i, r := range rects {
		if prev != nil && prev[i] == curHashes[i] {
			continue // unchanged tile — not retransmitted
		}
		lossless := mode == encPNG
		if mode == encMixed {
			_, exceeded := tileColourCount(cur, r, threshold)
			lossless = !exceeded
		}
		var b []byte
		var err error
		if lossless {
			b, err = encodeTilePNG(cur, r)
		} else {
			b, err = encodeTileJPEG(cur, r, jpegQ)
		}
		if err != nil {
			return 0, err
		}
		total += len(b)
	}
	return total, nil
}

// changedTileBytes is the mixed-classifier changed-tile-bytes numerator (D-10).
func changedTileBytes(cur *image.RGBA, rects []image.Rectangle, prev, curHashes []uint64, threshold, jpegQ int) (int, error) {
	return encodeChangedWork(cur, rects, prev, curHashes, threshold, jpegQ, encMixed)
}

// frameHashes hashes every tile of a frame (change-rate + bandwidth diff input).
func frameHashes(img *image.RGBA, rects []image.Rectangle) []uint64 {
	out := make([]uint64, len(rects))
	for i, r := range rects {
		out[i] = tileHash(img, r)
	}
	return out
}

// changedCount counts tiles whose hash differs between two frames' hash slices.
func changedCount(prev, cur []uint64) int {
	n := 0
	for i := range cur {
		if prev[i] != cur[i] {
			n++
		}
	}
	return n
}

// edgeFrac is the fraction of within-tile horizontal+vertical luma steps ≥ 24 —
// a text/detail marker used by the clarity adjudication to tell a recovered
// lossless-eligible sub-tile that is crisp TEXT (many glyph-stroke edges) from
// one that is a FLAT solid/sky region (few edges — a split photo, not a text
// clarity win).
func edgeFrac(img *image.RGBA, r image.Rectangle) float64 {
	if r.Dx() < 2 || r.Dy() < 2 {
		return 0
	}
	luma := func(x, y int) int {
		o := img.PixOffset(x, y)
		return (299*int(img.Pix[o]) + 587*int(img.Pix[o+1]) + 114*int(img.Pix[o+2])) / 1000
	}
	edges, total := 0, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if x+1 < r.Max.X {
				total++
				if d := luma(x+1, y) - luma(x, y); d >= 24 || d <= -24 {
					edges++
				}
			}
			if y+1 < r.Max.Y {
				total++
				if d := luma(x, y+1) - luma(x, y); d >= 24 || d <= -24 {
					edges++
				}
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float64(edges) / float64(total)
}
