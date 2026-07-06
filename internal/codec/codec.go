// Package codec owns GlassGate's frame-codec transform: the step that turns a
// CDP-native screencast JPEG into the payload actually put on the wire, plus its
// format label (SPEC §11 frame.format / frame_meta.format). CDP screencast emits
// JPEG (or PNG) only, so:
//
//   - "jpeg" is an IDENTITY passthrough — the CDP bytes are already JPEG, so they
//     are returned unchanged with no decode/re-encode. The v1.0/Phase-9 render hot
//     path is therefore untouched (CODEC-01/03).
//   - "webp" DECODES the CDP JPEG and re-encodes it as WebP via the system libwebp
//     (cgo). It lives in a //go:build cgo file so a CGO_ENABLED=0 build compiles
//     and streams JPEG with no C toolchain (CODEC-03); requesting "webp" from a
//     cgo-free binary is a fail-loud config error, not a silent whole-build flip.
//
// The registry is build-dependent: "jpeg" is always present (pure Go); "webp" is
// registered only under cgo. config validation asks Lookup whether the configured
// codec is available and fails loud when it is not.
package codec

import "sort"

// Codec transforms a CDP-native JPEG frame into the wire payload and its format
// label. quality is the encoder quality (0..100), shared with the CDP JPEG
// quality so one knob drives both. The returned format is the label the Sink puts
// in frame.format / frame_meta.format for the client's format-aware decode.
type Codec interface {
	Transform(cdpJPEG []byte, quality int) (payload []byte, format string, err error)
}

// registry maps a codec name to its implementation. Populated by package init()
// (jpeg, always) and the build-tagged webp file (webp, cgo only). It is written
// only at init time and read-only thereafter, so no lock is needed.
var registry = map[string]Codec{}

func register(name string, c Codec) { registry[name] = c }

// Lookup returns the codec registered for name in this build, and whether it is
// available. The available set is build-dependent: "webp" is present only in a
// cgo build, so a cgo-free binary returns (nil, false) for "webp" — the signal
// config validation turns into a fail-loud error.
func Lookup(name string) (Codec, bool) {
	c, ok := registry[name]
	return c, ok
}

// Available returns the codec names registered in this build, sorted, for
// operator-facing error messages ("available codecs are [...]").
func Available() []string {
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// jpegCodec is the identity passthrough. The CDP frame is already JPEG, so it is
// returned verbatim — no decode, no re-encode — keeping the render hot path
// byte-identical to the pre-Phase-10 pipeline.
type jpegCodec struct{}

func (jpegCodec) Transform(cdpJPEG []byte, _ int) ([]byte, string, error) {
	return cdpJPEG, "jpeg", nil
}

func init() { register("jpeg", jpegCodec{}) }
