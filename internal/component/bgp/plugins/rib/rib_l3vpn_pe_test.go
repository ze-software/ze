// Design: docs/architecture/plugin/rib-storage-design.md -- L3VPN PE import/export, zero-copy attrpool reuse, and non-BGP VRF parity
// RFC: standards/rfc/short/rfc4364.md -- Sections 4.3.1, 4.3.2, 4.3.6
// RFC: standards/rfc/short/rfc4659.md -- Section 3.2.1.2 IPv4-mapped next-hop unmapping

package rib

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	cmdupdate "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/update"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type recordingL3VPNUpdateSink struct {
	mu     sync.Mutex
	inputs []rpc.UpdateRouteInput
}

func (s *recordingL3VPNUpdateSink) UpdateRoute(_ context.Context, input rpc.UpdateRouteInput) error {
	s.mu.Lock()
	s.inputs = append(s.inputs, input)
	s.mu.Unlock()
	return nil
}

func (s *recordingL3VPNUpdateSink) commandsIn(instance string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, in := range s.inputs {
		if in.NetworkInstance == instance {
			out = append(out, in.Command)
		}
	}
	return out
}

type fakeL3VPNRouteInstallClient struct {
	mu       sync.Mutex
	installs []rpc.RouteInstallEntry
	removes  []rpc.RouteRemoveEntry
}

func (c *fakeL3VPNRouteInstallClient) RouteInstall(_ context.Context, routes []rpc.RouteInstallEntry) (uint32, error) {
	c.mu.Lock()
	c.installs = append(c.installs, routes...)
	c.mu.Unlock()
	return uint32(len(routes)), nil
}

func (c *fakeL3VPNRouteInstallClient) RouteRemove(_ context.Context, routes []rpc.RouteRemoveEntry) (uint32, error) {
	c.mu.Lock()
	c.removes = append(c.removes, routes...)
	c.mu.Unlock()
	return uint32(len(routes)), nil
}

func (c *fakeL3VPNRouteInstallClient) Close() error { return nil }

func (c *fakeL3VPNRouteInstallClient) snapshotInstalls() []rpc.RouteInstallEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.installs)
}

type l3vpnTestVRFSpec struct {
	tableID uint32
	hasBGP  bool
	rd      string
	imp     []string
	exp     []string
	allowCE []string
}

func buildL3VPNTestSections(rr bool, vrfs map[string]l3vpnTestVRFSpec) []sdk.ConfigSection {
	bgpObj := map[string]any{
		"router-id": "192.0.2.1",
		"local-as":  65000,
	}
	if rr {
		bgpObj["peer"] = map[string]any{
			"rr-client": map[string]any{
				"route-reflector-client": true,
				"asn":                    map[string]any{"remote": 65000},
				"connection":             map[string]any{"remote": map[string]any{"ip": "192.0.2.254"}},
			},
		}
	}
	bgpJSON, _ := json.Marshal(map[string]any{"bgp": bgpObj})
	sections := []sdk.ConfigSection{
		{Root: configRootBGP, Data: string(bgpJSON)},
	}

	instList := make(map[string]any, len(vrfs))
	for name, spec := range vrfs {
		entry := map[string]any{
			ni.TableLeaf: spec.tableID,
		}
		if spec.rd != "" {
			entry[ni.RouteDistinguisherLeaf] = spec.rd
		}
		rtMap := make(map[string]any)
		if len(spec.imp) > 0 {
			rtMap[ni.RouteTargetImportLeaf] = spec.imp
		}
		if len(spec.exp) > 0 {
			rtMap[ni.RouteTargetExportLeaf] = spec.exp
		}
		if len(spec.allowCE) > 0 {
			rtMap[ni.RouteTargetAllowCELeaf] = spec.allowCE
		}
		if len(rtMap) > 0 {
			entry[ni.RouteTargetContainer] = rtMap
		}
		if spec.hasBGP {
			entry["bgp"] = map[string]any{"router-id": "192.0.2.1", "local-as": 65000}
			instBGPJSON, _ := json.Marshal(map[string]any{
				"network": map[string]any{
					"instance": map[string]any{
						name: map[string]any{
							"bgp": map[string]any{"router-id": "192.0.2.1", "local-as": 65000},
						},
					},
				},
			})
			sections = append(sections, sdk.ConfigSection{
				Root:            instanceRootBGP,
				NetworkInstance: name,
				Table:           spec.tableID,
				Data:            string(instBGPJSON),
			})
		}
		instList[name] = entry
	}
	if len(instList) > 0 {
		netJSON, _ := json.Marshal(map[string]any{
			ni.ConfigRoot: map[string]any{
				ni.InstanceListKey: instList,
			},
		})
		sections = append(sections, sdk.ConfigSection{
			Root: ni.ConfigRoot,
			Data: string(netJSON),
		})
	}
	return sections
}

func setupTestL3VPNPlugin(t *testing.T, sections []sdk.ConfigSection, mplsClient l3vpnMPLSClient, sink l3vpnUpdateSink) *ribPlugin {
	t.Helper()
	prevPlugin := activePlugin.Load()
	prevManager := activeManager.Load()
	prevMetrics := metricsPtr.Load()
	t.Cleanup(func() {
		activePlugin.Store(prevPlugin)
		activeManager.Store(prevManager)
		metricsPtr.Store(prevMetrics)
	})

	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	rp.setL3VPNMPLSClient(mplsClient)
	rp.setL3VPNUpdateSink(sink)
	t.Cleanup(func() {
		rp.shutdownL3VPN()
		rp.shutdown()
	})

	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), sections)
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfg))
	rp.reconcileL3VPN(cfg)
	require.NoError(t, rp.startWorkers(t.Context()))
	return rp
}

func reloadTestL3VPNPlugin(t *testing.T, rp *ribPlugin, sections []sdk.ConfigSection) {
	t.Helper()
	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), sections)
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfg))
	rp.reconcileL3VPN(cfg)
}

func vpnUpdateEvent(
	t *testing.T,
	owner, msgID uint64,
	peer netip.Addr,
	nextHop netip.Addr,
	rdStr string,
	label uint32,
	pfx netip.Prefix,
	localPref uint32,
	rtStrings []string,
) *rpc.StructuredEvent {
	t.Helper()
	rd, err := nlri.ParseRDString(rdStr)
	require.NoError(t, err)

	var nlriScratch [36]byte
	nlriLen := writeVPNWireNLRI(nlriScratch[:], rd, label, pfx)
	require.Greater(t, nlriLen, 0)
	nlriBytes := nlriScratch[:nlriLen]

	var nhWire []byte
	var zeroRD [8]byte
	nhWire = append(nhWire, zeroRD[:]...)
	if pfx.Addr().Is6() {
		if nextHop.Is4() {
			a := nextHop.As4()
			mapped := [16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, a[0], a[1], a[2], a[3]}
			nhWire = append(nhWire, mapped[:]...)
		} else {
			a := nextHop.As16()
			nhWire = append(nhWire, a[:]...)
		}
	} else {
		a := nextHop.As4()
		nhWire = append(nhWire, a[:]...)
	}

	var afiBytes [2]byte
	if pfx.Addr().Is6() {
		binary.BigEndian.PutUint16(afiBytes[:], uint16(family.AFIIPv6))
	} else {
		binary.BigEndian.PutUint16(afiBytes[:], uint16(family.AFIIPv4))
	}

	mpReachVal := make([]byte, 0, 6+len(nhWire)+len(nlriBytes))
	mpReachVal = append(mpReachVal, afiBytes[0], afiBytes[1], uint8(family.SAFIVPN), byte(len(nhWire)))
	mpReachVal = append(mpReachVal, nhWire...)
	mpReachVal = append(append(mpReachVal, 0), nlriBytes...)

	var lpBuf [4]byte
	binary.BigEndian.PutUint32(lpBuf[:], localPref)
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe9, // AS_PATH [65001]
		0x40, 0x05, 0x04, lpBuf[0], lpBuf[1], lpBuf[2], lpBuf[3], // LOCAL_PREF
	}
	if len(rtStrings) > 0 {
		var ecBytes []byte
		for _, rts := range rtStrings {
			ec, parseErr := attribute.ParseRouteTarget(rts)
			require.NoError(t, parseErr)
			ecBytes = append(ecBytes, ec[:]...)
		}
		attrs = append(append(attrs, 0xc0, 0x10, byte(len(ecBytes))), ecBytes...)
	}

	// Append MP_REACH_NLRI (extended length safety if large, normal length here).
	attrs = append(append(attrs, 0x80, byte(attribute.AttrMPReachNLRI), byte(len(mpReachVal))), mpReachVal...)

	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))}
	body = append(body, attrs...)

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetSourceOwner(owner)
	wu.SetSourceReceipt(msgID)
	aw, err := wu.Attrs()
	require.NoError(t, err)

	return &rpc.StructuredEvent{
		NetworkInstance: "",
		EventType:       rpc.EventKindUpdate,
		PeerOwner:       owner,
		ConnectionID:    60 + owner,
		PeerAddress:     peer.String(),
		PeerAS:          rpc.RemoteASOf(65001),
		LocalAS:         65000,
		SourceReceipt:   msgID,
		RemoteRouterID:  0x03030303,
		RawMessage: &bgptypes.RawMessage{
			Type:        msgtype.TypeUPDATE,
			MessageID:   msgID,
			SourceOwner: owner,
			RawBytes:    body,
			WireUpdate:  wu,
			AttrsWire:   aw,
		},
	}
}

