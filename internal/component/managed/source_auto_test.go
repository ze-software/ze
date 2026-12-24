// Design: docs/architecture/config/yang-config-design.md -- source-address auto before conversion

package managed

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestManagedSourceAutoBeforeConversion verifies hub client treats absent and
// "auto" identically and refuses unspecified addresses.
//
// VALIDATES: Phase 1 -- managed client routes source-address through network.ParseSourceAddress.
// PREVENTS: auto failing as an invalid IP address before Phase 3 conversion.
func TestManagedSourceAutoBeforeConversion(t *testing.T) {
	for _, raw := range []string{"", "auto"} {
		src, err := parseManagedSourceAddress(raw)
		if err != nil {
			t.Fatalf("parseManagedSourceAddress(%q): %v", raw, err)
		}
		if !src.IsAuto() {
			t.Fatalf("parseManagedSourceAddress(%q) = %+v, want auto", raw, src)
		}
	}
	if _, err := parseManagedSourceAddress("0.0.0.0"); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Fatalf("0.0.0.0 err = %v, want ErrUnspecifiedSource", err)
	}
}
