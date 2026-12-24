// Design: docs/architecture/config/yang-config-design.md -- source-address auto before conversion

package radius

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
)

// TestRADIUSSourceAutoBeforeConversion verifies RADIUS login treats absent and
// "auto" identically and refuses unspecified addresses and "listener".
//
// VALIDATES: Phase 1 -- RADIUS login routes source-address through network.ParseSourceAddress.
// PREVENTS: auto failing as an invalid IP address or 0.0.0.0 passing before Phase 2.
func TestRADIUSSourceAutoBeforeConversion(t *testing.T) {
	buildTree := func(source string) *config.Tree {
		tree := config.NewTree()
		rad := tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication").GetOrCreateContainer("radius")
		srv := config.NewTree()
		srv.Set("key", "secret")
		rad.AddListEntry("server", "192.0.2.10", srv)
		if source != "" {
			rad.Set("source-address", source)
		}
		return tree
	}

	for _, raw := range []string{"", "auto"} {
		cfg, err := ExtractConfig(buildTree(raw))
		if err != nil {
			t.Fatalf("ExtractConfig(%q): %v", raw, err)
		}
		if cfg.SourceAddress != nil {
			t.Fatalf("ExtractConfig(%q) SourceAddress = %v, want nil", raw, cfg.SourceAddress)
		}
	}

	if _, err := ExtractConfig(buildTree("0.0.0.0")); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Fatalf("ExtractConfig(0.0.0.0) err = %v, want ErrUnspecifiedSource", err)
	}
	if _, err := ExtractConfig(buildTree("listener")); err == nil {
		t.Fatal("ExtractConfig(listener) = nil, want error")
	}
}