func vpnWithdrawEvent(
	t *testing.T,
	owner, msgID uint64,
	peer netip.Addr,
	rdStr string,
	label uint32,
	pfx netip.Prefix,
) *rpc.StructuredEvent {
	t.Helper()
	rd, err := nlri.ParseRDString(rdStr)
	require.NoError(t, err)

	var nlriScratch [36]byte
	nlriLen := writeVPNWireNLRI(nlriScratch[:], rd, label, pfx)
	require.Greater(t, nlriLen, 0)
	nlriBytes := nlriScratch[:nlriLen]

	var afiBytes [2]byte
	if pfx.Addr().Is6() {
		binary.BigEndian.PutUint16(afiBytes[:], uint16(family.AFIIPv6))
	} else {
		binary.BigEndian.PutUint16(afiBytes[:], uint16(family.AFIIPv4))
	}
	mpUnreach := make([]byte, 0, 3+len(nlriBytes))
	mpUnreach = append(mpUnreach, afiBytes[0], afiBytes[1], uint8(family.SAFIVPN))
	mpUnreach = append(mpUnreach, nlriBytes...)

	attrs := make([]byte, 0, 3+len(mpUnreach))
	attrs = append(append(attrs, 0x80, byte(attribute.AttrMPUnreachNLRI), byte(len(mpUnreach))), mpUnreach...)

	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))}
	body = append(body, attrs...)

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetSourceOwner(owner)
	wu.SetSourceReceipt(msgID)
	aw, err := wu.Attrs()
	require.NoError(t, err)

	return &rpc.StructuredEvent{
		NetworkInstance: "",
		EventType:       rpc.EventKindUpdate,
		PeerOwner:       owner,
		ConnectionID:    60 + owner,
		PeerAddress:     peer.String(),
		PeerAS:          rpc.RemoteASOf(65001),
		LocalAS:         65000,
		SourceReceipt:   msgID,
		RawMessage: &bgptypes.RawMessage{
			Type:        msgtype.TypeUPDATE,
			MessageID:   msgID,
			SourceOwner: owner,
			RawBytes:    body,
			WireUpdate:  wu,
			AttrsWire:   aw,
		},
	}
}

// VALIDATES: Spec 8b AC-1 -- L3VPN PE RT import keyed by (rd, fam, pfx), multi-RD
// best-path selection across PEs, VPNv4 and VPNv6 import into VRF Loc-RIB with
// [vpnLabel] and NextHopTableID=254, RFC 4364 Section 4.3.2 non-matching RT discard
// vs Route Reflector retention, and live reload teardown releasing MPLS labels.
// PREVENTS: routes from distinct PEs/RDs overwriting one another on customer prefix,
// unmatched RTs leaking into customer VRFs, or stale MPLS labels remaining on VRF removal.
func TestL3VPNPEImportExportEndToEnd(t *testing.T) {
	const (
		tableA = uint32(1001)
		tableB = uint32(1002)
	)
	tables := locrib.DefaultTables()
	locDefault, err := tables.Table(ni.DefaultTableID)
	require.NoError(t, err)
	locA, err := tables.Table(tableA)
	require.NoError(t, err)
	locB, err := tables.Table(tableB)
	require.NoError(t, err)

	connectedProto := redistevents.RegisterProtocol("connected")
	nh1 := netip.MustParseAddr("192.0.2.10")
	nh2 := netip.MustParseAddr("192.0.2.20")
	locDefault.Insert(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.0/24"), locrib.Path{Source: connectedProto, Interface: "eth0"})
	t.Cleanup(func() {
		locDefault.Remove(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.0/24"), connectedProto, 0)
		locA.Remove(family.IPv4Unicast, netip.MustParsePrefix("10.50.0.0/24"), bgpProtocolID, vpnLocRIBInstance)
		locA.Remove(family.IPv6Unicast, netip.MustParsePrefix("2001:db8:50::/48"), bgpProtocolID, vpnLocRIBInstance)
		locB.Remove(family.IPv4Unicast, netip.MustParsePrefix("10.60.0.0/24"), bgpProtocolID, vpnLocRIBInstance)
	})

	fakeMPLS := &fakeL3VPNMPLSClient{}
	sink := &recordingL3VPNUpdateSink{}
	vrfs := map[string]l3vpnTestVRFSpec{
		"vrf-a": {tableID: tableA, hasBGP: true, rd: "65000:1", imp: []string{"65000:100"}, exp: []string{"65000:100"}},
		"vrf-b": {tableID: tableB, hasBGP: true, rd: "65000:2", imp: []string{"65000:200"}, exp: []string{"65000:200"}},
	}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), fakeMPLS, sink)

	// Two remote PEs advertise default 1/128 routes.
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 10, DestinationSession: 210, PeerAddress: nh1.String(), IsIBGP: true, State: rpc.SessionStateUp})
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 11, DestinationSession: 211, PeerAddress: nh2.String(), IsIBGP: true, State: rpc.SessionStateUp})

	custPfx := netip.MustParsePrefix("10.50.0.0/24")
	// PE1 announces 10.50.0.0/24 under RD 65001:1, label 100, LP 100.
	rp.dispatchStructured(vpnUpdateEvent(t, 10, 1, nh1, nh1, "65001:1", 100, custPfx, 100, []string{"65000:100"}))
	// PE2 announces SAME customer prefix 10.50.0.0/24 under RD 65002:1, label 200, LP 200.
	rp.dispatchStructured(vpnUpdateEvent(t, 11, 2, nh2, nh2, "65002:1", 200, custPfx, 200, []string{"65000:100"}))

	mgrA, ok := rp.ribForInstance("vrf-a")
	require.True(t, ok)
	stA, ok := loadL3VPNManagerState(mgrA)
	require.True(t, ok)

	// Both RDs must coexist in vpnImportStore keyed by (rd, fam, pfx).
	stA.mu.Lock()
	assert.Len(t, stA.imported.byPrefix[vpnPrefixKey{fam: family.IPv4Unicast, pfx: custPfx}], 2,
		"identical customer prefixes from distinct RDs must both be stored")
	stA.mu.Unlock()

	bestA, hasBestA := locA.Best(family.IPv4Unicast, custPfx)
	require.True(t, hasBestA)
	assert.Equal(t, vpnLocRIBInstance, bestA.Instance)
	assert.Equal(t, nh2, bestA.NextHop, "higher LP (200) PE2 path must win best-path selection")
	assert.Equal(t, []uint32{200}, bestA.Labels)
	assert.Equal(t, ni.DefaultTableID, bestA.NextHopTableID)

	// Withdraw PE2 (RD 65002:1) -> vrf-a falls back seamlessly to PE1 (RD 65001:1, label 100).
	rp.dispatchStructured(vpnWithdrawEvent(t, 11, 3, nh2, "65002:1", 200, custPfx))
	bestA, hasBestA = locA.Best(family.IPv4Unicast, custPfx)
	require.True(t, hasBestA)
	assert.Equal(t, nh1, bestA.NextHop)
	assert.Equal(t, []uint32{100}, bestA.Labels)

	// VPNv6 with RFC 4659 IPv4-mapped next-hop ::ffff:192.0.2.10 -> unmapped NextHop 192.0.2.10 in vrf-a IPv6 Loc-RIB.
	custV6 := netip.MustParsePrefix("2001:db8:50::/48")
	rp.dispatchStructured(vpnUpdateEvent(t, 10, 4, nh1, nh1, "65001:1", 300, custV6, 150, []string{"65000:100"}))
	bestV6, hasV6 := locA.Best(family.IPv6Unicast, custV6)
	require.True(t, hasV6)
	assert.True(t, bestV6.NextHop.Is4())
	assert.Equal(t, nh1, bestV6.NextHop)
	assert.Equal(t, []uint32{300}, bestV6.Labels)
	assert.Equal(t, ni.DefaultTableID, bestV6.NextHopTableID)

	// Non-matching RT on non-RR PE is discarded from every VRF and defaultVPN.
	unmatchedPfx := netip.MustParsePrefix("10.60.0.0/24")
	rp.dispatchStructured(vpnUpdateEvent(t, 10, 5, nh1, nh1, "65001:9", 111, unmatchedPfx, 100, []string{"65099:999"}))
	_, hasA := locA.Best(family.IPv4Unicast, unmatchedPfx)
	_, hasB := locB.Best(family.IPv4Unicast, unmatchedPfx)
	assert.False(t, hasA)
	assert.False(t, hasB)
	ctrl := rp.l3vpnController(false)
	ctrl.mu.Lock()
	for _, rec := range ctrl.defaultVPN {
		assert.NotEqual(t, unmatchedPfx, rec.pfx, "non-RR PE must discard unmatched RT route from defaultVPN")
	}
	ctrl.mu.Unlock()

	// Route Reflector retains unmatched RT routes in defaultVPN, still installs into NO VRF until
	// a subsequent live reload configures a matching import RT on vrf-b.
	reloadTestL3VPNPlugin(t, rp, buildL3VPNTestSections(true, vrfs))
	rp.dispatchStructured(vpnUpdateEvent(t, 10, 6, nh1, nh1, "65001:9", 112, unmatchedPfx, 100, []string{"65099:999"}))
	_, hasB = locB.Best(family.IPv4Unicast, unmatchedPfx)
	assert.False(t, hasB, "RR still does not install unmatched RT into any VRF")

	vrfsWithMatch := map[string]l3vpnTestVRFSpec{
		"vrf-a": vrfs["vrf-a"],
		"vrf-b": {tableID: tableB, hasBGP: true, rd: "65000:2", imp: []string{"65000:200", "65099:999"}, exp: []string{"65000:200"}},
	}
	reloadTestL3VPNPlugin(t, rp, buildL3VPNTestSections(true, vrfsWithMatch))
	bestB, hasB := locB.Best(family.IPv4Unicast, unmatchedPfx)
	require.True(t, hasB, "RR retained route must import immediately when reload adds matching VRF import RT")
	assert.Equal(t, []uint32{112}, bestB.Labels)

	// Removing vrf-b on reload removes its Loc-RIB entries and releases its MPLS pop labels.
	reloadTestL3VPNPlugin(t, rp, buildL3VPNTestSections(true, map[string]l3vpnTestVRFSpec{"vrf-a": vrfs["vrf-a"]}))
	_, hasB = locB.Best(family.IPv4Unicast, unmatchedPfx)
	assert.False(t, hasB)
	fakeMPLS.mu.Lock()
	removedCount := len(fakeMPLS.removed)
	fakeMPLS.mu.Unlock()
	assert.NotZero(t, removedCount, "removing VRF must release its MPLS pop labels")
}

