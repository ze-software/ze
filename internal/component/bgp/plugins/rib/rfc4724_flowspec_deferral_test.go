// Design: docs/architecture/plugin/rib-storage-design.md -- no election in a deferred family
// Related: rib_flowspec_validation.go -- reconcileFlowSpecs, which selects the FlowSpec rules
// Related: selection_deferral.go -- isDeferred, reselectDeferredFamily
// RFC 4724 Section 4.1 -- see standards/rfc/short/rfc4724.md

package rib

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Goal: a FlowSpec rule is not selected before every neighbor sent the
// End-of-RIB of its family, whatever another family does.
// Method: two neighbors with graceful restart. Release ipv4/unicast, whose
// elections reconcile the FlowSpec rules, then release ipv4/flow.
//
// VALIDATES: AC-31, the release of ipv4/unicast. The session that ends and the
// validation that changes are TestFlowSpecRuleStaysDeferredWhateverElseChanges.
// PREVENTS: a firewall rule chosen from a part of the neighbors, because the
// unicast family was released first.
// RFC requirement: RFC4724-4.1-5 positive -- a FlowSpec rule is selected and published once the last neighbor sent the End-of-RIB of the FlowSpec family.
// RFC requirement: RFC4724-4.1-5 negative -- the release of ipv4/unicast, and its elections, publish no rule of a FlowSpec family that still waits for an End-of-RIB.
func TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred(t *testing.T) {
	r, bus := flowValidationFixture(t)
	source, other := netip.MustParseAddr("192.0.2.188"), netip.MustParseAddr("192.0.2.189")
	clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
	require.True(t, r.selectionDefer.arm(clk, time.Minute, []netip.Addr{source, other}, r.reselectDeferredFamily, func() {}))
	t.Cleanup(r.selectionDefer.stop)
	families := []family.Family{family.IPv4Unicast, flowspecFamily}
	r.selectionDefer.onPeerNegotiated(1701, source, true, false, families)
	r.selectionDefer.onPeerNegotiated(1702, other, true, false, families)

	flowValidationReceive(t, r, 1702, other, 65001, 70, family.IPv4Unicast, []byte{8, 10},
		flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 0, nil), false)
	flowValidationReceive(t, r, 1701, source, 65000, 71, flowspecFamily, flowspecNLRI(24, 10, 77, 0),
		flowValidationAttrs(nil, netip.Addr{}, 0, nil), false)
	require.Empty(t, flowValidationEvents(bus), "both families are deferred")

	r.selectionDefer.onPeerEOR(1701, source, family.IPv4Unicast)
	awaitReleases(t, &r.selectionDefer)
	r.selectionDefer.onPeerEOR(1702, other, family.IPv4Unicast)
	awaitReleases(t, &r.selectionDefer)
	require.False(t, r.selectionDefer.isDeferred(family.IPv4Unicast))
	require.True(t, r.selectionDefer.isDeferred(flowspecFamily))
	require.Empty(t, flowValidationEvents(bus), "ipv4/unicast is released, and ipv4/flow still waits")

	r.selectionDefer.onPeerEOR(1701, source, flowspecFamily)
	awaitReleases(t, &r.selectionDefer)
	require.Empty(t, flowValidationEvents(bus), "one neighbor still owes the End-of-RIB of ipv4/flow")
	r.selectionDefer.onPeerEOR(1702, other, flowspecFamily)
	awaitReleases(t, &r.selectionDefer)
	events := flowValidationEvents(bus)
	require.Len(t, events, 1, "every neighbor sent the End-of-RIB of ipv4/flow")
	require.False(t, events[0].Withdraw)
	require.Equal(t, flowspecNLRI(24, 10, 77, 0), events[0].NLRI)
}

// Goal: neither the end of a session nor a changed validation selects a FlowSpec rule
// of a held family.
// Method: hold one valid rule, let each of the two happen while nothing is released,
// then send the End-of-RIB that releases the family.
//
// VALIDATES: child 1 AC-31, a session that ends and a validation that changes.
// PREVENTS: a firewall rule chosen from a part of the neighbors on one of the paths
// that reconcile the rules with no election before it.
func TestFlowSpecRuleStaysDeferredWhateverElseChanges(t *testing.T) {
	const owner, coverOwner, leavingOwner = uint64(1701), uint64(1702), uint64(1703)
	source, cover := netip.MustParseAddr("192.0.2.188"), netip.MustParseAddr("192.0.2.189")
	leaving := netip.MustParseAddr("192.0.2.190")
	for name, change := range map[string]func(r *RIBManager){
		"a session ends": func(r *RIBManager) {
			r.handleStructuredState(&rpc.StructuredEvent{
				PeerAddress: leaving.String(), PeerOwner: leavingOwner, DestinationSession: 9,
				State: rpc.SessionStateDown, Reason: rpc.ReasonPeerRemoved,
			})
		},
		"a validation changes": func(r *RIBManager) {
			r.validationChanged([]ribevents.ValidationRoute{{
				Peer: cover, PeerOwner: coverOwner, Family: family.IPv4Unicast,
				Prefix: netip.MustParsePrefix("10.0.0.0/8"),
			}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, bus := flowValidationFixture(t)
			clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
			require.True(t, r.selectionDefer.arm(clk, time.Minute, []netip.Addr{source}, r.reselectDeferredFamily, func() {}))
			t.Cleanup(r.selectionDefer.stop)
			r.selectionDefer.onPeerNegotiated(owner, source, true, false, []family.Family{flowspecFamily})
			// A rule is valid only below a unicast route (RFC 8955 Section 6).
			flowValidationReceive(t, r, coverOwner, cover, 65001, 70, family.IPv4Unicast, []byte{8, 10},
				flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 0, nil), false)
			flowValidationReceive(t, r, owner, source, 65000, 71, flowspecFamily, flowspecNLRI(24, 10, 77, 0),
				flowValidationAttrs(nil, netip.Addr{}, 0, nil), false)
			require.Empty(t, flowValidationEvents(bus))

			change(r)
			awaitReleases(t, &r.selectionDefer)
			require.Empty(t, flowValidationEvents(bus), "ipv4/flow still waits")

			r.selectionDefer.onPeerEOR(owner, source, flowspecFamily)
			awaitReleases(t, &r.selectionDefer)
			require.Len(t, flowValidationEvents(bus), 1, "the rule is valid, and its family is released")
		})
	}
}
