// Design: docs/architecture/config/yang-config-design.md -- source-address auto before conversion

package tacacs

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestTACACSSourceAutoBeforeConversion verifies TACACS+ treats absent and
// "auto" identically and refuses unspecified addresses.
//
// VALIDATES: Phase 1 -- TACACS+ routes source-address through network.ParseSourceAddress.
// PREVENTS: auto failing as an invalid IP address before Phase 2 conversion.
func TestTACACSSourceAutoBeforeConversion(t *testing.T) {
	for _, raw := range []string{"", "auto"} {
		src, err := parseTACACSSourceAddress(raw)
		if err != nil {
			t.Fatalf("parseTACACSSourceAddress(%q): %v", raw, err)
		}
		if !src.IsAuto() {
			t.Fatalf("parseTACACSSourceAddress(%q) = %+v, want auto", raw, src)
		}
	}
	if _, err := parseTACACSSourceAddress("0.0.0.0"); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Fatalf("0.0.0.0 err = %v, want ErrUnspecifiedSource", err)
	}
}