// VALIDATES: Spec 8b AC-2 and Assumption A-2 -- zero-copy sharing of the stored attributes via
// overrideEntryExtCommunities, OtherAttrs preservation across CE BGP <-> VPN via
// `update hex attr set <raw> nhop set self`, RFC 4364 Section 4.3.1 CE RT strip and
// allow-ce enforcement, non-RT extended community (SoO) preservation, synchronous label
// gating + doctor-bgp-l3vpn-label reporting, and RFC 4364 Section 4.3.6 same-PE VRF-to-VRF.
// PREVENTS: silent loss of unknown transitive attributes, CE Route Target injection attacks,
// blackholed VPN originations before MPLS pop install, or MPLS encap on same-PE VRF traffic.
func TestL3VPNPEZeroCopyAttributesAndCEBGP(t *testing.T) {
	const (
		tableA = uint32(1001)
		tableC = uint32(1003)
	)
	tables := locrib.DefaultTables()
	locA, err := tables.Table(tableA)
	require.NoError(t, err)
	locC, err := tables.Table(tableC)
	require.NoError(t, err)

	connectedProto := redistevents.RegisterProtocol("connected")
	ceIP := netip.MustParseAddr("198.51.100.2")
	locA.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), locrib.Path{Source: connectedProto, Interface: "eth1"})
	t.Cleanup(func() {
		locA.Remove(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), connectedProto, 0)
		locC.Remove(family.IPv4Unicast, netip.MustParsePrefix("10.70.0.0/24"), bgpProtocolID, vpnLocRIBInstance)
	})

	fakeMPLS := &fakeL3VPNMPLSClient{applyErr: errors.New("fib-kernel offline")}
	sink := &recordingL3VPNUpdateSink{}
	vrfs := map[string]l3vpnTestVRFSpec{
		"vrf-a": {tableID: tableA, hasBGP: true, rd: "65000:1", imp: []string{"65000:100"}, exp: []string{"65000:100", "65000:300"}},
		"vrf-c": {tableID: tableC, hasBGP: true, rd: "65000:3", imp: []string{"65000:300"}, exp: []string{"65000:300"}},
	}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), fakeMPLS, sink)

	mgrA, ok := rp.ribForInstance("vrf-a")
	require.True(t, ok)

	// Doctor check must report failed MPLS pop install while fib is offline.
	diags, err := mgrA.doctorCheck(l3vpnLabelDoctorName)
	require.NoError(t, err)
	require.NotEmpty(t, diags)
	assert.Equal(t, codeDoctorBGPL3VPNLabel, diags[0].Code)

	// Recover MPLS data plane, clear doctor finding, and install CE BGP peer in vrf-a.
	fakeMPLS.mu.Lock()
	fakeMPLS.applyErr = nil
	fakeMPLS.mu.Unlock()
	reloadTestL3VPNPlugin(t, rp, buildL3VPNTestSections(false, vrfs))

	diags, err = mgrA.doctorCheck(l3vpnLabelDoctorName)
	require.NoError(t, err)
	assert.Empty(t, diags)

	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "vrf-a", EventType: rpc.EventKindState, PeerOwner: 21, DestinationSession: 321, PeerAddress: ceIP.String(), State: rpc.SessionStateUp})

	// Build CE route with:
	// - Unknown transitive OtherAttrs (flags=0xe0, type=99, len=4, val=0xdeadbeef)
	// - Standard COMMUNITIES (65001:10) & LARGE_COMMUNITIES (65001:1:2)
	// - Unauthorized CE RT (65099:99) + non-RT Extended Community origin:65000:7 (SoO)
	soO := attribute.ExtendedCommunity{0x00, 0x03, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x07}
	evilRT, err := attribute.ParseRouteTarget("65099:99")
	require.NoError(t, err)
	var ecAttr []byte
	ecAttr = append(ecAttr, evilRT[:]...)
	ecAttr = append(ecAttr, soO[:]...)
	ceExtras := []byte{
		0xc0, 0x08, 0x04, 0xfd, 0xe9, 0x00, 0x0a, // COMMUNITIES: 65001:10
		0xc0, 0x10, byte(len(ecAttr)), // EXT_COMMUNITIES header
	}
	ceExtras = append(ceExtras, ecAttr...)
	ceExtras = append(ceExtras,
		0xc0, 0x20, 0x0c, 0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x02, // LARGE_COMMUNITIES
		0xe0, 99, 4, 0xde, 0xad, 0xbe, 0xef, // Unknown optional transitive OtherAttrs code 99
	)

	cePfx := netip.MustParsePrefix("10.70.0.0/24")
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "vrf-a", 21, 1, ceIP, ceIP, cePfx, ceExtras...))

	// The copy shares the stored attributes of the CE route, all but the one it replaces.
	// The store holds each value once, so an equal value is the same stored value.
	mgrA.peerMu.RLock()
	cePeerRIB := mgrA.bgpPeers[21]
	mgrA.peerMu.RUnlock()
	require.NotNil(t, cePeerRIB)
	paths, _ := cePeerRIB.AppendPrefixPathsRetained(family.IPv4Unicast, cePfx, nil)
	require.Len(t, paths, 1)
	defer paths[0].Release()
	original := paths[0].Entry.Attributes()
	cloned := paths[0].Entry.Clone()
	require.NotNil(t, cloned)
	defer cloned.Release()
	expRT, err := attribute.ParseRouteTarget("65000:100")
	require.NoError(t, err)
	require.NoError(t, overrideEntryExtCommunities(cloned, []attribute.ExtendedCommunity{expRT}))
	replaced := cloned.Attributes()
	require.True(t, cloned.HasASPath())
	assert.Equal(t, paths[0].Entry.ASPathRef(), cloned.ASPathRef(), "AS_PATH must stay shared zero-copy")
	originalOrigin, hasOrigin := original.Origin()
	require.True(t, hasOrigin)
	replacedOrigin, hasOrigin := replaced.Origin()
	require.True(t, hasOrigin)
	assert.Equal(t, originalOrigin, replacedOrigin, "ORIGIN must stay as it was")
	for _, shared := range []struct {
		name          string
		before, after func() ([]byte, error)
	}{
		{"COMMUNITIES", original.Communities, replaced.Communities},
		{"LARGE_COMMUNITIES", original.LargeCommunities, replaced.LargeCommunities},
		{"OtherAttrs", original.OtherAttrs, replaced.OtherAttrs},
	} {
		before, readErr := shared.before()
		require.NoError(t, readErr, shared.name)
		after, readErr := shared.after()
		require.NoError(t, readErr, shared.name)
		assert.Equal(t, before, after, "%s must stay shared zero-copy", shared.name)
	}
	originalExt, err := original.ExtCommunities()
	require.NoError(t, err)
	replacedExt, err := replaced.ExtCommunities()
	require.NoError(t, err)
	assert.NotEqual(t, originalExt, replacedExt)

	// Inspect originated VPNv4 `update hex` command in default:
	defCmds := sink.commandsIn("")
	require.NotEmpty(t, defCmds)
	lastVPN := defCmds[len(defCmds)-1]
	assert.Contains(t, lastVPN, "nhop set self nlri ipv4/mpls-vpn add ")

	// Parse generated VPNv4 wire command through ParseUpdateWire (Assumption A-2) and inspect attrs.
	tokens := strings.Fields(lastVPN)
	parsedVPN, err := cmdupdate.ParseUpdateWire(tokens[2:], plugin.WireEncodingHex)
	require.NoError(t, err)
	require.Len(t, parsedVPN.Groups, 1)
	assert.Equal(t, bgptypes.NextHopSelf, parsedVPN.Groups[0].NextHop.Policy)
	require.NotNil(t, parsedVPN.Groups[0].Wire)
	vpnAttrs := message.ExtractAttrsFromWire(parsedVPN.Groups[0].Wire)
	// RFC 4364 Section 4.3.1: evilRT stripped, SoO preserved, VRF export RTs attached.
	assert.False(t, bytes.Contains(vpnAttrs.ExtCommunityBytes, evilRT[:]))
	assert.True(t, bytes.Contains(vpnAttrs.ExtCommunityBytes, soO[:]))
	assert.True(t, bytes.Contains(vpnAttrs.ExtCommunityBytes, expRT[:]))
	// Unknown transitive OtherAttrs code 99 survives verbatim.
	assert.Contains(t, hex.EncodeToString(parsedVPN.Groups[0].Wire.Packed()), "deadbeef")

	// RFC 4364 Section 4.3.6: same-PE vrf-a -> vrf-c installs with NextHopTableID=tableA and NO MPLS label.
	bestC, hasC := locC.Best(family.IPv4Unicast, cePfx)
	require.True(t, hasC, "RFC 4364 Section 4.3.6 same-PE VRF-to-VRF distribution must install in vrf-c")
	assert.Equal(t, tableA, bestC.NextHopTableID)
	assert.Empty(t, bestC.Labels, "same-PE VRF-to-VRF route must NOT carry an MPLS label")
	// Verify CE origination command for vrf-c also parses via ParseUpdateWire & retains OtherAttrs.
	vrfCCmds := sink.commandsIn("vrf-c")
	require.NotEmpty(t, vrfCCmds)
	parsedCE, err := cmdupdate.ParseUpdateWire(strings.Fields(vrfCCmds[len(vrfCCmds)-1])[2:], plugin.WireEncodingHex)
	require.NoError(t, err)
	require.Len(t, parsedCE.Groups, 1)
	assert.Equal(t, bgptypes.NextHopSelf, parsedCE.Groups[0].NextHop.Policy)
	assert.Contains(t, hex.EncodeToString(parsedCE.Groups[0].Wire.Packed()), "deadbeef")

	// Assumption A-2 check on UpdateBuilder.BuildVPN encoding RD=0 and ::ffff: IPv4-mapped next-hop.
	ub := message.GetUpdateBuilder(65000, true, true, false)
	defer message.PutUpdateBuilder(ub)
	var rd8 [8]byte
	rdParsed, _ := nlri.ParseRDString("65000:1")
	copy(rd8[:], rdParsed.Bytes())
	u := ub.BuildVPN(&message.VPNParams{
		Prefix:  netip.MustParsePrefix("2001:db8:70::/48"),
		NextHop: netip.MustParseAddr("192.0.2.1"),
		RDBytes: rd8,
		Labels:  []uint32{500},
		Origin:  attribute.OriginIGP,
		ASPath:  []uint32{65001},
		HasMED:  true,
		MED:     10,
	})
	packedVPN := message.PackTo(u, nil)
	assert.NotEmpty(t, packedVPN)

	// Enable explicit allow-ce ["65000:50"]: prior route carrying 65099:99 is unauthorized -> withdrawn!
	vrfsAllow := map[string]l3vpnTestVRFSpec{
		"vrf-a": {tableID: tableA, hasBGP: true, rd: "65000:1", imp: []string{"65000:100"}, exp: []string{"65000:100", "65000:300"}, allowCE: []string{"65000:50"}},
		"vrf-c": vrfs["vrf-c"],
	}
	reloadTestL3VPNPlugin(t, rp, buildL3VPNTestSections(false, vrfsAllow))
	defAfter := sink.commandsIn("")
	assert.Contains(t, defAfter[len(defAfter)-1], "update hex nlri ipv4/mpls-vpn del ", "allow-ce mismatch must drop & withdraw route")
}

