// Design: docs/architecture/config/yang-config-design.md -- explicit outbound source-address

package flowexport

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// TestFlowExportSourceAutoBeforeConversion verifies flow export refuses empty,
// unspecified, and unresolved listener source addresses without opening a
// socket, and accepts "auto".
//
// VALIDATES: Phase 3 / AC-3, AC-27, AC-28 -- flow export opens UDP sockets only
// with an explicit source-address.
// PREVENTS: absent source-address or 0.0.0.0 binding silently.
func TestFlowExportSourceAutoBeforeConversion(t *testing.T) {
	sender, err := NewSender("127.0.0.1", 6343, "auto", DatagramSizeDefault)
	if err != nil {
		t.Fatalf("NewSender(auto): %v", err)
	}
	if err := sender.Close(); err != nil {
		t.Fatalf("Close(auto): %v", err)
	}
	for _, tc := range []struct {
		name string
		src  string
		want error
	}{
		{name: "empty", src: "", want: network.ErrUnstatedSource},
		{name: "unspecified", src: "0.0.0.0", want: network.ErrUnspecifiedSource},
		{name: "listener", src: "listener", want: network.ErrListenerSourceUnresolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewSender("127.0.0.1", 6343, tc.src, DatagramSizeDefault); !errors.Is(err, tc.want) {
				t.Fatalf("NewSender(%q) err = %v, want %v", tc.src, err, tc.want)
			}
		})
	}
}
