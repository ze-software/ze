// Design: docs/architecture/meta/role.md -- the family decision of the OTC procedures
// Related: otc.go -- readUpdateFamilies, isPayloadUnicast, leakSparesOtherFamily, refusalSparesOtherFamily
// Related: otc_filter.go -- the answers under test

package role

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// mixedNLRI is 10.1.0.0/24 as the native NLRI and Withdrawn Routes fields hold it.
var mixedNLRI = []byte{24, 10, 1, 0}

// mixedUpdate builds an UPDATE body (RFC 4271 Section 4.3) from its three parts.
func mixedUpdate(withdrawn, attrs, nlri []byte) []byte {
	body := binary.BigEndian.AppendUint16(nil, uint16(len(withdrawn)))
	body = append(body, withdrawn...)
	body = binary.BigEndian.AppendUint16(body, uint16(len(attrs)))
	body = append(body, attrs...)
	return append(body, nlri...)
}

// joinAttrs concatenates path attributes in the order given.
func joinAttrs(attrs ...[]byte) []byte {
	var joined []byte
	for _, attr := range attrs {
		joined = append(joined, attr...)
	}
	return joined
}

// familyRemovals is the value of each family remove an answer holds.
func familyRemovals(out *sdk.FilterUpdateOutput) []string {
	var removed []string
	for _, set := range out.Sets {
		if set.Field == "family" && set.Action == rpc.FilterSetActionRemove {
			removed = append(removed, string(set.Value))
		}
	}
	return removed
}

// mixedPeers configures 10.0.0.1 as a Customer, 10.0.0.2 as a Provider and
// 10.0.0.3 as a Peer.
func mixedPeers(t *testing.T) {
	t.Helper()
	t.Cleanup(rfc9234ResetFilterState)
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider},
		"10.0.0.2": {role: roleCustomer},
		"10.0.0.3": {role: rolePeer},
	}, map[string]string{"cust": "10.0.0.1", "prov": "10.0.0.2", "peer": "10.0.0.3"})
}

// TestIsPayloadUnicastMixedUpdate proves the family decision for each combination
// of the native fields with a VPNv4 MP attribute, before and after it in attribute
// order.
//
// VALIDATES: native NLRI is IPv4 unicast whatever MP attribute is beside it.
// PREVENTS: one VPN route or withdrawal hiding a leaked IPv4 route.
//
// MUTATION: in otc.go isPayloadUnicast, remove the nativeNLRI check: every row that
// announces native NLRI fails.
func TestIsPayloadUnicastMixedUpdate(t *testing.T) {
	origin := []byte{0x40, 0x01, 0x01, 0x00}
	vpnReach, vpnUnreach := buildMPReachAttr(1, 128), buildMPUnreachAttr(1, 128)

	for _, tc := range []struct {
		name      string
		withdrawn []byte
		attrs     []byte
		nlri      []byte
		want      bool
	}{
		{"nlri, vpn reach last", nil, joinAttrs(origin, vpnReach), mixedNLRI, true},
		{"nlri, vpn reach first", nil, joinAttrs(vpnReach, origin), mixedNLRI, true},
		{"nlri, vpn unreach last", nil, joinAttrs(origin, vpnUnreach), mixedNLRI, true},
		{"nlri, vpn unreach first", nil, joinAttrs(vpnUnreach, origin), mixedNLRI, true},
		{"nlri, vpn reach then unreach", nil, joinAttrs(vpnReach, vpnUnreach, origin), mixedNLRI, true},
		{"nlri, vpn unreach then reach", nil, joinAttrs(vpnUnreach, vpnReach, origin), mixedNLRI, true},
		{"nlri and withdrawn, vpn reach", mixedNLRI, joinAttrs(origin, vpnReach), mixedNLRI, true},
		{"withdrawn, vpn reach", mixedNLRI, joinAttrs(origin, vpnReach), nil, false},
		{"withdrawn, vpn unreach", mixedNLRI, vpnUnreach, nil, false},
		{"withdrawn alone", mixedNLRI, nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, isPayloadUnicast(mixedUpdate(tc.withdrawn, tc.attrs, tc.nlri)))
		})
	}
}