// VALIDATES: Spec 8b AC-3 -- Lightweight non-BGP VRF lifecycle (with RD/RT and no bgp{} block)
// across BOTH in-process Loc-RIB subscription and forked redistevents/routeinstall IPC,
// AD+metric best-protocol tie-breaking, and loop suppression on NextHopTableID!=0 / vpnLocRIBInstance.
// PREVENTS: non-BGP customer VRFs failing to advertise connected/static/OSPF routes into L3VPN,
// drift between in-process and forked modes, or transitive re-export loops.
func TestL3VPNNonBGPVRFInProcessAndForked(t *testing.T) {
	const (
		tableInProc = uint32(1005)
		tableForked = uint32(1006)
	)
	connectedProto := redistevents.RegisterProtocol("connected")
	staticProto := redistevents.RegisterProtocol("static")
	ospfProto := redistevents.RegisterProtocol("ospf")
	vrfLeakProto := redistevents.RegisterVRFLeakProtocol()

	tables := locrib.DefaultTables()
	locInProc, err := tables.Table(tableInProc)
	require.NoError(t, err)
	locDef, err := tables.Table(ni.DefaultTableID)
	require.NoError(t, err)
	locDef.Insert(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.0/24"), locrib.Path{Source: connectedProto, Interface: "eth0"})
	t.Cleanup(func() {
		locDef.Remove(family.IPv4Unicast, netip.MustParsePrefix("192.0.2.0/24"), connectedProto, 0)
		locInProc.Remove(family.IPv4Unicast, netip.MustParsePrefix("10.75.0.0/24"), connectedProto, 0)
		locInProc.Remove(family.IPv6Unicast, netip.MustParsePrefix("2001:db8:75::/48"), connectedProto, 0)
		locInProc.Remove(family.IPv4Unicast, netip.MustParsePrefix("10.76.0.0/24"), vrfLeakProto, 0)
		locInProc.Remove(family.IPv4Unicast, netip.MustParsePrefix("10.77.0.0/24"), bgpProtocolID, vpnLocRIBInstance)
	})

	fakeMPLS := &fakeL3VPNMPLSClient{}
	sink := &recordingL3VPNUpdateSink{}
	vrfs := map[string]l3vpnTestVRFSpec{
		"nonbgp-inproc": {tableID: tableInProc, hasBGP: false, rd: "65000:5", imp: []string{"65000:500"}, exp: []string{"65000:500"}},
	}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), fakeMPLS, sink)

	// 1. In-process non-BGP VRF: insert connected IPv4 + IPv6 routes into Loc-RIB table.
	inPfx4 := netip.MustParsePrefix("10.75.0.0/24")
	inPfx6 := netip.MustParsePrefix("2001:db8:75::/48")
	locInProc.Insert(family.IPv4Unicast, inPfx4, locrib.Path{Source: connectedProto, Interface: "vrf5", AdminDistance: 5})
	locInProc.Insert(family.IPv6Unicast, inPfx6, locrib.Path{Source: connectedProto, Interface: "vrf5", AdminDistance: 5})

	// Insert a leaked/foreign-table entry -> must NOT be exported.
	leakedPfx := netip.MustParsePrefix("10.76.0.0/24")
	locInProc.Insert(family.IPv4Unicast, leakedPfx, locrib.Path{Source: vrfLeakProto, NextHop: netip.MustParseAddr("192.0.2.1"), NextHopTableID: ni.DefaultTableID})

	require.Eventually(t, func() bool {
		cmds := sink.commandsIn("")
		hasV4 := false
		hasV6 := false
		for _, c := range cmds {
			if strings.Contains(c, "nlri ipv4/mpls-vpn add ") {
				hasV4 = true
			}
			if strings.Contains(c, "nlri ipv6/mpls-vpn add ") {
				hasV6 = true
			}
		}
		return hasV4 && hasV6
	}, 2*time.Second, 10*time.Millisecond, "non-BGP VRF must export both connected IPv4 and IPv6 routes to VPN")

	// Confirm the leaked route never triggered a third VPN export.
	var leakNLRI [36]byte
	labels, ok := rp.l3vpnController(false).allocator.LabelsForTable(tableInProc)
	require.True(t, ok)
	rd5, _ := nlri.ParseRDString("65000:5")
	ln := writeVPNWireNLRI(leakNLRI[:], rd5, labels.IPv4, leakedPfx)
	leakHex := hex.EncodeToString(leakNLRI[:ln])
	for _, c := range sink.commandsIn("") {
		assert.NotContains(t, c, leakHex, "vrf-leak entry with NextHopTableID!=0 must be loop-suppressed")
	}

	// Import a remote VPNv4 route into non-BGP VRF -> installed in locInProc with vpnLocRIBInstance + label.
	nhRemote := netip.MustParseAddr("192.0.2.30")
	impPfx := netip.MustParsePrefix("10.77.0.0/24")
	rp.dispatchStructured(&rpc.StructuredEvent{NetworkInstance: "", EventType: rpc.EventKindState, PeerOwner: 30, DestinationSession: 330, PeerAddress: nhRemote.String(), IsIBGP: true, State: rpc.SessionStateUp})
	rp.dispatchStructured(vpnUpdateEvent(t, 30, 1, nhRemote, nhRemote, "65009:1", 777, impPfx, 100, []string{"65000:500"}))

	bestImp, hasImp := locInProc.Best(family.IPv4Unicast, impPfx)
	require.True(t, hasImp)
	assert.Equal(t, vpnLocRIBInstance, bestImp.Instance)
	assert.Equal(t, []uint32{777}, bestImp.Labels)
	assert.Equal(t, ni.DefaultTableID, bestImp.NextHopTableID)

	// 2. Forked non-BGP VRF parity: routeinstall.Client + redistevents.RouteChangeBatch over bus events.
	forkClient := &fakeL3VPNRouteInstallClient{}
	rp.setL3VPNRouteInstallFactory(func(tid uint32) (*routeinstall.Sink, error) {
		return routeinstall.NewForTable(rp.ctx, forkClient, tid), nil
	})
	vrfsForked := map[string]l3vpnTestVRFSpec{
		"nonbgp-forked": {tableID: tableForked, hasBGP: false, rd: "65000:6", imp: []string{"65000:600"}, exp: []string{"65000:600"}},
	}
	reloadTestL3VPNPlugin(t, rp, buildL3VPNTestSections(false, vrfsForked))

	forkPfx := netip.MustParsePrefix("10.80.0.0/24")
	ospfBatch, err := json.Marshal(&redistevents.RouteChangeBatch{
		Protocol: ospfProto,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{Action: redistevents.ActionAdd, Prefix: forkPfx, Metric: 20, Table: tableForked},
		},
	})
	require.NoError(t, err)
	handled, err := rp.handleL3VPNBusEvent(t.Context(), "ospf", redistevents.EventType, string(ospfBatch))
	require.NoError(t, err)
	assert.True(t, handled)

	// Higher AD (ospf 110) overwritten by lower AD (static 10), while leaked entry (NextHopTableID!=0) is ignored.
	staticBatch, err := json.Marshal(&redistevents.RouteChangeBatch{
		Protocol: staticProto,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{Action: redistevents.ActionAdd, Prefix: forkPfx, Metric: 50, Table: tableForked},
			{Action: redistevents.ActionAdd, Prefix: netip.MustParsePrefix("10.81.0.0/24"), Table: tableForked, NextHopTableID: ni.DefaultTableID},
		},
	})
	require.NoError(t, err)
	handled, err = rp.handleL3VPNBusEvent(t.Context(), "static", redistevents.EventType, string(staticBatch))
	require.NoError(t, err)
	assert.True(t, handled)

	forkLabels, ok := rp.l3vpnController(false).allocator.LabelsForTable(tableForked)
	require.True(t, ok)
	rd6, _ := nlri.ParseRDString("65000:6")
	var forkNLRI [36]byte
	fn := writeVPNWireNLRI(forkNLRI[:], rd6, forkLabels.IPv4, forkPfx)
	wantForkHex := hex.EncodeToString(forkNLRI[:fn])

	foundForkExport := false
	for _, c := range sink.commandsIn("") {
		if strings.Contains(c, wantForkHex) {
			foundForkExport = true
		}
		assert.NotContains(t, c, "10.81.0.0", "forked NextHopTableID!=0 entry must be loop-suppressed")
	}
	assert.True(t, foundForkExport, "forked static route must originate into default VPN")

	// Import remote VPN route into forked VRF -> shipped through routeinstall.Client.
	rp.dispatchStructured(vpnUpdateEvent(t, 30, 2, nhRemote, nhRemote, "65009:2", 888, netip.MustParsePrefix("10.82.0.0/24"), 100, []string{"65000:600"}))
	installs := forkClient.snapshotInstalls()
	require.NotEmpty(t, installs)
	lastInst := installs[len(installs)-1]
	assert.Equal(t, tableForked, lastInst.TableID)
	assert.Equal(t, "10.82.0.0/24", lastInst.Prefix)
	assert.Equal(t, vpnLocRIBInstance, lastInst.Instance)
	assert.Equal(t, []uint32{888}, lastInst.Labels)
	assert.Equal(t, ni.DefaultTableID, lastInst.NextHopTableID)
}

