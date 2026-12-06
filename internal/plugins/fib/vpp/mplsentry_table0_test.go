// Design: docs/architecture/mpls/mpls-kernel.md -- table-0 OpPush refusal on fib-vpp
package fibvpp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/mplsfib"
)

// TestFibVPPRefusesTableZeroPush verifies fib-vpp refuses table-0 OpPush adds
// and removes on (mpls-fib, entry) without programming VPP routes.
//
// VALIDATES: AC-10 -- fib-vpp rejects table-0 OpPush (labeled, empty stack,
// and remove) with an error naming sysrib and sends zero VPP requests.
// PREVENTS: a table-0 OpPush on mpls-fib bypassing sysrib arbitration on VPP
// (D-1, D-2).
func TestFibVPPRefusesTableZeroPush(t *testing.T) {
	w := newLabelWriter(t, 0)
	fec := netip.MustParsePrefix("198.51.100.0/24")
	nh := netip.MustParseAddr("192.0.2.1")

	cases := []struct {
		name  string
		entry mplsfib.Entry
	}{
		{
			name: "add labeled table-0 push",
			entry: mplsfib.Entry{
				Action:    mplsfib.ActionAdd,
				Op:        mplsfib.OpPush,
				FEC:       fec,
				OutLabels: []uint32{300},
				NextHop:   nh,
				Source:    1,
			},
		},
		{
			name: "add implicit-null table-0 push",
			entry: mplsfib.Entry{
				Action:  mplsfib.ActionAdd,
				Op:      mplsfib.OpPush,
				FEC:     fec,
				NextHop: nh,
				Source:  1,
			},
		},
		{
			name: "remove table-0 push",
			entry: mplsfib.Entry{
				Action: mplsfib.ActionRemove,
				Op:     mplsfib.OpPush,
				FEC:    fec,
				Source: 1,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := w.apply(tc.entry)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "sysrib")
		})
	}
	assert.Empty(t, w.ch.requests, "refused table-0 pushes must send no VPP requests")
}
