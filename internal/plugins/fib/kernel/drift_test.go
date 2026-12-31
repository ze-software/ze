package fibkernel

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/drift"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type driftRouteBackend struct {
	routes  []installedRoute
	listErr error
	onList  func()
}

func (b *driftRouteBackend) addRoute(_, _ string) error      { return nil }
func (b *driftRouteBackend) delRoute(_ string) (bool, error) { return true, nil }
func (b *driftRouteBackend) replaceRoute(_, _ string) error  { return nil }
func (b *driftRouteBackend) close() error                    { return nil }
func (b *driftRouteBackend) listZeRoutes() ([]installedRoute, error) {
	if b.onList != nil {
		b.onList()
	}
	return b.routes, b.listErr
}

// VALIDATES: checkDrift returns StatusClean when the routes of every table match, counts the routes of every table, and releases f.mu before calling listZeRoutes.
// PREVENTS: false drift from a named routing table or lock contention during netlink route dumps.
func TestFIBKernelDriftClean(t *testing.T) {
	var f *fibKernel
	lockReleased := false
	b := &driftRouteBackend{
		routes: []installedRoute{
			{prefix: "10.0.0.0/24", nextHop: "192.168.1.1", table: mainTableID},
			{prefix: "10.1.0.0/24", nextHop: "192.168.1.2", table: mainTableID},
			{prefix: "10.99.0.0/24", nextHop: "192.168.1.99", table: 100},
		},
		onList: func() {
			// Acquiring write lock inside listZeRoutes proves f.mu.RLock was released first.
			f.mu.Lock()
			lockReleased = true
			f.mu.Unlock()
		},
	}
	f = newFIBKernel(b)
	f.installed[mainRoute("10.0.0.0/24")] = "192.168.1.1"
	f.installed[mainRoute("10.1.0.0/24")] = "192.168.1.2"
	f.installed[routeKey{prefix: "10.99.0.0/24", table: 100}] = "192.168.1.99"

	out := f.checkDrift()
	assert.True(t, lockReleased, "f.mu must be released before backend.listZeRoutes")
	assert.Equal(t, pluginName, out.Subsystem)
	assert.Equal(t, string(drift.StatusClean), out.Status)
	assert.Equal(t, 3, out.Checked)
	assert.Equal(t, 0, out.Drifted)
	assert.False(t, out.Truncated)
	require.NotNil(t, out.Findings)
	assert.Empty(t, out.Findings)
}

// VALIDATES: checkDrift reports KindMissing when an installed route is absent from kernel routes.
// PREVENTS: externally deleted Ze routes going undetected.
func TestFIBKernelDriftMissingRoute(t *testing.T) {
	b := &driftRouteBackend{
		routes: []installedRoute{
			{prefix: "10.0.0.0/24", nextHop: "192.168.1.1", table: mainTableID},
		},
	}
	f := newFIBKernel(b)
	f.installed[mainRoute("10.0.0.0/24")] = "192.168.1.1"
	f.installed[mainRoute("10.2.0.0/24")] = "192.168.1.2"

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusDrifted), out.Status)
	assert.Equal(t, 2, out.Checked)
	assert.Equal(t, 1, out.Drifted)
	require.Len(t, out.Findings, 1)
	assert.Equal(t, "10.2.0.0/24", out.Findings[0].Subject)
	assert.Equal(t, string(drift.KindMissing), out.Findings[0].Kind)
	assert.Equal(t, "192.168.1.2", out.Findings[0].Expected)
	assert.Equal(t, driftStateAbsent, out.Findings[0].Actual)
}

// VALIDATES: checkDrift reports KindExtra when a Ze-owned main-table route exists in kernel but not in f.installed.
// PREVENTS: orphan Ze kernel routes forwarding stale traffic unnoticed.
func TestFIBKernelDriftExtraRoute(t *testing.T) {
	b := &driftRouteBackend{
		routes: []installedRoute{
			{prefix: "10.0.0.0/24", nextHop: "192.168.1.1", table: mainTableID},
			{prefix: "10.8.0.0/24", nextHop: "192.168.1.8", table: mainTableID},
		},
	}
	f := newFIBKernel(b)
	f.installed[mainRoute("10.0.0.0/24")] = "192.168.1.1"

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusDrifted), out.Status)
	assert.Equal(t, 1, out.Checked)
	assert.Equal(t, 1, out.Drifted)
	require.Len(t, out.Findings, 1)
	assert.Equal(t, "10.8.0.0/24", out.Findings[0].Subject)
	assert.Equal(t, string(drift.KindExtra), out.Findings[0].Kind)
	assert.Equal(t, driftStateAbsent, out.Findings[0].Expected)
	assert.Equal(t, "192.168.1.8", out.Findings[0].Actual)
}