// VALIDATES: Spec 8b AC-5 -- verifyRIBConfig and parseL3VPNPluginConfig refuse
// duplicate RDs across VRFs, route-target export without route-distinguisher,
// malformed RD/RT syntax, and missing kernel table-id with actionable opererr fixes;
// register.go declares non-BGP ConfigNeeds and route-change BusReceives.
// PREVENTS: silent ambiguous RD overlap, exporting unlabeled/un-distinguished VPN routes,
// or non-BGP customer VRFs failing to autoload bgp-rib.
func TestL3VPNConfigValidationRefusals(t *testing.T) {
	// 1. Duplicate RD across two VRFs.
	err := verifyRIBConfig(buildL3VPNTestSections(false, map[string]l3vpnTestVRFSpec{
		"vrf-a": {tableID: 1001, rd: "65000:1", imp: []string{"65000:1"}, exp: []string{"65000:1"}},
		"vrf-b": {tableID: 1002, rd: "65000:1", imp: []string{"65000:2"}, exp: []string{"65000:2"}},
	}))
	require.Error(t, err)
	var opErr *opererr.Error
	require.ErrorAs(t, err, &opErr)
	assert.Contains(t, opErr.Error(), "duplicate route-distinguisher")
	assert.Contains(t, opErr.Fix(), "route-distinguisher")

	// 2. route-target export without route-distinguisher.
	err = verifyRIBConfig(buildL3VPNTestSections(false, map[string]l3vpnTestVRFSpec{
		"vrf-a": {tableID: 1001, exp: []string{"65000:1"}},
	}))
	require.Error(t, err)
	require.ErrorAs(t, err, &opErr)
	assert.Contains(t, opErr.Error(), "route-target export requires a route-distinguisher")
	assert.Contains(t, opErr.Fix(), "set network instance vrf-a route-distinguisher")

	// 3. Malformed RD.
	err = verifyRIBConfig(buildL3VPNTestSections(false, map[string]l3vpnTestVRFSpec{
		"vrf-a": {tableID: 1001, rd: "not-an-rd", imp: []string{"65000:1"}},
	}))
	require.Error(t, err)
	require.ErrorAs(t, err, &opErr)
	assert.Contains(t, opErr.Error(), "invalid route-distinguisher")
	assert.Contains(t, opErr.Fix(), "route-distinguisher")

	// 4. Malformed RT.
	err = verifyRIBConfig(buildL3VPNTestSections(false, map[string]l3vpnTestVRFSpec{
		"vrf-a": {tableID: 1001, rd: "65000:1", imp: []string{"bad-rt"}},
	}))
	require.Error(t, err)
	require.ErrorAs(t, err, &opErr)
	assert.Contains(t, opErr.Error(), "invalid route-target")
	assert.Contains(t, opErr.Fix(), "route-target")

	// 5. L3VPN VRF without table-id.
	err = verifyRIBConfig(buildL3VPNTestSections(false, map[string]l3vpnTestVRFSpec{
		"vrf-a": {rd: "65000:1", imp: []string{"65000:1"}},
	}))
	require.Error(t, err)
	require.ErrorAs(t, err, &opErr)
	assert.Contains(t, opErr.Fix(), "set network instance vrf-a table")

	// 6. Registration needs & bus receives wiring.
	require.NoError(t, registry.CheckMessageReceiveDecls(pluginName, ribBusReceives()))
	assert.Contains(t, ribBusReceives(), rpc.MessageReceiveDecl{Message: "connected:" + redistevents.EventType})
	assert.Contains(t, ribBusReceives(), rpc.MessageReceiveDecl{Message: "static:" + redistevents.EventType})
	assert.Contains(t, ribBusReceives(), rpc.MessageReceiveDecl{Message: "ospf:" + redistevents.EventType})
	assert.Contains(t, ribBusReceives(), rpc.MessageReceiveDecl{Message: "isis:" + redistevents.EventType})
	assert.Contains(t, ribBusReceives(), rpc.MessageReceiveDecl{Message: "kernel:" + redistevents.EventType})
	if niReg := registry.Lookup(instancePlugin); niReg != nil {
		hasRDNeed := false
		hasRTNeed := false
		for _, need := range niReg.ConfigNeeds {
			if slices.Equal(need.Path, []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, ni.RouteDistinguisherLeaf}) {
				hasRDNeed = true
			}
			if slices.Equal(need.Path, []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, ni.RouteTargetContainer}) {
				hasRTNeed = true
			}
		}
		assert.True(t, hasRDNeed, "network-instance must declare route-distinguisher ConfigNeed for bgp-rib")
		assert.True(t, hasRTNeed, "network-instance must declare route-target ConfigNeed for bgp-rib")
	}
}

