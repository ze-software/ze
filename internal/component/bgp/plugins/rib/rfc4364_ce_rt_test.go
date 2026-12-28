// Design: docs/architecture/plugin/rib-storage-design.md -- RFC 4364 Section 4.3.1 CE Route Target filtering and stripping
// RFC: standards/rfc/short/rfc4364.md -- RFC4364-4.3.1-1 and RFC4364-4.3.1-2 proof tests
// Related: rib_l3vpn_export.go -- exportCustomerRoute, sanitizeCEExtCommunities, originateVPNRouteTo

package rib

import (
	"bytes"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	cmdupdate "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/update"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	ceRTAllowed      = "65000:10"
	ceRTExport       = "65000:20"
	ceRTUnauthorized = "65000:99"
)

func mustCERouteTarget(t *testing.T, s string) attribute.ExtendedCommunity {
	t.Helper()
	ec, err := attribute.ParseRouteTarget(s)
	require.NoError(t, err)
	return ec
}

func mustCEExtCommunity(t *testing.T, s string) attribute.ExtendedCommunity {
	t.Helper()
	ec, err := attribute.ParseSingleExtCommunity(s)
	require.NoError(t, err)
	return ec
}

func buildCEExtCommAttr(ecs ...attribute.ExtendedCommunity) []byte {
	ecBytes := make([]byte, 0, len(ecs)*8)
	for _, ec := range ecs {
		ecBytes = append(ecBytes, ec[:]...)
	}
	attr := make([]byte, 0, 3+len(ecBytes))
	attr = append(attr, 0xc0, 0x10, byte(len(ecBytes)))
	return append(attr, ecBytes...)
}

func setupCERTTestPlugin(t *testing.T, vrfName string, tableID uint32, rd string, allowCE, exportRTs []string) (*ribPlugin, *recordingL3VPNUpdateSink) {
	t.Helper()
	return setupCERTTestVRFs(t, map[string]l3vpnTestVRFSpec{
		vrfName: {
			tableID: tableID,
			hasBGP:  true,
			rd:      rd,
			exp:     exportRTs,
			allowCE: allowCE,
		},
	}, tableID)
}

func setupCERTTestVRFs(t *testing.T, vrfs map[string]l3vpnTestVRFSpec, connectedTables ...uint32) (*ribPlugin, *recordingL3VPNUpdateSink) {
	t.Helper()
	tables := locrib.DefaultTables()
	connectedProto := redistevents.RegisterProtocol("connected")
	ceSubnet := netip.MustParsePrefix("198.51.100.0/24")
	for _, tableID := range connectedTables {
		locVRF, err := tables.Table(tableID)
		require.NoError(t, err)
		locVRF.Insert(family.IPv4Unicast, ceSubnet, locrib.Path{Source: connectedProto, Interface: "eth1"})
		tid := tableID
		t.Cleanup(func() {
			if tbl, tblErr := tables.Table(tid); tblErr == nil {
				tbl.Remove(family.IPv4Unicast, ceSubnet, connectedProto, 0)
			}
		})
	}

	sink := &recordingL3VPNUpdateSink{}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), &fakeL3VPNMPLSClient{}, sink)
	return rp, sink
}

func bringUpCERTPeer(rp *ribPlugin, vrfName string, owner uint64, ceIP netip.Addr) {
	rp.dispatchStructured(&rpc.StructuredEvent{
		NetworkInstance:    vrfName,
		EventType:          rpc.EventKindState,
		PeerOwner:          owner,
		DestinationSession: 300 + owner,
		PeerAddress:        ceIP.String(),
		State:              rpc.SessionStateUp,
	})
}

func parseOriginatedVPNAttrs(t *testing.T, cmd string) message.CommonAttrs {
	t.Helper()
	assert.Contains(t, cmd, "nhop set self nlri ipv4/mpls-vpn add ")
	tokens := strings.Fields(cmd)
	require.GreaterOrEqual(t, len(tokens), 3)
	parsed, err := cmdupdate.ParseUpdateWire(tokens[2:], plugin.WireEncodingHex)
	require.NoError(t, err)
	require.Len(t, parsed.Groups, 1)
	assert.Equal(t, bgptypes.NextHopSelf, parsed.Groups[0].NextHop.Policy)
	require.NotNil(t, parsed.Groups[0].Wire)
	return message.ExtractAttrsFromWire(parsed.Groups[0].Wire)
}

