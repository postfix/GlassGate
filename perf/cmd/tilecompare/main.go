// Command tilecompare is the Phase-25 measured-comparison harness (PERF-06): a
// HERMETIC, pure-Go microbench that measures the three coexisting transports —
// tile (the real internal/tile.Sink), ws-binary (internal/stream.WSBinarySink,
// full-frame JPEG q70) and WebRTC/VP8 (internal/vp8 transcode, cgo-only) —
// head-to-head over the committed perf/corpus-tiles/ frames across the four
// regimes (idle/scroll/navigate/partial-repaint), and commits a machine-diffable
// baseline record:
//
//	perf/tile-comparison.json  machine-diffable per-regime x per-transport table
//	perf/tile-comparison.md    human summary
//
// Per regime x transport it computes, from REAL encode paths (never asserted):
//
//	(a) bytes/frame     tile  = the REAL changed-tile envelope wire size
//	                            (meta manifest + concatenated tile blobs), read by
//	                            draining the Sink's latest-wins mailbox per frame;
//	                    ws-binary = the REAL WSBinarySink envelope (frame_meta +
//	                            full-frame JPEG-q70 payload);
//	                    WebRTC = the VP8 stream size (keyframe + P-frames), cgo.
//	(b) server encode+hash CPU (ms/frame p50/p95 via perf/cpumsframe):
//	                    tile  = the full Sink.SendFrame pipeline (decode + FNV
//	                            hash + classify + per-tile encode + envelope
//	                            marshal); ws-binary = the full-frame JPEG-q70
//	                            encode; WebRTC = the JPEG/RGBA -> I420 -> VP8
//	                            transcode.
//	(c) worst-case client decode+composite CPU (the navigate/all-tiles fan-out):
//	                    tile  = decode N tiles + composite; ws-binary = one
//	                            full-frame JPEG decode; WebRTC = one VP8 keyframe
//	                            decode. Server-side proxy of the client cost
//	                            (documented); the real browser decode is the
//	                            Phase-23 E2E, re-referenced.
//	(d) text SSIM       (perf/imgquality.SSIM, the documented 8x8-window luma
//	                    approximation) of each transport's decoded output vs the
//	                    near-lossless PNG source, on a text-dominant regime frame.
//	(e) navigation latency  re-reported from the docs/benches.md glass-to-glass
//	                    methodology (WS PERF-04 hook + the Phase-13 WebRTC
//	                    receive-path numbers), localhost-scoped (tc/netem absent).
//	(f) no-freeze convergence  the Phase-23 drop-convergence result re-reported
//	                    (canvas reconciles within the refresh bound under forced
//	                    programmatic loss — internal/server/tile_integration_test.go).
//
// It binds NO port, opens NO browser, and touches NO network — exactly like
// perf/cmd/vp8bench / perf/cmd/tilebench — so it is CI-safe and reproducible. The
// WebRTC/VP8 column is cgo-only: on a CGO_ENABLED=0 build it degrades to a
// reported "n/a (cgo-free build)" (build-tag split in vp8_cgo.go / vp8_nocgo.go),
// never a build/test failure.
//
// Objective measurement only — the default-transport DECISION is plan 25-02; this
// harness changes no shipped default or config.
//
//	go run ./perf/cmd/tilecompare -corpus perf/corpus-tiles -out perf -iters 30
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/postfix/GlassGate/internal/browser"
	"github.com/postfix/GlassGate/internal/config"
	"github.com/postfix/GlassGate/internal/session"
	"github.com/postfix/GlassGate/internal/stream"
	"github.com/postfix/GlassGate/internal/tile"
	"github.com/postfix/GlassGate/perf/cpumsframe"
	"github.com/postfix/GlassGate/perf/imgquality"
)

const (
	schema         = "glassgate.tile-comparison/1"
	ssimApproxNote = "perf/imgquality.SSIM is a non-overlapping 8x8-window luma SSIM (standard C1/C2), a compact deterministic approximation of Wang et al. MS-SSIM — NOT a full 11x11 Gaussian-windowed implementation. Read the SSIM numbers as that approximation."
	netemNote      = "tc/netem is UNAVAILABLE on this host (the documented perf-harness condition, perf/BASELINE.md / D-03). Bytes are measured from the committed corpus frames (loopback captures); loss-dependent numbers use programmatic drops, not shaped links. The tile-vs-WebRTC byte comparison is reported honestly: tile can LOSE bytes to VP8 on high-motion regimes (navigate/scroll) while WINNING pixel clarity on text (lossless PNG tiles)."
)

var regimeNames = []string{"idle", "scroll", "navigate", "partial-repaint"}

// discardLog is the throwaway logger for the fake sessions (no output).
var discardLog = slog.New(slog.NewTextHandler(io.Discard, nil))

// --- artifact schema --------------------------------------------------------