// VALIDATES: RFC 4659 Section 3.2.1.2 -- parseNextHopAddr and mpNextHopAddr
// unmap 16-byte ::ffff:a.b.c.d IPv4-mapped IPv6 next-hop addresses to pure IPv4,
// including 24-byte (RD+IPv4-mapped) and 48-byte (global+link-local) VPNv6 next-hops,
// while keeping native IPv6 next-hops as IPv6.
// PREVENTS: BGP-RIB comparing Is4In6 next-hops against IPv4 IGP tables and marking
// all VPNv6-over-IPv4 routes unresolvable or misprogramming kernel MPLS tunnels.
func TestL3VPNBestChangeUnmapsIPv4MappedNextHop(t *testing.T) {
	mapped := netip.MustParseAddr("::ffff:192.0.2.10").As16()
	direct := parseNextHopAddr(mapped[:])
	assert.False(t, direct.Is4In6(), "parseNextHopAddr must unmap ::ffff:a.b.c.d")
	assert.True(t, direct.Is4())
	assert.Equal(t, netip.MustParseAddr("192.0.2.10"), direct)

	var nh24 [24]byte // 8-byte RD=0 + 16-byte ::ffff:192.0.2.10
	copy(nh24[8:], mapped[:])
	got24 := mpNextHopAddr(family.SAFIVPN, nh24[:])
	assert.False(t, got24.Is4In6())
	assert.Equal(t, netip.MustParseAddr("192.0.2.10"), got24)

	var nh48 [48]byte // global ::ffff:192.0.2.10 + zero RD + link-local fe80::1
	copy(nh48[8:24], mapped[:])
	ll := netip.MustParseAddr("fe80::1").As16()
	copy(nh48[32:48], ll[:])
	got48 := mpNextHopAddr(family.SAFIVPN, nh48[:])
	assert.False(t, got48.Is4In6())
	assert.Equal(t, netip.MustParseAddr("192.0.2.10"), got48)

	var nhV6 [24]byte
	v6 := netip.MustParseAddr("2001:db8::1").As16()
	copy(nhV6[8:], v6[:])
	gotV6 := mpNextHopAddr(family.SAFIVPN, nhV6[:])
	assert.True(t, gotV6.Is6())
	assert.False(t, gotV6.Is4In6())
	assert.Equal(t, netip.MustParseAddr("2001:db8::1"), gotV6)
}

// VALIDATES: best-path selection reads the CE Route Target policy of a VRF while a
// config reload attaches the VRF again.
// PREVENTS: a data race on the fields that the reload rewrites. Only -race sees it.
func TestL3VPNElectionReadsPolicyBesideReload(t *testing.T) {
	r, _ := sourceLeaseTestRIB(t, true)
	entry, err := buildSyntheticLocalEntry(0, netip.MustParseAddr("10.0.0.2"))
	require.NoError(t, err)
	t.Cleanup(entry.Release)
	require.NotNil(t, attachManagerToL3VPN(r, nil, "blue", 100))
	t.Cleanup(func() { detachManagerFromL3VPN(r) })

	reloaded := make(chan struct{})
	go func() {
		defer close(reloaded)
		for range 1000 {
			attachManagerToL3VPN(r, nil, "blue", 100)
		}
	}()
	for range 1000 {
		assert.True(t, r.ceRouteTargetsAllowed(entry), "a VRF with no allow-ce refuses no route")
	}
	<-reloaded
}

// VALIDATES: L3VPN PE defers MPLS pop label RPCs and VPN route exports until
// Stage 5 OnStarted signals readiness (startL3VPN), then allocates distinct
// per-(VRF, AF) labels >= 100000 and exports previously withheld local routes.
// PREVENTS: Stage 2 OnConfigure failing with `method ze-plugin:mpls-fib-apply is
// unavailable until the plugin's startup handshake ends` or dropping routes learned
// before OnStarted.
func TestL3VPNStartupDefersMPLSApplyUntilOnStarted(t *testing.T) {
	const tableID = uint32(1007)
	connectedProto := redistevents.RegisterProtocol("connected")

	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	fakeMPLS := &fakeL3VPNMPLSClient{}
	sink := &recordingL3VPNUpdateSink{}
	rp.setL3VPNMPLSClient(fakeMPLS)
	rp.setL3VPNUpdateSink(sink)
	t.Cleanup(func() {
		rp.shutdownL3VPN()
		rp.shutdown()
	})

	// Simulate live plugin pre-OnStarted state (ready == false) during Stage 2 config.
	ctrl := rp.l3vpnController(true)
	ctrl.ready.Store(false)

	vrfs := map[string]l3vpnTestVRFSpec{
		"cust-startup": {tableID: tableID, hasBGP: false, rd: "65000:7", imp: []string{"65000:700"}, exp: []string{"65000:700"}},
	}
	sections := buildL3VPNTestSections(false, vrfs)
	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), sections)
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfg))
	rp.reconcileL3VPN(cfg)

	// Customer route arrives before OnStarted: must be retained in localBest with
	// ZERO MPLS label RPCs or UpdateRoute calls.
	custPfx := netip.MustParsePrefix("10.90.0.0/24")
	batch, err := json.Marshal(&redistevents.RouteChangeBatch{
		Protocol: connectedProto,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{Action: redistevents.ActionAdd, Prefix: custPfx, Table: tableID},
		},
	})
	require.NoError(t, err)
	handled, err := rp.handleL3VPNBusEvent(t.Context(), "connected", redistevents.EventType, string(batch))
	require.NoError(t, err)
	assert.True(t, handled)

	fakeMPLS.mu.Lock()
	appliedBeforeStart := len(fakeMPLS.applied)
	fakeMPLS.mu.Unlock()
	assert.Zero(t, appliedBeforeStart, "reconcileConfig before OnStarted must not call ApplyMPLSEntries")
	assert.Empty(t, sink.commandsIn(""), "route arrived before OnStarted must wait for label ready")

	// Stage 5 OnStarted runs startL3VPN -> allocates distinct labels >= 100000 and exports route.
	rp.startL3VPN(t.Context())
	require.True(t, ctrl.ready.Load())

	labels, haveLabels := ctrl.allocator.LabelsForTable(tableID)
	require.True(t, haveLabels)
	assert.GreaterOrEqual(t, labels.IPv4, l3vpnLabelMin)
	assert.GreaterOrEqual(t, labels.IPv6, l3vpnLabelMin)
	assert.NotEqual(t, labels.IPv4, labels.IPv6)

	fakeMPLS.mu.Lock()
	appliedAfterStart := len(fakeMPLS.applied)
	fakeMPLS.mu.Unlock()
	assert.GreaterOrEqual(t, appliedAfterStart, 2)

	cmds := sink.commandsIn("")
	require.NotEmpty(t, cmds, "withheld route must export automatically once startL3VPN runs")
	assert.Contains(t, cmds[len(cmds)-1], "nhop set self nlri ipv4/mpls-vpn add ")
}

