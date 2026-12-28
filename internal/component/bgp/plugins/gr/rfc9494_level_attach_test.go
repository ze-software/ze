// Design: docs/guide/graceful-restart.md -- the LLGR procedures this plugin inserts in the peers' filter lists
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, LLGR_STALE stays on a route that is further advertised
// Related: gr_filter.go -- evaluateLLGREgress and lacksLLGRStale, the producers under test
// Related: gr_filter_test.go -- judgeBoth, which delivers one case on both transports

package gr

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestLLGREgressAttachesLLGRStaleFromLevel asks llgr-egress about a route whose
// body lacks LLGR_STALE, at each stale level, as the engine's view and as a
// forked fields object. A restore renewed from a route server carries such a
// body: bgp-rib attached the community to its own copy, not to that one.
//
// RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when the
// route is further advertised."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-9: the level
// alone decides, so the route leaves with the community toward every neighbor
// it may reach.
// PREVENTS: a long-lived stale route leaving unmarked, and a route in its
// conventional GR period, or a fresh one, being marked.
//
// RFC requirement: RFC9494-4.3-2 positive -- evaluateGRFilter answers a route at stale level 2 whose COMMUNITIES lacks LLGR_STALE with the set that adds 65535:6, toward a neighbor that sent the LLGR Capability and, before NO_EXPORT and LOCAL_PREF 0, toward an internal one that did not and has advertise-llgr-stale enable.
// RFC requirement: RFC9494-4.3-2 negative -- evaluateGRFilter accepts the same route unchanged at stale level 1 and at no level toward both neighbors, and adds nothing at level 2 when the body already holds the community.
// RFC requirement: RFC9494-4.2-4 positive -- on egress, evaluateGRFilter attaches 65535:6 to a route given stale level 2 whose COMMUNITIES lacks it, toward a neighbor that sent the LLGR Capability and toward an internal one that has advertise-llgr-stale enable.
// RFC requirement: RFC9494-4.2-4 negative -- evaluateGRFilter attaches nothing to the same route toward the same neighbors at stale level 1 or at no level.
func TestLLGREgressAttachesLLGRStaleFromLevel(t *testing.T) {
	setEgressState(advertiseStaleTo(newTestEgressState(map[uint64]*llgrPeerCap{109: {connectionID: 55}}), "partial"))
	t.Cleanup(func() { setEgressState(nil) })

	capable := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 109, Address: netip.MustParseAddr("10.0.0.9"), PeerAS: 65001, LocalAS: 65000}
	internal := filterapi.PeerFilterInfo{Name: "partial", ConnectionID: 55, PeerOwner: 103, Address: netip.MustParseAddr("10.0.0.3"), PeerAS: 65000, LocalAS: 65000, IsIBGP: true}
	source := filterapi.PeerFilterInfo{ConnectionID: 55, PeerOwner: 101, Address: netip.MustParseAddr("10.0.0.1"), LLGRAdvertised: true}
	at := func(dest filterapi.PeerFilterInfo, level uint8) policyview.Session {
		session := policyview.ExportSession(dest, source, true, filterapi.ExportExplicit)
		if level == 0 {
			return session
		}
		return session.WithExportMetadata(map[string]any{"stale": level})
	}
	const (
		toCapable  = `{"connection-id":55,"peer-address":"10.0.0.9","peer-owner":109,"peer-as":65001,"local-as":65000,"ibgp":false`
		toInternal = `{"connection-id":55,"peer-name":"partial","peer-address":"10.0.0.3","peer-owner":103,"peer-as":65000,"local-as":65000,"ibgp":true`
	)
	addStale := rpc.FilterSet{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:6"`)}
	partial := []rpc.FilterSet{
		addStale,
		{Field: "attach-no-export", Action: rpc.FilterSetActionSet, Value: json.RawMessage("true")},
		{Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(`"65535:65281"`)},
		{Field: "local-preference", Action: rpc.FilterSetActionSet, Value: json.RawMessage("0")},
	}
	plain, marked := ingressTestPlainUpdate(), ingressTestUpdate(ingressLLGRStale)
	for _, tc := range []llgrCase{
		{"level 2 toward an LLGR neighbor", llgrEgressFilterName, plain, at(capable, 2),
			toCapable + `,"stale":2}`, rpc.FilterModify, []rpc.FilterSet{addStale}},
		{"level 2 toward an internal neighbor without LLGR", llgrEgressFilterName, plain, at(internal, 2),
			toInternal + `,"stale":2}`, rpc.FilterModify, partial},
		{"level 2, the body holds it", llgrEgressFilterName, marked, at(capable, 2),
			toCapable + `,"stale":2,"community":["llgr-stale"]}`, rpc.FilterAccept, nil},
		{"level 1 toward an LLGR neighbor", llgrEgressFilterName, plain, at(capable, 1),
			toCapable + `,"stale":1}`, rpc.FilterAccept, nil},
		{"level 1 toward an internal neighbor without LLGR", llgrEgressFilterName, plain, at(internal, 1),
			toInternal + `,"stale":1}`, rpc.FilterAccept, nil},
		{"no level toward an LLGR neighbor", llgrEgressFilterName, plain, at(capable, 0),
			toCapable + `}`, rpc.FilterAccept, nil},
		{"no level toward an internal neighbor without LLGR", llgrEgressFilterName, plain, at(internal, 0),
			toInternal + `}`, rpc.FilterAccept, nil},
	} {
		judgeBoth(t, &tc)
	}
}
