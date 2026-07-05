package input

import (
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// Resize updates the remote viewport to w×h CSS pixels with DeviceScaleFactor
// pinned to 1 (SPEC §12.5). Pinning DSF=1 keeps the 1:1 coordinate mapping the
// input dispatch relies on: a CSS pixel at (x, y) is exactly one dispatched
// pixel, regardless of the host's physical resolution.
func Resize(page *rod.Page, w, h int) error {
	return page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             w,
		Height:            h,
		DeviceScaleFactor: 1,
		Mobile:            false,
	})
}