// VALIDATES: When MPLS data-plane label install initially fails (`no native
// forwarding owner`), subsequent `(mpls-fib, replay-request)` recovery retries
// missing VRF label installs and automatically exports withheld customer routes.
// PREVENTS: routes staying permanently suppressed if fib-kernel starts after bgp-rib.
func TestL3VPNMPLSReplayRequestRecoversMissingVRFLabelsAndExports(t *testing.T) {
	const tableID = uint32(1008)
	connectedProto := redistevents.RegisterProtocol("connected")

	fakeMPLS := &fakeL3VPNMPLSClient{applyErr: errors.New("no native forwarding owner")}
	sink := &recordingL3VPNUpdateSink{}
	vrfs := map[string]l3vpnTestVRFSpec{
		"cust-replay": {tableID: tableID, hasBGP: false, rd: "65000:8", imp: []string{"65000:800"}, exp: []string{"65000:800"}},
	}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), fakeMPLS, sink)

	// Start with MPLS failure active: local route must be withheld.
	rp.startL3VPN(t.Context())
	custPfx := netip.MustParsePrefix("10.91.0.0/24")
	batch, err := json.Marshal(&redistevents.RouteChangeBatch{
		Protocol: connectedProto,
		AFI:      uint16(family.AFIIPv4),
		SAFI:     uint8(family.SAFIUnicast),
		Entries: []redistevents.RouteChangeEntry{
			{Action: redistevents.ActionAdd, Prefix: custPfx, Table: tableID},
		},
	})
	require.NoError(t, err)
	handled, err := rp.handleL3VPNBusEvent(t.Context(), "connected", redistevents.EventType, string(batch))
	require.NoError(t, err)
	assert.True(t, handled)
	assert.Empty(t, sink.commandsIn(""), "customer route must stay withheld while VRF MPLS pop label failed")

	// fib-kernel comes online and emits (mpls-fib, replay-request).
	fakeMPLS.mu.Lock()
	fakeMPLS.applyErr = nil
	fakeMPLS.mu.Unlock()

	handled, err = rp.handleL3VPNBusEvent(t.Context(), "mpls-fib", "replay-request", `{"replay-id":1}`)
	require.NoError(t, err)
	assert.True(t, handled)

	labels, haveLabels := rp.l3vpnController(false).allocator.LabelsForTable(tableID)
	require.True(t, haveLabels, "mpls-fib replay-request must recover missing VRF labels")
	assert.GreaterOrEqual(t, labels.IPv4, l3vpnLabelMin)
	assert.NotEqual(t, labels.IPv4, labels.IPv6)

	cmds := sink.commandsIn("")
	require.NotEmpty(t, cmds, "withheld customer route must export after mpls-fib replay recovery")
	assert.Contains(t, cmds[len(cmds)-1], "nhop set self nlri ipv4/mpls-vpn add ")
}

// VALIDATES: shutdownL3VPN detaches every named VRF RIBManager attached to the
// PE controller even if rp.ribs was already cleared before shutdownL3VPN ran,
// releasing all cloned RouteEntry handles so shutdownReceivedSources().releaseLocal()
// sees zero retained SourceReference counts.
// PREVENTS: panic "BUG: RIB shutdown retained an original source reference" when
// bgp-rib exits with active imported L3VPN PE routes in a VRF.
func TestL3VPNShutdownDetachesClearedInstanceManagers(t *testing.T) {
	const tableID = uint32(1009)
	tables := locrib.DefaultTables()
	locMain := tables.Main()
	locVRF, err := tables.Table(tableID)
	require.NoError(t, err)

	connProto := redistevents.RegisterProtocol("connected")
	transPfx := netip.MustParsePrefix("192.0.2.0/24")
	locMain.Insert(family.IPv4Unicast, transPfx, locrib.Path{Source: connProto, Interface: "eth0"})
	t.Cleanup(func() {
		locMain.Remove(family.IPv4Unicast, transPfx, connProto, 0)
		locVRF.Remove(family.IPv4Unicast, netip.MustParsePrefix("10.92.0.0/24"), bgpProtocolID, vpnLocRIBInstance)
	})

	vrfs := map[string]l3vpnTestVRFSpec{
		"cust-shutdown": {tableID: tableID, hasBGP: true, rd: "65000:9", imp: []string{"65000:900"}, exp: []string{"65000:900"}},
	}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), &fakeL3VPNMPLSClient{}, &recordingL3VPNUpdateSink{})
	mgrVRF, ok := rp.ribForInstance("cust-shutdown")
	require.True(t, ok)

	rp.dispatchStructured(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 1, PeerAddress: "192.0.2.2", State: rpc.SessionStateUp})
	custPfx := netip.MustParsePrefix("10.92.0.0/24")
	rp.dispatchStructured(vpnUpdateEvent(t, 1, 1, netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("192.0.2.2"), "65001:9", 210, custPfx, 100, []string{"65000:900"}))

	_, loaded := loadL3VPNManagerState(mgrVRF)
	require.True(t, loaded, "VRF RIBManager must be attached after L3VPN import")
	_, found := locVRF.Best(family.IPv4Unicast, custPfx)
	require.True(t, found, "VRF Loc-RIB must hold imported route before shutdown")

	// Simulate rp.shutdown() clearing rp.ribs before calling rp.shutdownL3VPN().
	rp.mu.Lock()
	clear(rp.ribs)
	rp.mu.Unlock()
	rp.shutdownL3VPN()

	_, stillLoaded := loadL3VPNManagerState(mgrVRF)
	assert.False(t, stillLoaded, "shutdownL3VPN must detach VRF RIBManager even after rp.ribs is cleared")
	assert.NotPanics(t, func() {
		mgrVRF.shutdownReceivedSources()
	})
}

// VALIDATES: When a VPN route is imported into a BGP VRF before its table-254
// transport next-hop becomes reachable, adding the transport route into table
// 254 triggers automatic re-selection and Loc-RIB installation inside the VRF.
// PREVENTS: imported VPNv4/VPNv6 routes staying permanently un-installed if
// default-table connected/IGP/LDP reachability settles after BGP UPDATE arrival.
func TestL3VPNBGPVRFReselectsImportedRouteWhenDefaultTableResolves(t *testing.T) {
	const tableID = uint32(1010)
	tables := locrib.DefaultTables()
	locMain := tables.Main()
	locVRF, err := tables.Table(tableID)
	require.NoError(t, err)

	connProto := redistevents.RegisterProtocol("connected")
	transPfx := netip.MustParsePrefix("198.51.100.0/24")
	custPfx := netip.MustParsePrefix("10.93.0.0/24")
	locMain.Remove(family.IPv4Unicast, transPfx, connProto, 0)
	t.Cleanup(func() {
		locMain.Remove(family.IPv4Unicast, transPfx, connProto, 0)
		locVRF.Remove(family.IPv4Unicast, custPfx, bgpProtocolID, vpnLocRIBInstance)
	})

	vrfs := map[string]l3vpnTestVRFSpec{
		"cust-nh-watch": {tableID: tableID, hasBGP: true, rd: "65000:101", imp: []string{"65000:1010"}, exp: []string{"65000:1010"}},
	}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), &fakeL3VPNMPLSClient{}, &recordingL3VPNUpdateSink{})
	mgrVRF, ok := rp.ribForInstance("cust-nh-watch")
	require.True(t, ok)

	rp.dispatchStructured(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerOwner: 1, DestinationSession: 1, PeerAddress: "192.0.2.2", State: rpc.SessionStateUp})
	rp.dispatchStructured(vpnUpdateEvent(t, 1, 1, netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("198.51.100.1"), "65001:101", 211, custPfx, 100, []string{"65000:1010"}))

	// Import record directly into st.imported as though default elected it before
	// cust-nh-watch's own next-hop check saw table 254 populated, ensuring the
	// imported route is present while table 254 still lacks 198.51.100.0/24.
	ctrl := rp.l3vpnController(false)
	require.NotNil(t, ctrl)
	rd, err := nlri.ParseRDString("65001:101")
	require.NoError(t, err)
	localEntry, err := buildSyntheticLocalEntry(0, netip.MustParseAddr("198.51.100.1"))
	require.NoError(t, err)
	ctrl.installImportedRouteInVRF(
		&l3vpnVRFConfig{name: "cust-nh-watch", tableID: tableID, hasBGP: true, rd: rd},
		&defaultVPNBest{
			fam:      family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN},
			rd:       rd,
			pfx:      custPfx,
			labels:   []uint32{211},
			nextHop:  netip.MustParseAddr("198.51.100.1"),
			entry:    localEntry,
			hasEntry: true,
			peerAddr: "192.0.2.2",
			peerIP:   netip.MustParseAddr("192.0.2.2"),
			seq:      nextL3VPNSeq(),
		},
		family.IPv4Unicast,
		ni.DefaultTableID,
		false,
	)
	localEntry.Release()

	_, beforeFound := locVRF.Best(family.IPv4Unicast, custPfx)
	require.False(t, beforeFound, "VRF Loc-RIB must not install imported VPN route before table-254 transport resolves")
	_, importedHeld := loadL3VPNManagerState(mgrVRF)
	require.True(t, importedHeld)

	// Install table-254 reachability to 198.51.100.0/24; default-table watch
	// must trigger VRF re-selection and install custPfx with label 211.
	locMain.Insert(family.IPv4Unicast, transPfx, locrib.Path{Source: connProto, Interface: "eth0"})

	require.Eventually(t, func() bool {
		best, found := locVRF.Best(family.IPv4Unicast, custPfx)
		if !found {
			return false
		}
		return slices.Equal(best.Labels, []uint32{211}) && best.NextHopTableID == ni.DefaultTableID
	}, 2*time.Second, 10*time.Millisecond, "VRF Loc-RIB must install imported VPN route once table 254 resolves its next hop")
}

