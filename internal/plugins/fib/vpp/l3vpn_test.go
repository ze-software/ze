// Design: docs/architecture/mpls/mpls-kernel.md -- VPP VRF DEAG egress pop and forwarding readback tests
// Related: mpls.go -- govppMPLSBackend.addLabelRoutes, labelRoute.hasIPTable, labelPath
// Related: mplsentry.go -- addLabelEntryLocked VRF TableID mapping
// Related: mplsforwarding.go -- dumpLabelForwarding VRF TableID readback

package fibvpp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/mpls"

	"github.com/ze-software/ze/internal/core/mplsfib"
)

// TestVPPL3VPNLabelRoute proves that fib-vpp preserves explicit VRF table IDs
// on DEAG OpPop label routes without breaking default-table label programming
// or readback.
//
// VALIDATES: AC-3 (hasIPTable preservation in govppMPLSBackend.addLabelRoutes,
// addLabelEntryLocked vppTableOf mapping for VRF/254/0 and refusal of invalid
// tables, delLabelRoutes deleting EOS=1 and EOS=0, and dumpLabelForwarding
// reporting TableID only on VRF DEAG pop rows).
// PREVENTS: govppMPLSBackend.addLabelRoutes overwriting VRF ipTableID with
// b.tableID, networkinstance.ValidateRouteTable(0) breaking TableID == 0 pops,
// or dumpLabelForwarding omitting table-id on VRF pops or leaking it onto
// default-table/swap/next-hop rows.
func TestVPPL3VPNLabelRoute(t *testing.T) {
	t.Run("govppMPLSBackend preserves hasIPTable", func(t *testing.T) {
		const mainTable = uint32(7)
		const vrfTable = uint32(1000)

		for _, tc := range []struct {
			name      string
			inLabel   uint32
			fec       string
			wantProto fib_types.FibPathNhProto
		}{
			{
				name:      "ipv4 VRF DEAG pop",
				inLabel:   80000,
				fec:       "10.10.10.0/24",
				wantProto: fib_types.FIB_API_PATH_NH_PROTO_IP4,
			},
			{
				name:      "ipv6 VRF DEAG pop",
				inLabel:   80001,
				fec:       "2001:db8:10::/64",
				wantProto: fib_types.FIB_API_PATH_NH_PROTO_IP6,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ch := &testChannel{}
				b := newGovppMPLSBackend(ch, mainTable, testRouteSource(ch))
				fec := netip.MustParsePrefix(tc.fec)

				require.NoError(t, b.addLabelRoutes(labelRoute{
					inLabel:    tc.inLabel,
					fec:        fec,
					ipTableID:  vrfTable,
					hasIPTable: true,
				}))
				require.Len(t, ch.requests, 2)

				eosReq, ok := ch.requests[0].(*mpls.MplsRouteAddDel)
				require.True(t, ok)
				assert.True(t, eosReq.MrIsAdd)
				assert.Equal(t, uint32(mplsTableZero), eosReq.MrRoute.MrTableID)
				assert.Equal(t, tc.inLabel, eosReq.MrRoute.MrLabel)
				assert.Equal(t, uint8(1), eosReq.MrRoute.MrEos)
				assert.Equal(t, uint8(tc.wantProto), eosReq.MrRoute.MrEosProto)
				require.Len(t, eosReq.MrRoute.MrPaths, 1)
				eosPath := eosReq.MrRoute.MrPaths[0]
				assert.Equal(t, tc.wantProto, eosPath.Proto)
				assert.Equal(t, vrfTable, eosPath.TableID)
				assert.Equal(t, noInterface, eosPath.SwIfIndex)
				assert.Equal(t, []uint32{implicitNullLabel}, pathLabels(eosPath))

				neosReq, ok := ch.requests[1].(*mpls.MplsRouteAddDel)
				require.True(t, ok)
				assert.True(t, neosReq.MrIsAdd)
				assert.Equal(t, uint32(mplsTableZero), neosReq.MrRoute.MrTableID)
				assert.Equal(t, tc.inLabel, neosReq.MrRoute.MrLabel)
				assert.Equal(t, uint8(0), neosReq.MrRoute.MrEos)
				require.Len(t, neosReq.MrRoute.MrPaths, 1)
				neosPath := neosReq.MrRoute.MrPaths[0]
				assert.Equal(t, fib_types.FIB_API_PATH_NH_PROTO_MPLS, neosPath.Proto)
				assert.Equal(t, uint32(mplsTableZero), neosPath.TableID)
				assert.Equal(t, noInterface, neosPath.SwIfIndex)
				assert.Equal(t, []uint32{implicitNullLabel}, pathLabels(neosPath))

				// hasIPTable: false uses b.tableID.
				require.NoError(t, b.addLabelRoutes(labelRoute{
					inLabel: tc.inLabel + 10,
					fec:     fec,
				}))
				require.Len(t, ch.requests, 4)
				defReq, ok := ch.requests[2].(*mpls.MplsRouteAddDel)
				require.True(t, ok)
				assert.Equal(t, uint8(1), defReq.MrRoute.MrEos)
				require.Len(t, defReq.MrRoute.MrPaths, 1)
				assert.Equal(t, mainTable, defReq.MrRoute.MrPaths[0].TableID)
			})
		}
	})

	t.Run("addLabelEntryLocked maps VRF, 254, 0 and refuses invalid", func(t *testing.T) {
		const mainTable = uint32(7)
		fec := netip.MustParsePrefix("10.10.10.0/24")

		newMockWriter := func() (*fibVPP, *mockMPLSBackend) {
			mb := &mockMPLSBackend{}
			f := newFibVPPWithMPLS(&mockBackend{}, mb)
			f.srv6TableID = mainTable
			f.ipTableID = mainTable
			return f, mb
		}

		// TableID 1000 -> ipTableID = 1000, hasIPTable = true.
		f, mb := newMockWriter()
		require.NoError(t, f.addLabelEntryLocked(&mplsfib.Entry{
			Action:  mplsfib.ActionAdd,
			Op:      mplsfib.OpPop,
			InLabel: 80000,
			FEC:     fec,
			TableID: 1000,
			Source:  1,
		}))
		require.Len(t, mb.labelAdds, 1)
		assert.Equal(t, uint32(1000), mb.labelAdds[0].ipTableID)
		assert.True(t, mb.labelAdds[0].hasIPTable)

		// TableID 254 -> ipTableID = f.srv6TableID, hasIPTable = true.
		f, mb = newMockWriter()
		require.NoError(t, f.addLabelEntryLocked(&mplsfib.Entry{
			Action:  mplsfib.ActionAdd,
			Op:      mplsfib.OpPop,
			InLabel: 80002,
			FEC:     fec,
			TableID: 254,
			Source:  1,
		}))
		require.Len(t, mb.labelAdds, 1)
		assert.Equal(t, mainTable, mb.labelAdds[0].ipTableID)
		assert.True(t, mb.labelAdds[0].hasIPTable)

		// TableID 0 -> hasIPTable = false; govppMPLSBackend applies b.tableID.
		f, mb = newMockWriter()
		require.NoError(t, f.addLabelEntryLocked(&mplsfib.Entry{
			Action:  mplsfib.ActionAdd,
			Op:      mplsfib.OpPop,
			InLabel: 80003,
			FEC:     fec,
			TableID: 0,
			Source:  1,
		}))
		require.Len(t, mb.labelAdds, 1)
		assert.False(t, mb.labelAdds[0].hasIPTable)

		w := newLabelWriter(t, mainTable)
		w.fib.srv6TableID = mainTable
		require.NoError(t, w.apply(mplsfib.Entry{
			Action:  mplsfib.ActionAdd,
			Op:      mplsfib.OpPop,
			InLabel: 80003,
			FEC:     fec,
			TableID: 0,
			Source:  1,
		}))
		reqs := w.routes()
		require.Len(t, reqs, 2)
		assert.Equal(t, mainTable, reqs[0].MrRoute.MrPaths[0].TableID)

		// OpSwap with TableID != 0 is refused cleanly.
		f, mb = newMockWriter()
		err := f.addLabelEntryLocked(&mplsfib.Entry{
			Action:    mplsfib.ActionAdd,
			Op:        mplsfib.OpSwap,
			InLabel:   80004,
			OutLabels: []uint32{900},
			NextHop:   netip.MustParseAddr("192.0.2.1"),
			TableID:   1000,
			Source:    1,
		})
		require.Error(t, err)
		assert.Empty(t, mb.labelAdds)
		assert.Empty(t, f.labelOwners)

		// Invalid TableIDs (7, 999, 2000) are refused cleanly without touching VPP.
		for _, badTable := range []uint32{7, 999, 2000} {
			f, mb = newMockWriter()
			err := f.addLabelEntryLocked(&mplsfib.Entry{
				Action:  mplsfib.ActionAdd,
				Op:      mplsfib.OpPop,
				InLabel: 80010,
				FEC:     fec,
				TableID: badTable,
				Source:  1,
			})
			require.Error(t, err, "table %d", badTable)
			assert.Empty(t, mb.labelAdds, "table %d", badTable)
			assert.Equal(t, 0, mb.tables, "table %d must not create MPLS table 0", badTable)
			assert.Empty(t, f.labelOwners, "table %d", badTable)

			wBad := newLabelWriter(t, mainTable)
			wBad.fib.srv6TableID = mainTable
			err = wBad.apply(mplsfib.Entry{
				Action:  mplsfib.ActionAdd,
				Op:      mplsfib.OpPop,
				InLabel: 80010,
				FEC:     fec,
				TableID: badTable,
				Source:  1,
			})
			require.Error(t, err, "apply table %d", badTable)
			assert.Empty(t, wBad.ch.requests, "apply table %d", badTable)
		}
	})

	t.Run("delLabelRoutes deletes both EOS=1 and EOS=0", func(t *testing.T) {
		ch := &testChannel{}
		b := newGovppMPLSBackend(ch, 0, testRouteSource(ch))
		require.NoError(t, b.delLabelRoutes(80000))
		require.Len(t, ch.requests, 2)
		for i, wantEOS := range []uint8{1, 0} {
			req, ok := ch.requests[i].(*mpls.MplsRouteAddDel)
			require.True(t, ok)
			assert.False(t, req.MrIsAdd)
			assert.Equal(t, uint32(mplsTableZero), req.MrRoute.MrTableID)
			assert.Equal(t, uint32(80000), req.MrRoute.MrLabel)
			assert.Equal(t, wantEOS, req.MrRoute.MrEos)
		}

		// Also verify ActionRemove through mplsfib.Apply clears labelOwners.
		w := newLabelWriter(t, 7)
		w.fib.srv6TableID = 7
		fec := netip.MustParsePrefix("10.10.10.0/24")
		require.NoError(t, w.apply(mplsfib.Entry{
			Action:  mplsfib.ActionAdd,
			Op:      mplsfib.OpPop,
			InLabel: 80000,
			FEC:     fec,
			TableID: 1000,
			Source:  1,
		}))
		assert.Contains(t, w.fib.labelOwners, uint32(80000))
		before := len(w.routes())
		require.NoError(t, w.apply(mplsfib.Entry{
			Action:  mplsfib.ActionRemove,
			Op:      mplsfib.OpPop,
			InLabel: 80000,
			FEC:     fec,
			TableID: 1000,
			Source:  1,
		}))
		dels := w.routes()[before:]
		require.Len(t, dels, 2)
		assert.False(t, dels[0].MrIsAdd)
		assert.Equal(t, uint8(1), dels[0].MrRoute.MrEos)
		assert.False(t, dels[1].MrIsAdd)
		assert.Equal(t, uint8(0), dels[1].MrRoute.MrEos)
		assert.NotContains(t, w.fib.labelOwners, uint32(80000))
	})

	t.Run("dumpLabelForwarding sets TableID on VRF DEAG pop only", func(t *testing.T) {
		vrfPop := labelRoute{
			inLabel:    80000,
			fec:        netip.MustParsePrefix("10.10.10.0/24"),
			ipTableID:  1000,
			hasIPTable: true,
		}
		vrfPopS1, err := labelRouteFor(vrfPop, 1)
		require.NoError(t, err)
		vrfPopS0, err := labelRouteFor(vrfPop, 0)
		require.NoError(t, err)

		vrfPop6 := labelRoute{
			inLabel:    80001,
			fec:        netip.MustParsePrefix("2001:db8:10::/64"),
			ipTableID:  1999,
			hasIPTable: true,
		}
		vrfPop6S1, err := labelRouteFor(vrfPop6, 1)
		require.NoError(t, err)
		vrfPop6S0, err := labelRouteFor(vrfPop6, 0)
		require.NoError(t, err)

		defZeroPopS1, err := labelRouteFor(labelRoute{
			inLabel:   80010,
			fec:       netip.MustParsePrefix("192.0.2.0/24"),
			ipTableID: 0,
		}, 1)
		require.NoError(t, err)
		def254PopS1, err := labelRouteFor(labelRoute{
			inLabel:   80011,
			fec:       netip.MustParsePrefix("192.0.2.0/24"),
			ipTableID: 254,
		}, 1)
		require.NoError(t, err)
		nhPopS1, err := labelRouteFor(labelRoute{
			inLabel:   80012,
			nextHop:   netip.MustParseAddr("192.0.2.1"),
			ipTableID: 1000,
		}, 1)
		require.NoError(t, err)
		swapS1, err := labelRouteFor(labelRoute{
			inLabel:   80013,
			outLabels: []uint32{90001},
			nextHop:   netip.MustParseAddr("192.0.2.1"),
			ipTableID: 1000,
		}, 1)
		require.NoError(t, err)

		ch := &forwardingChannel{
			labelRoutes: []mpls.MplsRoute{
				// Deliberately place S=0 before S=1 for 80001 to verify S=1 wins.
				vrfPopS1,
				vrfPopS0,
				vrfPop6S0,
				vrfPop6S1,
				defZeroPopS1,
				def254PopS1,
				nhPopS1,
				swapS1,
			},
		}

		rows, err := dumpLabelForwarding(ch)
		require.NoError(t, err)
		require.Len(t, rows, 6)

		byLabel := make(map[int]mplsfib.ForwardingEntry, len(rows))
		for _, r := range rows {
			byLabel[r.entry.InLabel] = r.entry
		}

		require.NotNil(t, byLabel[80000].TableID)
		assert.Equal(t, uint32(1000), *byLabel[80000].TableID)
		assert.Equal(t, "pop", byLabel[80000].Operation)
		assert.Empty(t, byLabel[80000].OutLabels)
		assert.Empty(t, byLabel[80000].NextHop)

		require.NotNil(t, byLabel[80001].TableID)
		assert.Equal(t, uint32(1999), *byLabel[80001].TableID)
		assert.Equal(t, "pop", byLabel[80001].Operation)

		assert.Nil(t, byLabel[80010].TableID, "default table 0 pop keeps TableID nil")
		assert.Equal(t, "pop", byLabel[80010].Operation)

		assert.Nil(t, byLabel[80011].TableID, "default table 254 pop keeps TableID nil")
		assert.Equal(t, "pop", byLabel[80011].Operation)

		assert.Nil(t, byLabel[80012].TableID, "next-hop pop keeps TableID nil")
		assert.Equal(t, "pop", byLabel[80012].Operation)
		assert.Equal(t, "192.0.2.1", byLabel[80012].NextHop)

		assert.Nil(t, byLabel[80013].TableID, "swap keeps TableID nil")
		assert.Equal(t, "swap", byLabel[80013].Operation)
	})
}
