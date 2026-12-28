package fibvpp

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestFIBVPPClearsNoSuchFIBAndTablePurge verifies that VPP NO_SUCH_FIB errors
// during route withdrawal or stale-route sweeping clear installed entries,
// failure records, and route-source leftovers for the deleted non-main table
// without suppressing NO_SUCH_FIB on installs, while retireTables purges the
// batcher and lets the same table ID be recreated cleanly.
//
// VALIDATES: spec-vrf-5-dynamic AC-4, Phase 4 (fib-vpp NO_SUCH_FIB cleanup &
// pre-teardown table retire).
// PREVENTS: stale f.installed, routeFailures, or batcher slots blocking table
// reuse after VRF deletion races ahead of route withdrawal.
func TestFIBVPPClearsNoSuchFIBAndTablePurge(t *testing.T) {
	t.Run("remove ignores NO_SUCH_FIB and purges VRF table state while install still fails", func(t *testing.T) {
		ch := &testChannel{}
		f := openBoundWriter(t, ch, stillConnected)
		f.routes.keepFailure(ipRouteKey{table: 1000, prefix: netip.MustParsePrefix("10.1.9.0/24")}, errors.New("stale fail"))
		f.routes.keepFailure(ipRouteKey{table: 0, prefix: netip.MustParsePrefix("10.0.9.0/24")}, errors.New("main stale fail"))

		vrfPfx := netip.MustParsePrefix("10.1.0.0/24")
		siblingPfx := netip.MustParsePrefix("10.1.1.0/24")
		mainPfx := netip.MustParsePrefix("10.2.0.0/24")
		otherVRFPfx := netip.MustParsePrefix("10.3.0.0/24")
		nh := netip.MustParseAddr("192.0.2.1")

		// Install into main table (mapped to VPP 0), VRF 1000, and VRF 1001.
		f.processEvent(&incomingBatch{Changes: []incomingChange{
			{Action: routeaction.Add, TableID: testMainTable, Prefix: mainPfx, NextHop: nh},
			{Action: routeaction.Add, TableID: 1000, Prefix: vrfPfx, NextHop: nh},
			{Action: routeaction.Add, TableID: 1001, Prefix: otherVRFPfx, NextHop: nh},
		}})
		// Record a prior failure and refusal in table 1000 plus one in main.
		f.mu.Lock()
		if f.routeFailures == nil {
			f.routeFailures = make(map[srv6RouteKey]routeFailure)
		}
		if f.srv6Refusals == nil {
			f.srv6Refusals = make(map[srv6RouteKey]srv6Refusal)
		}
		f.routeFailures[srv6RouteKey{table: 1000, prefix: siblingPfx}] = routeFailure{
			reason: failureRefused, err: api.NO_SUCH_FIB, nextHop: nh.String(),
		}
		f.srv6Refusals[srv6RouteKey{table: 1000, prefix: siblingPfx}] = srv6Refusal{err: api.NO_SUCH_FIB}
		f.noteTableVerdictLocked(&incomingChange{Prefix: siblingPfx, TableID: 1000}, errors.New("table test"))
		f.mu.Unlock()

		// Simulate VPP deleting table 1000 first: Withdraw returns NO_SUCH_FIB.
		ch.retval = int32(api.NO_SUCH_FIB)
		f.processEvent(&incomingBatch{Changes: []incomingChange{
			{Action: routeaction.Withdraw, TableID: 1000, Prefix: vrfPfx},
		}})

		f.mu.RLock()
		assert.NotContains(t, f.installed, srv6RouteKey{table: 1000, prefix: vrfPfx})
		assert.NotContains(t, f.routeFailures, srv6RouteKey{table: 1000, prefix: vrfPfx})
		assert.NotContains(t, f.routeFailures, srv6RouteKey{table: 1000, prefix: siblingPfx})
		assert.NotContains(t, f.srv6Refusals, srv6RouteKey{table: 1000, prefix: siblingPfx})
		assert.NotContains(t, f.tableRefusals, routeTableKey{table: 1000, prefix: siblingPfx})
		assert.Contains(t, f.installed, srv6RouteKey{table: 0, prefix: mainPfx})
		assert.Contains(t, f.installed, srv6RouteKey{table: 1001, prefix: otherVRFPfx})
		f.mu.RUnlock()

		_, rsErrs, _ := f.routes.staleFailures()
		assert.NotContains(t, rsErrs, ipRouteKey{table: 1000, prefix: vrfPfx})
		assert.NotContains(t, rsErrs, ipRouteKey{table: 1000, prefix: netip.MustParsePrefix("10.1.9.0/24")})
		assert.Contains(t, rsErrs, ipRouteKey{table: 0, prefix: netip.MustParsePrefix("10.0.9.0/24")})

		// Install into a missing table MUST still fail and record routeFailures.
		installPfx := netip.MustParsePrefix("10.1.2.0/24")
		f.processEvent(&incomingBatch{Changes: []incomingChange{
			{Action: routeaction.Add, TableID: 1000, Prefix: installPfx, NextHop: nh},
		}})
		f.mu.RLock()
		assert.NotContains(t, f.installed, srv6RouteKey{table: 1000, prefix: installPfx})
		assert.Contains(t, f.routeFailures, srv6RouteKey{table: 1000, prefix: installPfx})
		f.mu.RUnlock()

		// MPLS withdrawal against deleted table clears mplsInstalled without failure.
		mplsPfx := netip.MustParsePrefix("10.1.3.0/24")
		f.mu.Lock()
		f.mplsInstalled[srv6RouteKey{table: 1000, prefix: mplsPfx}] = true
		f.mu.Unlock()
		f.processEvent(&incomingBatch{Changes: []incomingChange{
			{Action: routeaction.Withdraw, TableID: 1000, Prefix: mplsPfx},
		}})
		f.mu.RLock()
		assert.NotContains(t, f.mplsInstalled, srv6RouteKey{table: 1000, prefix: mplsPfx})
		assert.NotContains(t, f.routeFailures, srv6RouteKey{table: 1000, prefix: mplsPfx})
		f.mu.RUnlock()

		// Recreate table 1000: installs cleanly once VPP table exists again.
		ch.retval = 0
		f.processEvent(&incomingBatch{Changes: []incomingChange{
			{Action: routeaction.Add, TableID: 1000, Prefix: vrfPfx, NextHop: nh},
		}})
		f.mu.RLock()
		assert.Contains(t, f.installed, srv6RouteKey{table: 1000, prefix: vrfPfx})
		assert.NotContains(t, f.routeFailures, srv6RouteKey{table: 1000, prefix: vrfPfx})
		f.mu.RUnlock()
	})

	t.Run("sweepForTable treats NO_SUCH_FIB on stale non-main route as cleaned", func(t *testing.T) {
		ch := &testChannel{
			retval:   int32(api.NO_SUCH_FIB),
			ipTables: []ip.IPTable{{TableID: 0}},
		}
		rs := testRouteSource(ch)
		rs.stale = map[ipRouteKey]struct{}{
			{table: 1000, prefix: netip.MustParsePrefix("10.10.0.0/24")}: {},
		}
		rs.sweepForTable(0)
		_, errs, _ := rs.staleFailures()
		assert.Empty(t, errs)
	})

	t.Run("retireTables purges queued batcher slots and installed routes then allows recreate", func(t *testing.T) {
		ch := &testChannel{}
		f := openBoundWriter(t, ch, stillConnected)
		b := newRouteBatcher(newAtomicBatchConfig(batchConfig{size: 16, intervalMs: 10}))
		f.batcher = b

		nh := netip.MustParseAddr("192.0.2.2")
		p1000 := netip.MustParsePrefix("10.20.0.0/24")
		p1001 := netip.MustParsePrefix("10.21.0.0/24")
		pMain := netip.MustParsePrefix("10.22.0.0/24")

		f.processEvent(&incomingBatch{Changes: []incomingChange{
			{Action: routeaction.Add, TableID: testMainTable, Prefix: pMain, NextHop: nh},
			{Action: routeaction.Add, TableID: 1000, Prefix: p1000, NextHop: nh},
			{Action: routeaction.Add, TableID: 1001, Prefix: p1001, NextHop: nh},
		}})
		// Park an extra queued change in table 1000 beside one in table 1001.
		b.enqueueOrDirect([]incomingChange{
			{Action: routeaction.Add, TableID: 1001, Prefix: netip.MustParsePrefix("10.21.1.0/24"), NextHop: nh},
			{Action: routeaction.Add, TableID: 1000, Prefix: netip.MustParsePrefix("10.20.1.0/24"), NextHop: nh},
		})
		f.retireTables([]uint32{1000, networkinstance.DefaultTableID})

		f.mu.RLock()
		assert.NotContains(t, f.installed, srv6RouteKey{table: 1000, prefix: p1000})
		assert.Contains(t, f.installed, srv6RouteKey{table: 1001, prefix: p1001})
		assert.Contains(t, f.installed, srv6RouteKey{table: 0, prefix: pMain})
		f.mu.RUnlock()

		queued := b.drainChunk(16)
		b.finishChunk()
		require.Len(t, queued, 1)
		assert.Equal(t, uint32(1001), queued[0].TableID)
	})
}

func TestFIBVPPSectionRetireRegistration(t *testing.T) {
	reg := engineRegistration()
	require.NotEmpty(t, reg.ConfigOperations)
	assert.Equal(t, configRoot, reg.ConfigOperations[0].Root)
	assert.False(t, reg.ConfigOperations[0].Decompose)
	assert.Equal(t, []rpc.ConfigOperationType{rpc.OperationSectionRetire}, reg.ConfigOperations[0].Operations)

	raw := []byte(`[
		{"root":"fib/vpp","network-instance":"default","table":254},
		{"root":"fib/vpp","network-instance":"vrf-red","table":1000},
		{"root":"fib/vpp","network-instance":"vrf-red","table":1000},
		{"root":"fib/vpp","network-instance":"vrf-blue","table":1001}
	]`)
	tables, err := retiredVPPTableIDs(raw)
	require.NoError(t, err)
	assert.Equal(t, []uint32{1000, 1001}, tables)
}
