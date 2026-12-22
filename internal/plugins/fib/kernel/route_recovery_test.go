// Design: docs/architecture/core-design.md -- FIB kernel route monitoring

package fibkernel

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/routewatch"
	"github.com/ze-software/ze/internal/core/rtproto"
)

// VALIDATES: The running FIB worker restores selected routes silently removed
// by the kernel, while leaving present and withdrawn routes alone.
// PREVENTS: IPv4 routes staying absent after their egress comes back up.
func TestFIBKernelRecoversSilentRouteLoss(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := newMockBackend()
		fib := newFIBKernel(backend)
		missing := netip.MustParsePrefix("198.18.1.0/26")
		present := netip.MustParsePrefix("198.18.2.0/26")
		withdrawn := netip.MustParsePrefix("198.18.3.0/26")
		gateway := netip.MustParseAddr("192.0.2.11")
		fib.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, TableID: mainTableID, Prefix: missing, NextHop: gateway},
			{Action: routeaction.Add, TableID: mainTableID, Prefix: present, NextHop: gateway},
			{Action: routeaction.Add, TableID: mainTableID, Prefix: withdrawn, NextHop: gateway},
			{Action: routeaction.Withdraw, TableID: mainTableID, Prefix: withdrawn},
		}))
		clear(backend.added)
		backend.zeRoutes = []installedRoute{{prefix: present.String(), nextHop: gateway.String(), table: mainTableID}}

		go fib.runRetryLoop(t.Context())
		time.Sleep(31 * time.Second) // synctest virtual time drives the worker's timer.
		synctest.Wait()

		assert.Equal(t, map[string]string{missing.String(): gateway.String()}, backend.added)
		assert.Empty(t, backend.replaced)
	})
}

// VALIDATES: Recovery compares prefix, table and kernel priority and adds back
// the full forwarding entry, including every ECMP next hop.
// PREVENTS: A route in another table or at a different metric masking loss.
func TestFIBKernelRecoveryMatchesRouteSlot(t *testing.T) {
	backend := newRichMockBackend()
	fib := newFIBKernel(backend)
	missing := incomingChange{
		Action: routeaction.Add, Prefix: netip.MustParsePrefix("198.18.1.0/26"),
		NextHop: netip.MustParseAddr("192.0.2.11"), Interface: "eth1", Weight: 2, TableID: 100, Metric: 7,
		ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("192.0.2.12"), Interface: "eth1", Weight: 5}},
	}
	present := incomingChange{
		Action: routeaction.Add, Prefix: netip.MustParsePrefix("2001:db8:1::/64"),
		NextHop: netip.MustParseAddr("2001:db8:2::1"), Interface: "eth2", TableID: 254,
	}
	fib.processEvent(makeSysribPayload([]incomingChange{missing, present}))
	backend.richAdded = nil
	backend.zeRoutes = []installedRoute{
		{prefix: missing.Prefix.String(), table: 200, metric: missing.Metric},
		{prefix: missing.Prefix.String(), table: missing.TableID, metric: 20},
		{prefix: present.Prefix.String(), metric: 1024, table: mainTableID},
	}

	fib.recoverMissingRoutes(t.Context())

	assert.Equal(t, []RichRoute{changeToRichRoute(&missing)}, backend.richAdded)
	assert.Empty(t, backend.richReplaced)
}

type refusedWithdrawBackend struct{ *mockBackend }

func (*refusedWithdrawBackend) delRoute(string) (bool, error) {
	return false, errors.New("kernel refused route delete")
}

// VALIDATES: A failed withdrawal retains ownership for cleanup, and a later
// kernel deletion leaves the withdrawn route absent.
// PREVENTS: Either recovery path resurrecting a withdrawn prefix.
func TestFIBKernelFailedWithdrawDoesNotRecover(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	backend := &refusedWithdrawBackend{newMockBackend()}
	fib := newFIBKernel(backend)
	prefix := netip.MustParsePrefix("198.18.1.0/26")
	gateway := netip.MustParseAddr("192.0.2.11")
	fib.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: prefix, NextHop: gateway},
		{Action: routeaction.Withdraw, TableID: mainTableID, Prefix: prefix},
	}))
	clear(backend.added)

	fib.handleExternalChange(routewatch.RouteEvent{
		Action: routewatch.ActionRemove, Prefix: prefix, TableID: 254, Protocol: rtproto.FIBKernel,
	})
	fib.recoverMissingRoutes(t.Context())

	assert.Equal(t, gateway.String(), fib.installed[mainRoute(prefix.String())])
	assert.Empty(t, backend.added)
	assert.Empty(t, backend.replaced)
}

