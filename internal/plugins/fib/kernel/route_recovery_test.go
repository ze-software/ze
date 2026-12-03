// Design: docs/architecture/core-design.md -- FIB kernel route monitoring

package fibkernel

import (
	"errors"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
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
			{Action: routeaction.Add, Prefix: missing, NextHop: gateway},
			{Action: routeaction.Add, Prefix: present, NextHop: gateway},
			{Action: routeaction.Add, Prefix: withdrawn, NextHop: gateway},
			{Action: routeaction.Withdraw, Prefix: withdrawn},
		}))
		clear(backend.added)
		backend.zeRoutes = []installedRoute{{prefix: present.String(), nextHop: gateway.String()}}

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
		{prefix: present.Prefix.String(), metric: 1024},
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
		{Action: routeaction.Add, Prefix: prefix, NextHop: gateway},
		{Action: routeaction.Withdraw, Prefix: prefix},
	}))
	clear(backend.added)

	fib.handleExternalChange(routewatch.RouteEvent{
		Action: routewatch.ActionRemove, Prefix: prefix, TableID: 254, Protocol: rtproto.FIBKernel,
	})
	fib.recoverMissingRoutes(t.Context())

	assert.Equal(t, gateway.String(), fib.installed[prefix.String()])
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
		Action: routeaction.Add, Prefix: prefix, NextHop: netip.MustParseAddr("192.0.2.11"),
	}}))
	clear(backend.added)
	backend.replaceErr = errors.New("network is unreachable")
	fib.processEvent(makeSysribPayload([]incomingChange{{
		Action: routeaction.Update, Prefix: prefix, NextHop: netip.MustParseAddr("192.0.2.12"),
	}}))
	failureTime := time.Now().Add(-2 * fibLagTimeout)
	fib.pending[prefix.String()] = failureTime
	fib.retryDuePending(time.Now().Add(time.Second))
	entry := fib.pendingChanges[prefix.String()]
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
