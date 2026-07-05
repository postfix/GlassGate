package input

import (
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// Resize updates the remote viewport to w×h with the given deviceScaleFactor.
// The client sends its display's devicePixelRatio so Chromium renders at the
// physical pixel density of the client's screen (e.g. a 3440×1440 display at
// DPR 1 renders at 3440×1440; a 2560×1440 at DPR 2 renders at 5120×2880).
func Resize(page *rod.Page, w, h int, deviceScaleFactor float64) error {
	if deviceScaleFactor <= 0 {
		deviceScaleFactor = 1
	}
	return page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             w,
		Height:            h,
		DeviceScaleFactor: deviceScaleFactor,
		Mobile:            false,
	})
}
