// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address

package tacacs

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestTACACSSourceRequiresExplicitValue verifies parseServerSource accepts
// "auto" and refuses unstated, unspecified, and listener source addresses.
//
// VALIDATES: Phase 2b / AC-1, AC-3, AC-28 -- TACACS+ server requires explicit source-address.
// PREVENTS: absent source-address or 0.0.0.0 dialing silently.
func TestTACACSSourceRequiresExplicitValue(t *testing.T) {
	src, err := parseServerSource(TacacsServer{Address: "127.0.0.1:49", SourceAddress: "auto"})
	if err != nil {
		t.Fatalf("parseServerSource(auto): %v", err)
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
		{name: "listener", raw: "listener", want: network.ErrListenerSourceUnresolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseServerSource(TacacsServer{Address: "127.0.0.1:49", SourceAddress: tc.raw}); !errors.Is(err, tc.want) {
				t.Fatalf("parseServerSource(%q) err = %v, want %v", tc.raw, err, tc.want)
			}
		})
	}
}