// VALIDATES: CE routes carrying an unauthorized Route Target are excluded at VRF best-path candidacy before VRF Loc-RIB installation, same-PE VRF distribution, and VPNv4 origination when allow-ce is configured, without shadowing valid competing routes.
// PREVENTS: a CE customer site injecting an unauthorized Route Target into VRF Loc-RIB, shadowing valid routes for the same prefix, leaking to same-PE VRFs, or originating into VPNv4 advertisements.
//
// RFC requirement: RFC4364-4.3.1-1 positive — CE BGP routes carrying a Route Target outside allow-ce (single unauthorized or mixed authorized+unauthorized) are filtered out of VRF Loc-RIB, same-PE VRF distribution, and default VPNv4 origination, and cannot shadow a valid route carrying only authorized Route Targets.
func TestRFC4364AllowCEFiltersUnauthorizedRouteTargets(t *testing.T) {
	const (
		vrfName     = "vrf-ce-filter"
		peerVRFName = "vrf-ce-peer"
		vrfTableID  = uint32(1021)
		peerTableID = uint32(1025)
	)
	rp, sink := setupCERTTestVRFs(t, map[string]l3vpnTestVRFSpec{
		vrfName: {
			tableID: vrfTableID,
			hasBGP:  true,
			rd:      "65000:11",
			exp:     []string{ceRTExport},
			allowCE: []string{ceRTAllowed},
		},
		peerVRFName: {
			tableID: peerTableID,
			hasBGP:  true,
			rd:      "65000:15",
			imp:     []string{ceRTExport, ceRTAllowed},
			exp:     []string{"65000:25"},
		},
	}, vrfTableID)

	tables := locrib.DefaultTables()
	locVRF, err := tables.Table(vrfTableID)
	require.NoError(t, err)
	locPeerVRF, err := tables.Table(peerTableID)
	require.NoError(t, err)

	ce1IP := netip.MustParseAddr("198.51.100.11")
	ce2IP := netip.MustParseAddr("198.51.100.21")
	bringUpCERTPeer(rp, vrfName, 101, ce1IP)
	bringUpCERTPeer(rp, vrfName, 102, ce2IP)

	authRT := mustCERouteTarget(t, ceRTAllowed)
	exportRT := mustCERouteTarget(t, ceRTExport)
	unauthRT := mustCERouteTarget(t, ceRTUnauthorized)

	unauthPfx := netip.MustParsePrefix("10.121.1.0/24")
	mixedPfx := netip.MustParsePrefix("10.121.2.0/24")
	shadowPfx := netip.MustParsePrefix("10.121.3.0/24")

	// Single unauthorized RT must be excluded from VRF Loc-RIB, same-PE VRF, and default VPNv4.
	rp.dispatchStructured(vrfLeakUpdateEvent(
		t, vrfName, 101, 1, ce1IP, ce1IP,
		unauthPfx,
		buildCEExtCommAttr(unauthRT)...,
	))
	// Mixed authorized + unauthorized RTs must also be excluded from VRF Loc-RIB, same-PE VRF, and default VPNv4.
	rp.dispatchStructured(vrfLeakUpdateEvent(
		t, vrfName, 101, 2, ce1IP, ce1IP,
		mixedPfx,
		buildCEExtCommAttr(authRT, unauthRT)...,
	))

	_, hasUnauth := locVRF.Best(family.IPv4Unicast, unauthPfx)
	assert.False(t, hasUnauth, "unauthorized RT CE route must not install into VRF Loc-RIB")
	_, hasMixed := locVRF.Best(family.IPv4Unicast, mixedPfx)
	assert.False(t, hasMixed, "mixed authorized+unauthorized RT CE route must not install into VRF Loc-RIB")
	_, peerHasUnauth := locPeerVRF.Best(family.IPv4Unicast, unauthPfx)
	assert.False(t, peerHasUnauth, "unauthorized RT CE route must not distribute to same-PE VRF")
	_, peerHasMixed := locPeerVRF.Best(family.IPv4Unicast, mixedPfx)
	assert.False(t, peerHasMixed, "mixed-RT CE route must not distribute to same-PE VRF")
	assert.Empty(t, sink.commandsIn(""), "neither unauthorized nor mixed-RT CE route may be originated into default VPNv4")

	// Competing unauthorized route from a lower-IP / lower-MED peer must not shadow a valid authorized route.
	validAttrs := []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x64} // MED 100
	validAttrs = append(validAttrs, buildCEExtCommAttr(authRT)...)
	rp.dispatchStructured(vrfLeakUpdateEvent(
		t, vrfName, 102, 1, ce2IP, ce2IP,
		shadowPfx,
		validAttrs...,
	))
	rp.dispatchStructured(vrfLeakUpdateEvent(
		t, vrfName, 101, 3, ce1IP, ce1IP,
		shadowPfx,
		buildCEExtCommAttr(unauthRT)...,
	))

	bestVRF, hasBest := locVRF.Best(family.IPv4Unicast, shadowPfx)
	require.True(t, hasBest, "valid authorized CE route must remain installed in VRF Loc-RIB")
	assert.Equal(t, ce2IP, bestVRF.NextHop, "unauthorized CE route must not shadow valid authorized route in VRF Loc-RIB")
	peerBest, hasPeerBest := locPeerVRF.Best(family.IPv4Unicast, shadowPfx)
	require.True(t, hasPeerBest, "valid authorized CE route must distribute to same-PE VRF despite unauthorized rival")
	assert.Equal(t, vrfTableID, peerBest.NextHopTableID)

	cmds := sink.commandsIn("")
	require.Len(t, cmds, 1, "unauthorized CE route must not replace or suppress valid VPNv4 origination")
	attrs := parseOriginatedVPNAttrs(t, cmds[0])
	assert.True(t, bytes.Contains(attrs.ExtCommunityBytes, authRT[:]), "authorized CE RT must remain in default VPNv4")
	assert.True(t, bytes.Contains(attrs.ExtCommunityBytes, exportRT[:]), "VRF export RT must remain in default VPNv4")
	assert.False(t, bytes.Contains(attrs.ExtCommunityBytes, unauthRT[:]), "unauthorized CE RT must not appear in default VPNv4")
}

