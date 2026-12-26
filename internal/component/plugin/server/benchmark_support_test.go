package server

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// internalBuildTestWireToPath returns the path map and the resolved schema it
// comes from, so each caller supplies argument definitions for that same model.
func internalBuildTestWireToPath(tb testing.TB) (map[string]string, *yang.Resolved) {
	tb.Helper()
	loader, err := yang.DefaultLoader()
	if err != nil {
		tb.Fatalf("resolve the YANG schema this binary links: %v", err)
	}
	return yang.WireMethodToPath(loader), loader
}

func loadBenchmarkBuiltins(b *testing.B, d *dispatch.Dispatcher) error {
	b.Helper()
	paths, loader := internalBuildTestWireToPath(b)
	return dispatch.LoadBuiltins(d, paths, nil, nil, yang.PathToArgDefs(loader), yang.BuildCommandTree(loader))
}
