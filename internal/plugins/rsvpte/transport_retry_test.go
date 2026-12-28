// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- raw IP transport retry until router-id is available
package rsvpte

import (
	"context"
	"fmt"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	retryTestRouterID         = "10.91.1.1"
	retryTestEgress           = "10.91.9.1"
	retryTestAddrAddedPayload = `{"name":"up0","address":"10.91.1.1","prefix-length":24,"family":"ipv4"}`
)

func configuredRetryTx(t *testing.T) (*rsvpteTxState, *lspTable, *admissionController) {
	t.Helper()
	log := slogutil.DiscardLogger()
	table := newLSPTable()
	admission := newAdmissionController()
	tx := newRSVPTETxState(log, table, admission)
	raw := fmt.Sprintf(
		`{"rsvp-te":{"router-id":%q,"tunnel":{"t1":{"destination":%q,"tunnel-id":"1"}}}}`,
		retryTestRouterID, retryTestEgress,
	)
	require.NoError(t, tx.configure([]sdk.ConfigSection{{Root: Namespace, Data: raw}}))
	return tx, table, admission
}

func pathSendCount(ft *fakeTransport) int {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	count := 0
	for i := range ft.sent {
		msg, err := DecodeMessage(ft.sent[i].payload)
		if err == nil && msg.Header.MsgType == MsgTypePath {
			count++
		}
	}
	return count
}