// TestRFC9234MixedUpdateLeakFromCustomer proves that a leaked IPv4 route does not
// pass because the same UPDATE carries a VPNv4 MP attribute.
//
// RFC requirement: RFC9234-5-1 positive -- native IPv4 NLRI with OTC received from a Customer is refused when the UPDATE also carries a VPNv4 MP_UNREACH_NLRI (the UPDATE is withdrawn) or a VPNv4 MP_REACH_NLRI (ipv4/unicast is removed), with the MP attribute before and after OTC.
//
// MUTATION: in otc.go isPayloadUnicast, remove the nativeNLRI check: no answer
// withdraws or removes anything.
func TestRFC9234MixedUpdateLeakFromCustomer(t *testing.T) {
	mixedPeers(t)
	src := filterapi.PeerFilterInfo{Name: "cust", Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}
	marked := buildTestAttrs(65009)

	for _, attrs := range [][]byte{
		joinAttrs(marked, buildMPUnreachAttr(1, 128)),
		joinAttrs(buildMPUnreachAttr(1, 128), marked),
	} {
		out := otcIngressAnswer(t, src, mixedUpdate(nil, attrs, mixedNLRI))
		assert.Equal(t, sdk.FilterWithdraw, out.Action)
	}
	for _, attrs := range [][]byte{
		joinAttrs(marked, buildMPReachAttr(1, 128)),
		joinAttrs(buildMPReachAttr(1, 128), marked),
	} {
		out := otcIngressAnswer(t, src, mixedUpdate(nil, attrs, mixedNLRI))
		require.Equal(t, sdk.FilterModify, out.Action)
		assert.Equal(t, []string{`"ipv4/unicast"`}, familyRemovals(out))
	}
}

// RFC requirement: RFC9234-5-2 positive -- native IPv4 NLRI received from a Peer of AS 65003 with OTC 65009 is refused when the UPDATE also carries a VPNv4 MP_UNREACH_NLRI (the UPDATE is withdrawn) or a VPNv4 MP_REACH_NLRI (ipv4/unicast is removed).
//
// MUTATION: in otc.go isPayloadUnicast, remove the nativeNLRI check: no answer
// withdraws or removes anything.
func TestRFC9234MixedUpdateLeakFromPeer(t *testing.T) {
	mixedPeers(t)
	src := filterapi.PeerFilterInfo{Name: "peer", Address: netip.MustParseAddr("10.0.0.3"), PeerAS: 65003}
	marked := buildTestAttrs(65009)

	out := otcIngressAnswer(t, src, mixedUpdate(nil, joinAttrs(marked, buildMPUnreachAttr(1, 128)), mixedNLRI))
	assert.Equal(t, sdk.FilterWithdraw, out.Action)

	out = otcIngressAnswer(t, src, mixedUpdate(nil, joinAttrs(marked, buildMPReachAttr(1, 128)), mixedNLRI))
	require.Equal(t, sdk.FilterModify, out.Action)
	assert.Equal(t, []string{`"ipv4/unicast"`}, familyRemovals(out))
}

// RFC requirement: RFC9234-5-10 positive -- when an UPDATE from a Customer carries OTC, native IPv4 NLRI and a VPNv4 MP_REACH_NLRI, the ingress answer removes ipv4/unicast alone: it does not withdraw the UPDATE and names no other family.
//
// MUTATION: in otc.go decideOTCIngress, remove the leakSparesOtherFamily branch:
// the whole UPDATE is withdrawn.
func TestRFC9234MixedUpdateLeakSparesVPN(t *testing.T) {
	mixedPeers(t)
	src := filterapi.PeerFilterInfo{Name: "cust", Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}

	out := otcIngressAnswer(t, src, mixedUpdate(nil, joinAttrs(buildTestAttrs(65009), buildMPReachAttr(1, 128)), mixedNLRI))
	require.Equal(t, sdk.FilterModify, out.Action)
	assert.Equal(t, []string{`"ipv4/unicast"`}, familyRemovals(out))
	_, stamped := answerOTC(t, out)
	assert.False(t, stamped)
}