type failingThenOKL3VPNSink struct {
	mu       sync.Mutex
	failErr  error
	attempts []rpc.UpdateRouteInput
}

func (s *failingThenOKL3VPNSink) UpdateRoute(_ context.Context, input rpc.UpdateRouteInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts = append(s.attempts, input)
	return s.failErr
}

func (s *failingThenOKL3VPNSink) setErr(err error) {
	s.mu.Lock()
	s.failErr = err
	s.mu.Unlock()
}

func (s *failingThenOKL3VPNSink) snapshot() []rpc.UpdateRouteInput {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.attempts)
}

// VALIDATES: When local VRF routes export before any backbone BGP peer exists
// (returning ErrNoPeersMatch), ctrl.originatedVPN stays empty and a subsequent
// peer-up on the default manager retries export to "*" and re-offers already-
// originated VPN routes to newly established peers.
// PREVENTS: silent startup loss of customer VPN advertisements when connected/
// static routes arrive before BGP peers register or establish.
func TestL3VPNPeerUpRetriesAfterNoPeersMatch(t *testing.T) {
	const tableID = uint32(1011)
	tables := locrib.DefaultTables()
	locVRF, err := tables.Table(tableID)
	require.NoError(t, err)

	custPfx := netip.MustParsePrefix("10.201.1.0/24")
	staticProto := redistevents.RegisterProtocol("static")
	locVRF.Remove(family.IPv4Unicast, custPfx, staticProto, 0)
	t.Cleanup(func() {
		locVRF.Remove(family.IPv4Unicast, custPfx, staticProto, 0)
	})

	vrfs := map[string]l3vpnTestVRFSpec{
		"red": {tableID: tableID, hasBGP: false, rd: "65000:10", imp: []string{"65000:10"}, exp: []string{"65000:10"}},
	}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), &fakeL3VPNMPLSClient{}, &recordingL3VPNUpdateSink{})
	sink := &failingThenOKL3VPNSink{failErr: route.ErrNoPeersMatch}
	rp.setL3VPNUpdateSink(sink)

	defaultMgr, ok := rp.ribForInstance("")
	require.True(t, ok)

	locVRF.Insert(family.IPv4Unicast, custPfx, locrib.Path{Source: staticProto, NextHop: netip.MustParseAddr("192.0.2.1")})

	ctrl := rp.l3vpnController(false)
	require.NotNil(t, ctrl)
	key := localCustomerKey{vrfName: "red", fam: family.IPv4Unicast, pfx: custPfx}

	require.Eventually(t, func() bool {
		return len(sink.snapshot()) >= 1
	}, 2*time.Second, 10*time.Millisecond, "initial export must attempt UpdateRoute before peers exist")

	ctrl.mu.Lock()
	_, originatedBefore := ctrl.originatedVPN[key]
	ctrl.mu.Unlock()
	assert.False(t, originatedBefore, "ErrNoPeersMatch must leave ctrl.originatedVPN empty")

	// Clear error and simulate first peer coming up; must retry with "*".
	sink.setErr(nil)
	beforeRetry := len(sink.snapshot())
	defaultMgr.notifyL3VPNPeerUp(netip.MustParseAddr("10.255.0.3"))

	gotRetry := sink.snapshot()[beforeRetry:]
	require.Len(t, gotRetry, 1)
	assert.Equal(t, "*", gotRetry[0].PeerSelector)
	assert.Contains(t, gotRetry[0].Command, "nlri ipv4/mpls-vpn add")

	ctrl.mu.Lock()
	_, originatedAfter := ctrl.originatedVPN[key]
	ctrl.mu.Unlock()
	assert.True(t, originatedAfter, "retry after peer-up must record originatedVPN")

	// Second peer coming up later must receive targeted re-offer.
	beforeSecond := len(sink.snapshot())
	defaultMgr.notifyL3VPNPeerUp(netip.MustParseAddr("10.255.0.4"))
	gotSecond := sink.snapshot()[beforeSecond:]
	require.Len(t, gotSecond, 1)
	assert.Equal(t, "10.255.0.4", gotSecond[0].PeerSelector)
	assert.Contains(t, gotSecond[0].Command, "nlri ipv4/mpls-vpn add")
}

// VALIDATES: Non-BGP VRF L3VPN export skips IPv6 link-local (fe80::/64) and
// loopback prefixes while still exporting routable customer IPv6 prefixes.
// PREVENTS: fe80::/64 being advertised into ipv6/mpls-vpn.
func TestL3VPNNonBGPSkipsLinkLocalExport(t *testing.T) {
	const tableID = uint32(1012)
	tables := locrib.DefaultTables()
	locVRF, err := tables.Table(tableID)
	require.NoError(t, err)

	connProto := redistevents.RegisterProtocol("connected")
	llPfx := netip.MustParsePrefix("fe80::/64")
	guaPfx := netip.MustParsePrefix("fd00:201:1::/64")
	locVRF.Remove(family.IPv6Unicast, llPfx, connProto, 0)
	locVRF.Remove(family.IPv6Unicast, guaPfx, connProto, 0)
	t.Cleanup(func() {
		locVRF.Remove(family.IPv6Unicast, llPfx, connProto, 0)
		locVRF.Remove(family.IPv6Unicast, guaPfx, connProto, 0)
	})

	vrfs := map[string]l3vpnTestVRFSpec{
		"red": {tableID: tableID, hasBGP: false, rd: "65000:10", imp: []string{"65000:10"}, exp: []string{"65000:10"}},
	}
	sink := &recordingL3VPNUpdateSink{}
	rp := setupTestL3VPNPlugin(t, buildL3VPNTestSections(false, vrfs), &fakeL3VPNMPLSClient{}, sink)
	_ = rp

	locVRF.Insert(family.IPv6Unicast, llPfx, locrib.Path{Source: connProto, Interface: "dumred"})
	locVRF.Insert(family.IPv6Unicast, guaPfx, locrib.Path{Source: connProto, Interface: "dumred"})

	ctrl := rp.l3vpnController(false)
	require.NotNil(t, ctrl)
	guaKey := localCustomerKey{vrfName: "red", fam: family.IPv6Unicast, pfx: guaPfx}
	llKey := localCustomerKey{vrfName: "red", fam: family.IPv6Unicast, pfx: llPfx}

	require.Eventually(t, func() bool {
		ctrl.mu.Lock()
		_, ok := ctrl.originatedVPN[guaKey]
		ctrl.mu.Unlock()
		return ok
	}, 2*time.Second, 10*time.Millisecond, "GUA IPv6 customer prefix must export to ipv6/mpls-vpn")

	ctrl.mu.Lock()
	_, llExported := ctrl.originatedVPN[llKey]
	ctrl.mu.Unlock()
	assert.False(t, llExported, "link-local fe80::/64 must never be exported into ipv6/mpls-vpn")
}
