package fibkernel

import (
	"context"
	"net/netip"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
)

type vrfKernelTestBackend struct {
	*mockBackend
	addErr map[uint32]error
	delErr map[uint32]error
	listed []installedRoute
}

func newVRFKernelTestBackend() *vrfKernelTestBackend {
	return &vrfKernelTestBackend{
		mockBackend: newMockBackend(),
		addErr:      make(map[uint32]error),
		delErr:      make(map[uint32]error),
	}
}

func (b *vrfKernelTestBackend) addRichRoute(r RichRoute) error {
	if err := b.addErr[r.TableID]; err != nil {
		return err
	}
	return nil
}

func (b *vrfKernelTestBackend) replaceRichRoute(r RichRoute) error {
	return b.addRichRoute(r)
}

func (b *vrfKernelTestBackend) delRichRoute(_ netip.Prefix, tableID uint32) (bool, error) {
	if err := b.delErr[tableID]; err != nil {
		return false, err
	}
	return true, nil
}

func (b *vrfKernelTestBackend) listZeRoutes() ([]installedRoute, error) {
	return append([]installedRoute(nil), b.listed...), nil
}

// TestFIBKernelDropsMissingTableRetriesAndRetires verifies that fib-kernel
// treats ENODEV/ENXIO/ErrInterfaceNotFound on route removal as idempotent
// cleanup, drops pending retries and route-recovery entries for non-main
// tables when the VRF table or device is gone (while keeping main-table
// retries), and cleanly retires a table ahead of Zone 2 VRF teardown.
//
// VALIDATES: spec-vrf-5-dynamic AC-4, Phase 4 (fib-kernel missing-dev cleanup
// & section retire).
// PREVENTS: fib-kernel retrying forever or keeping sync-failure warnings after
// VRF deletion.
func TestFIBKernelDropsMissingTableRetriesAndRetires(t *testing.T) {
	t.Run("remove ignores ENODEV and ErrInterfaceNotFound cleanly", func(t *testing.T) {
		report.ClearSource(reportSourceFIB)
		t.Cleanup(func() { report.ClearSource(reportSourceFIB) })

		b := newVRFKernelTestBackend()
		f := newFIBKernel(b)
		nh := netip.MustParseAddr("192.0.2.1")
		p1000 := netip.MustParsePrefix("10.10.0.0/24")
		p1001 := netip.MustParsePrefix("10.11.0.0/24")

		f.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, TableID: 1000, Prefix: p1000, NextHop: nh, Protocol: "static"},
			{Action: routeaction.Add, TableID: 1001, Prefix: p1001, NextHop: nh, Protocol: "static"},
		}))

		b.delErr[1000] = syscall.ENODEV
		b.delErr[1001] = iface.ErrInterfaceNotFound
		f.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Withdraw, TableID: 1000, Prefix: p1000},
			{Action: routeaction.Withdraw, TableID: 1001, Prefix: p1001},
		}))

		f.mu.RLock()
		assert.Empty(t, f.installed)
		assert.Empty(t, f.forwarding)
		f.mu.RUnlock()
		assert.Empty(t, report.Warnings())
	})

	t.Run("retry drops non-main pending entry on missing dev while keeping main table retry", func(t *testing.T) {
		report.ClearSource(reportSourceFIB)
		t.Cleanup(func() { report.ClearSource(reportSourceFIB) })

		b := newVRFKernelTestBackend()
		f := newFIBKernel(b)
		nh := netip.MustParseAddr("192.0.2.1")
		vrfPfx := netip.MustParsePrefix("10.20.0.0/24")
		mainPfx := netip.MustParsePrefix("10.21.0.0/24")
		vrfKey := routeKey{prefix: vrfPfx.String(), table: 1000}
		mainKey := routeKey{prefix: mainPfx.String(), table: mainTableID}

		b.addErr[1000] = syscall.ENODEV
		b.addErr[mainTableID] = syscall.ENODEV
		f.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, TableID: 1000, Prefix: vrfPfx, NextHop: nh, Protocol: "static", Interface: "vrf-red"},
			{Action: routeaction.Add, TableID: mainTableID, Prefix: mainPfx, NextHop: nh, Protocol: "static", Interface: "eth1"},
		}))

		f.mu.Lock()
		require.Contains(t, f.pendingChanges, vrfKey)
		require.Contains(t, f.pendingChanges, mainKey)
		f.retryOnePendingLocked(vrfKey, time.Now(), b)
		f.retryOnePendingLocked(mainKey, time.Now(), b)
		_, vrfPending := f.pendingChanges[vrfKey]
		_, mainPending := f.pendingChanges[mainKey]
		f.mu.Unlock()

		assert.False(t, vrfPending, "deleted VRF pending retry should be dropped on ENODEV")
		assert.True(t, mainPending, "main table pending retry must be kept for hotplug device appearance")
	})

	t.Run("route recovery drops missing non-main VRF route on ENXIO cleanly", func(t *testing.T) {
		report.ClearSource(reportSourceFIB)
		t.Cleanup(func() { report.ClearSource(reportSourceFIB) })

		b := newVRFKernelTestBackend()
		f := newFIBKernel(b)
		nh := netip.MustParseAddr("192.0.2.1")
		vrfPfx := netip.MustParsePrefix("10.30.0.0/24")
		vrfKey := routeKey{prefix: vrfPfx.String(), table: 1000}

		f.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, TableID: 1000, Prefix: vrfPfx, NextHop: nh, Protocol: "static"},
		}))
		// Simulate missing from kernel dump and VRF gone when recovery tries add.
		b.addErr[1000] = syscall.ENXIO
		f.recoverMissingRoutes(context.Background())

		f.mu.RLock()
		assert.NotContains(t, f.forwarding, vrfKey)
		assert.NotContains(t, f.installed, vrfKey)
		f.mu.RUnlock()
		for _, w := range report.Warnings() {
			assert.NotEqual(t, routeRecoverySubject, w.Subject)
		}
	})

	t.Run("retireTables flushes owned VRF routes and pending retries while leaving main untouched", func(t *testing.T) {
		report.ClearSource(reportSourceFIB)
		t.Cleanup(func() { report.ClearSource(reportSourceFIB) })

		b := newVRFKernelTestBackend()
		f := newFIBKernel(b)
		nh := netip.MustParseAddr("192.0.2.1")
		p1000 := netip.MustParsePrefix("10.40.0.0/24")
		pPend := netip.MustParsePrefix("10.40.1.0/24")
		pMain := netip.MustParsePrefix("10.41.0.0/24")
		p1001 := netip.MustParsePrefix("10.42.0.0/24")

		f.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, TableID: mainTableID, Prefix: pMain, NextHop: nh, Protocol: "static"},
			{Action: routeaction.Add, TableID: 1000, Prefix: p1000, NextHop: nh, Protocol: "static"},
			{Action: routeaction.Add, TableID: 1001, Prefix: p1001, NextHop: nh, Protocol: "static"},
		}))
		b.addErr[1000] = syscall.EAGAIN
		f.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, TableID: 1000, Prefix: pPend, NextHop: nh, Protocol: "static"},
		}))

		f.retireTables([]uint32{1000, networkinstance.DefaultTableID})

		f.mu.RLock()
		assert.NotContains(t, f.installed, routeKey{prefix: p1000.String(), table: 1000})
		assert.NotContains(t, f.pendingChanges, routeKey{prefix: pPend.String(), table: 1000})
		assert.Contains(t, f.installed, routeKey{prefix: pMain.String(), table: mainTableID})
		assert.Contains(t, f.installed, routeKey{prefix: p1001.String(), table: 1001})
		f.mu.RUnlock()
	})
}

func TestFIBKernelSectionRetireParsing(t *testing.T) {
	raw := []byte(`[
		{"root":"fib/kernel","network-instance":"default","table":254},
		{"root":"fib/kernel","network-instance":"vrf-red","table":1000},
		{"root":"fib/kernel","network-instance":"vrf-red","table":1000},
		{"root":"fib/kernel","network-instance":"vrf-blue","table":1001}
	]`)
	tables, err := retiredKernelTableIDs(raw)
	require.NoError(t, err)
	assert.Equal(t, []uint32{1000, 1001}, tables)
}
