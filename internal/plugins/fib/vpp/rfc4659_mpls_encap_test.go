// Design: docs/research/vpp-deployment-reference.md -- VPP FIB IPv6 VPN MPLS encapsulation via GoVPP
// RFC: standards/rfc/short/rfc4659.md -- RFC4659-4-1 and RFC4659-4-6 VPP dataplane proof tests
// Related: backend.go -- govppBackend.addRichRoute, resolveNextHopTable, applyPathLabels
// Related: mpls.go -- uniformLabels

package fibvpp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip_types"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
)

const rfc4659VPPMainTableID uint32 = 7

func addRFC4659VPPTunneledRoute(t *testing.T) *testChannel {
	t.Helper()
	ch := &testChannel{}
	backend := newGovppBackend(ch, rfc4659VPPMainTableID, testRouteSource(ch))
	err := backend.addRichRoute(vppRichRoute{
		Prefix:         netip.MustParsePrefix("2001:db8:100::/48"),
		TableID:        testInstanceOne,
		NextHop:        netip.MustParseAddr("172.16.10.2"),
		NextHopTableID: testMainTable,
		RouteType:      sysribevents.RouteTypeUnicast,
		Labels:         []uint32{16064, 80064},
	})
	require.NoError(t, err)
	return ch
}

// VALIDATES: fib-vpp addRichRoute lowers a tunneled VRF IPv6 VPN route into an IPRouteAddDelV2 request targeting the VRF table, resolving the IPv4 next hop in the main VPP table, and imposing [transport, vpn] MPLS labels.
// PREVENTS: fib-vpp dropping cross-table MPLS labels, writing into the wrong VPP table, or failing to map NextHopTableID 254 to the configured main VPP table ID.
//
// RFC requirement: RFC4659-4-1 positive — fib-vpp addRichRoute encodes a tunneled VRF IPv6 VPN route into VRF table 1001 with FibPath.TableID mapped to mainTableID, IPv4 NextHop 172.16.10.2, and LabelStack [16064, 80064].
func TestRFC4659FIBVPPInstallsTunneledIPv6VPNRoute(t *testing.T) {
	ch := addRFC4659VPPTunneledRoute(t)
	reqs := ipRouteRequests(ch, 0)
	require.Len(t, reqs, 1)

	req := reqs[0]
	assert.True(t, req.IsAdd)
	assert.Equal(t, uint32(testInstanceOne), req.Route.TableID)
	assert.Equal(t, ip_types.ADDRESS_IP6, req.Route.Prefix.Address.Af)
	assert.Equal(t, ip_types.IP6Address(netip.MustParsePrefix("2001:db8:100::/48").Addr().As16()), req.Route.Prefix.Address.Un.GetIP6())
	assert.Equal(t, uint8(48), req.Route.Prefix.Len)

	require.Len(t, req.Route.Paths, 1)
	p := req.Route.Paths[0]
	assert.Equal(t, rfc4659VPPMainTableID, p.TableID)
	assert.Equal(t, noInterface, p.SwIfIndex)
	assert.Equal(t, fib_types.FIB_API_PATH_NH_PROTO_IP4, p.Proto)
	assert.Equal(t, ip_types.IP4Address(netip.MustParseAddr("172.16.10.2").As4()), p.Nh.Address.GetIP4())
	assert.Equal(t, uint8(2), p.NLabels)
	assert.Equal(t, uint32(16064), p.LabelStack[0].Label)
	assert.Equal(t, uint32(80064), p.LabelStack[1].Label)
}

// VALIDATES: fib-vpp encodes MPLS LSP tunneling for an IPv6 VPN route as a direct MPLS label stack on a normal FibPath with zero outer IP tunnel encapsulation.
// PREVENTS: fib-vpp wrapping MPLS-tunneled VPNv6 traffic in an extra IP encapsulation header or using non-normal path flags.
//
// RFC requirement: RFC4659-4-6 positive — fib-vpp pushes [16064, 80064] directly onto the VPP IPv6 route FibPath (Type NORMAL, Flags NONE, Proto IP4, NLabels 2) with zero outer IP tunnel encapsulation.
func TestRFC4659FIBVPPMPLSPushesLabelsDirectlyWithoutIPHeader(t *testing.T) {
	ch := addRFC4659VPPTunneledRoute(t)
	reqs := ipRouteRequests(ch, 0)
	require.Len(t, reqs, 1)
	require.Len(t, reqs[0].Route.Paths, 1)

	p := reqs[0].Route.Paths[0]
	assert.Equal(t, fib_types.FIB_API_PATH_TYPE_NORMAL, p.Type)
	assert.Equal(t, fib_types.FIB_API_PATH_FLAG_NONE, p.Flags)
	assert.Equal(t, fib_types.FIB_API_PATH_NH_PROTO_IP4, p.Proto)
	assert.Equal(t, uint8(2), p.NLabels)
	assert.Equal(t, uint32(16064), p.LabelStack[0].Label)
	assert.Equal(t, uint8(1), p.LabelStack[0].IsUniform)
	assert.Equal(t, uint32(80064), p.LabelStack[1].Label)
	assert.Equal(t, uint8(1), p.LabelStack[1].IsUniform)
}

// VALIDATES: a plain IPv6 route without MPLS labels encodes zero pushed labels and keeps IPv6 next-hop forwarding.
// PREVENTS: fib-vpp attaching a spurious MPLS label stack onto unlabeled IPv6 VRF routes.
//
// RFC requirement: RFC4659-4-6 negative — a plain IPv6 route with no MPLS labels sets NLabels == 0 and FIB_API_PATH_NH_PROTO_IP6 with an IPv6 gateway.
func TestRFC4659FIBVPPNonMPLSRoutePushesNoLabelStack(t *testing.T) {
	ch := &testChannel{}
	backend := newGovppBackend(ch, rfc4659VPPMainTableID, testRouteSource(ch))
	gw := netip.MustParseAddr("2001:db8:fe::2")
	err := backend.addRichRoute(vppRichRoute{
		Prefix:         netip.MustParsePrefix("2001:db8:200::/48"),
		TableID:        testInstanceOne,
		NextHop:        gw,
		NextHopTableID: testMainTable,
		RouteType:      sysribevents.RouteTypeUnicast,
	})
	require.NoError(t, err)

	reqs := ipRouteRequests(ch, 0)
	require.Len(t, reqs, 1)
	assert.Equal(t, uint32(testInstanceOne), reqs[0].Route.TableID)
	require.Len(t, reqs[0].Route.Paths, 1)

	p := reqs[0].Route.Paths[0]
	assert.Equal(t, rfc4659VPPMainTableID, p.TableID)
	assert.Equal(t, fib_types.FIB_API_PATH_TYPE_NORMAL, p.Type)
	assert.Equal(t, fib_types.FIB_API_PATH_FLAG_NONE, p.Flags)
	assert.Equal(t, fib_types.FIB_API_PATH_NH_PROTO_IP6, p.Proto)
	assert.Equal(t, ip_types.IP6Address(gw.As16()), p.Nh.Address.GetIP6())
	assert.Equal(t, uint8(0), p.NLabels)
}
