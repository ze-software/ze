// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- VPP metric independence and LFA/TI-LFA FibPath.Preference backup encoding
// Related: tables.go -- vppChangeOf table normalization and discard stripping
// Related: fibvpp.go -- hasRichFields, singlePathPush, changeToRichRoute
// Related: backend.go -- govppBackend.addRichRoute

package fibvpp

import (
	"math"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip_types"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
)

// TestFibVPPMetricDoesNotChangePathWeight proves AC-8: varying
// BestChangeEntry.Metric leaves FibPath.Weight unchanged at default 1 or the
// explicit ECMP weight configured on each path.
//
// VALIDATES: spec-fib-nexthop-objects-vpp-metric AC-8 (FibPath.Weight is
// independent of route Metric for both single-path and ECMP routes).
// PREVENTS: fib-vpp deriving ECMP load-sharing weights from BestChangeEntry.Metric.
func TestFibVPPMetricDoesNotChangePathWeight(t *testing.T) {
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	nh1 := netip.MustParseAddr("192.0.2.1")
	nh2 := netip.MustParseAddr("192.0.2.2")
	nh3 := netip.MustParseAddr("192.0.2.3")

	t.Run("single_path_default_and_explicit_weight", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			metric     uint32
			weight     uint8
			wantWeight uint8
		}{
			{name: "metric_zero_default_weight", metric: 0, weight: 0, wantWeight: 1},
			{name: "metric_100_default_weight", metric: 100, weight: 0, wantWeight: 1},
			{name: "metric_max_default_weight", metric: math.MaxUint32, weight: 0, wantWeight: 1},
			{name: "metric_100_explicit_weight", metric: 100, weight: 5, wantWeight: 5},
			{name: "metric_max_explicit_weight", metric: math.MaxUint32, weight: 9, wantWeight: 9},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ch := &testChannel{}
				f := newTableWriter(ch, 0)
				f.processEvent(makeBatch(incomingChange{
					Action:   routeaction.Add,
					Prefix:   prefix,
					NextHop:  nh1,
					Weight:   tc.weight,
					Metric:   tc.metric,
					TableID:  testMainTable,
					Protocol: "ospf",
				}))
				reqs := ipRouteRequests(ch, 0)
				require.Len(t, reqs, 1)
				require.Len(t, reqs[0].Route.Paths, 1)
				assert.Equal(t, tc.wantWeight, reqs[0].Route.Paths[0].Weight)
				assert.Equal(t, fibPathPreferencePrimary, reqs[0].Route.Paths[0].Preference)
			})
		}
	})

	t.Run("ecmp_weights_independent_of_metric", func(t *testing.T) {
		ch := &testChannel{}
		f := newTableWriter(ch, 0)
		f.processEvent(makeBatch(incomingChange{
			Action:   routeaction.Add,
			Prefix:   prefix,
			NextHop:  nh1,
			Weight:   0,
			Metric:   12345,
			TableID:  testMainTable,
			Protocol: "bgp",
			ECMPPaths: []sysribevents.ECMPPath{
				{NextHop: nh2, Weight: 3},
				{NextHop: nh3, Weight: 7},
			},
		}))
		reqs := ipRouteRequests(ch, 0)
		require.Len(t, reqs, 1)
		require.Len(t, reqs[0].Route.Paths, 3)
		assert.Equal(t, uint8(1), reqs[0].Route.Paths[0].Weight)
		assert.Equal(t, uint8(3), reqs[0].Route.Paths[1].Weight)
		assert.Equal(t, uint8(7), reqs[0].Route.Paths[2].Weight)
	})
}