type recoveryReplaceBackend struct {
	*mockBackend
	replaceErr error
}

func (b *recoveryReplaceBackend) replaceRoute(prefix, nextHop string) error {
	if b.replaceErr != nil {
		return b.replaceErr
	}
	return b.mockBackend.replaceRoute(prefix, nextHop)
}

// VALIDATES: After normal retries expire for a replacement, recovery installs
// the newer selection when the kernel has lost the previously installed route.
// PREVENTS: Reinstalling an older next hop or leaving the selected route absent.
func TestFIBKernelRecoveryUsesLatestSelection(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	backend := &recoveryReplaceBackend{mockBackend: newMockBackend()}
	fib := newFIBKernel(backend)
	fib.retryMaxAttempts = 1
	prefix := netip.MustParsePrefix("198.18.2.0/26")
	fib.processEvent(makeSysribPayload([]incomingChange{{
		Action: routeaction.Add, TableID: mainTableID, Prefix: prefix, NextHop: netip.MustParseAddr("192.0.2.11"),
	}}))
	clear(backend.added)
	backend.replaceErr = errors.New("network is unreachable")
	fib.processEvent(makeSysribPayload([]incomingChange{{
		Action: routeaction.Update, TableID: mainTableID, Prefix: prefix, NextHop: netip.MustParseAddr("192.0.2.12"),
	}}))
	failureTime := time.Now().Add(-2 * fibLagTimeout)
	fib.pending[mainRoute(prefix.String())] = failureTime
	fib.retryDuePending(time.Now().Add(time.Second))
	entry := fib.pendingChanges[mainRoute(prefix.String())]
	require.NotNil(t, entry)
	require.Equal(t, 1, entry.attempts)
	_, lagging, _ := report.SourceWarnings(reportSourceFIB, reportCodeFIBProgrammingLag, "pending")
	require.True(t, lagging)

	backend.replaceErr = nil
	fib.recoverMissingRoutes(t.Context())

	assert.Equal(t, "192.0.2.12", backend.replaced[prefix.String()])
	assert.Empty(t, backend.added)
	assert.Empty(t, fib.pendingChanges)
	_, lagging, _ = report.SourceWarnings(reportSourceFIB, reportCodeFIBProgrammingLag, "pending")
	assert.False(t, lagging)
}

type raceDumpBackend struct {
	*mockBackend
	onList    func()
	rejectAdd map[string]error
}

func (b *raceDumpBackend) listZeRoutes() ([]installedRoute, error) {
	if b.onList != nil {
		b.onList()
	}
	return b.mockBackend.listZeRoutes()
}

func (b *raceDumpBackend) addRoute(prefix, nextHop string) error {
	if err := b.rejectAdd[prefix]; err != nil {
		return err
	}
	return b.mockBackend.addRoute(prefix, nextHop)
}

// VALIDATES: Routes installed or updated while listZeRoutes is in flight are
// skipped by that recovery pass instead of hitting EEXIST and raising a false
// fib-sync-failure warning.
// PREVENTS: Normal BGP churn during a kernel dump degrading the fib health check.
func TestFIBKernelRecoverySkipsRoutesInstalledDuringDump(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	missing := netip.MustParsePrefix("198.18.1.0/26")
	raced := netip.MustParsePrefix("198.18.2.0/26")
	gateway := netip.MustParseAddr("192.0.2.11")

	var fib *fibKernel
	backend := &raceDumpBackend{
		mockBackend: newMockBackend(),
		rejectAdd:   map[string]error{},
	}
	backend.onList = func() {
		fib.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, TableID: mainTableID, Prefix: raced, NextHop: gateway},
		}))
		// After processEvent installs raced, a duplicate exclusive add would
		// return EEXIST from the kernel.
		backend.rejectAdd[raced.String()] = errors.New("file exists")
	}
	fib = newFIBKernel(backend)
	fib.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: missing, NextHop: gateway},
	}))
	clear(backend.added)

	fib.recoverMissingRoutes(t.Context())

	assert.Equal(t, map[string]string{
		missing.String(): gateway.String(),
		raced.String():   gateway.String(),
	}, backend.added)
	_, warned, _ := report.SourceWarnings(reportSourceFIB, reportCodeFIBSyncFailure, routeRecoverySubject)
	assert.False(t, warned, "concurrently installed route must not trigger route-recovery warning")
}