// VALIDATES: CE routes whose Route Targets are permitted by allow-ce are admitted into VRF Loc-RIB and originated into default VPNv4 with both CE and VRF export RTs.
// PREVENTS: allow-ce filtering dropping authorized CE-attached Route Targets in VRF selection or along the full export path.
//
// RFC requirement: RFC4364-4.3.1-1 negative — CE BGP route carrying only Route Targets permitted by allow-ce is installed in VRF Loc-RIB and originated into default VPNv4 carrying both the CE Route Target and VRF export Route Targets.
func TestRFC4364AllowCEAcceptsAuthorizedRouteTargets(t *testing.T) {
	const (
		vrfName = "vrf-ce-allow"
		tableID = uint32(1022)
	)
	rp, sink := setupCERTTestPlugin(t, vrfName, tableID, "65000:12", []string{ceRTAllowed}, []string{ceRTExport})

	ceIP := netip.MustParseAddr("198.51.100.12")
	bringUpCERTPeer(rp, vrfName, 102, ceIP)

	authRT := mustCERouteTarget(t, ceRTAllowed)
	exportRT := mustCERouteTarget(t, ceRTExport)

	pfx := netip.MustParsePrefix("10.122.1.0/24")
	rp.dispatchStructured(vrfLeakUpdateEvent(
		t, vrfName, 102, 1, ceIP, ceIP,
		pfx,
		buildCEExtCommAttr(authRT)...,
	))

	locVRF, err := locrib.DefaultTables().Table(tableID)
	require.NoError(t, err)
	best, hasBest := locVRF.Best(family.IPv4Unicast, pfx)
	require.True(t, hasBest, "authorized CE route must install into VRF Loc-RIB")
	assert.Equal(t, ceIP, best.NextHop)

	cmds := sink.commandsIn("")
	require.Len(t, cmds, 1)
	attrs := parseOriginatedVPNAttrs(t, cmds[0])
	assert.True(t, bytes.Contains(attrs.ExtCommunityBytes, authRT[:]), "authorized CE RT must be carried in default VPNv4")
	assert.True(t, bytes.Contains(attrs.ExtCommunityBytes, exportRT[:]), "VRF export RT must be carried in default VPNv4")
}