// VALIDATES: checkDrift reports KindMismatch when kernel route next-hop diverges from desired next-hop.
// PREVENTS: silent next-hop divergence between RIB intent and kernel FIB.
func TestFIBKernelDriftNextHopMismatch(t *testing.T) {
	b := &driftRouteBackend{
		routes: []installedRoute{
			{prefix: "10.0.0.0/24", nextHop: "192.168.9.9", table: mainTableID},
		},
	}
	f := newFIBKernel(b)
	f.installed[mainRoute("10.0.0.0/24")] = "192.168.1.1"

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusDrifted), out.Status)
	assert.Equal(t, 1, out.Checked)
	assert.Equal(t, 1, out.Drifted)
	require.Len(t, out.Findings, 1)
	assert.Equal(t, "10.0.0.0/24", out.Findings[0].Subject)
	assert.Equal(t, string(drift.KindMismatch), out.Findings[0].Kind)
	assert.Equal(t, "192.168.1.1", out.Findings[0].Expected)
	assert.Equal(t, "192.168.9.9", out.Findings[0].Actual)
}

// VALIDATES: checkDrift returns StatusError when backend.listZeRoutes returns an error.
// PREVENTS: netlink dump failures being hidden as clean FIB state.
func TestFIBKernelDriftBackendError(t *testing.T) {
	b := &driftRouteBackend{listErr: errors.New("netlink dump failed")}
	f := newFIBKernel(b)
	f.installed[mainRoute("10.0.0.0/24")] = "192.168.1.1"

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusError), out.Status)
	assert.Equal(t, "netlink dump failed", out.Error)
	require.NotNil(t, out.Findings)
	assert.Empty(t, out.Findings)
}

// VALIDATES: checkDrift returns StatusUnavailable when f.backend is nil.
// PREVENTS: nil pointer dereference when backend is absent.
func TestFIBKernelDriftNilBackend(t *testing.T) {
	f := newFIBKernel(nil)

	out := f.checkDrift()
	assert.Equal(t, pluginName, out.Subsystem)
	assert.Equal(t, string(drift.StatusUnavailable), out.Status)
	assert.Equal(t, 0, out.Checked)
	assert.Equal(t, 0, out.Drifted)
	require.NotNil(t, out.Findings)
	assert.Empty(t, out.Findings)
}

// VALIDATES: checkDrift caps findings at drift.MaxFindingsPerSubsystem (64) and sets Truncated.
// PREVENTS: unbounded drift payloads when large routing tables diverge.
func TestFIBKernelDriftTruncation(t *testing.T) {
	const total = drift.MaxFindingsPerSubsystem + 6
	b := &driftRouteBackend{}
	f := newFIBKernel(b)
	for i := range total {
		var tb textbuf.Buffer
		pfx := tb.Str("10.0.").Int(int64(i)).Str(".0/24").String()
		f.installed[mainRoute(pfx)] = "192.168.1.1"
	}

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusDrifted), out.Status)
	assert.Equal(t, total, out.Checked)
	assert.Equal(t, total, out.Drifted)
	assert.True(t, out.Truncated)
	assert.Len(t, out.Findings, drift.MaxFindingsPerSubsystem)

	handlerOut, err := f.handleDriftCheck(pluginName)
	require.NoError(t, err)
	assert.Equal(t, out, handlerOut)
}