// VALIDATES: startup transport bind retry when the configured router-id address is
// not yet assigned on a Linux interface (syscall.EADDRNOTAVAIL, e.g. before VPP
// lcp-sync applies interface addresses), plus immediate stop on non-transient
// bind errors such as syscall.EPERM, and late-engine pickup in runRefreshLoop.
// PREVENTS: RSVP-TE permanently disabling signaling at boot after an EADDRNOTAVAIL
// bind failure, spinning on non-EADDRNOTAVAIL errors, or pinning nil in loops.
func TestRSVPTEEngineAttachesWhenRouterIDBecomesAvailable(t *testing.T) {
	require.NoError(t, events.RegisterEventType(ifaceevents.Namespace, ifaceevents.EventAddrAdded))
	require.NoError(t, events.RegisterEventType(ifaceevents.Namespace, ifaceevents.EventUp))

	routerIP := netip.MustParseAddr(retryTestRouterID)
	egressIP := netip.MustParseAddr(retryTestEgress)

	t.Run("retries on EADDRNOTAVAIL until EventAddrAdded", func(t *testing.T) {
		bus, err := server.NewServer(&server.ServerConfig{}, nil)
		require.NoError(t, err)
		tx, table, admission := configuredRetryTx(t)
		ft := newFakeTransport()
		ft.localAddresses = []netip.Addr{routerIP}

		var ready atomic.Bool
		var attempts atomic.Int32
		openTransport := func(addr netip.Addr) (Transport, error) {
			assert.Equal(t, routerIP, addr)
			attempts.Add(1)
			if !ready.Load() {
				return nil, fmt.Errorf("bind %s: %w", addr, syscall.EADDRNOTAVAIL)
			}
			return ft, nil
		}

		ctx, cancel := context.WithCancel(context.Background())
		var workers sync.WaitGroup
		t.Cleanup(func() {
			cancel()
			workers.Wait()
			if running := tx.detachEngine(); running != nil {
				running.shutdown()
			}
		})

		act := &rsvpteActivation{
			runCtx:    ctx,
			ctx:       ctx,
			bus:       bus,
			tx:        tx,
			lspTable:  table,
			admission: admission,
			workers:   &workers,
			log:       slogutil.DiscardLogger(),
		}
		// Long ticker proves EventAddrAdded wakes the retry loop immediately.
		activateRSVPTE(act, openTransport, 5*time.Second)

		require.Equal(t, int32(1), attempts.Load())
		require.Nil(t, tx.currentEngine(), "engine stays nil while router-id is absent")
		_, _, sentBefore := ft.lastByType(MsgTypePath)
		assert.False(t, sentBefore)

		ready.Store(true)
		_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventAddrAdded, retryTestAddrAddedPayload)
		require.NoError(t, err)

		require.Eventually(t, func() bool {
			return tx.currentEngine() != nil
		}, 2*time.Second, 5*time.Millisecond, "engine attaches after EventAddrAdded")

		require.Eventually(t, func() bool {
			msg, dst, ok := ft.lastByType(MsgTypePath)
			return ok && dst == egressIP && msg.Session.TunnelID == 1
		}, 2*time.Second, 5*time.Millisecond, "reconcileStarted signals configured LSP once attached")

		assert.Equal(t, int32(2), attempts.Load(), "openTransport runs once initially and once on wake")

		// Subsequent interface events must not invoke openTransport again.
		_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventAddrAdded, retryTestAddrAddedPayload)
		require.NoError(t, err)
		_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventUp, `{"name":"up0"}`)
		require.NoError(t, err)
		time.Sleep(25 * time.Millisecond)
		assert.Equal(t, int32(2), attempts.Load(), "openTransport stops being invoked once attached")
	})

	t.Run("retries via ticker and refresh loop picks up late-attached engine", func(t *testing.T) {
		tx, table, admission := configuredRetryTx(t)
		ft := newFakeTransport()
		ft.localAddresses = []netip.Addr{routerIP}

		var ready atomic.Bool
		var attempts atomic.Int32
		openTransport := func(addr netip.Addr) (Transport, error) {
			attempts.Add(1)
			if !ready.Load() {
				return nil, fmt.Errorf("bind %s: %w", addr, syscall.EADDRNOTAVAIL)
			}
			return ft, nil
		}

		ctx, cancel := context.WithCancel(context.Background())
		var workers sync.WaitGroup
		t.Cleanup(func() {
			cancel()
			workers.Wait()
			if running := tx.detachEngine(); running != nil {
				running.shutdown()
			}
		})

		log := slogutil.DiscardLogger()
		act := &rsvpteActivation{
			runCtx:    ctx,
			ctx:       ctx,
			tx:        tx,
			lspTable:  table,
			admission: admission,
			workers:   &workers,
			log:       log,
		}
		activateRSVPTE(act, openTransport, 10*time.Millisecond)

		loopCfg := tx.currentConfig()
		loopCfg.RefreshPeriod = 15 * time.Millisecond
		workers.Go(func() { runRefreshLoop(ctx, log, table, loopCfg, tx.currentEngine) })

		require.Nil(t, tx.currentEngine())
		ready.Store(true)

		require.Eventually(t, func() bool {
			return tx.currentEngine() != nil
		}, 2*time.Second, 5*time.Millisecond, "ticker retries and attaches engine")

		require.Eventually(t, func() bool {
			return pathSendCount(ft) >= 2
		}, 2*time.Second, 5*time.Millisecond, "runRefreshLoop picks up late-attached engine")

		settled := attempts.Load()
		time.Sleep(35 * time.Millisecond)
		assert.Equal(t, settled, attempts.Load(), "ticker stops calling openTransport once attached")
	})

	t.Run("stops immediately on initial non-EADDRNOTAVAIL error", func(t *testing.T) {
		bus, err := server.NewServer(&server.ServerConfig{}, nil)
		require.NoError(t, err)
		tx, table, admission := configuredRetryTx(t)

		var attempts atomic.Int32
		openTransport := func(addr netip.Addr) (Transport, error) {
			attempts.Add(1)
			return nil, fmt.Errorf("bind %s: %w", addr, syscall.EPERM)
		}

		ctx, cancel := context.WithCancel(context.Background())
		var workers sync.WaitGroup
		t.Cleanup(func() {
			cancel()
			workers.Wait()
		})

		act := &rsvpteActivation{
			runCtx:    ctx,
			ctx:       ctx,
			bus:       bus,
			tx:        tx,
			lspTable:  table,
			admission: admission,
			workers:   &workers,
			log:       slogutil.DiscardLogger(),
		}
		activateRSVPTE(act, openTransport, 10*time.Millisecond)

		time.Sleep(50 * time.Millisecond)
		assert.Equal(t, int32(1), attempts.Load(), "non-EADDRNOTAVAIL must not retry")
		assert.Nil(t, tx.currentEngine())
		assert.Len(t, table.All(), 1, "reconcileStarted still records configured LSP intent")
	})

	t.Run("stops immediately when retry encounters non-EADDRNOTAVAIL error", func(t *testing.T) {
		bus, err := server.NewServer(&server.ServerConfig{}, nil)
		require.NoError(t, err)
		tx, table, admission := configuredRetryTx(t)

		var attempts atomic.Int32
		openTransport := func(addr netip.Addr) (Transport, error) {
			n := attempts.Add(1)
			if n == 1 {
				return nil, fmt.Errorf("bind %s: %w", addr, syscall.EADDRNOTAVAIL)
			}
			return nil, fmt.Errorf("bind %s: %w", addr, syscall.EPERM)
		}

		ctx, cancel := context.WithCancel(context.Background())
		var workers sync.WaitGroup
		t.Cleanup(func() {
			cancel()
			workers.Wait()
		})

		act := &rsvpteActivation{
			runCtx:    ctx,
			ctx:       ctx,
			bus:       bus,
			tx:        tx,
			lspTable:  table,
			admission: admission,
			workers:   &workers,
			log:       slogutil.DiscardLogger(),
		}
		activateRSVPTE(act, openTransport, 10*time.Millisecond)
		require.Equal(t, int32(1), attempts.Load())

		_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventUp, `{"name":"up0"}`)
		require.NoError(t, err)

		require.Eventually(t, func() bool {
			return attempts.Load() == 2
		}, 2*time.Second, 5*time.Millisecond)

		time.Sleep(50 * time.Millisecond)
		assert.Equal(t, int32(2), attempts.Load(), "retry loop must stop spinning after syscall.EPERM")
		assert.Nil(t, tx.currentEngine())
		assert.Len(t, table.All(), 1, "reconcileStarted records configured LSP intent on permanent failure")
	})

	t.Run("syncs config reload during openTransport and reconciles pre-attach edits", func(t *testing.T) {
		bus, err := server.NewServer(&server.ServerConfig{}, nil)
		require.NoError(t, err)
		log := slogutil.DiscardLogger()
		table := newLSPTable()
		admission := newAdmissionController()
		tx := newRSVPTETxState(log, table, admission)

		initial := `{"rsvp-te":{"router-id":"10.91.1.1","refresh-period":"30","tunnel":{` +
			`"t1":{"destination":"10.91.9.1","tunnel-id":"1","explicit-route":{"1":{"address":"10.91.2.1/32"},"2":{"address":"10.91.9.1/32"}}},` +
			`"t2":{"destination":"10.91.9.2","tunnel-id":"2"}}}}`
		require.NoError(t, tx.configure([]sdk.ConfigSection{{Root: Namespace, Data: initial}}))

		ft := newFakeTransport()
		ft.localAddresses = []netip.Addr{routerIP}

		var ready atomic.Bool
		var attempts atomic.Int32
		openTransport := func(addr netip.Addr) (Transport, error) {
			attempts.Add(1)
			if !ready.Load() {
				return nil, fmt.Errorf("bind %s: %w", addr, syscall.EADDRNOTAVAIL)
			}
			// Simulate a concurrent reload committing while openTransport runs
			// (before engine attachment under tx.mu).
			concurrent := `{"rsvp-te":{"router-id":"10.91.1.1","refresh-period":"7","tunnel":{` +
				`"t1":{"destination":"10.91.9.1","tunnel-id":"1","explicit-route":{"1":{"address":"10.91.3.1/32"},"2":{"address":"10.91.9.1/32"}}},` +
				`"t3":{"destination":"10.91.9.3","tunnel-id":"3"},` +
				`"t4":{"destination":"10.91.9.4","tunnel-id":"4"}}}}`
			if err := tx.verify([]sdk.ConfigSection{{Root: Namespace, Data: concurrent}}); err != nil {
				return nil, err
			}
			if err := tx.apply(); err != nil {
				return nil, err
			}
			return ft, nil
		}

		ctx, cancel := context.WithCancel(context.Background())
		var workers sync.WaitGroup
		t.Cleanup(func() {
			cancel()
			workers.Wait()
			if running := tx.detachEngine(); running != nil {
				running.shutdown()
			}
		})

		act := &rsvpteActivation{
			runCtx:    ctx,
			ctx:       ctx,
			bus:       bus,
			tx:        tx,
			lspTable:  table,
			admission: admission,
			workers:   &workers,
			log:       log,
		}
		activateRSVPTE(act, openTransport, 5*time.Second)
		require.Equal(t, int32(1), attempts.Load())

		// Record initial pre-attach LSP intent while eng == nil so we prove
		// preAttachReload purges t2 from lspTable and updates t1's pending ERO.
		tx.reconcileStarted()
		t1Key := lspKey{
			TunnelEndpoint: egressIP, TunnelID: 1,
			ExtTunnelID: addrToUint32(routerIP), SenderAddr: routerIP, LSPID: 1,
		}
		t2Key := lspKey{
			TunnelEndpoint: netip.MustParseAddr("10.91.9.2"), TunnelID: 2,
			ExtTunnelID: addrToUint32(routerIP), SenderAddr: routerIP, LSPID: 1,
		}
		_, t2ExistsBefore := table.Get(t2Key)
		require.True(t, t2ExistsBefore, "t2 must exist in lspTable before pre-attach removal")
		t1LSPBefore, t1ExistsBefore := table.Get(t1Key)
		require.True(t, t1ExistsBefore)
		t1LSPBefore.mu.Lock()
		require.True(t, t1LSPBefore.PSB.pendingWirePath, "t1 starts with pendingWirePath before attach")
		require.Equal(t, netip.MustParsePrefix("10.91.2.1/32"), t1LSPBefore.PSB.ERO[0].Address)
		t1LSPBefore.mu.Unlock()

		// Reload while eng == nil: deletes t2, updates t1 ERO, adds t3.
		preAttachReload := `{"rsvp-te":{"router-id":"10.91.1.1","refresh-period":"12","tunnel":{` +
			`"t1":{"destination":"10.91.9.1","tunnel-id":"1","explicit-route":{"1":{"address":"10.91.3.1/32"},"2":{"address":"10.91.9.1/32"}}},` +
			`"t3":{"destination":"10.91.9.3","tunnel-id":"3"}}}}`
		require.NoError(t, tx.verify([]sdk.ConfigSection{{Root: Namespace, Data: preAttachReload}}))
		require.NoError(t, tx.apply())

		_, t2Exists := table.Get(t2Key)
		assert.False(t, t2Exists, "removed tunnel is purged from lspTable even when eng == nil")

		t1LSP, t1Exists := table.Get(t1Key)
		require.True(t, t1Exists)
		t1LSP.mu.Lock()
		assert.True(t, t1LSP.PSB.pendingWirePath, "pre-attach tunnel waits for wire PATH")
		assert.Equal(t, netip.MustParsePrefix("10.91.3.1/32"), t1LSP.PSB.ERO[0].Address)
		t1LSP.mu.Unlock()

		ready.Store(true)
		_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventAddrAdded, retryTestAddrAddedPayload)
		require.NoError(t, err)

		require.Eventually(t, func() bool {
			return tx.currentEngine() != nil
		}, 2*time.Second, 5*time.Millisecond)

		eng := tx.currentEngine()
		assert.Equal(t, 7*time.Second, eng.cfg().RefreshPeriod, "concurrent reload during openTransport syncs into e.cfg()")

		require.Eventually(t, func() bool {
			return pathSendCount(ft) == 3
		}, 2*time.Second, 5*time.Millisecond, "t1, t3, and t4 send immediate PATHs on attach")

		t1LSP.mu.Lock()
		assert.False(t, t1LSP.PSB.pendingWirePath)
		t1LSP.mu.Unlock()

		ft.mu.Lock()
		sent := append([]sentMsg(nil), ft.sent...)
		ft.mu.Unlock()
		seenTunnels := make(map[uint16]sentMsg, len(sent))
		for _, m := range sent {
			decoded, err := DecodeMessage(m.payload)
			require.NoError(t, err)
			seenTunnels[decoded.Session.TunnelID] = m
			if decoded.Session.TunnelID == 1 {
				assert.Equal(t, uint32(7000), decoded.TimeValues.RefreshPeriod)
			}
		}
		assert.Contains(t, seenTunnels, uint16(1))
		assert.Equal(t, netip.MustParseAddr("10.91.3.1"), seenTunnels[1].dst, "t1 uses updated ERO hop")
		assert.NotContains(t, seenTunnels, uint16(2), "deleted t2 must never be signaled")
		assert.Contains(t, seenTunnels, uint16(3))
		assert.Contains(t, seenTunnels, uint16(4))
	})
}
