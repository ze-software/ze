// Design: docs/architecture/config/yang-config-design.md -- source-address auto before conversion

package l2tpauthradius

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestL2TPRADIUSSourceAutoBeforeConversion verifies L2TP RADIUS treats absent
// and "auto" identically and refuses unspecified addresses and "listener"
// before Phase 2 adds per-server listener resolution.
//
// VALIDATES: Phase 1 -- L2TP RADIUS routes source-address through network.ParseSourceAddress.
// PREVENTS: auto failing as an invalid IP address or 0.0.0.0 passing before Phase 2.
func TestL2TPRADIUSSourceAutoBeforeConversion(t *testing.T) {
	buildTree := func(source string) map[string]any {
		rad := map[string]any{
			"server": map[string]any{
				"isp1": map[string]any{
					"address": "192.0.2.30",
					"key":     "secret",
				},
			},
		}
		if source != "" {
			rad["source-address"] = source
		}
		return map[string]any{
			"l2tp": map[string]any{
				"auth": map[string]any{
					"radius": rad,
				},
			},
		}
	}

	for _, raw := range []string{"", "auto"} {
		cfg, err := parseConfigFromTree(buildTree(raw))
		if err != nil {
			t.Fatalf("parseConfigFromTree(%q): %v", raw, err)
		}
		if cfg.SourceAddress != nil {
			t.Fatalf("parseConfigFromTree(%q) SourceAddress = %v, want nil", raw, cfg.SourceAddress)
		}
	}
	if _, err := parseConfigFromTree(buildTree("0.0.0.0")); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Fatalf("parseConfigFromTree(0.0.0.0) err = %v, want ErrUnspecifiedSource", err)
	}
	if _, err := parseConfigFromTree(buildTree("listener")); err == nil {
		t.Fatal("parseConfigFromTree(listener) = nil, want error")
	}
}
