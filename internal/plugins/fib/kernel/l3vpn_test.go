// Design: docs/architecture/mpls/mpls-kernel.md -- L3VPN VRF OpPop dispatch and validation
package fibkernel

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
)

// VALIDATES: spec-vrf-8a AC-1, AC-4 -- fib-kernel admits OpPop with valid
// route tables (254, 1000, 1999) without an RSVP bypass packet-mark and threads
// popTableID to mplsBackend.addMPLSSwap (for both add and remove), keeps the
// 0x5a000000 mark requirement on OpPush, and refuses OpPop with invalid
// TableIDs or a valid NextHop alongside a nonzero TableID.
// PREVENTS: VRF OpPop entries being rejected by the RSVP bypass mark guard or
// leaking invalid tables / addressed VRF pops into the kernel backend.
func TestKernelL3VPNPop(t *testing.T) {
	t.Run("accepts valid route table OpPop without bypass mark", func(t *testing.T) {
		mb := newMPLSMockBackend()
		f := newFIBKernel(mb)
		bus := newMPLSApplyBus(t, f)

		cases := []struct {
			inLabel uint32
			tableID uint32
			fec     string
		}{
			{inLabel: 80000, tableID: 1000, fec: "10.10.10.0/24"},
			{inLabel: 80001, tableID: 254, fec: "192.0.2.0/24"},
			{inLabel: 80002, tableID: 1999, fec: "2001:db8:10::/64"},
		}
		for i, tc := range cases {
			entry := mplsfibevents.Entry{
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: tc.inLabel,
				TableID: tc.tableID,
				FEC:     netip.MustParsePrefix(tc.fec),
				Source:  3,
			}
			require.NoError(t, mplsfibevents.Apply(bus, []mplsfibevents.Entry{entry}), "table %d", tc.tableID)
			require.Len(t, mb.swapsAdded, i+1)
			assert.Equal(t, tc.inLabel, mb.swapsAdded[i].in)
			assert.Equal(t, tc.tableID, mb.swapsAdded[i].popTableID)
			assert.Empty(t, mb.swapsAdded[i].out)
			assert.False(t, mb.swapsAdded[i].nh.IsValid())
			assert.Equal(t, uint16(3), f.mplsSwaps[tc.inLabel].source)
		}

		// Removing a VRF OpPop clears it through delMPLSSwap.
		rm := mplsfibevents.Entry{
			Action:  mplsfibevents.ActionRemove,
			Op:      mplsfibevents.OpPop,
			InLabel: 80000,
			TableID: 1000,
			FEC:     netip.MustParsePrefix("10.10.10.0/24"),
			Source:  3,
		}
		require.NoError(t, mplsfibevents.Apply(bus, []mplsfibevents.Entry{rm}))
		assert.Equal(t, []uint32{80000}, mb.swapsDeleted)
		_, stillTracked := f.mplsSwaps[80000]
		assert.False(t, stillTracked)
	})

	t.Run("OpPush still requires bypass context mark", func(t *testing.T) {
		ctxMB := &mplsContextMockBackend{mplsMockBackend: newMPLSMockBackend()}
		f := newFIBKernel(ctxMB)
		bus := newMPLSApplyBus(t, f)

		fec := netip.MustParsePrefix("198.51.100.0/24")
		nh := netip.MustParseAddr("10.0.0.5")

		badPush := mplsfibevents.Entry{
			Action:    mplsfibevents.ActionAdd,
			Op:        mplsfibevents.OpPush,
			TableID:   1000,
			FEC:       fec,
			NextHop:   nh,
			OutLabels: []uint32{300},
		}
		err := mplsfibevents.Apply(bus, []mplsfibevents.Entry{badPush})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "outside the bypass namespace")
		assert.Empty(t, ctxMB.contextsAdded)

		goodPush := badPush
		goodPush.TableID = 0x5a000001
		require.NoError(t, mplsfibevents.Apply(bus, []mplsfibevents.Entry{goodPush}))
		require.Len(t, ctxMB.contextsAdded, 1)
		assert.Equal(t, uint32(0x5a000001), ctxMB.contextsAdded[0].TableID)
	})

	t.Run("refuses invalid OpPop table IDs and addressed VRF OpPop", func(t *testing.T) {
		nh := netip.MustParseAddr("10.0.0.5")
		refused := map[string]mplsfibevents.Entry{
			"table 7": {
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 80010,
				TableID: 7,
			},
			"table 999": {
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 80011,
				TableID: 999,
			},
			"table 2000": {
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 80012,
				TableID: 2000,
			},
			"bypass mark table on OpPop": {
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 80013,
				TableID: 0x5a000001,
			},
			"valid NextHop with VRF TableID": {
				Action:  mplsfibevents.ActionAdd,
				Op:      mplsfibevents.OpPop,
				InLabel: 80014,
				TableID: 1000,
				NextHop: nh,
			},
		}

		for name, entry := range refused {
			t.Run(name, func(t *testing.T) {
				mb := newMPLSMockBackend()
				f := newFIBKernel(mb)
				err := mplsfibevents.Apply(newMPLSApplyBus(t, f), []mplsfibevents.Entry{entry})
				require.Error(t, err)
				assert.True(t, strings.Contains(err.Error(), "pop") || strings.Contains(err.Error(), "invalid"),
					"unexpected error %v", err)
				assert.Empty(t, mb.swapsAdded)
				assert.Empty(t, f.mplsSwaps)
			})
		}
	})
}