// TestFibVPPBackupHandling proves AC-12: vppChangeOf clones and table-maps
// Backup while stripping Backup on discards, singlePathPush defers labeled
// backup routes to addRichRoute, primary/ECMP paths carry Preference 0 and
// backup paths carry Preference 1 with uniform-mode repair labels, and
// backup-only or >255-path routes are refused cleanly.
//
// VALIDATES: spec-fib-nexthop-objects-vpp-metric AC-12 (native VPP LFA/TI-LFA
// backup encoding via FibPath.Preference).
// PREVENTS: fib-vpp dropping Backup, routing labeled+backup entries through
// processMPLSChange, retaining Backup on BLACKHOLE/discard routes, or
// installing backup-only paths without a valid primary.
func TestFibVPPBackupHandling(t *testing.T) {
	prefix := netip.MustParsePrefix("198.51.100.0/24")
	primary1 := netip.MustParseAddr("192.0.2.1")
	primary2 := netip.MustParseAddr("192.0.2.2")
	backup1 := netip.MustParseAddr("192.0.2.11")
	backup2 := netip.MustParseAddr("192.0.2.12")
	backup3 := netip.MustParseAddr("192.0.2.13")

	t.Run("vppChangeOf_clones_table_maps_and_strips_discards", func(t *testing.T) {
		const configuredMain = 7
		ch := &testChannel{}
		f := newTableWriter(ch, configuredMain)

		publishedBackup := []sysribevents.ECMPPath{
			{NextHop: backup1, NextHopTableID: testInstanceOne},
			{NextHop: backup2, NextHopTableID: testMainTable},
			{NextHop: backup3, NextHopTableID: 0},
		}
		origTables := []uint32{testInstanceOne, testMainTable, 0}

		f.processEvent(makeBatch(incomingChange{
			Action:   routeaction.Add,
			Prefix:   prefix,
			NextHop:  primary1,
			TableID:  testMainTable,
			Protocol: "ospf",
			Backup:   publishedBackup,
		}))

		for i, wantOrig := range origTables {
			assert.Equal(t, wantOrig, publishedBackup[i].NextHopTableID, "published Backup slice must not be mutated")
		}

		reqs := ipRouteRequests(ch, 0)
		require.Len(t, reqs, 1)
		req := reqs[0]
		assert.Equal(t, uint32(configuredMain), req.Route.TableID)
		assert.Equal(t, uint8(4), req.Route.NPaths)
		require.Len(t, req.Route.Paths, 4)
		assert.Equal(t, fibPathPreferencePrimary, req.Route.Paths[0].Preference)
		assert.Equal(t, uint32(configuredMain), req.Route.Paths[0].TableID)
		wantBackupTables := []uint32{testInstanceOne, configuredMain, configuredMain}
		for i, wantTable := range wantBackupTables {
			p := req.Route.Paths[i+1]
			assert.Equal(t, fibPathPreferenceBackup, p.Preference, "backup %d preference", i)
			assert.Equal(t, wantTable, p.TableID, "backup %d table", i)
			assert.Equal(t, fib_types.FIB_API_PATH_TYPE_NORMAL, p.Type, "backup %d type", i)
		}

		// Invalid backup NextHopTableID is refused before reaching VPP.
		beforeRefusal := len(ch.requests)
		f.processEvent(makeBatch(incomingChange{
			Action:  routeaction.Add,
			Prefix:  prefix,
			NextHop: primary1,
			TableID: testMainTable,
			Backup:  []sysribevents.ECMPPath{{NextHop: backup1, NextHopTableID: 999}},
		}))
		assert.Len(t, ch.requests, beforeRefusal)
		findings := askRefusedRoutes(t, f)
		require.NotEmpty(t, findings)

		// Discard routes strip Backup (alongside Labels, SRv6SID, PathMTU).
		for _, dt := range []struct {
			routeType sysribevents.RouteType
			wantType  fib_types.FibPathType
		}{
			{sysribevents.RouteTypeBlackhole, fib_types.FIB_API_PATH_TYPE_DROP},
			{sysribevents.RouteTypeUnreachable, fib_types.FIB_API_PATH_TYPE_ICMP_UNREACH},
			{sysribevents.RouteTypeProhibit, fib_types.FIB_API_PATH_TYPE_ICMP_PROHIBIT},
		} {
			before := len(ch.requests)
			f.processEvent(makeBatch(incomingChange{
				Action:    routeaction.Add,
				Prefix:    prefix,
				TableID:   testInstanceOne,
				RouteType: dt.routeType,
				Labels:    []uint32{300},
				SRv6SID:   netip.MustParseAddr("2001:db8:99::1"),
				PathMTU:   1400,
				Backup:    []sysribevents.ECMPPath{{NextHop: backup1, Labels: []uint32{400}}},
			}))
			discardReqs := ipRouteRequests(ch, before)
			require.Len(t, discardReqs, 1)
			require.Len(t, discardReqs[0].Route.Paths, 1)
			assert.Equal(t, dt.wantType, discardReqs[0].Route.Paths[0].Type)
			assert.Equal(t, uint8(1), discardReqs[0].Route.Paths[0].Weight)
			assert.Equal(t, fibPathPreferencePrimary, discardReqs[0].Route.Paths[0].Preference)
			assert.Zero(t, discardReqs[0].Route.Paths[0].NLabels)
		}
	})

	t.Run("single_path_labeled_with_tilfa_backup_uses_addRichRoute", func(t *testing.T) {
		ch := &testChannel{}
		source := testRouteSource(ch)
		mplsMock := &mockMPLSBackend{}
		f := newFibVPPWithMPLS(newGovppBackend(ch, 7, source), mplsMock)
		f.routes = source
		f.srv6TableID, f.ipTableID = 7, 7

		key := srv6RouteKey{prefix: prefix, table: 7}
		f.processEvent(makeBatch(incomingChange{
			Action:   routeaction.Add,
			Prefix:   prefix,
			NextHop:  primary1,
			Labels:   []uint32{100, 101},
			TableID:  testMainTable,
			Protocol: "ospf",
			Backup: []sysribevents.ECMPPath{
				{NextHop: backup1, Labels: []uint32{200, 201}, NextHopTableID: testInstanceTwo, Weight: 3},
			},
		}))

		assert.Empty(t, mplsMock.pushes, "labeled route with Backup must NOT enter processMPLSChange")
		assert.False(t, f.mplsInstalled[key])
		_, isInstalled := f.installed[key]
		assert.True(t, isInstalled)

		reqs := ipRouteRequests(ch, 0)
		require.Len(t, reqs, 1)
		req := reqs[0]
		assert.True(t, req.IsAdd)
		assert.False(t, req.IsMultipath)
		assert.Equal(t, uint8(2), req.Route.NPaths)
		require.Len(t, req.Route.Paths, 2)

		p0 := req.Route.Paths[0]
		assert.Equal(t, fibPathPreferencePrimary, p0.Preference)
		assert.Equal(t, ip_types.IP4Address(primary1.As4()), p0.Nh.Address.GetIP4())
		assert.Equal(t, uint32(7), p0.TableID)
		assert.Equal(t, uint8(2), p0.NLabels)
		assert.Equal(t, uint32(100), p0.LabelStack[0].Label)
		assert.Equal(t, uint8(1), p0.LabelStack[0].IsUniform)
		assert.Equal(t, uint8(0), p0.LabelStack[0].TTL)
		assert.Equal(t, uint32(101), p0.LabelStack[1].Label)
		assert.Equal(t, uint8(1), p0.LabelStack[1].IsUniform)
		assert.Equal(t, uint8(0), p0.LabelStack[1].TTL)

		p1 := req.Route.Paths[1]
		assert.Equal(t, fibPathPreferenceBackup, p1.Preference)
		assert.Equal(t, ip_types.IP4Address(backup1.As4()), p1.Nh.Address.GetIP4())
		assert.Equal(t, uint32(testInstanceTwo), p1.TableID)
		assert.Equal(t, uint8(3), p1.Weight)
		assert.Equal(t, uint8(2), p1.NLabels)
		assert.Equal(t, uint32(200), p1.LabelStack[0].Label)
		assert.Equal(t, uint8(1), p1.LabelStack[0].IsUniform)
		assert.Equal(t, uint8(0), p1.LabelStack[0].TTL)
		assert.Equal(t, uint32(201), p1.LabelStack[1].Label)
		assert.Equal(t, uint8(1), p1.LabelStack[1].IsUniform)
		assert.Equal(t, uint8(0), p1.LabelStack[1].TTL)
	})

	t.Run("ecmp_primary_plus_backups_and_skip_targetless_backup", func(t *testing.T) {
		ch := &testChannel{}
		f := newTableWriter(ch, 0)
		f.processEvent(makeBatch(incomingChange{
			Action:    routeaction.Add,
			Prefix:    prefix,
			NextHop:   primary1,
			Weight:    2,
			TableID:   testMainTable,
			ECMPPaths: []sysribevents.ECMPPath{{NextHop: primary2, Weight: 4}},
			Backup: []sysribevents.ECMPPath{
				{}, // targetless backup must be skipped
				{NextHop: backup1, Weight: 1},
				{NextHop: backup2, Weight: 2},
			},
		}))

		reqs := ipRouteRequests(ch, 0)
		require.Len(t, reqs, 1)
		require.Len(t, reqs[0].Route.Paths, 4)
		assert.Equal(t, fibPathPreferencePrimary, reqs[0].Route.Paths[0].Preference)
		assert.Equal(t, ip_types.IP4Address(primary1.As4()), reqs[0].Route.Paths[0].Nh.Address.GetIP4())
		assert.Equal(t, fibPathPreferencePrimary, reqs[0].Route.Paths[1].Preference)
		assert.Equal(t, ip_types.IP4Address(primary2.As4()), reqs[0].Route.Paths[1].Nh.Address.GetIP4())
		assert.Equal(t, fibPathPreferenceBackup, reqs[0].Route.Paths[2].Preference)
		assert.Equal(t, ip_types.IP4Address(backup1.As4()), reqs[0].Route.Paths[2].Nh.Address.GetIP4())
		assert.Equal(t, fibPathPreferenceBackup, reqs[0].Route.Paths[3].Preference)
		assert.Equal(t, ip_types.IP4Address(backup2.As4()), reqs[0].Route.Paths[3].Nh.Address.GetIP4())
	})

	t.Run("backup_only_with_no_valid_primary_is_refused", func(t *testing.T) {
		ch := &testChannel{}
		backend := newGovppBackend(ch, 0, testRouteSource(ch))
		err := backend.addRichRoute(vppRichRoute{
			Prefix:    prefix,
			TableID:   0,
			RouteType: sysribevents.RouteTypeUnicast,
			Backup:    []sysribevents.ECMPPath{{NextHop: backup1}},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no paths for prefix")
		assert.Empty(t, ch.requests)
	})

	t.Run("total_paths_over_255_refused", func(t *testing.T) {
		ch := &testChannel{}
		backend := newGovppBackend(ch, 0, testRouteSource(ch))
		backups := make([]sysribevents.ECMPPath, 255)
		for i := range backups {
			backups[i] = sysribevents.ECMPPath{NextHop: backup1}
		}
		err := backend.addRichRoute(vppRichRoute{
			Prefix:    prefix,
			NextHop:   primary1,
			TableID:   0,
			RouteType: sysribevents.RouteTypeUnicast,
			Backup:    backups,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "uint8 limit")
		assert.Empty(t, ch.requests)
	})
}