// VALIDATES: routes with an invalid NextHop (such as static next-table routes)
// record an empty next-hop string rather than "invalid IP", so checkDrift
// matches netlinkBackend.listZeRoutes cleanly with StatusClean.
// PREVENTS: false doctor-dataplane-drift findings on static next-table routes.
func TestFIBKernelNextTableDriftClean(t *testing.T) {
	b := &driftRouteBackend{
		routes: []installedRoute{
			{prefix: "0.0.0.0/0", nextHop: "", table: 1001},
		},
	}
	f := newFIBKernel(b)
	key := routeKey{prefix: "0.0.0.0/0", table: 1001}
	change := &incomingChange{
		TableID:        1001,
		Prefix:         netip.MustParsePrefix("0.0.0.0/0"),
		NextHopTableID: 254,
	}
	f.mu.Lock()
	f.recordInstalledLocked(key, change, false, false)
	f.mu.Unlock()

	assert.Empty(t, f.installed[key], "next-table route must not store invalid IP")

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusClean), out.Status)
	assert.Equal(t, 1, out.Checked)
	assert.Equal(t, 0, out.Drifted)
	assert.Empty(t, out.Findings)
}

// VALIDATES: checkDrift keeps every route listed for a prefix and table, checks
// metric alongside next hop, and reports a stale lower-metric Ze route as extra
// regardless of kernel listing order.
// PREVENTS: a stale lower-metric route being overwritten in the actual map by a
// higher-metric desired route and missed by the drift check.
func TestFIBKernelDriftStaleLowerMetricRoute(t *testing.T) {
	stale := installedRoute{prefix: "10.0.0.0/24", nextHop: "192.0.2.1", table: mainTableID, metric: 20}
	wanted := installedRoute{prefix: "10.0.0.0/24", nextHop: "192.0.2.2", table: mainTableID, metric: 200}

	for _, tc := range []struct {
		name   string
		routes []installedRoute
	}{
		{name: "stale listed first", routes: []installedRoute{stale, wanted}},
		{name: "wanted listed first", routes: []installedRoute{wanted, stale}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFIBKernel(&driftRouteBackend{routes: tc.routes})
			key := mainRoute("10.0.0.0/24")
			change := &incomingChange{
				TableID:  mainTableID,
				Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
				NextHop:  netip.MustParseAddr("192.0.2.2"),
				Distance: 200,
			}
			f.mu.Lock()
			f.recordInstalledLocked(key, change, false, false)
			f.mu.Unlock()

			out := f.checkDrift()
			assert.Equal(t, string(drift.StatusDrifted), out.Status)
			assert.Equal(t, 1, out.Checked)
			assert.Equal(t, 1, out.Drifted)
			require.Len(t, out.Findings, 1)
			assert.Equal(t, "10.0.0.0/24", out.Findings[0].Subject)
			assert.Equal(t, string(drift.KindExtra), out.Findings[0].Kind)
			assert.Equal(t, driftStateAbsent, out.Findings[0].Expected)
			assert.Equal(t, "192.0.2.1", out.Findings[0].Actual)
			assert.Equal(t, "metric 20", out.Findings[0].Detail)
		})
	}
}

// VALIDATES: checkDrift reports both missing (at expected metric) and extra
// (at actual metric) when the kernel holds a Ze route only at the wrong metric.
// PREVENTS: a route installed at the wrong priority passing the drift check.
func TestFIBKernelDriftWrongMetricOnly(t *testing.T) {
	f := newFIBKernel(&driftRouteBackend{
		routes: []installedRoute{
			{prefix: "10.0.0.0/24", nextHop: "192.0.2.2", table: mainTableID, metric: 20},
		},
	})
	key := mainRoute("10.0.0.0/24")
	change := &incomingChange{
		TableID:  mainTableID,
		Prefix:   netip.MustParsePrefix("10.0.0.0/24"),
		NextHop:  netip.MustParseAddr("192.0.2.2"),
		Distance: 200,
	}
	f.mu.Lock()
	f.recordInstalledLocked(key, change, false, false)
	f.mu.Unlock()

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusDrifted), out.Status)
	assert.Equal(t, 1, out.Checked)
	assert.Equal(t, 2, out.Drifted)
	require.Len(t, out.Findings, 2)
	assert.Equal(t, string(drift.KindMissing), out.Findings[0].Kind)
	assert.Equal(t, "10.0.0.0/24", out.Findings[0].Subject)
	assert.Equal(t, "192.0.2.2", out.Findings[0].Expected)
	assert.Equal(t, driftStateAbsent, out.Findings[0].Actual)
	assert.Equal(t, "metric 200", out.Findings[0].Detail)
	assert.Equal(t, string(drift.KindExtra), out.Findings[1].Kind)
	assert.Equal(t, "10.0.0.0/24", out.Findings[1].Subject)
	assert.Equal(t, driftStateAbsent, out.Findings[1].Expected)
	assert.Equal(t, "192.0.2.2", out.Findings[1].Actual)
	assert.Equal(t, "metric 20", out.Findings[1].Detail)
}

