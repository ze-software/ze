// Design: docs/guide/graceful-restart.md -- readvertising a stale route rebuilt from storage
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, a long-lived stale route that is further advertised
// Related: gr_filter.go -- evaluateLLGREgress and fromLongLivedSource, the producers under test
// Related: gr_long_lived_record_test.go -- the plugin and the session events these tests drive

package gr

import (
	"encoding/json"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// retainedSourceOwner is the source whose LLGR period these tests open, and
// retainedSourceDest the LLGR-capable neighbor of every instance.
const (
	retainedSourceOwner uint64 = 701
	retainedSourceDest  uint64 = 109
	retainedDestConn    uint64 = 55
)

// retainedIPv6Update announces 2001:db8::/32 with no COMMUNITIES attribute.
func retainedIPv6Update() []byte {
	return []byte{
		0x00, 0x00, // Withdrawn Routes length 0
		0x00, 0x24, // Total Path Attribute Length 36
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x00, // AS_PATH = empty
		0x80, 0x0e, 0x1a, // MP_REACH_NLRI, 26 octets
		0x00, 0x02, 0x01, 0x10, // ipv6/unicast, a 16-octet next hop
		0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x01,
		0x00,                         // reserved
		0x20, 0x20, 0x01, 0x0d, 0xb8, // 2001:db8::/32
	}
}

// rebuiltRoute is one route of the source, as an export rail hands it over. The
// zero value of each member is the common case: the default instance, an IPv4
// route rebuilt from storage with no stored level.
type rebuiltRoute struct {
	instance   string
	owner      uint64
	connection uint64
	level      uint8
	payload    []byte
	live       bool // not rebuilt from storage
}

// retainedRoute is a route of the retained source on connection.
func retainedRoute(connection uint64) rebuiltRoute {
	return rebuiltRoute{owner: retainedSourceOwner, connection: connection}
}

// judgeRebuilt asks llgr-egress about route toward the LLGR-capable neighbor and
// toward an external neighbor without LLGR, on the engine's view and forked, and
// asserts that it leaves as long-lived stale or as it is. The forked fields are
// what the engine writes for the reads grFilterDecls declares, so a fact the
// filter reads and does not declare is absent there.
func judgeRebuilt(t *testing.T, stale bool, name string, route rebuiltRoute) {
	t.Helper()
	body := route.payload
	if body == nil {
		body = ingressTestPlainUpdate()
	}
	source := filterapi.PeerFilterInfo{Address: netip.MustParseAddr(testPeer), PeerAS: 65001,
		PeerOwner: route.owner, ConnectionID: route.connection, LLGRAdvertised: true}
	meta := map[string]any{}
	if !route.live {
		meta[filterapi.MetaKeyRebuilt] = true
	}
	if route.level > 0 {
		meta["stale"] = route.level
	}
	var reads []string
	for _, decl := range grFilterDecls() {
		if decl.Name != llgrEgressFilterName {
			continue
		}
		for _, field := range decl.Reads {
			if field != rpc.FilterFieldRaw {
				reads = append(reads, field)
			}
		}
	}

	capable := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.9"), PeerAS: 65009, LocalAS: 65000,
		PeerOwner: retainedSourceDest, ConnectionID: retainedDestConn}
	external := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.4"), PeerAS: 65004, LocalAS: 65000,
		PeerOwner: 104, ConnectionID: 56}
	addStale := []rpc.FilterSet{{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:6"`)}}
	for _, dest := range []*struct {
		name   string
		facts  filterapi.PeerFilterInfo
		action rpc.FilterAction
		sets   []rpc.FilterSet
	}{
		{"LLGR neighbor", capable, rpc.FilterModify, addStale},
		{"external neighbor without LLGR", external, rpc.FilterWithdraw, nil},
	} {
		if !stale {
			dest.action, dest.sets = rpc.FilterAccept, nil
		}
		var view policyview.View
		view.Reset(wireu.NewWireUpdate(body, 0),
			policyview.ExportSession(dest.facts, source, true, filterapi.ExportExplicit).WithExportMetadata(meta))
		fields, err := policyview.AppendFields(nil, &view, reads)
		require.NoError(t, err, name)
		header := rpc.FilterUpdateInput{Filter: llgrEgressFilterName, NetworkInstance: route.instance}
		fast := rpc.ViewFilterRoute(&header, llgrViewRoute{view: &view, raw: body})
		forked := rpc.InputFilterRoute(&rpc.FilterUpdateInput{Filter: llgrEgressFilterName, NetworkInstance: route.instance,
			Raw: body, Fields: fields})
		for transport, call := range map[string]*sdk.FilterRoute{"fast path": &fast, "forked": &forked} {
			out, err := evaluateGRFilter(call)
			require.NoError(t, err, "%s: %s: %s", name, dest.name, transport)
			assert.Equal(t, dest.action, out.Action, "%s: %s: %s", name, dest.name, transport)
			assert.Equal(t, dest.sets, out.Sets, "%s: %s: %s", name, dest.name, transport)
		}
	}
}

// admitLLGRNeighbor records that the capable neighbor of judgeRebuilt sent the
// LLGR Capability in instance inst.
func admitLLGRNeighbor(gp *grPlugin, inst string) {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	gp.ensureStateForInstanceLocked(inst).peerLLGRCaps[retainedSourceDest] = &llgrPeerCap{connectionID: retainedDestConn}
}

// TestLLGREgressRecoversLevelOfRetainedSource drops a source into its LLGR
// period through the plugin's own session events, and asks llgr-egress about its
// routes as a store that kept them as received rebuilds them: with no level, or
// at the level of the conventional GR period, and without LLGR_STALE.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from
// which the Long-Lived Graceful Restart Capability has not been received." and
// "The LLGR_STALE community MUST NOT be removed when the route is further
// advertised."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-18.
// PREVENTS: a route server client that connects during the LLGR period getting
// the source's stale routes as fresh ones, and a fresh route being marked.
//
// RFC requirement: RFC9494-4.3-2 positive -- evaluateGRFilter answers a route rebuilt from storage at level 0 or 1, of the source connection that entered its LLGR period or an earlier one, with the set that adds 65535:6 toward an LLGR neighbor, in the default and a named instance, and still does after End-of-RIB, expiry and a purge.
// RFC requirement: RFC9494-4.3-2 negative -- evaluateGRFilter accepts the same route unchanged from a newer connection, for a family with stale time 0 or no record, in another instance, during the conventional GR period, after the owner's removal, with an absent source fact, and without the rebuilt mark.
// RFC requirement: RFC9494-4.3-3 positive -- evaluateGRFilter answers each of those stale routes with a withdraw toward an external neighbor that sent no LLGR Capability.
// RFC requirement: RFC9494-4.3-3 negative -- evaluateGRFilter accepts each of those fresh routes toward the same neighbor.
// RFC requirement: RFC9494-4.2-6 positive -- once the session of a source ends and its LLGR period begins, evaluateGRFilter withholds the source's routes rebuilt from storage from an external neighbor that sent no LLGR Capability: the withholding procedure of Section 4.3.
// RFC requirement: RFC9494-4.2-6 negative -- before that session ends, during its conventional GR period, and for a newer connection of the source, evaluateGRFilter accepts the same routes toward that neighbor.
func TestLLGREgressRecoversLevelOfRetainedSource(t *testing.T) {
	v4, v6 := family.IPv4Unicast, family.IPv6Unicast

	for _, inst := range []string{"", "red"} {
		others := []string{"red", "blue"}
		if inst != "" {
			others = []string{"", "blue"}
		}
		t.Run("during the LLGR period in instance "+normalizedInstanceName(inst), func(t *testing.T) {
			gp := newLongLivedPlugin(t)
			for _, each := range append(others, inst) {
				admitLLGRNeighbor(gp, each)
			}
			// IPv6 is listed with a stale time of 0: no LLGR period begins for it.
			source := longLivedSource(t, inst, retainedSourceOwner, 41)
			longLivedOpen(gp, source, 0, true, map[family.Family]uint32{v4: 3600, v6: 0})

			at := func(change func(*rebuiltRoute)) rebuiltRoute {
				route := retainedRoute(41)
				route.instance = inst
				change(&route)
				return route
			}
			same := at(func(*rebuiltRoute) {})
			judgeRebuilt(t, false, "before the session ends", same)
			longLivedDown(gp, source)

			judgeRebuilt(t, true, "the recorded connection", same)
			judgeRebuilt(t, true, "stored at level 1", at(func(r *rebuiltRoute) { r.level = 1 }))
			judgeRebuilt(t, true, "an earlier connection", at(func(r *rebuiltRoute) { r.connection = 40 }))
			judgeRebuilt(t, true, "an earlier connection, stored at level 1",
				at(func(r *rebuiltRoute) { r.connection, r.level = 40, 1 }))

			judgeRebuilt(t, false, "a newer connection", at(func(r *rebuiltRoute) { r.connection = 42 }))
			judgeRebuilt(t, false, "a newer connection, stored at level 1",
				at(func(r *rebuiltRoute) { r.connection, r.level = 42, 1 }))
			judgeRebuilt(t, false, "a family with stale time 0", at(func(r *rebuiltRoute) { r.payload = retainedIPv6Update() }))
			for _, other := range others {
				judgeRebuilt(t, false, "instance "+normalizedInstanceName(other), at(func(r *rebuiltRoute) { r.instance = other }))
			}
			judgeRebuilt(t, false, "another owner", at(func(r *rebuiltRoute) { r.owner = 702 }))
			judgeRebuilt(t, false, "no source owner", at(func(r *rebuiltRoute) { r.owner = 0 }))
			judgeRebuilt(t, false, "no source connection", at(func(r *rebuiltRoute) { r.connection = 0 }))
			judgeRebuilt(t, false, "no announced family",
				at(func(r *rebuiltRoute) { r.payload = []byte{0x00, 0x02, 0x08, 0x0a, 0x00, 0x00} }))
			judgeRebuilt(t, false, "not rebuilt", at(func(r *rebuiltRoute) { r.live = true }))
			judgeRebuilt(t, false, "not rebuilt, at level 1", at(func(r *rebuiltRoute) { r.live, r.level = true, 1 }))

			gp.onPeerRemoved(source.grPeer)
			judgeRebuilt(t, false, "a removed owner", same)
		})
	}

	t.Run("each family by its own period", func(t *testing.T) {
		gp := newLongLivedPlugin(t)
		admitLLGRNeighbor(gp, "")
		source := longLivedSource(t, "", retainedSourceOwner, 41)
		longLivedOpen(gp, source, 0, true, map[family.Family]uint32{v6: 3600})
		longLivedDown(gp, source)
		ipv6 := retainedRoute(41)
		ipv6.payload = retainedIPv6Update()
		judgeRebuilt(t, true, "the family of the period", ipv6)
		judgeRebuilt(t, false, "another family", retainedRoute(41))
	})

	t.Run("the conventional GR period, then the LLGR period, then expiry", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gp := newLongLivedPlugin(t)
			admitLLGRNeighbor(gp, "")
			source := longLivedSource(t, "", retainedSourceOwner, 41)
			longLivedOpen(gp, source, 5, true, map[family.Family]uint32{v4: 10})
			longLivedDown(gp, source)
			stored := retainedRoute(41)
			stored.level = 1
			judgeRebuilt(t, false, "conventional GR period", retainedRoute(41))
			judgeRebuilt(t, false, "conventional GR period, stored at level 1", stored)

			time.Sleep(6 * time.Second)
			synctest.Wait()
			require.True(t, gp.state.llgrFamilyActive(source, v4))
			judgeRebuilt(t, true, "LLGR period", retainedRoute(41))
			judgeRebuilt(t, true, "LLGR period, stored at level 1", stored)

			time.Sleep(10 * time.Second)
			synctest.Wait()
			require.False(t, gp.state.peerActive(source), "the timer expired")
			judgeRebuilt(t, true, "after expiry", retainedRoute(41))
		})
	})

	t.Run("after End-of-RIB", func(t *testing.T) {
		gp := newLongLivedPlugin(t)
		admitLLGRNeighbor(gp, "")
		first := longLivedSource(t, "", retainedSourceOwner, 41)
		second := longLivedSource(t, "", retainedSourceOwner, 42)
		long := map[family.Family]uint32{v4: 3600}
		longLivedOpen(gp, first, 0, true, long)
		longLivedDown(gp, first)
		longLivedOpen(gp, second, 0, true, long)
		longLivedUp(gp, second)
		require.True(t, gp.state.peerActive(first), "the reconnect keeps the stale routes")
		longLivedEOR(gp, second, v4)
		require.False(t, gp.state.peerActive(first), "End-of-RIB completed the cycle")
		judgeRebuilt(t, true, "the ended connection", retainedRoute(41))
		judgeRebuilt(t, false, "the refreshed route of the live connection", retainedRoute(42))
	})

	t.Run("after a purge", func(t *testing.T) {
		gp := newLongLivedPlugin(t)
		admitLLGRNeighbor(gp, "")
		first := longLivedSource(t, "", retainedSourceOwner, 41)
		second := longLivedSource(t, "", retainedSourceOwner, 42)
		long := map[family.Family]uint32{v4: 3600}
		longLivedOpen(gp, first, 0, true, long)
		longLivedDown(gp, first)
		// The new OPEN lists the family with the F bit clear.
		longLivedOpen(gp, second, 0, false, long)
		longLivedUp(gp, second)
		require.False(t, gp.state.familyRetained(first, v4), "the reconnect purged the family")
		judgeRebuilt(t, true, "the ended connection", retainedRoute(41))
		judgeRebuilt(t, false, "the live connection", retainedRoute(42))
	})
}

// normalizedInstanceName names an instance in a test's output.
func normalizedInstanceName(inst string) string {
	if inst == "" {
		return "default"
	}
	return inst
}
