//go:build tinygo && ze_core

// Design: docs/architecture/diagnostics/production-diagnostics.md -- TinyGo build-tag stub for localhost pprof server

package main

import (
	"fmt"
	"os"
)

// startPprof is a no-op under TinyGo (net/http/pprof unsupported).
func startPprof(addr string) {
	fmt.Fprintf(os.Stderr, "warning: --pprof not supported in TinyGo build\n")
	os.Exit(1)
}