// VALIDATES: checkDrift reports every extra Ze route for an unwanted prefix in
// sorted metric order rather than collapsing them to one finding.
// PREVENTS: multiple stale Ze routes for a withdrawn prefix being undercounted.
func TestFIBKernelDriftMultipleExtraMetricsForUnwantedPrefix(t *testing.T) {
	f := newFIBKernel(&driftRouteBackend{
		routes: []installedRoute{
			{prefix: "10.8.0.0/24", nextHop: "192.0.2.2", table: mainTableID, metric: 200},
			{prefix: "10.8.0.0/24", nextHop: "192.0.2.1", table: mainTableID, metric: 20},
		},
	})

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusDrifted), out.Status)
	assert.Equal(t, 0, out.Checked)
	assert.Equal(t, 2, out.Drifted)
	require.Len(t, out.Findings, 2)
	assert.Equal(t, string(drift.KindExtra), out.Findings[0].Kind)
	assert.Equal(t, "10.8.0.0/24", out.Findings[0].Subject)
	assert.Equal(t, "192.0.2.1", out.Findings[0].Actual)
	assert.Equal(t, "metric 20", out.Findings[0].Detail)
	assert.Equal(t, string(drift.KindExtra), out.Findings[1].Kind)
	assert.Equal(t, "10.8.0.0/24", out.Findings[1].Subject)
	assert.Equal(t, "192.0.2.2", out.Findings[1].Actual)
	assert.Equal(t, "metric 200", out.Findings[1].Detail)
}

// VALIDATES: checkDrift normalizes omitted IPv6 priority (0) to Linux's default
// metric 1024 and still detects a stale IPv6 route at another metric.
// PREVENTS: false missing/extra drift on IPv6 routes installed with metric 0.
func TestFIBKernelDriftIPv6DefaultMetric(t *testing.T) {
	key := mainRoute("2001:db8::/32")
	change := &incomingChange{
		TableID: mainTableID,
		Prefix:  netip.MustParsePrefix("2001:db8::/32"),
		NextHop: netip.MustParseAddr("2001:db8::1"),
	}

	t.Run("clean at linux default metric 1024", func(t *testing.T) {
		f := newFIBKernel(&driftRouteBackend{
			routes: []installedRoute{
				{prefix: "2001:db8::/32", nextHop: "2001:db8::1", table: mainTableID, metric: 1024},
			},
		})
		f.mu.Lock()
		f.recordInstalledLocked(key, change, false, false)
		f.mu.Unlock()

		out := f.checkDrift()
		assert.Equal(t, string(drift.StatusClean), out.Status)
		assert.Equal(t, 1, out.Checked)
		assert.Equal(t, 0, out.Drifted)
		assert.Empty(t, out.Findings)
	})

	t.Run("stale metric 20 alongside default metric 1024", func(t *testing.T) {
		f := newFIBKernel(&driftRouteBackend{
			routes: []installedRoute{
				{prefix: "2001:db8::/32", nextHop: "2001:db8::2", table: mainTableID, metric: 20},
				{prefix: "2001:db8::/32", nextHop: "2001:db8::1", table: mainTableID, metric: 1024},
			},
		})
		f.mu.Lock()
		f.recordInstalledLocked(key, change, false, false)
		f.mu.Unlock()

		out := f.checkDrift()
		assert.Equal(t, string(drift.StatusDrifted), out.Status)
		assert.Equal(t, 1, out.Checked)
		assert.Equal(t, 1, out.Drifted)
		require.Len(t, out.Findings, 1)
		assert.Equal(t, string(drift.KindExtra), out.Findings[0].Kind)
		assert.Equal(t, "2001:db8::/32", out.Findings[0].Subject)
		assert.Equal(t, driftStateAbsent, out.Findings[0].Expected)
		assert.Equal(t, "2001:db8::2", out.Findings[0].Actual)
		assert.Equal(t, "metric 20", out.Findings[0].Detail)
	})
}
