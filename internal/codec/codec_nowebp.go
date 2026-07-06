//go:build !cgo

// This file is the cgo-free half of the codec build-tag split (CODEC-03). It is
// compiled ONLY when cgo is disabled (CGO_ENABLED=0) and deliberately registers
// nothing: with no libwebp binding available, "webp" is simply absent from the
// registry, so codec.Lookup("webp") returns false and config validation fails
// loud ("webp requires a cgo build"). The presence of this file makes the split
// explicit and keeps the package compiling with zero C dependencies — the
// cgo-free fallback INV-01/CODEC-03 require, and the leg Phase 14 re-verifies.
package codec
