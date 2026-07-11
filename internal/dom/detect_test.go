package dom

// HYBRID-01 (v7.0): unit tests for the PURE NO-GO classification decision
// (classifyCounts) — the class boundaries, rich-media precedence, the conservative
// blind-subtree divergence margin, and (critically) the NO-FALSE-POSITIVE case: a
// GO page (zero divergence, no rich media) is never demoted. No browser; both legs.
// The live-CDP end-to-end behavior (does DOMSnapshot pierce closed shadow? do the
// counts diverge?) is proven separately by the requireChromium E2E in the server
// package — this locks the decision logic in isolation.

import "testing"

func TestClassifyCounts(t *testing.T) {
	cases := []struct {
		name                                         string
		serverNodes, serializable, canvas, video, xo int
		wantClass                                    NoGoClass
		wantNoGo                                     bool
	}{
		// GO / HYBRID pages — the forbidden-false-positive guard. Zero divergence
		// (static-doc measured 427/427) and a below-margin divergence both stay GO.
		{"go_text_article_zero_divergence", 427, 427, 0, 0, 0, NoGoNone, false},
		{"go_below_margin_divergence", 430, 400, 0, 0, 0, NoGoNone, false}, // div 30 < 40
		{"go_at_margin_minus_one", 439, 400, 0, 0, 0, NoGoNone, false},     // div 39 < 40

		// NO-GO classes.
		{"canvas", 40, 40, 1, 0, 0, NoGoCanvas, true},
		{"video", 40, 40, 0, 1, 0, NoGoVideo, true},
		{"cross_origin_iframe", 40, 40, 0, 0, 1, NoGoCrossOrigin, true},
		{"blind_subtree_closed_shadow", 230, 30, 0, 0, 0, NoGoBlindSubtree, true}, // div 200 (measured)
		{"blind_subtree_at_margin", 440, 400, 0, 0, 0, NoGoBlindSubtree, true},    // div 40 == margin

		// Precedence: an explicit rich-media/opaque element (more specific, more
		// certain) wins over a large divergence.
		{"canvas_over_divergence", 500, 100, 1, 0, 0, NoGoCanvas, true},
		{"video_over_canvasless_divergence", 500, 100, 0, 1, 0, NoGoVideo, true},
		{"cross_origin_over_divergence", 500, 100, 0, 0, 1, NoGoCrossOrigin, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := classifyCounts(c.serverNodes, c.serializable, c.canvas, c.video, c.xo)
			if r.Class != c.wantClass {
				t.Errorf("class = %q, want %q (div=%d canvas=%d video=%d xo=%d)",
					r.Class, c.wantClass, r.Divergence, c.canvas, c.video, c.xo)
			}
			if r.IsNoGo() != c.wantNoGo {
				t.Errorf("IsNoGo = %v, want %v", r.IsNoGo(), c.wantNoGo)
			}
			if r.Divergence != c.serverNodes-c.serializable {
				t.Errorf("Divergence = %d, want %d", r.Divergence, c.serverNodes-c.serializable)
			}
		})
	}
}

// TestBlindSubtreeMarginHeadroom documents (and locks) that the tuned margin sits
// safely between the measured GO baseline (static-doc divergence 0) and the measured
// closed-shadow divergence (200): the ~100-node closed roots clear it 5x over, while a
// GO page has zero divergence — huge headroom, so the fail-safe conservative bias
// costs no real detection.
func TestBlindSubtreeMarginHeadroom(t *testing.T) {
	if blindSubtreeMargin <= 0 {
		t.Fatalf("blindSubtreeMargin must be > 0, got %d", blindSubtreeMargin)
	}
	const measuredClosedShadowDivergence = 200 // 39-SUMMARY measured value
	if measuredClosedShadowDivergence <= blindSubtreeMargin {
		t.Fatalf("margin %d not below the measured closed-shadow divergence %d (would miss the F3 case)",
			blindSubtreeMargin, measuredClosedShadowDivergence)
	}
	// A GO page's divergence (0) must be strictly under the margin (no false positive).
	if classifyCounts(427, 427, 0, 0, 0).IsNoGo() {
		t.Fatalf("GO page (427/427) classified NO-GO — false-positive demotion")
	}
}