// TestMixedUpdateLeakWithWithdrawalIsWithdrawnWhole proves the limit of the family
// removal: it drops the family's withdrawals too, so an UPDATE that holds one is
// withdrawn whole. A leak whose MP_REACH_NLRI is unicast has no family to spare.
//
// VALIDATES: a withdrawal beside a leaked route takes effect.
// PREVENTS: a dead IPv4 route kept in the RIB.
//
// MUTATION: in otc.go leakSparesOtherFamily, remove the withdrawsIPv4Unicast
// condition: the first two rows answer modify. In inOTCScope, refuse AFI 2: the
// third row answers modify.
func TestMixedUpdateLeakWithWithdrawalIsWithdrawnWhole(t *testing.T) {
	mixedPeers(t)
	src := filterapi.PeerFilterInfo{Name: "cust", Address: netip.MustParseAddr("10.0.0.1"), PeerAS: 65001}
	marked := buildTestAttrs(65009)
	other := []byte{24, 10, 2, 0}

	for name, body := range map[string][]byte{
		"native withdrawal": mixedUpdate(other, joinAttrs(marked, buildMPReachAttr(1, 128)), mixedNLRI),
		"mp withdrawal":     mixedUpdate(nil, joinAttrs(marked, buildMPReachAttr(1, 128), buildMPUnreachAttr(1, 1)), mixedNLRI),
		"ipv6 unicast":      mixedUpdate(nil, joinAttrs(marked, buildMPReachAttr(2, 1)), mixedNLRI),
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, sdk.FilterWithdraw, otcIngressAnswer(t, src, body).Action)
		})
	}
}

// RFC requirement: RFC9234-5-3 positive -- native IPv4 NLRI without OTC received from a Provider of AS 65002 gets OTC 65002 when the UPDATE also carries a VPNv4 MP_REACH_NLRI or MP_UNREACH_NLRI, with the MP attribute first or last.
//
// MUTATION: in otc.go isPayloadUnicast, remove the nativeNLRI check: no answer sets
// OTC.
func TestRFC9234MixedUpdateStampFromProvider(t *testing.T) {
	mixedPeers(t)
	src := filterapi.PeerFilterInfo{Name: "prov", Address: netip.MustParseAddr("10.0.0.2"), PeerAS: 65002}
	plain := buildTestAttrs(0)

	for _, mp := range [][]byte{buildMPReachAttr(1, 128), buildMPUnreachAttr(1, 128)} {
		for _, attrs := range [][]byte{joinAttrs(plain, mp), joinAttrs(mp, plain)} {
			asn, stamped := answerOTC(t, otcIngressAnswer(t, src, mixedUpdate(nil, attrs, mixedNLRI)))
			require.True(t, stamped)
			assert.Equal(t, uint32(65002), asn)
		}
	}
}

// mixedEgressAnswer is the otc-egress filter's answer through the forked transport.
func mixedEgressAnswer(t *testing.T, body []byte, fields string) *sdk.FilterUpdateOutput {
	t.Helper()
	out, err := evaluateRoleFilter(otcForkedRoute(otcEgressFilterName, body, fields))
	require.NoError(t, err)
	require.NotNil(t, out)
	return out
}

// RFC requirement: RFC9234-5-5 positive -- native IPv4 NLRI with OTC from a source with no role is refused toward a Provider when the UPDATE also carries a VPNv4 MP_REACH_NLRI or MP_UNREACH_NLRI.
//
// MUTATION: in otc.go isPayloadUnicast, remove the nativeNLRI check: both UPDATEs
// are accepted.
func TestRFC9234MixedUpdateOTCNotSentToProvider(t *testing.T) {
	mixedPeers(t)
	fields := `{"peer-name":"prov","peer-address":"10.0.0.2","local-as":64512}`
	for _, mp := range [][]byte{buildMPReachAttr(1, 128), buildMPUnreachAttr(1, 128)} {
		out := mixedEgressAnswer(t, mixedUpdate(nil, joinAttrs(buildTestAttrs(65009), mp), mixedNLRI), fields)
		assert.Equal(t, sdk.FilterReject, out.Action)
	}
}

