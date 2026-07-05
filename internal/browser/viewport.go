package browser

import (
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"

	"github.com/postfix/GlassGate/internal/config"
)

// applyViewport pins the page's device metrics to the configured geometry with a
// fixed device-scale-factor and mobile emulation off (SPEC §9). Pinning the
// metrics keeps the client-canvas -> viewport coordinate mapping honest for the
// later input phases (research/PITFALLS Pitfall 4), and avoids Chromium falling
// back to a mobile layout on a headless host (Pitfall 8).
func applyViewport(page *rod.Page, cfg config.Config) error {
	return page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             cfg.Browser.DefaultWidth,
		Height:            cfg.Browser.DefaultHeight,
		DeviceScaleFactor: cfg.Browser.DefaultDeviceScale,
		Mobile:            false,
	})
}
