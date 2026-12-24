// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address

package managed

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestManagedSourceAutoBeforeConversion verifies hub client refuses empty,
// unspecified, and unresolved listener source addresses without opening a
// socket, and accepts "auto".
//
// VALIDATES: Phase 3 / AC-3, AC-27, AC-28 -- hub client requires an explicit source-address.
// PREVENTS: absent source-address or 0.0.0.0 dialing silently.
func TestManagedSourceAutoBeforeConversion(t *testing.T) {
	src, err := network.ParseSourceAddress("auto")
	if err != nil {
		t.Fatalf("ParseSourceAddress(auto): %v", err)
	}
	if !src.IsAuto() {
		t.Fatalf("auto = %+v, want auto", src)
	}
	for _, tc := range []struct {
		name string
		raw  string
		want error
	}{
		{name: "empty", raw: "", want: network.ErrUnstatedSource},
		{name: "unspecified", raw: "0.0.0.0", want: network.ErrUnspecifiedSource},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := network.ParseSourceAddress(tc.raw); !errors.Is(err, tc.want) {
				t.Fatalf("ParseSourceAddress(%q) err = %v, want %v", tc.raw, err, tc.want)
			}
		})
	}
	t.Run("listener", func(t *testing.T) {
		parsed, err := network.ParseSourceAddress("listener")
		if err != nil {
			t.Fatalf("ParseSourceAddress(listener): %v", err)
		}
		var dialer network.RealDialer
		if err := dialer.SetSourceAddress(parsed); !errors.Is(err, network.ErrListenerSourceUnresolved) {
			t.Fatalf("SetSourceAddress(listener) err = %v, want %v", err, network.ErrListenerSourceUnresolved)
		}
	})
}