// TestMixedUpdateSourceRefusalSparesVPN proves that a refusal which comes from the
// source peer's role or from its export set removes ipv4/unicast alone when the
// UPDATE also announces VPNv4 routes, and rejects the UPDATE when it announces none.
//
// VALIDATES: the VPN routes of a mixed UPDATE are still sent.
// PREVENTS: a unicast rule that withdraws routes of a family outside its scope.
//
// MUTATION: in otc_filter.go evaluateOTCEgress, remove the refusalSparesOtherFamily
// branch: the answers with an MP_REACH_NLRI become reject.
func TestMixedUpdateSourceRefusalSparesVPN(t *testing.T) {
	t.Cleanup(rfc9234ResetFilterState)
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleProvider, resolvedExport: []string{roleCustomer}},
		"10.0.0.2": {role: roleCustomer},
		"10.0.0.3": {role: rolePeer},
	}, nil)
	reach := mixedUpdate(nil, joinAttrs(buildTestAttrs(0), buildMPReachAttr(1, 128)), mixedNLRI)
	unreach := mixedUpdate(nil, joinAttrs(buildTestAttrs(0), buildMPUnreachAttr(1, 128)), mixedNLRI)

	for name, fields := range map[string]string{
		"source role": `{"src-role":"customer","peer-address":"10.0.0.3","local-as":64512,"source-peer-address":"10.0.0.2"}`,
		"export set":  `{"src-role":"provider","peer-address":"10.0.0.9","local-as":64512,"source-peer-address":"10.0.0.1"}`,
	} {
		t.Run(name, func(t *testing.T) {
			out := mixedEgressAnswer(t, reach, fields)
			require.Equal(t, sdk.FilterModify, out.Action)
			assert.Equal(t, []string{`"ipv4/unicast"`}, familyRemovals(out))
			assert.Len(t, out.Sets, 1)

			assert.Equal(t, sdk.FilterReject, mixedEgressAnswer(t, unreach, fields).Action)
		})
	}
}

// TestOTCEgressVPNWithdrawalReachesProvider proves that a VPNv4 withdrawal learned
// from a Provider is sent to another Provider. The role pair refuses a unicast
// UPDATE, so the family check alone decides.
//
// VALIDATES: a withdrawal outside the OTC scope is not refused on egress.
// PREVENTS: a Provider left with a VPN route that was withdrawn.
//
// RFC requirement: RFC9234-5-10 positive -- an UPDATE that holds only a VPNv4 MP_UNREACH_NLRI, without OTC and learned from a Provider, is accepted by the egress filter toward another Provider, and no OTC is queued for it.
//
// MUTATION: in otc.go OTCEgressFilter, remove the isPayloadUnicast check: the
// withdrawal is refused.
func TestOTCEgressVPNWithdrawalReachesProvider(t *testing.T) {
	t.Cleanup(rfc9234ResetFilterState)
	setFilterState(map[string]*peerRoleConfig{
		"10.0.0.1": {role: roleCustomer},
		"10.0.0.5": {role: roleCustomer},
	}, nil)
	setFilterRemoteRole("10.0.0.1", "", roleProvider)
	setFilterRemoteRole("10.0.0.5", "", roleProvider)
	src := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.1")}
	dest := filterapi.PeerFilterInfo{Address: netip.MustParseAddr("10.0.0.5"), LocalAS: 65000}

	var mods filterapi.ModAccumulator
	accept := OTCEgressFilter(src, dest, buildTestPayload(buildMPUnreachAttr(1, 128), nil),
		map[string]any{"src-role": roleCustomer}, &mods)
	assert.True(t, accept)
	assert.Equal(t, 0, mods.Len())
}

// mixedViewRoute is the fast path's view of one route: the engine's policy view and
// the UPDATE body.
type mixedViewRoute struct {
	view *policyview.View
	raw  []byte
}

func (m mixedViewRoute) Fields() ([]byte, error) { return nil, nil }
func (m mixedViewRoute) Raw() []byte             { return m.raw }
func (m mixedViewRoute) Engine() any             { return m.view }

// vpnReachAttr is a complete VPNv4 MP_REACH_NLRI: next hop RD 0:0 192.0.2.1, and
// 10.9.0.0/24 with label 100 and RD 65000:1.
func vpnReachAttr() []byte {
	value := []byte{0, 1, 128, 12, 0, 0, 0, 0, 0, 0, 0, 0, 192, 0, 2, 1, 0}
	value = append(value, 112, 0x00, 0x06, 0x41, 0, 0, 0xFD, 0xE8, 0, 0, 0, 1, 10, 9, 0)
	return append([]byte{0x80, mpReachAttrCode, byte(len(value))}, value...)
}