// VALIDATES: Recovery detects partial ECMP loss (a missing IPv6 sibling or a
// dead IPv4 next hop) and restores the full ECMP group through the
// ownership-checked replace path, leaving healthy ECMP groups untouched.
// PREVENTS: Multi-interface ECMP routes staying permanently degraded after one
// uplink flaps.
func TestFIBKernelRecoveryRepairsPartialECMPLoss(t *testing.T) {
	backend := newRichMockBackend()
	fib := newFIBKernel(backend)

	v6Partial := incomingChange{
		Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("2001:db8:1::/64"),
		NextHop: netip.MustParseAddr("2001:db8:11::2"), Interface: "eth1",
		ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("2001:db8:12::2"), Interface: "eth2"}},
	}
	v4Degraded := incomingChange{
		Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("198.18.10.0/24"),
		NextHop: netip.MustParseAddr("192.0.2.11"), Interface: "eth1", Metric: 7,
		ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("198.51.100.12"), Interface: "eth2"}},
	}
	v4Healthy := incomingChange{
		Action: routeaction.Add, TableID: mainTableID, Prefix: netip.MustParsePrefix("198.18.20.0/24"),
		NextHop: netip.MustParseAddr("192.0.2.11"), Interface: "eth1", Metric: 7,
		ECMPPaths: []sysribevents.ECMPPath{{NextHop: netip.MustParseAddr("198.51.100.12"), Interface: "eth2"}},
	}

	fib.processEvent(makeSysribPayload([]incomingChange{v6Partial, v4Degraded, v4Healthy}))
	backend.richAdded = nil
	backend.richReplaced = nil
	backend.zeRoutes = []installedRoute{
		// Only one of two IPv6 siblings survived.
		{prefix: v6Partial.Prefix.String(), metric: 1024, nextHops: 1, table: mainTableID},
		// IPv4 route exists, but one next hop is marked RTNH_F_DEAD.
		{prefix: v4Degraded.Prefix.String(), metric: 7, nextHops: 1, degraded: true, table: mainTableID},
		// Both IPv4 next hops are live.
		{prefix: v4Healthy.Prefix.String(), metric: 7, nextHops: 2, table: mainTableID},
	}

	fib.recoverMissingRoutes(t.Context())

	assert.Empty(t, backend.richAdded)
	assert.ElementsMatch(t, []RichRoute{
		changeToRichRoute(&v6Partial),
		changeToRichRoute(&v4Degraded),
	}, backend.richReplaced)
}

// VALIDATES: Recovery wakes promptly on a kernel connected-route add
// (RTPROT_KERNEL) and on an interface:up EventBus notification without waiting
// for the 30-second fallback ticker.
// PREVENTS: Up to 30 seconds of blackholing after a brief link flap.
func TestFIBKernelRecoveryWakesOnLinkUp(t *testing.T) {
	t.Run("kernel-route-add", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			backend := newMockBackend()
			fib := newFIBKernel(backend)
			missing := netip.MustParsePrefix("198.18.1.0/26")
			gateway := netip.MustParseAddr("192.0.2.11")
			fib.processEvent(makeSysribPayload([]incomingChange{
				{Action: routeaction.Add, TableID: mainTableID, Prefix: missing, NextHop: gateway},
			}))
			clear(backend.added)

			go fib.runRetryLoop(t.Context())
			synctest.Wait()

			fib.handleExternalChange(routewatch.RouteEvent{
				Action: routewatch.ActionAdd, Prefix: netip.MustParsePrefix("192.0.2.0/24"),
				TableID: 254, Protocol: rtprotKernel,
			})
			time.Sleep(time.Second) // synctest virtual time drives the 250ms debounce.
			synctest.Wait()

			assert.Equal(t, map[string]string{missing.String(): gateway.String()}, backend.added)
		})
	})

	t.Run("interface-up-event", func(t *testing.T) {
		_ = events.RegisterNamespace(ifaceevents.Namespace, ifaceevents.EventUp)
		backend := newMockBackend()
		fib := newFIBKernel(backend)
		bus := startFIBKernelOnTestBus(t)
		missing := netip.MustParsePrefix("198.18.2.0/26")
		gateway := netip.MustParseAddr("192.0.2.12")
		fib.processEvent(makeSysribPayload([]incomingChange{
			{Action: routeaction.Add, TableID: mainTableID, Prefix: missing, NextHop: gateway},
		}))
		backend.mu.Lock()
		clear(backend.added)
		backend.mu.Unlock()

		ctx, cancel := context.WithCancel(t.Context())
		ready := make(chan error, 1)
		var wg sync.WaitGroup
		wg.Go(func() { fib.run(ctx, false, ready) })
		t.Cleanup(func() {
			cancel()
			wg.Wait()
		})
		require.NoError(t, <-ready)

		_, err := bus.Emit(ifaceevents.Namespace, ifaceevents.EventUp, `{"name":"eth1","index":2}`)
		require.NoError(t, err)

		require.Eventually(t, func() bool {
			backend.mu.Lock()
			defer backend.mu.Unlock()
			return backend.added[missing.String()] == gateway.String()
		}, 3*time.Second, 20*time.Millisecond, "interface:up must restore missing route well before the 30s fallback")
	})
}

