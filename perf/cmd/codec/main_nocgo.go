//go:build !cgo

// The JPEG-vs-WebP comparison requires the cgo WebP encoder (internal/codec under
// cgo). This stub keeps `CGO_ENABLED=0 go build ./...` succeeding (CODEC-03) while
// making the cgo requirement explicit at run time.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "codec: the JPEG-vs-WebP comparison requires a cgo build (CGO_ENABLED=1 with libwebp)")
	os.Exit(1)
}