// TestMixedUpdateSameAnswerOnBothTransports judges one mixed UPDATE from the
// engine's view, as a plugin in the daemon does, and from the fields object the
// engine encodes for the reads the filter declares, as an external plugin does.
//
// VALIDATES: both transports give the answer named in each row.
// PREVENTS: a leak that only one transport stops, and a declared read that the
// engine cannot encode for a mixed UPDATE.
//
// MUTATION: in otc_filter.go otcFilterDecls, remove the family read from either
// filter: its declaration no longer admits the family remove, and the last
// assertion fails. In viewOTCSession, drop the peer-address read: the view answers
// accept.
func TestMixedUpdateSameAnswerOnBothTransports(t *testing.T) {
	mixedPeers(t)
	ctxID, err := bgpctx.Registry.Register(bgpctx.NewEncodingContext(
		&capability.PeerIdentity{LocalASN: 64512, PeerASN: 65001},
		&capability.EncodingCaps{ASN4: true}, bgpctx.DirectionRecv))
	require.NoError(t, err)
	reads := map[string][]string{}
	for _, decl := range otcFilterDecls() {
		reads[decl.Name] = decl.Reads
	}
	peer := func(addr string, as uint32) filterapi.PeerFilterInfo {
		return filterapi.PeerFilterInfo{Address: netip.MustParseAddr(addr), PeerAS: as, LocalAS: 64512}
	}
	customer, provider, lateral := peer("10.0.0.1", 65001), peer("10.0.0.2", 65002), peer("10.0.0.3", 65003)
	marked := joinAttrs(buildTestAttrs(65009), vpnReachAttr())
	plain := joinAttrs(buildTestAttrs(0), vpnReachAttr())

	for _, tc := range []struct {
		name    string
		filter  string
		session policyview.Session
		body    []byte
		want    sdk.FilterAction
		removes bool
	}{
		{"ingress leak", otcIngressFilterName, policyview.ImportSession(customer), mixedUpdate(nil, marked, mixedNLRI), sdk.FilterModify, true},
		{"ingress leak and withdrawal", otcIngressFilterName, policyview.ImportSession(customer), mixedUpdate(mixedNLRI, marked, mixedNLRI), sdk.FilterWithdraw, false},
		{"ingress stamp", otcIngressFilterName, policyview.ImportSession(provider), mixedUpdate(nil, plain, mixedNLRI), sdk.FilterModify, false},
		{"egress OTC", otcEgressFilterName, policyview.ExportSession(provider, customer, true, filterapi.ExportKind(0)), mixedUpdate(nil, marked, mixedNLRI), sdk.FilterReject, false},
		{"egress source role", otcEgressFilterName, policyview.ExportSession(lateral, provider, true, filterapi.ExportKind(0)), mixedUpdate(nil, plain, mixedNLRI), sdk.FilterModify, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var view policyview.View
			defer view.Clear()
			view.Reset(wireu.NewWireUpdate(tc.body, ctxID), tc.session)

			header := rpc.FilterUpdateInput{Filter: tc.filter}
			fast := rpc.ViewFilterRoute(&header, mixedViewRoute{view: &view, raw: tc.body})
			inDaemon, err := evaluateRoleFilter(&fast)
			require.NoError(t, err)

			fields, err := policyview.AppendFields(nil, &view, reads[tc.filter])
			require.NoError(t, err)
			external := mixedForkedAnswer(t, tc.filter, tc.body, fields)

			assert.Equal(t, tc.want, inDaemon.Action)
			assert.Equal(t, inDaemon, external)
			if tc.removes {
				assert.Equal(t, []string{`"ipv4/unicast"`}, familyRemovals(inDaemon))
				assert.Contains(t, reads[tc.filter], "family",
					"the engine refuses a family remove from a filter that does not read family")
			} else {
				assert.Empty(t, familyRemovals(inDaemon))
			}
		})
	}
}

// mixedForkedAnswer is the answer of an external plugin to the route.
func mixedForkedAnswer(t *testing.T, filter string, body, fields []byte) *sdk.FilterUpdateOutput {
	t.Helper()
	out, err := evaluateRoleFilter(otcForkedRoute(filter, body, string(fields)))
	require.NoError(t, err)
	return out
}
