//go:build !ze_distro

package yang

import (
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
)

func TestMinimalBuildRegistersUpdateSchema(t *testing.T) {
	// VALIDATES: minimal (no-tag) build still registers the shared update command tree.
	// PREVENTS: gating firmware implementation code from removing update bgp peer prefix.
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if _, held := schema.Module("ze-cli-update-cmd"); !held {
		t.Fatal("ze-cli-update-cmd module not registered")
	}
}