// cpuStat is a p50/p95 (+ mean/min/max) CPU-ms/frame summary, matching the
// perf/cpumsframe / tilebench shape so every percentile is computed identically.
type cpuStat struct {
	P50  float64 `json:"p50"`
	P95  float64 `json:"p95"`
	Mean float64 `json:"mean"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
}

func statFrom(r cpumsframe.Result) cpuStat {
	return cpuStat{P50: r.MS.P50, P95: r.MS.P95, Mean: r.MeanMS, Min: r.MinMS, Max: r.MaxMS}
}

// hostInfo captures the measurement host for the committed record.
type hostInfo struct {
	Hostname string `json:"hostname"`
	CPU      string `json:"cpu"`
	NumCPU   int    `json:"numCpu"`
	GoOS     string `json:"goos"`
	GoArch   string `json:"goarch"`
}

// transportMetrics is one transport's per-regime numbers. Available is false for
// the WebRTC/VP8 column on a cgo-free build (Note then carries the reason).
type transportMetrics struct {
	Transport         string  `json:"transport"`
	Available         bool    `json:"available"`
	BytesPerFrameMean float64 `json:"bytesPerFrameMean"`
	BytesPerFrameP50  float64 `json:"bytesPerFrameP50"`
	KeyframeBytes     float64 `json:"keyframeBytes"`
	DeltaMeanBytes    float64 `json:"deltaMeanBytes"`
	ServerEncodeCPUMs cpuStat `json:"serverEncodeCpuMsPerFrame"`
	Note              string  `json:"note,omitempty"`
}

// regimeRow is one regime's tile/ws-binary/WebRTC-VP8 cells.
type regimeRow struct {
	Regime    string           `json:"regime"`
	Frames    int              `json:"frames"`
	Tile      transportMetrics `json:"tile"`
	WSBinary  transportMetrics `json:"wsBinary"`
	WebRTCVP8 transportMetrics `json:"webrtcVp8"`
}

// clientDecodeBlock is the worst-case (navigate/all-tiles fan-out) client
// decode+composite CPU proxy: tile decodes N tiles + composites, ws-binary
// decodes one full frame, WebRTC decodes one VP8 keyframe.
type clientDecodeBlock struct {
	Regime           string  `json:"regime"`
	TileDecodeCompMs cpuStat `json:"tileDecodeCompositeCpuMsPerFrame"`
	WSBinaryDecodeMs cpuStat `json:"wsBinaryDecodeCpuMsPerFrame"`
	WebRTCVP8Avail   bool    `json:"webrtcVp8Available"`
	WebRTCVP8Ms      cpuStat `json:"webrtcVp8DecodeCpuMsPerFrame"`
	Note             string  `json:"note"`
}

// ssimBlock is the text-clarity metric: each transport's decoded output vs the
// near-lossless PNG source on a text-dominant regime frame.
type ssimBlock struct {
	Regime            string  `json:"regime"`
	Frame             string  `json:"frame"`
	Le256TileFraction float64 `json:"le256TileFraction"`
	Reference         string  `json:"reference"`
	Method            string  `json:"method"`
	TileSSIM          float64 `json:"tileSsim"`
	WSBinarySSIM      float64 `json:"wsBinarySsim"`
	WebRTCVP8SSIM     float64 `json:"webrtcVp8Ssim"`
	WebRTCAvail       bool    `json:"webrtcVp8Available"`
	Note              string  `json:"note"`
}

// navLatencyBlock re-reports the glass-to-glass navigation-latency methodology +
// the already-measured numbers (this harness does not re-measure it live).
type navLatencyBlock struct {
	Methodology       string   `json:"methodology"`
	WSGlassToGlassP50 float64  `json:"wsGlassToGlassMsP50"`
	WSGlassToGlassP95 float64  `json:"wsGlassToGlassMsP95"`
	WebRTCJitterBufMs string   `json:"webrtcJitterBufferMsPerFrame"`
	WebRTCComposedE2E string   `json:"webrtcComposedLocalhostE2eMs"`
	TileNote          string   `json:"tileNote"`
	Refs              []string `json:"refs"`
	Caveat            string   `json:"caveat"`
}

// convergenceBlock re-reports the Phase-23 no-freeze drop-convergence result.
type convergenceBlock struct {
	Result       string `json:"result"`
	ForcedLoss   string `json:"forcedLossLevelW"`
	RefreshBound string `json:"refreshBound"`
	Test         string `json:"test"`
	Caveat       string `json:"caveat"`
}

// Comparison is the committed, machine-diffable tile-vs-ws-binary-vs-WebRTC record.
type Comparison struct {
	Schema          string            `json:"schema"`
	GeneratedAt     string            `json:"generatedAt"`
	Host            hostInfo          `json:"host"`
	Corpus          string            `json:"corpus"`
	CaptureFormat   string            `json:"captureFormat"`
	Viewport        string            `json:"viewport"`
	Transports      []string          `json:"transports"`
	Regimes         []string          `json:"regimes"`
	FramesPerRegime map[string]int    `json:"framesPerRegime"`
	Iterations      int               `json:"iterations"`
	JpegQuality     int               `json:"jpegQuality"`
	VP8             vp8Params         `json:"vp8Params"`
	PerRegime       []regimeRow       `json:"perRegime"`
	ClientDecode    clientDecodeBlock `json:"worstCaseClientDecode"`
	TextSSIM        ssimBlock         `json:"textSsim"`
	NavLatency      navLatencyBlock   `json:"navigationLatency"`
	NoFreeze        convergenceBlock  `json:"noFreezeConvergence"`
	Methodology     []string          `json:"methodology"`
	Caveats         []string          `json:"caveats"`
}

// vp8Params records the VP8 encoder settings the WebRTC column used.
type vp8Params struct {
	BitrateKbps int    `json:"bitrateKbps"`
	Fps         int    `json:"fps"`
	CpuUsed     int    `json:"cpuUsed"`
	Available   bool   `json:"available"`
	Note        string `json:"note"`
}

// --- cross-build-tag VP8 seam ----------------------------------------------

// regimeData is one regime's raw (PNG) corpus bytes + decoded RGBA frames. It is
// the shared input the cgo/nocgo measureVP8 halves consume.
type regimeData struct {
	Name string
	Raw  [][]byte
	Imgs []*image.RGBA
	W, H int
}

// vp8Opts carries the VP8 measurement parameters across the build-tag seam.
type vp8Opts struct {
	Iters   int
	Warm    float64
	Bitrate int
	Fps     int
	CpuUsed int
	W, H    int
}

// vp8RegimeMetrics is the VP8 per-regime byte + encode-CPU cell.
type vp8RegimeMetrics struct {
	BytesPerFrameMean float64
	KeyframeBytes     float64
	DeltaMeanBytes    float64
	EncodeCPU         cpuStat
}

// vp8Metrics is the whole WebRTC/VP8 column. Available is false on a cgo-free
// build; the caller then reports "n/a (cgo-free build)" for every VP8 cell.
type vp8Metrics struct {
	Available       bool
	Note            string
	PerRegime       map[string]vp8RegimeMetrics
	ClientDecodeCPU cpuStat // navigate keyframe decode
	SSIM            float64
}

// tileManifest mirrors internal/tile's tileFrameMeta wire shape (json tags) so
// the harness can reconstruct the composited client image from the REAL envelope
// the Sink produced (Meta manifest + concatenated Payload blobs).
type tileManifest struct {
	Type   string         `json:"type"`
	Seq    uint64         `json:"seq"`
	Width  int            `json:"w"`
	Height int            `json:"h"`
	Full   bool           `json:"full"`
	Tiles  []manifestTile `json:"tiles"`
}

type manifestTile struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	W      int    `json:"w"`
	H      int    `json:"h"`
	Format string `json:"format"`
	Off    int    `json:"off"`
	Len    int    `json:"len"`
}

func main() {
	corpusDir := flag.String("corpus", "perf/corpus-tiles", "committed tile corpus root")
	outDir := flag.String("out", "perf", "output directory for the comparison artifacts")
	iters := flag.Int("iters", 30, "corpus replays for the CPU percentiles")
	warm := flag.Float64("warmup", cpumsframe.DefaultTrimFraction, "leading warm-up fraction dropped before percentiles")
	jpegQ := flag.Int("jpeg-q", 70, "ws-binary full-frame JPEG quality (Streaming.Quality default)")
	vp8Bitrate := flag.Int("vp8-bitrate", 6000, "WebRTC VP8 target bitrate kbps (config WebRTC.BitrateKbps default)")
	vp8Fps := flag.Int("vp8-fps", 15, "WebRTC VP8 timebase fps (webrtc-budget fpsCap)")
	vp8CpuUsed := flag.Int("vp8-cpuused", 8, "libvpx VP8E_SET_CPUUSED (higher = faster/lower quality)")
	flag.Parse()

	// Load the near-lossless PNG corpus (the single ground-truth source: every
	// transport encodes the IDENTICAL pixels, so the table is truly
	// apples-to-apples and the SSIM reference is common). Tile REQUIRES a
	// near-lossless capture — a q70 capture inflates the colour count and
	// misroutes text to lossy (internal/tile doc) — so PNG is the honest source.
	regs := make([]regimeData, 0, len(regimeNames))
	framesPer := map[string]int{}
	var w, h int
	for _, name := range regimeNames {
		rd := loadRegime(*corpusDir, name)
		regs = append(regs, rd)
		framesPer[name] = len(rd.Raw)
		w, h = rd.W, rd.H
	}

	mgr := newFakeManager()
	defer mgr.Shutdown()

	opts := cpumsframe.Options{Iterations: *iters, WarmupTrim: *warm}

	// Pick the text-dominant SSIM frame by MEASURED <=256-colour tile fraction
	// (the tile lossless/lossy classifier boundary): tile's text-clarity win is a
	// property of <=256-colour text tiles, so SSIM is only interpretable on a
	// genuinely text-dominant frame. On this corpus that is partial-repaint (the
	// two-column-body-text workload, ~94% <=256) vs the photo-heavy bbc articles
	// (idle ~28%). Selected programmatically — not hand-picked — so the number
	// stays honest and self-documenting.
	navigate := regimeByName(regs, "navigate")
	ssimReg := regs[0]
	ssimLe256 := -1.0
	for _, rd := range regs {
		if f := le256Fraction(rd.Imgs[0]); f > ssimLe256 {
			ssimLe256, ssimReg = f, rd
		}
	}

	// VP8 column (cgo-only). navigate frames feed the client-decode proxy; the
	// text-dominant frame is the SSIM reference (shared across all transports).
	vp8 := measureVP8(regs, ssimReg.Imgs[0], navigate.Imgs, vp8Opts{
		Iters: *iters, Warm: *warm, Bitrate: *vp8Bitrate, Fps: *vp8Fps, CpuUsed: *vp8CpuUsed, W: w, H: h,
	})

	// --- per-regime x per-transport table ---
	var rows []regimeRow
	for _, rd := range regs {
		fmt.Fprintf(os.Stderr, "regime %-16s (%d png frames)\n", rd.Name, len(rd.Raw))

		// tile: REAL Sink envelope bytes + REAL SendFrame pipeline CPU.
		tMean, tP50, tKf, tDelta := tileBytesRegime(mgr, rd)
		tCPU := statFrom(mustMeasure(rd.Raw, tileEncodeMeasure(mgr, rd.W, rd.H), opts, rd.Name, "tile-encode"))

		// ws-binary: REAL WSBinarySink envelope bytes (q70 full-frame) + q70 encode CPU.
		wMean, wP50, wKf, wDelta := wsBytesRegime(mgr, rd, *jpegQ)
		wCPU := statFrom(mustMeasure(rd.Raw, jpegEncodeMeasure(*jpegQ), opts, rd.Name, "wsbinary-encode"))

		row := regimeRow{
			Regime: rd.Name, Frames: len(rd.Raw),
			Tile: transportMetrics{
				Transport: "tile", Available: true,
				BytesPerFrameMean: tMean, BytesPerFrameP50: tP50, KeyframeBytes: tKf, DeltaMeanBytes: tDelta,
				ServerEncodeCPUMs: tCPU,
				Note:              "changed-tile envelope (meta manifest + concatenated tile blobs) via the real internal/tile.Sink; CPU = full SendFrame pipeline (decode+FNV hash+classify+per-tile encode+marshal)",
			},
			WSBinary: transportMetrics{
				Transport: "ws-binary", Available: true,
				BytesPerFrameMean: wMean, BytesPerFrameP50: wP50, KeyframeBytes: wKf, DeltaMeanBytes: wDelta,
				ServerEncodeCPUMs: wCPU,
				Note:              fmt.Sprintf("full-frame JPEG-q%d every frame via the real WSBinarySink (frame_meta+payload); CPU = full-frame q%d encode only (production ws-binary passes through the CDP-encoded JPEG)", *jpegQ, *jpegQ),
			},
		}
		if vp8.Available {
			vm := vp8.PerRegime[rd.Name]
			row.WebRTCVP8 = transportMetrics{
				Transport: "webrtc-vp8", Available: true,
				BytesPerFrameMean: vm.BytesPerFrameMean, KeyframeBytes: vm.KeyframeBytes, DeltaMeanBytes: vm.DeltaMeanBytes,
				ServerEncodeCPUMs: vm.EncodeCPU,
				Note:              fmt.Sprintf("VP8 stream (keyframe + P-frames) @%dkbps/%dfps via internal/vp8; CPU includes the RGBA->I420 per-pixel conversion (near-lossless source is RGBA) — the production JPEG->I420 fast path is cheaper, see perf/vp8-transcode-gate.json", *vp8Bitrate, *vp8Fps),
			}
		} else {
			row.WebRTCVP8 = transportMetrics{Transport: "webrtc-vp8", Available: false, Note: vp8.Note}
		}
		rows = append(rows, row)
	}

	// --- worst-case client decode+composite CPU (navigate/all-tiles fan-out) ---
	navBlobs := tileNavBlobs(mgr, navigate)
	navJpegs := jpegFrames(navigate.Imgs, *jpegQ)
	tileClientCPU := statFrom(mustMeasure(navBlobs, tileClientMeasure(w, h), opts, "navigate", "tile-client-decode"))
	wsClientCPU := statFrom(mustMeasure(navJpegs, jpegDecodeMeasure(), opts, "navigate", "wsbinary-client-decode"))
	client := clientDecodeBlock{
		Regime:           "navigate",
		TileDecodeCompMs: tileClientCPU,
		WSBinaryDecodeMs: wsClientCPU,
		WebRTCVP8Avail:   vp8.Available,
		Note:             "server-side proxy of the client cost on the navigate (≈100% tiles change) worst case: tile decodes every changed tile + composites onto a full-viewport canvas; ws-binary decodes one full-frame JPEG; WebRTC decodes one VP8 keyframe. The real browser decode is the Phase-23 E2E (internal/server/tile_integration_test.go).",
	}
	if vp8.Available {
		client.WebRTCVP8Ms = vp8.ClientDecodeCPU
	}

	// --- text SSIM (near-lossless source reference) ---
	ref := ssimReg.Imgs[0]
	tileSSIM := tileFrameSSIM(mgr, ssimReg, ref)
	wsSSIM := imgquality.SSIM(ref, jpegRoundTrip(ref, *jpegQ))
	ssim := ssimBlock{
		Regime:            ssimReg.Name,
		Frame:             "frame-000",
		Le256TileFraction: ssimLe256,
		Reference:         "the near-lossless PNG corpus source frame itself (NOT a re-encoded intermediate): each transport encodes these exact source pixels and is scored against them",
		Method:            "8x8-window luma SSIM (perf/imgquality.SSIM, documented approximation)",
		TileSSIM:          tileSSIM,
		WSBinarySSIM:      wsSSIM,
		WebRTCAvail:       vp8.Available,
		Note:              fmt.Sprintf("text-dominant frame auto-selected by measured <=256-colour tile fraction (%.1f%% of tiles here). tile PNG-encodes <=256-colour text tiles losslessly -> byte-identical to source (SSIM 1.0 on those tiles); >256-colour tiles route to JPEG-q70. ws-binary re-encodes the whole frame at q70. Higher = crisper. On the photo-heavy article regimes (idle ~28%%, navigate ~50%% <=256) whole-frame SSIM is near parity because most tiles are photos both paths encode lossily — tile's win is concentrated on the <=256-colour text tiles, which dominate here.", ssimLe256*100),
	}
	if vp8.Available {
		ssim.WebRTCVP8SSIM = vp8.SSIM
	}

	cmp := Comparison{
		Schema:          schema,
		GeneratedAt:     time.Now().UTC().Format(time.RFC3339),
		Host:            hostInfoNow(),
		Corpus:          *corpusDir,
		CaptureFormat:   "png (near-lossless) — the single ground-truth source; every transport encodes the identical pixels",
		Viewport:        fmt.Sprintf("%dx%d", w, h),
		Transports:      []string{"tile", "ws-binary", "webrtc-vp8"},
		Regimes:         regimeNames,
		FramesPerRegime: framesPer,
		Iterations:      *iters,
		JpegQuality:     *jpegQ,
		VP8:             vp8Params{BitrateKbps: *vp8Bitrate, Fps: *vp8Fps, CpuUsed: *vp8CpuUsed, Available: vp8.Available, Note: vp8.Note},
		PerRegime:       rows,
		ClientDecode:    client,
		TextSSIM:        ssim,
		NavLatency:      navLatencyReport(),
		NoFreeze:        convergenceReport(),
		Methodology: []string{
			"Hermetic: reads only the committed perf/corpus-tiles/ PNG frames; binds no port, opens no browser, touches no network (like perf/cmd/vp8bench / tilebench).",
			"Source of truth = the near-lossless PNG corpus (16 frames/regime). All three transports encode the IDENTICAL decoded pixels, so the byte + CPU + SSIM comparison is apples-to-apples and shares one SSIM reference.",
			"bytes/frame: tile = the REAL internal/tile.Sink changed-tile envelope wire size (meta manifest + concatenated tile blobs), read by draining the Sink's capacity-1 latest-wins mailbox per frame (tile.Options{} — no periodic refresh, so bytes are pure change-driven delta traffic; the RefreshFrames/RefreshInterval reliability refresh is excluded for apples-to-apples delta accounting). ws-binary = the REAL WSBinarySink envelope (frame_meta + full-frame JPEG-q70). WebRTC = the VP8 stream size (keyframe + P-frames).",
			"server encode+hash CPU: p50/p95 CPU-ms/frame via perf/cpumsframe (numpy R-7 percentiles, warm-up-trimmed). tile = full Sink.SendFrame pipeline; ws-binary = full-frame q70 encode only; WebRTC = JPEG/RGBA->I420->VP8 transcode.",
			"worst-case client decode+composite CPU: measured on the navigate regime (≈100% tiles change) — tile decodes every tile + composites; ws-binary/WebRTC decode one full frame. A documented server-side proxy of the client cost.",
			"text SSIM: perf/imgquality.SSIM of each transport's decoded output vs the near-lossless source, on the text-dominant frame auto-selected by measured <=256-colour tile fraction (partial-repaint on this corpus).",
			"navigation latency + no-freeze convergence: re-reported (not re-measured) from docs/benches.md + the Phase-13/Phase-23 results.",
		},
		Caveats: []string{netemNote, ssimApproxNote,
			"ws-binary server CPU is the modeled full-frame q70 encode; production ws-binary passes through the CDP-encoded JPEG (the encode happens in Chromium's capture), so its real Go-side encode CPU is ~0 — the q70-encode figure is the apples-to-apples full-frame-encode cost vs tile's in-Go per-tile encode.",
			"WebRTC/VP8 CPU includes the RGBA->I420 per-pixel conversion because the near-lossless source is RGBA; the production JPEG->I420 fast path is cheaper (see perf/vp8-transcode-gate.json). VP8 BYTES are unaffected by the I420 fill path (same pixels -> same VP8 output).",
			"VP8 client-decode + SSIM use forced keyframes so each frame is self-contained (internal/vp8.Decode is stateless).",
		},
	}

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatalf("mkdir %s: %v", *outDir, err)
	}
	jsonPath := filepath.Join(*outDir, "tile-comparison.json")
	writeJSON(jsonPath, cmp)
	mdPath := filepath.Join(*outDir, "tile-comparison.md")
	writeFile(mdPath, renderMD(cmp))
	printSummary(cmp, jsonPath, mdPath)
}

// --- tile column (real Sink) ------------------------------------------------

// tileBytesRegime drives the REAL internal/tile.Sink over a regime's PNG frames
// and reads the exact per-frame envelope wire size (meta+payload) by draining the
// Sink's latest-wins mailbox after each frame. A no-change delta frame the Sink
// deliberately does not enqueue counts as 0 wire bytes (honest steady-state cost).
func tileBytesRegime(mgr *session.Manager, rd regimeData) (mean, p50, keyframe, deltaMean float64) {
	sess := mustCreate(mgr)
	sink := tile.NewSink(sess, discardLog, tile.Options{})
	perFrame := make([]float64, 0, len(rd.Raw))
	for i, raw := range rd.Raw {
		sink.SendFrame(uint64(i), 0, "png", rd.W, rd.H, raw, 0)
		perFrame = append(perFrame, float64(drainBytes(sess)))
	}
	return byteStats(perFrame)
}

// tileEncodeMeasure returns a cpumsframe MeasureFunc timing the full real
// Sink.SendFrame pipeline (decode + hash + classify + per-tile encode + marshal +
// enqueue) per frame. A fresh Sink (empty baseline) is used per regime.
func tileEncodeMeasure(mgr *session.Manager, w, h int) cpumsframe.MeasureFunc {
	sess := mustCreate(mgr)
	sink := tile.NewSink(sess, discardLog, tile.Options{})
	var seq uint64
	return func(b []byte) (time.Duration, error) {
		t0 := time.Now()
		sink.SendFrame(seq, 0, "png", w, h, b, 0)
		d := time.Since(t0)
		seq++
		return d, nil
	}
}

// tileNavBlobs precomputes, for each navigate frame, the REAL full-tile envelope
// (ForceKeyframe -> every tile present = the all-tiles fan-out worst case),
// serialized as [uint32 metaLen | meta | payload] for the client-decode measure.
func tileNavBlobs(mgr *session.Manager, rd regimeData) [][]byte {
	sess := mustCreate(mgr)
	sink := tile.NewSink(sess, discardLog, tile.Options{})
	blobs := make([][]byte, 0, len(rd.Raw))
	for i, raw := range rd.Raw {
		sink.ForceKeyframe()
		sink.SendFrame(uint64(i), 0, "png", rd.W, rd.H, raw, 0)
		env := drainEnv(sess)
		blob := make([]byte, 4+len(env.Meta)+len(env.Payload))
		binary.BigEndian.PutUint32(blob[:4], uint32(len(env.Meta)))
		copy(blob[4:], env.Meta)
		copy(blob[4+len(env.Meta):], env.Payload)
		blobs = append(blobs, blob)
	}
	return blobs
}

// tileClientMeasure returns a cpumsframe MeasureFunc that reconstructs the client
// composite from a serialized envelope blob: parse the manifest (untimed), then
// time decoding every tile + drawing it onto a full-viewport canvas.
func tileClientMeasure(w, h int) cpumsframe.MeasureFunc {
	return func(blob []byte) (time.Duration, error) {
		metaLen := int(binary.BigEndian.Uint32(blob[:4]))
		meta := blob[4 : 4+metaLen]
		payload := blob[4+metaLen:]
		var m tileManifest
		if err := json.Unmarshal(meta, &m); err != nil {
			return 0, err
		}
		t0 := time.Now()
		canvas := image.NewRGBA(image.Rect(0, 0, w, h))
		for _, tl := range m.Tiles {
			img, _, err := image.Decode(bytes.NewReader(payload[tl.Off : tl.Off+tl.Len]))
			if err != nil {
				return 0, err
			}
			draw.Draw(canvas, image.Rect(tl.X, tl.Y, tl.X+tl.W, tl.Y+tl.H), img, image.Point{}, draw.Src)
		}
		return time.Since(t0), nil
	}
}

// tileFrameSSIM composites the REAL tile envelope for a frame (full frame -> all
// tiles) and returns SSIM vs the near-lossless reference.
func tileFrameSSIM(mgr *session.Manager, rd regimeData, ref *image.RGBA) float64 {
	sess := mustCreate(mgr)
	sink := tile.NewSink(sess, discardLog, tile.Options{})
	sink.SendFrame(0, 0, "png", rd.W, rd.H, rd.Raw[0], 0)
	env := drainEnv(sess)
	comp, err := compositeEnvelope(env.Meta, env.Payload, rd.W, rd.H)
	if err != nil {
		fatalf("composite tile SSIM frame: %v", err)
	}
	return imgquality.SSIM(ref, comp)
}

// compositeEnvelope reconstructs the client-composited image from a tile envelope.
func compositeEnvelope(meta, payload []byte, w, h int) (*image.RGBA, error) {
	var m tileManifest
	if err := json.Unmarshal(meta, &m); err != nil {
		return nil, err
	}
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	for _, tl := range m.Tiles {
		img, _, err := image.Decode(bytes.NewReader(payload[tl.Off : tl.Off+tl.Len]))
		if err != nil {
			return nil, err
		}
		draw.Draw(canvas, image.Rect(tl.X, tl.Y, tl.X+tl.W, tl.Y+tl.H), img, image.Point{}, draw.Src)
	}
	return canvas, nil
}

// --- ws-binary column (real WSBinarySink) -----------------------------------

// wsBytesRegime drives the REAL WSBinarySink with a q70 full-frame payload per
// frame and reads the exact envelope wire size (frame_meta + payload).
func wsBytesRegime(mgr *session.Manager, rd regimeData, q int) (mean, p50, keyframe, deltaMean float64) {
	sess := mustCreate(mgr)
	sink := stream.NewWSBinarySink(sess)
	perFrame := make([]float64, 0, len(rd.Imgs))
	for i, img := range rd.Imgs {
		sink.SendFrame(uint64(i), 0, "jpeg", rd.W, rd.H, encodeJPEG(img, q), 0)
		perFrame = append(perFrame, float64(drainBytes(sess)))
	}
	return byteStats(perFrame)
}

// jpegEncodeMeasure times ONLY the full-frame q70 encode (decode untimed).
func jpegEncodeMeasure(q int) cpumsframe.MeasureFunc {
	return func(b []byte) (time.Duration, error) {
		img, err := decodeImage(b)
		if err != nil {
			return 0, err
		}
		t0 := time.Now()
		if err := jpeg.Encode(io.Discard, img, &jpeg.Options{Quality: q}); err != nil {
			return 0, err
		}
		return time.Since(t0), nil
	}
}

// jpegDecodeMeasure times one full-frame JPEG decode (the ws-binary client cost).
func jpegDecodeMeasure() cpumsframe.MeasureFunc {
	return func(b []byte) (time.Duration, error) {
		t0 := time.Now()
		if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
			return 0, err
		}
		return time.Since(t0), nil
	}
}

func jpegFrames(imgs []*image.RGBA, q int) [][]byte {
	out := make([][]byte, len(imgs))
	for i, img := range imgs {
		out[i] = encodeJPEG(img, q)
	}
	return out
}

func encodeJPEG(img image.Image, q int) []byte {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		fatalf("jpeg encode: %v", err)
	}
	return buf.Bytes()
}

func jpegRoundTrip(img image.Image, q int) *image.RGBA {
	dec, err := decodeImage(encodeJPEG(img, q))
	if err != nil {
		fatalf("jpeg round-trip decode: %v", err)
	}
	return dec
}

// --- re-reported blocks -----------------------------------------------------

func navLatencyReport() navLatencyBlock {
	return navLatencyBlock{
		Methodology:       "glass-to-glass = wall(render) - wall(frame build), via the WS PERF-04 latency hook (rendered - (serverTS + clock-offset)); the offset aligns the server Unix-milli clock with the browser performance.timeOrigin clock (perf/runner.go). Localhost-scoped (network transit ≈ 0).",
		WSGlassToGlassP50: 1.300,
		WSGlassToGlassP95: 1.833,
		WebRTCJitterBufMs: "~7.65–9.17 ms/frame (2 live Phase-13 captures)",
		WebRTCComposedE2E: "≈30–40 ms composed localhost end-to-end (Phase-13, RTC-05)",
		TileNote:          "tile rides the SAME single-writer WS envelope pump as ws-binary and forces a full-tile keyframe on navigation (Session.ForceKeyframe -> next frame is a full-tile refresh), so its navigation settle ≈ ws-binary glass-to-glass (one full-tile refresh delivered over the same PERF-04-instrumented path). Not re-measured here — referenced.",
		Refs:              []string{"docs/benches.md", "perf/BASELINE.md (glass-to-glass 1.300/1.833 ms)", "perf/BENCHMARKS.md Phase 13 (WebRTC receive-path latency)"},
		Caveat:            "tc/netem is unavailable on this host, so these are localhost (unshaped-loopback) latencies, not link-shaped glass-to-glass. A rigorous cross-transport shared-clock netem run is the remaining manual rigour (docs/benches.md GAP #2).",
	}
}

func convergenceReport() convergenceBlock {
	return convergenceBlock{
		Result:       "PASS — after forced mid-session mailbox drops the client canvas reconciles to pixel-correct once the periodic full-tile refresh fires (the falsifiable no-freeze gate), proven end-to-end in a real browser.",
		ForcedLoss:   "W = a burst of 300 valid full-frame envelopes flooding the capacity-1 latest-wins mailbox far faster than the single-writer pump can drain, forcing it to drop undelivered envelopes (Metrics FramesDropped > 0 asserted).",
		RefreshBound: "the periodic full-tile refresh interval (RefreshFrames = 6 in the test); the canvas is polled until pixel-correct within that window.",
		Test:         "internal/server/tile_integration_test.go:TestTileBrowserDropConvergence (Phase 23, D-08b/D-07).",
		Caveat:       "tc/netem is unavailable, so convergence-under-loss is proven with PROGRAMMATIC drops (the latest-wins mailbox draining under a burst), exactly as perf/BASELINE.md documents; a real netem ≥W run is an optional manual confirmation (D-03/D-07).",
	}
}

// --- corpus + session helpers -----------------------------------------------

// loadRegime loads a regime's near-lossless PNG frames (sorted) and decodes them.
func loadRegime(corpus, name string) regimeData {
	dir := filepath.Join(corpus, name, "png")
	entries, err := os.ReadDir(dir)
	if err != nil {
		fatalf("read corpus regime %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".png") {
			names = append(names, e.Name())
		}
	}
	if len(names) < 2 {
		fatalf("regime %s: need >=2 png frames, got %d", name, len(names))
	}
	sort.Strings(names)
	raw := make([][]byte, 0, len(names))
	imgs := make([]*image.RGBA, 0, len(names))
	var w, h int
	for i, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			fatalf("read %s: %v", n, err)
		}
		img, err := decodeImage(b)
		if err != nil {
			fatalf("decode %s/%s: %v", name, n, err)
		}
		if i == 0 {
			w, h = img.Bounds().Dx(), img.Bounds().Dy()
		} else if img.Bounds().Dx() != w || img.Bounds().Dy() != h {
			fatalf("regime %s: frame %s dims %dx%d != pinned %dx%d", name, n, img.Bounds().Dx(), img.Bounds().Dy(), w, h)
		}
		raw = append(raw, b)
		imgs = append(imgs, img)
	}
	return regimeData{Name: name, Raw: raw, Imgs: imgs, W: w, H: h}
}

func regimeByName(regs []regimeData, name string) regimeData {
	for _, r := range regs {
		if r.Name == name {
			return r
		}
	}
	fatalf("regime %q not loaded", name)
	return regimeData{}
}

// newFakeManager builds a session Manager with a fake (no-Chromium) launcher and
// metrics enabled, so the REAL tile/ws-binary Sinks can be driven end-to-end
// hermetically (the internal/tile test's newMetricsSink pattern). Isolation is
// forced to "process" and the sessions root to a temp dir so no shared browser is
// created and no real sessions dir is touched.
func newFakeManager() *session.Manager {
	cfg := config.Defaults()
	cfg.Metrics.Enabled = true
	cfg.Browser.Isolation = "process"
	tmp, err := os.MkdirTemp("", "tilecompare-sessions-")
	if err != nil {
		fatalf("temp sessions dir: %v", err)
	}
	cfg.Sessions.RootDir = tmp
	mgr := session.New(cfg, discardLog)
	mgr.SetLauncher(func(_ config.Config, profileDir, downloadDir string, _ *slog.Logger) (*browser.Launched, error) {
		return &browser.Launched{ProfileDir: profileDir, DownloadDir: downloadDir}, nil
	})
	return mgr
}

func mustCreate(mgr *session.Manager) *session.Session {
	sess, err := mgr.Create()
	if err != nil {
		fatalf("create fake session: %v", err)
	}
	return sess
}

// drainBytes non-blockingly receives one envelope from the Sink mailbox and
// returns its wire size (meta+payload), or 0 if nothing was enqueued (a no-change
// delta frame the Sink deliberately skipped).
func drainBytes(sess *session.Session) int {
	select {
	case env := <-sess.Frames():
		return len(env.Meta) + len(env.Payload)
	default:
		return 0
	}
}

func drainEnv(sess *session.Session) session.FrameEnvelope {
	select {
	case env := <-sess.Frames():
		return env
	default:
		return session.FrameEnvelope{}
	}
}

// --- measurement + math helpers ---------------------------------------------

func mustMeasure(frames [][]byte, fn cpumsframe.MeasureFunc, opts cpumsframe.Options, regime, pass string) cpumsframe.Result {
	r, err := cpumsframe.Measure(frames, fn, opts)
	if err != nil {
		fatalf("measure %s/%s: %v", regime, pass, err)
	}
	return r
}

// byteStats returns mean, p50, keyframe (frame 0) and delta-mean (frames 1..N-1)
// of a per-frame byte series.
func byteStats(perFrame []float64) (mean, p50, keyframe, deltaMean float64) {
	if len(perFrame) == 0 {
		return 0, 0, 0, 0
	}
	keyframe = perFrame[0]
	var sum float64
	for _, v := range perFrame {
		sum += v
	}
	mean = sum / float64(len(perFrame))
	sorted := append([]float64(nil), perFrame...)
	sort.Float64s(sorted)
	p50 = quantile(sorted, 0.5)
	if len(perFrame) > 1 {
		var ds float64
		for _, v := range perFrame[1:] {
			ds += v
		}
		deltaMean = ds / float64(len(perFrame)-1)
	} else {
		deltaMean = keyframe
	}
	return mean, p50, keyframe, deltaMean
}

// quantile is the numpy/R-7 linear interpolation used across the perf harness.
func quantile(sorted []float64, q float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := q * float64(n-1)
	lo := int(pos)
	if float64(lo) == pos {
		return sorted[lo]
	}
	hi := lo + 1
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// decodeImage decodes PNG/JPEG bytes into a 0-origin *image.RGBA.
func decodeImage(b []byte) (*image.RGBA, error) {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return toRGBA(img), nil
}

func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok && r.Rect.Min == (image.Point{}) {
		return r
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

// le256Fraction returns the fraction of 256x256 tiles in img with <=256 unique
// RGB colours — the internal/tile classifier's lossless-eligible ("text") share.
// It mirrors internal/tile's tileColourCount early-exit at the threshold and is
// used only to select + document a genuinely text-dominant SSIM frame.
func le256Fraction(img *image.RGBA) float64 {
	const tile, threshold = 256, 256
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	var total, le int
	for y := 0; y < h; y += tile {
		for x := 0; x < w; x += tile {
			r := image.Rect(x, y, min(x+tile, w), min(y+tile, h))
			total++
			if !tileExceedsColours(img, r, threshold) {
				le++
			}
		}
	}
	if total == 0 {
		return 0
	}
	return float64(le) / float64(total)
}

// tileExceedsColours reports whether tile r has more than threshold unique RGB
// colours, early-exiting as soon as the threshold is passed (alpha ignored —
// opaque screencast frames), matching internal/tile.tileColourCount.
func tileExceedsColours(img *image.RGBA, r image.Rectangle, threshold int) bool {
	seen := make(map[uint32]struct{}, threshold+1)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		base := img.PixOffset(r.Min.X, y)
		for x := r.Min.X; x < r.Max.X; x++ {
			p := img.Pix[base : base+3 : base+3]
			key := uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
			base += 4
			if _, ok := seen[key]; !ok {
				seen[key] = struct{}{}
				if len(seen) > threshold {
					return true
				}
			}
		}
	}
	return false
}

func hostInfoNow() hostInfo {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	return hostInfo{Hostname: host, CPU: cpuModel(), NumCPU: runtime.NumCPU(), GoOS: runtime.GOOS, GoArch: runtime.GOARCH}
}

func cpuModel() string {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return runtime.GOARCH
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "model name") {
			if i := strings.Index(line, ":"); i >= 0 {
				return strings.TrimSpace(line[i+1:])
			}
		}
	}
	return runtime.GOARCH
}

// --- output -----------------------------------------------------------------

func renderMD(c Comparison) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Phase 25 — tile vs ws-binary vs WebRTC measured comparison (PERF-06)\n\n")
	fmt.Fprintf(&b, "Generated %s on %s (%d CPU, %s/%s). Hermetic replay of the committed `%s` near-lossless PNG corpus (%s viewport); binds no port, no browser, no network. %d CPU iterations, ws-binary JPEG q%d, VP8 @%dkbps/%dfps.\n\n",
		c.GeneratedAt, c.Host.CPU, c.Host.NumCPU, c.Host.GoOS, c.Host.GoArch, c.Corpus, c.Viewport, c.Iterations, c.JpegQuality, c.VP8.BitrateKbps, c.VP8.Fps)
	if !c.VP8.Available {
		fmt.Fprintf(&b, "> **WebRTC/VP8 column: %s** (cgo-free build). Re-run under a cgo build (`CGO_ENABLED=1` with libvpx) for the VP8 numbers.\n\n", c.VP8.Note)
	}

	fmt.Fprintf(&b, "## Bytes/frame (per regime × transport)\n\n")
	fmt.Fprintf(&b, "Tile = REAL changed-tile envelope (meta+payload) via internal/tile.Sink; ws-binary = REAL WSBinarySink full-frame JPEG-q%d envelope; WebRTC = VP8 stream. Mean is over all frames (incl. the initial keyframe); Δ-mean is the steady-state delta (frames 1..N-1).\n\n", c.JpegQuality)
	fmt.Fprintf(&b, "| regime | tile mean | tile Δ-mean | tile p50 | ws-binary mean | WebRTC-VP8 mean |\n|---|---:|---:|---:|---:|---:|\n")
	for _, r := range c.PerRegime {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", r.Regime,
			bfmt(r.Tile.BytesPerFrameMean), bfmt(r.Tile.DeltaMeanBytes), bfmt(r.Tile.BytesPerFrameP50),
			bfmt(r.WSBinary.BytesPerFrameMean), vp8Cell(r.WebRTCVP8, r.WebRTCVP8.BytesPerFrameMean))
	}
	fmt.Fprintf(&b, "\n- Tile keyframe (first full frame) bytes per regime: ")
	for i, r := range c.PerRegime {
		if i > 0 {
			fmt.Fprintf(&b, ", ")
		}
		fmt.Fprintf(&b, "%s=%s", r.Regime, bfmt(r.Tile.KeyframeBytes))
	}
	fmt.Fprintf(&b, ".\n\n")

	fmt.Fprintf(&b, "## Server encode+hash CPU (ms/frame, p50 / p95)\n\n")
	fmt.Fprintf(&b, "tile = full Sink.SendFrame pipeline (decode+hash+classify+per-tile encode+marshal); ws-binary = full-frame q%d encode only; WebRTC = JPEG/RGBA→I420→VP8 transcode.\n\n", c.JpegQuality)
	fmt.Fprintf(&b, "| regime | tile p50 | tile p95 | ws-binary p50 | ws-binary p95 | WebRTC-VP8 p50 | WebRTC-VP8 p95 |\n|---|---:|---:|---:|---:|---:|---:|\n")
	for _, r := range c.PerRegime {
		fmt.Fprintf(&b, "| %s | %.3f | %.3f | %.3f | %.3f | %s | %s |\n", r.Regime,
			r.Tile.ServerEncodeCPUMs.P50, r.Tile.ServerEncodeCPUMs.P95,
			r.WSBinary.ServerEncodeCPUMs.P50, r.WSBinary.ServerEncodeCPUMs.P95,
			cpuCell(r.WebRTCVP8, r.WebRTCVP8.ServerEncodeCPUMs.P50), cpuCell(r.WebRTCVP8, r.WebRTCVP8.ServerEncodeCPUMs.P95))
	}
	fmt.Fprintf(&b, "\n")

	fmt.Fprintf(&b, "## Worst-case client decode+composite CPU (navigate, ms/frame)\n\n")
	fmt.Fprintf(&b, "%s\n\n", c.ClientDecode.Note)
	fmt.Fprintf(&b, "| transport | p50 | p95 |\n|---|---:|---:|\n")
	fmt.Fprintf(&b, "| tile (decode N tiles + composite) | %.3f | %.3f |\n", c.ClientDecode.TileDecodeCompMs.P50, c.ClientDecode.TileDecodeCompMs.P95)
	fmt.Fprintf(&b, "| ws-binary (one full-frame decode) | %.3f | %.3f |\n", c.ClientDecode.WSBinaryDecodeMs.P50, c.ClientDecode.WSBinaryDecodeMs.P95)
	if c.ClientDecode.WebRTCVP8Avail {
		fmt.Fprintf(&b, "| WebRTC-VP8 (one keyframe decode) | %.3f | %.3f |\n", c.ClientDecode.WebRTCVP8Ms.P50, c.ClientDecode.WebRTCVP8Ms.P95)
	} else {
		fmt.Fprintf(&b, "| WebRTC-VP8 (one keyframe decode) | n/a | n/a |\n")
	}
	fmt.Fprintf(&b, "\n")

	fmt.Fprintf(&b, "## Text SSIM (regime %s, %s; text-dominant: %.1f%% of tiles are ≤256-colour)\n\n", c.TextSSIM.Regime, c.TextSSIM.Frame, c.TextSSIM.Le256TileFraction*100)
	fmt.Fprintf(&b, "Reference: %s. Method: %s.\n\n", c.TextSSIM.Reference, c.TextSSIM.Method)
	fmt.Fprintf(&b, "| transport | SSIM |\n|---|---:|\n")
	fmt.Fprintf(&b, "| tile | %.4f |\n", c.TextSSIM.TileSSIM)
	fmt.Fprintf(&b, "| ws-binary (JPEG q%d) | %.4f |\n", c.JpegQuality, c.TextSSIM.WSBinarySSIM)
	if c.TextSSIM.WebRTCAvail {
		fmt.Fprintf(&b, "| WebRTC-VP8 | %.4f |\n", c.TextSSIM.WebRTCVP8SSIM)
	} else {
		fmt.Fprintf(&b, "| WebRTC-VP8 | n/a |\n")
	}
	fmt.Fprintf(&b, "\n- %s\n\n", c.TextSSIM.Note)

	fmt.Fprintf(&b, "## Navigation latency (re-reported)\n\n")
	fmt.Fprintf(&b, "- Methodology: %s\n", c.NavLatency.Methodology)
	fmt.Fprintf(&b, "- WS glass-to-glass: p50 %.3f ms / p95 %.3f ms.\n", c.NavLatency.WSGlassToGlassP50, c.NavLatency.WSGlassToGlassP95)
	fmt.Fprintf(&b, "- WebRTC: jitter-buffer %s; %s.\n", c.NavLatency.WebRTCJitterBufMs, c.NavLatency.WebRTCComposedE2E)
	fmt.Fprintf(&b, "- %s\n", c.NavLatency.TileNote)
	fmt.Fprintf(&b, "- Refs: %s.\n", strings.Join(c.NavLatency.Refs, "; "))
	fmt.Fprintf(&b, "- Caveat: %s\n\n", c.NavLatency.Caveat)

	fmt.Fprintf(&b, "## No-freeze convergence (re-reported)\n\n")
	fmt.Fprintf(&b, "- %s\n", c.NoFreeze.Result)
	fmt.Fprintf(&b, "- Forced loss (W): %s\n", c.NoFreeze.ForcedLoss)
	fmt.Fprintf(&b, "- Refresh bound: %s\n", c.NoFreeze.RefreshBound)
	fmt.Fprintf(&b, "- Test: %s\n", c.NoFreeze.Test)
	fmt.Fprintf(&b, "- Caveat: %s\n\n", c.NoFreeze.Caveat)

	fmt.Fprintf(&b, "## Methodology\n\n")
	for _, m := range c.Methodology {
		fmt.Fprintf(&b, "- %s\n", m)
	}
	fmt.Fprintf(&b, "\n## Caveats (honest reporting, D-03)\n\n")
	for _, cv := range c.Caveats {
		fmt.Fprintf(&b, "- %s\n", cv)
	}
	fmt.Fprintf(&b, "\n_Objective measurement only (PERF-06). The default-transport decision is plan 25-02; this harness changes no shipped default._\n")
	return b.String()
}

func bfmt(v float64) string { return fmt.Sprintf("%.0f", v) }

func vp8Cell(m transportMetrics, v float64) string {
	if !m.Available {
		return "n/a"
	}
	return bfmt(v)
}

func cpuCell(m transportMetrics, v float64) string {
	if !m.Available {
		return "n/a"
	}
	return fmt.Sprintf("%.3f", v)
}

func printSummary(c Comparison, jsonPath, mdPath string) {
	fmt.Fprintf(os.Stderr, "\n=== tile vs ws-binary vs WebRTC (bytes/frame mean) ===\n")
	for _, r := range c.PerRegime {
		fmt.Fprintf(os.Stderr, "%-16s tile=%-8.0f ws-binary=%-8.0f webrtc-vp8=%s\n",
			r.Regime, r.Tile.BytesPerFrameMean, r.WSBinary.BytesPerFrameMean, vp8Cell(r.WebRTCVP8, r.WebRTCVP8.BytesPerFrameMean))
	}
	fmt.Fprintf(os.Stderr, "text SSIM (%s, %.0f%% <=256): tile=%.4f ws-binary=%.4f webrtc-vp8=%s\n", c.TextSSIM.Regime, c.TextSSIM.Le256TileFraction*100,
		c.TextSSIM.TileSSIM, c.TextSSIM.WSBinarySSIM, ssimCell(c.TextSSIM))
	fmt.Fprintf(os.Stderr, "wrote %s and %s\n", jsonPath, mdPath)
}

func ssimCell(s ssimBlock) string {
	if !s.WebRTCAvail {
		return "n/a"
	}
	return fmt.Sprintf("%.4f", s.WebRTCVP8SSIM)
}

func writeJSON(path string, v any) {
	f, err := os.Create(path)
	if err != nil {
		fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fatalf("encode %s: %v", path, err)
	}
}

func writeFile(path, content string) {
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		fatalf("write %s: %v", path, err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "tilecompare: "+format+"\n", args...)
	os.Exit(1)
}
