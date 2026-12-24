// Design: docs/architecture/config/yang-config-design.md -- source-address auto before conversion

package bmp

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestBMPSourceAutoBeforeConversion verifies BMP sender rejects unspecified
// source addresses instead of falling back to OS default, and accepts empty
// and "auto" before Phase 3 conversion.
//
// VALIDATES: Phase 1 / Section 9.1 -- BMP never dials from OS default on invalid source.
// PREVENTS: invalid source-address silently falling back to an OS-selected source.
func TestBMPSourceAutoBeforeConversion(t *testing.T) {
	for _, raw := range []string{"", "auto"} {
		src := network.SourceAddressAuto()
		var err error
		if raw != "" {
			src, err = network.ParseSourceAddress(raw)
		}
		if err != nil {
			t.Fatalf("ParseSourceAddress(%q): %v", raw, err)
		}
		if !src.IsAuto() {
			t.Fatalf("raw %q resolved to %+v, want auto", raw, src)
		}
	}
	if _, err := network.ParseSourceAddress("0.0.0.0"); !errors.Is(err, network.ErrUnspecifiedSource) {
		t.Fatalf("0.0.0.0 err = %v, want ErrUnspecifiedSource", err)
	}
}