type failingAddBackend struct {
	*mockBackend
	addErr error
}

func (b *failingAddBackend) addRoute(prefix, nextHop string) error {
	if b.addErr != nil {
		return b.addErr
	}
	return b.mockBackend.addRoute(prefix, nextHop)
}

// VALIDATES: A brand-new route whose initial install and backoff retries
// exhausted while a link was down (so it never entered f.forwarding) is retried
// and installed by recoverMissingRoutes once the link recovers.
// PREVENTS: Routes first announced during a long outage staying unprogrammed.
func TestFIBKernelRecoveryRetriesExhaustedInitialInstall(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	backend := &failingAddBackend{mockBackend: newMockBackend(), addErr: errors.New("network is unreachable")}
	fib := newFIBKernel(backend)
	fib.retryMaxAttempts = 1
	prefix := netip.MustParsePrefix("198.18.30.0/24")
	gateway := netip.MustParseAddr("192.0.2.11")

	fib.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: prefix, NextHop: gateway},
	}))
	fib.retryDuePending(time.Now().Add(time.Second))
	require.Empty(t, fib.forwarding)
	require.Equal(t, 1, fib.pendingChanges[mainRoute(prefix.String())].attempts)

	backend.addErr = nil
	fib.recoverMissingRoutes(t.Context())

	assert.Equal(t, gateway.String(), backend.added[prefix.String()])
	assert.Contains(t, fib.forwarding, mainRoute(prefix.String()))
	assert.Empty(t, fib.pendingChanges)
	_, warned, _ := report.SourceWarnings(reportSourceFIB, reportCodeFIBSyncFailure, prefix.String())
	assert.False(t, warned)
}

// VALIDATES: Route recovery logs restorations and failures (with the registered
// fib-sync-failure code) and updates fibMetrics counters.
// PREVENTS: Silent kernel route loss and recovery leaving no log or metric trace.
func TestFIBKernelRecoveryRecordsMetricsAndLogs(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	prevLogger := logger()
	var logBuf bytes.Buffer
	setLogger(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo})))
	t.Cleanup(func() { setLogger(prevLogger) })

	reg := withOutcomeMetrics(t)

	backend := &failingAddBackend{mockBackend: newMockBackend()}
	fib := newFIBKernel(backend)
	prefix := netip.MustParsePrefix("198.18.40.0/24")
	gateway := netip.MustParseAddr("192.0.2.11")
	fib.processEvent(makeSysribPayload([]incomingChange{
		{Action: routeaction.Add, TableID: mainTableID, Prefix: prefix, NextHop: gateway},
	}))
	clear(backend.added)

	// First pass fails: logs Warn with code=fib-sync-failure and bumps error metric.
	backend.addErr = errors.New("network is unreachable")
	fib.recoverMissingRoutes(t.Context())
	assert.Contains(t, logBuf.String(), "level=WARN")
	assert.Contains(t, logBuf.String(), "code="+reportCodeFIBSyncFailure)
	assert.Contains(t, scrapeOutcomeMetrics(t, reg), `ze_fibkernel_errors_total{operation="add"} 1`)

	// Second pass succeeds: logs Info and bumps routeInstalls metric (1 initial + 1 recovered = 2).
	logBuf.Reset()
	backend.addErr = nil
	fib.recoverMissingRoutes(t.Context())
	assert.Contains(t, logBuf.String(), "level=INFO")
	assert.Contains(t, logBuf.String(), "restored=1")
	assert.Contains(t, scrapeOutcomeMetrics(t, reg), "ze_fibkernel_route_installs_total 2")
}