// VALIDATES: CE-supplied Route Targets are stripped on the full export path when allow-ce is absent before originating into default VPNv4.
// PREVENTS: a CE without allow-ce smuggling Route Targets into the provider VPN backbone.
//
// RFC requirement: RFC4364-4.3.1-2 positive — when allow-ce is absent, exportCustomerRoute strips CE-supplied Route Targets before originating into default VPNv4 and carries VRF export Route Targets.
func TestRFC4364DefaultStripsCERouteTargets(t *testing.T) {
	const vrfName = "vrf-ce-strip"
	rp, sink := setupCERTTestPlugin(t, vrfName, 1023, "65000:13", nil, []string{ceRTExport})

	ceIP := netip.MustParseAddr("198.51.100.13")
	bringUpCERTPeer(rp, vrfName, 103, ceIP)

	ceRT := mustCERouteTarget(t, ceRTUnauthorized)
	exportRT := mustCERouteTarget(t, ceRTExport)

	rp.dispatchStructured(vrfLeakUpdateEvent(
		t, vrfName, 103, 1, ceIP, ceIP,
		netip.MustParsePrefix("10.123.1.0/24"),
		buildCEExtCommAttr(ceRT)...,
	))

	cmds := sink.commandsIn("")
	require.Len(t, cmds, 1)
	attrs := parseOriginatedVPNAttrs(t, cmds[0])
	assert.False(t, bytes.Contains(attrs.ExtCommunityBytes, ceRT[:]), "CE-supplied RT must be stripped from default VPNv4")
	assert.True(t, bytes.Contains(attrs.ExtCommunityBytes, exportRT[:]), "VRF export RT must be attached to default VPNv4")
}

// VALIDATES: non-Route-Target extended communities such as Site-of-Origin survive default CE Route Target stripping into default VPNv4.
// PREVENTS: stripping CE Route Targets from erasing Site-of-Origin or other non-RT extended communities on export.
//
// RFC requirement: RFC4364-4.3.1-2 negative — non-Route-Target extended communities on a CE route survive into the originated default VPNv4 wire update when stripping CE Route Targets.
func TestRFC4364DefaultPreservesNonRouteTargetExtCommunities(t *testing.T) {
	const vrfName = "vrf-ce-soo"
	rp, sink := setupCERTTestPlugin(t, vrfName, 1024, "65000:14", nil, []string{ceRTExport})

	ceIP := netip.MustParseAddr("198.51.100.14")
	bringUpCERTPeer(rp, vrfName, 104, ceIP)

	soo := mustCEExtCommunity(t, "origin:65000:1")
	ceRT := mustCERouteTarget(t, ceRTUnauthorized)
	exportRT := mustCERouteTarget(t, ceRTExport)

	rp.dispatchStructured(vrfLeakUpdateEvent(
		t, vrfName, 104, 1, ceIP, ceIP,
		netip.MustParsePrefix("10.124.1.0/24"),
		buildCEExtCommAttr(soo, ceRT)...,
	))

	cmds := sink.commandsIn("")
	require.Len(t, cmds, 1)
	attrs := parseOriginatedVPNAttrs(t, cmds[0])
	assert.True(t, bytes.Contains(attrs.ExtCommunityBytes, soo[:]), "Site-of-Origin must survive into default VPNv4")
	assert.True(t, bytes.Contains(attrs.ExtCommunityBytes, exportRT[:]), "VRF export RT must be attached to default VPNv4")
	assert.False(t, bytes.Contains(attrs.ExtCommunityBytes, ceRT[:]), "CE-supplied RT must be stripped from default VPNv4")
}
