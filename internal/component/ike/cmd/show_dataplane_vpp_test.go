// VALIDATES: VPP dataplane readback consumers in the IPsec CLI handlers
// (`show vpn ipsec dataplane sa`, `show vpn ipsec dataplane policy`,
// `show vpn ipsec dataplane drift`, and `show vpn ipsec` child counters).
// PREVENTS: fabricated zero limits or counters on VPP SAs, widened or lost
// foreign VPP SPD ranges or RESOLVE actions, raw key leakage in JSON output,
// bare-SPI cross-peer misattribution, or Linux XFRM netlink error messages on
// VPP read failures.
//
// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- VPP dataplane read surface
// Related: show_dataplane.go -- dataplane SA, policy, and drift handlers
// Related: show_ipsec.go -- engine-belief show handler and SAD counter joins

package cmd

import (
	"encoding/json"
	"fmt"
	"net"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/engine"
	"github.com/ze-software/ze/internal/component/plugin"
)

const (
	vppTestKeyBytes        = "bytes"
	vppTestKeyPackets      = "packets"
	vppTestKeyBytesHard    = "bytes-hard"
	vppTestKeyPacketsHard  = "packets-hard"
	vppTestKeyBytesIn      = "bytes-in"
	vppTestKeyPacketsIn    = "packets-in"
	vppTestKeyBytesOut     = "bytes-out"
	vppTestKeyPacketsOut   = "packets-out"
	vppTestKeyCountersKnow = "counters-known"
	vppTestKeyChildSA      = "child-sa"
	vppTestKeySrcPort      = "src-port"
	vppTestKeyDstPort      = "dst-port"
	vppTestKeyAction       = "action"
	vppTestKeySPD          = "spd"
	vppTestKeyRole         = "role"
	vppTestKeyOwner        = "owner"
	vppTestKeyOwnerKnown   = "owner-known"
	vppTestPeerAlpha       = "peer-alpha"
	vppTestPeerBeta        = "peer-beta"
	vppTestWANLabel        = "wan0"
	vppTestForeignSPD      = "vpp-spd-9"
	vppTestAddrLocal       = "192.0.2.1"
	vppTestAddrPeerA       = "192.0.2.2"
	vppTestAddrPeerB       = "192.0.2.3"
	vppTestErrCapNetAdmin  = "CAP_NET_ADMIN"
	vppTestErrXFRMUser     = "CONFIG_XFRM_USER"
	vppTestErrNetlink      = "netlink"
)

func renderJSONRows(t *testing.T, cmdLine string, data any) ([]map[string]any, string) {
	t.Helper()
	payload, err := json.Marshal(data)
	require.NoError(t, err)
	_, renderJSON, errMsg := command.ProcessPipesDefaultFormatChecked(cmdLine, "")
	require.Empty(t, errMsg)
	rendered := renderJSON(string(payload))
	var rows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(rendered), &rows))
	return rows, rendered
}

func requireVPPReadError(t *testing.T, resp *plugin.Response, wantWhat, wantDetail string) {
	t.Helper()
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Nil(t, resp.Data)
	require.Contains(t, resp.Error, "cannot read the VPP "+wantWhat)
	require.Contains(t, resp.Error, wantDetail)
	require.Contains(t, resp.Error, "check VPP daemon status")
	require.NotContains(t, resp.Error, vppTestErrCapNetAdmin)
	require.NotContains(t, resp.Error, vppTestErrXFRMUser)
	require.NotContains(t, resp.Error, vppTestErrNetlink)
}

// TestShowDataplaneVPPReadbackSA validates AC-4, AC-5, and AC-6 for
// `show vpn ipsec dataplane sa` (full dump sorted by SPI and `| limit spi`) on
// VPP-shaped SAInfo records, nullable hard limits and unknown counters,
// tunnel vs transport options, absence of raw key material in JSON, and VPP
// read failure formatting without Linux netlink causes.
func TestShowDataplaneVPPReadbackSA(t *testing.T) {
	fixedEF, err := dataplane.FixedOuterDSCP(46)
	require.NoError(t, err)

	// Unsorted SPI order verifies that the handler sorts SA records by numeric SPI.
	useDataplane(t, &fakeDataplane{sas: []dataplane.SAInfo{
		{
			SPI:               300,
			Src:               net.ParseIP(vppTestAddrLocal),
			Dst:               net.ParseIP(vppTestAddrPeerA),
			IfID:              0,
			Proto:             dataplane.ProtoESP,
			Mode:              dataplane.ModeTunnel,
			Dir:               dataplane.SADirOut,
			Encryption:        "aes-gcm-256",
			EncryptionKeyBits: 256,
			BytesCurrent:      4096,
			PacketsCurrent:    12,
			LimitsUnknown:     true,
			OptionsRead:       true,
			Options: dataplane.SAOptions{
				DF:             dataplane.DFClear,
				OuterDSCP:      fixedEF,
				ICMPErrorCheck: false,
			},
		},
		{
			SPI:               100,
			Src:               net.ParseIP(vppTestAddrPeerA),
			Dst:               net.ParseIP(vppTestAddrLocal),
			IfID:              0,
			Proto:             dataplane.ProtoESP,
			Mode:              dataplane.ModeTunnel,
			Dir:               dataplane.SADirIn,
			Encryption:        "aes-cbc-128",
			EncryptionKeyBits: 128,
			Integrity:         "hmac-sha256-128",
			IntegrityKeyBits:  256,
			ReplayWindow:      64,
			BytesCurrent:      0,
			PacketsCurrent:    0,
			LimitsUnknown:     true,
			OptionsRead:       true,
			Options: dataplane.SAOptions{
				DF:             dataplane.DFCopy,
				OuterDSCP:      dataplane.OuterDSCPCopy,
				ICMPErrorCheck: false,
			},
		},
		{
			SPI:               200,
			IfID:              0,
			Proto:             dataplane.ProtoESP,
			Mode:              dataplane.ModeTransport,
			Dir:               dataplane.SADirOut,
			Encryption:        "chacha20-poly1305",
			EncryptionKeyBits: 256,
			// Non-zero values must be suppressed to null when CountersUnknown is true.
			BytesCurrent:    999,
			PacketsCurrent:  9,
			CountersUnknown: true,
			LimitsUnknown:   true,
			OptionsRead:     false,
		},
	}})

	resp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	jsonRows, rendered := renderJSONRows(t, "show vpn ipsec dataplane sa | json", resp.Data)
	require.Len(t, jsonRows, 3)

	// Row 0: SPI 100 (inbound tunnel, measured zero counters, null hard limits).
	require.Equal(t, float64(100), jsonRows[0][fieldSPI])
	require.Equal(t, float64(0), jsonRows[0][jsonKeyIfID])
	require.Equal(t, "in", jsonRows[0][fieldDirection])
	require.Equal(t, float64(64), jsonRows[0]["replay-window"])
	require.Equal(t, float64(0), jsonRows[0][vppTestKeyBytes], "measured zero must stay numeric 0")
	require.Equal(t, float64(0), jsonRows[0][vppTestKeyPackets], "measured zero must stay numeric 0")
	require.Nil(t, jsonRows[0][vppTestKeyBytesHard], "VPP has no hard byte limit; must be null")
	require.Nil(t, jsonRows[0][vppTestKeyPacketsHard], "VPP has no hard packet limit; must be null")
	require.Equal(t, true, jsonRows[0][jsonKeyOptionsKnown])
	require.Nil(t, jsonRows[0][jsonKeyDFBit])
	require.Nil(t, jsonRows[0][jsonKeyDSCPMap])
	require.Equal(t, false, jsonRows[0][jsonKeyICMPErrorCheck])
	require.Equal(t, "", jsonRows[0]["added-at"])
	require.Equal(t, "", jsonRows[0]["used-at"])

	// Row 1: SPI 200 (transport, OptionsRead false, CountersUnknown true).
	require.Equal(t, float64(200), jsonRows[1][fieldSPI])
	require.Equal(t, "transport", jsonRows[1][jsonKeyMode])
	require.Equal(t, "", jsonRows[1][fieldSrc])
	require.Equal(t, "", jsonRows[1][fieldDst])
	require.Nil(t, jsonRows[1][vppTestKeyBytes], "CountersUnknown must emit null bytes")
	require.Nil(t, jsonRows[1][vppTestKeyPackets], "CountersUnknown must emit null packets")
	require.Nil(t, jsonRows[1][vppTestKeyBytesHard])
	require.Nil(t, jsonRows[1][vppTestKeyPacketsHard])
	require.Equal(t, false, jsonRows[1][jsonKeyOptionsKnown])
	require.Nil(t, jsonRows[1][jsonKeyDFBit])
	require.Nil(t, jsonRows[1][jsonKeyDSCPMap])
	require.Nil(t, jsonRows[1][jsonKeyICMPErrorCheck])

	// Row 2: SPI 300 (outbound tunnel, measured non-zero counters, tunnel options).
	require.Equal(t, float64(300), jsonRows[2][fieldSPI])
	require.Equal(t, "tunnel", jsonRows[2][jsonKeyMode])
	require.Equal(t, "out", jsonRows[2][fieldDirection])
	require.Equal(t, "aes-gcm-256", jsonRows[2][fieldEncryption])
	require.Equal(t, float64(256), jsonRows[2]["encryption-keybits"])
	require.Equal(t, "", jsonRows[2][fieldIntegrity])
	require.Equal(t, float64(4096), jsonRows[2][vppTestKeyBytes])
	require.Equal(t, float64(12), jsonRows[2][vppTestKeyPackets])
	require.Nil(t, jsonRows[2][vppTestKeyBytesHard])
	require.Nil(t, jsonRows[2][vppTestKeyPacketsHard])
	require.Equal(t, true, jsonRows[2][jsonKeyOptionsKnown])
	require.Equal(t, "clear", jsonRows[2][jsonKeyDFBit])
	require.Equal(t, "46", jsonRows[2][jsonKeyDSCPMap])
	require.Nil(t, jsonRows[2][jsonKeyICMPErrorCheck])

	// AC-5: serialized JSON must carry only algorithm metadata and key bit lengths,
	// never raw key fields or key bytes.
	for _, row := range jsonRows {
		for _, forbidden := range []string{"enc-key", "auth-key", "crypto-key", "integrity-key", "key"} {
			_, present := row[forbidden]
			require.False(t, present, "SA row must not expose raw key field %q", forbidden)
		}
	}
	for _, forbidden := range []string{`"enc-key"`, `"auth-key"`, `"crypto-key"`, `"integrity-key"`} {
		require.NotContains(t, rendered, forbidden)
	}

	// `| limit spi 300` narrows to the matching VPP SA.
	filteredResp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeySPI, "300"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, filteredResp.Status)
	filteredRows := rowsOf(t, filteredResp, jsonKeySAs)
	require.Len(t, filteredRows, 1)
	require.Equal(t, uint32(300), filteredRows[0][fieldSPI])
	require.Equal(t, uint64(4096), filteredRows[0][vppTestKeyBytes])
	require.Nil(t, filteredRows[0][vppTestKeyBytesHard])

	// AC-6: ErrVPPRead (even wrapping syscall.EPERM) reports the VPP failure
	// cleanly without blaming Linux CAP_NET_ADMIN / CONFIG_XFRM_USER / netlink.
	useDataplane(t, &fakeDataplane{
		saErr: fmt.Errorf("%w: stats segment /net/ipsec/sa unavailable: %w", dataplane.ErrVPPRead, syscall.EPERM),
	})
	errResp, err := handleShowVPNIPsecDataplaneSA(nil, commandtest.Args())
	require.NoError(t, err)
	requireVPPReadError(t, errResp, "SAD", "stats segment /net/ipsec/sa unavailable")
}

// TestShowDataplaneVPPReadbackPolicy validates AC-4 and AC-6 for
// `show vpn ipsec dataplane policy` over VPP-shaped PolicyInfo records:
// Ze bound WAN SPD, foreign SPD, non-CIDR IP ranges, non-exact port ranges,
// SPActionResolve, orphan PROTECT with nil tunnel endpoints / unknown mode,
// ICMP type/code ranges, and ErrVPPRead error formatting.
func TestShowDataplaneVPPReadbackPolicy(t *testing.T) {
	_, localNet, err := net.ParseCIDR("10.1.0.0/24")
	require.NoError(t, err)
	_, remoteNet, err := net.ParseCIDR("10.2.0.0/24")
	require.NoError(t, err)
	_, orphanSrc, err := net.ParseCIDR("10.9.0.0/24")
	require.NoError(t, err)
	_, orphanDst, err := net.ParseCIDR("10.10.0.0/24")
	require.NoError(t, err)

	useDataplane(t, &fakeDataplane{policies: []dataplane.PolicyInfo{
		{
			Src:        localNet,
			Dst:        remoteNet,
			SrcPort:    dataplane.AnyPortMatch(),
			DstPort:    dataplane.ExactPortMatch(443),
			Dir:        dataplane.SADirOut,
			UpperProto: 6,
			Priority:   dataplane.PriorityChildSA,
			IfID:       0,
			IfIndex:    5,
			SPDLabel:   vppTestWANLabel,
			Action:     dataplane.SPActionProtect,
			Mode:       dataplane.ModeTunnel,
			TunnelSrc:  net.ParseIP(vppTestAddrLocal),
			TunnelDst:  net.ParseIP(vppTestAddrPeerA),
			Owner:      vppTestPeerAlpha,
			OwnerKnown: true,
			Role:       dataplane.PolicyRoleChildSA,
		},
		{
			SrcRange:     "10.0.0.1-10.0.0.5",
			DstRange:     "10.0.1.10-10.0.1.20",
			SrcPortRange: "1000-2000",
			DstPortRange: "3000-4000",
			Dir:          dataplane.SADirIn,
			UpperProto:   17,
			Priority:     100,
			IfID:         0,
			SPDLabel:     vppTestForeignSPD,
			Action:       dataplane.SPActionResolve,
			OwnerKnown:   false,
			Role:         dataplane.PolicyRoleUnspecified,
		},
		{
			Src:        orphanSrc,
			Dst:        orphanDst,
			Dir:        dataplane.SADirOut,
			IfID:       0,
			IfIndex:    5,
			SPDLabel:   vppTestWANLabel,
			Action:     dataplane.SPActionProtect,
			Mode:       0,
			TunnelSrc:  nil,
			TunnelDst:  nil,
			OwnerKnown: false,
			Role:       dataplane.PolicyRoleUnspecified,
		},
		{
			SrcPortRange: "3-5",
			DstPortRange: "0-2",
			Dir:          dataplane.SADirOut,
			UpperProto:   1,
			IfID:         0,
			SPDLabel:     vppTestForeignSPD,
			Action:       dataplane.SPActionDiscard,
			OwnerKnown:   false,
			Role:         dataplane.PolicyRoleUnspecified,
		},
	}})

	resp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	jsonRows, _ := renderJSONRows(t, "show vpn ipsec dataplane policy | json", resp.Data)
	require.Len(t, jsonRows, 4)

	// Row 0: Ze-owned Child SA PROTECT on bound WAN SPD.
	require.Equal(t, vppTestWANLabel, jsonRows[0][vppTestKeySPD])
	require.Equal(t, float64(0), jsonRows[0][jsonKeyIfID])
	require.Equal(t, float64(5), jsonRows[0]["if-index"])
	require.Equal(t, "10.1.0.0/24", jsonRows[0][fieldSrc])
	require.Equal(t, "10.2.0.0/24", jsonRows[0][fieldDst])
	require.Equal(t, "any", jsonRows[0][vppTestKeySrcPort])
	require.Equal(t, "443", jsonRows[0][vppTestKeyDstPort])
	require.Equal(t, "protect", jsonRows[0][vppTestKeyAction])
	require.Equal(t, "tunnel", jsonRows[0][jsonKeyMode])
	require.Equal(t, vppTestAddrLocal, jsonRows[0][fieldTunnelSrc])
	require.Equal(t, vppTestAddrPeerA, jsonRows[0][fieldTunnelDst])
	require.Equal(t, vppTestPeerAlpha, jsonRows[0][vppTestKeyOwner])
	require.Equal(t, true, jsonRows[0][vppTestKeyOwnerKnown])
	require.Equal(t, "child-sa", jsonRows[0][vppTestKeyRole])

	// Row 1: foreign non-CIDR address range, non-exact port range, and RESOLVE.
	require.Equal(t, vppTestForeignSPD, jsonRows[1][vppTestKeySPD])
	require.Equal(t, "10.0.0.1-10.0.0.5", jsonRows[1][fieldSrc])
	require.Equal(t, "10.0.1.10-10.0.1.20", jsonRows[1][fieldDst])
	require.Equal(t, "1000-2000", jsonRows[1][vppTestKeySrcPort])
	require.Equal(t, "3000-4000", jsonRows[1][vppTestKeyDstPort])
	require.Equal(t, "resolve", jsonRows[1][vppTestKeyAction])
	require.Equal(t, unknownValue, jsonRows[1][vppTestKeyOwner])
	require.Equal(t, false, jsonRows[1][vppTestKeyOwnerKnown])
	require.Equal(t, unknownValue, jsonRows[1][vppTestKeyRole])

	// Row 2: orphan PROTECT referencing an absent SA stays visible.
	require.Equal(t, vppTestWANLabel, jsonRows[2][vppTestKeySPD])
	require.Equal(t, "protect", jsonRows[2][vppTestKeyAction])
	require.Equal(t, unknownValue, jsonRows[2][jsonKeyMode])
	require.Equal(t, "", jsonRows[2][fieldTunnelSrc])
	require.Equal(t, "", jsonRows[2][fieldTunnelDst])
	require.Equal(t, unknownValue, jsonRows[2][vppTestKeyOwner])
	require.Equal(t, false, jsonRows[2][vppTestKeyOwnerKnown])

	// Row 3: ICMP entry with type/code ranges preserves verbatim ranges.
	require.Equal(t, vppTestForeignSPD, jsonRows[3][vppTestKeySPD])
	require.Equal(t, "discard", jsonRows[3][vppTestKeyAction])
	require.Equal(t, "3-5", jsonRows[3][vppTestKeySrcPort])
	require.Equal(t, "0-2", jsonRows[3][vppTestKeyDstPort])
	require.Equal(t, "3-5", jsonRows[3]["icmp-type"])
	require.Equal(t, "0-2", jsonRows[3]["icmp-code"])

	// AC-6: ErrVPPRead on SPD dump formats VPP error without XFRM text.
	useDataplane(t, &fakeDataplane{
		polErr: fmt.Errorf("%w: spd dump stream aborted: %w", dataplane.ErrVPPRead, syscall.EPROTONOSUPPORT),
	})
	errResp, err := handleShowVPNIPsecDataplanePolicy(nil, commandtest.Args())
	require.NoError(t, err)
	requireVPPReadError(t, errResp, "SPD", "spd dump stream aborted")
}

// TestShowDataplaneVPPDriftAndCounters validates AC-4 and AC-6 for
// `show vpn ipsec dataplane drift` and `show vpn ipsec` child counters over
// VPP-shaped SAs (IfID 0): destination-qualified SAIdentity disambiguation for
// colliding SPIs, survival across rekey with sad_id/stat_index reuse,
// CountersUnknown emitting null counters and counters-known false, and
// ErrVPPRead keeping `show vpn ipsec` alive while drift returns a VPP error.
func TestShowDataplaneVPPDriftAndCounters(t *testing.T) {
	local := net.ParseIP(vppTestAddrLocal)
	peerA := net.ParseIP(vppTestAddrPeerA)
	peerB := net.ParseIP(vppTestAddrPeerB)

	table := engine.NewSATable()
	saA := &engine.SA{PeerName: vppTestPeerAlpha, State: engine.StateEstablished}
	saA.InitiatorSPI[0] = 1
	saB := &engine.SA{PeerName: vppTestPeerBeta, State: engine.StateEstablished}
	saB.InitiatorSPI[0] = 2
	require.True(t, table.Insert(saA))
	require.True(t, table.Insert(saB))
	engine.SetActiveTableForTest(table)
	t.Cleanup(func() { engine.SetActiveTableForTest(nil) })

	peers := map[string]engine.PeerInfo{
		vppTestPeerAlpha: {
			PeerName:    vppTestPeerAlpha,
			HasChild:    true,
			ChildInSPI:  100,
			ChildOutSPI: 200,
			ChildIfID:   0,
			ChildInID:   dataplane.IdentityOf(100, local, dataplane.ProtoESP, 0),
			ChildOutID:  dataplane.IdentityOf(200, peerA, dataplane.ProtoESP, 0),
		},
		vppTestPeerBeta: {
			PeerName:    vppTestPeerBeta,
			HasChild:    true,
			ChildInSPI:  101,
			ChildOutSPI: 200,
			ChildIfID:   0,
			ChildInID:   dataplane.IdentityOf(101, local, dataplane.ProtoESP, 0),
			ChildOutID:  dataplane.IdentityOf(200, peerB, dataplane.ProtoESP, 0),
		},
	}
	usePeerInfo(t, peers)

	// Both peers share outbound SPI 200 toward distinct destinations with IfID 0.
	fake := &fakeDataplane{sas: []dataplane.SAInfo{
		{SPI: 100, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 1111, PacketsCurrent: 11, LimitsUnknown: true},
		{SPI: 200, Dst: peerA, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 4096, PacketsCurrent: 12, LimitsUnknown: true},
		{SPI: 101, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 2222, PacketsCurrent: 22, LimitsUnknown: true},
		{SPI: 200, Dst: peerB, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 8192, PacketsCurrent: 24, LimitsUnknown: true},
	}}
	useDataplane(t, fake)

	// Clean state: drift is empty and each peer gets its own destination-qualified counters.
	driftResp, err := handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, driftResp.Status)
	require.Empty(t, rowsOf(t, driftResp, "drift"))

	showResp := showVPNIPsecAllSAs()
	require.Equal(t, plugin.StatusDone, showResp.Status)
	byPeer := childByPeer(t, showResp)
	require.Equal(t, uint64(4096), byPeer[vppTestPeerAlpha][vppTestKeyBytesOut])
	require.Equal(t, uint64(12), byPeer[vppTestPeerAlpha][vppTestKeyPacketsOut])
	require.Equal(t, true, byPeer[vppTestPeerAlpha][vppTestKeyCountersKnow])
	require.Equal(t, uint64(8192), byPeer[vppTestPeerBeta][vppTestKeyBytesOut])
	require.Equal(t, uint64(24), byPeer[vppTestPeerBeta][vppTestKeyPacketsOut])
	require.Equal(t, true, byPeer[vppTestPeerBeta][vppTestKeyCountersKnow])

	// Remove peer-beta's outbound SA (SPI 200 -> peerB) while peer-alpha's (SPI 200 -> peerA) stays.
	fake.sas = fake.sas[:3]
	driftResp, err = handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, driftResp.Status)
	require.Contains(t, driftResp.Error, vppTestPeerBeta)
	require.Contains(t, driftResp.Error, "outbound")
	require.NotContains(t, driftResp.Error, vppTestPeerAlpha)

	showResp = showVPNIPsecAllSAs()
	byPeer = childByPeer(t, showResp)
	require.Equal(t, uint64(4096), byPeer[vppTestPeerAlpha][vppTestKeyBytesOut])
	require.Nil(t, byPeer[vppTestPeerBeta][vppTestKeyBytesOut])
	require.Nil(t, byPeer[vppTestPeerBeta][vppTestKeyPacketsOut])
	require.Equal(t, true, byPeer[vppTestPeerBeta][vppTestKeyCountersKnow],
		"a missing SA in a readable SAD is drift, keeping counters-known true")

	// Rekey survival across sad_id/stat_index reuse: peer-alpha rotates to SPI 300/400
	// while retired SA 100 remains in the rekey window and peer-beta recovers.
	peers[vppTestPeerAlpha] = engine.PeerInfo{
		PeerName:    vppTestPeerAlpha,
		HasChild:    true,
		ChildInSPI:  300,
		ChildOutSPI: 400,
		ChildIfID:   0,
		ChildInID:   dataplane.IdentityOf(300, local, dataplane.ProtoESP, 0),
		ChildOutID:  dataplane.IdentityOf(400, peerA, dataplane.ProtoESP, 0),
	}
	fake.sas = []dataplane.SAInfo{
		{SPI: 100, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 9999, PacketsCurrent: 99, LimitsUnknown: true},
		{SPI: 300, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 512, PacketsCurrent: 2, LimitsUnknown: true},
		{SPI: 400, Dst: peerA, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 1024, PacketsCurrent: 4, LimitsUnknown: true},
		{SPI: 101, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 2222, PacketsCurrent: 22, LimitsUnknown: true},
		{SPI: 200, Dst: peerB, Proto: dataplane.ProtoESP, IfID: 0, BytesCurrent: 8192, PacketsCurrent: 24, LimitsUnknown: true},
	}
	driftResp, err = handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, driftResp.Status)
	require.Empty(t, rowsOf(t, driftResp, "drift"))

	showResp = showVPNIPsecAllSAs()
	byPeer = childByPeer(t, showResp)
	require.Equal(t, uint64(512), byPeer[vppTestPeerAlpha][vppTestKeyBytesIn])
	require.Equal(t, uint64(2), byPeer[vppTestPeerAlpha][vppTestKeyPacketsIn])
	require.Equal(t, uint64(1024), byPeer[vppTestPeerAlpha][vppTestKeyBytesOut])
	require.Equal(t, uint64(4), byPeer[vppTestPeerAlpha][vppTestKeyPacketsOut])
	require.Equal(t, true, byPeer[vppTestPeerAlpha][vppTestKeyCountersKnow])

	// CountersUnknown on one SA makes that SA's counters null and counters-known false.
	fake.sas[2].CountersUnknown = true
	showResp = showVPNIPsecAllSAs()
	byPeer = childByPeer(t, showResp)
	require.Equal(t, uint64(512), byPeer[vppTestPeerAlpha][vppTestKeyBytesIn])
	require.Nil(t, byPeer[vppTestPeerAlpha][vppTestKeyBytesOut])
	require.Nil(t, byPeer[vppTestPeerAlpha][vppTestKeyPacketsOut])
	require.Equal(t, false, byPeer[vppTestPeerAlpha][vppTestKeyCountersKnow])
	require.Equal(t, true, byPeer[vppTestPeerBeta][vppTestKeyCountersKnow])

	// ErrVPPRead keeps `show vpn ipsec` alive with null counters and counters-known false,
	// while `show vpn ipsec dataplane drift` returns a VPP StatusError without XFRM text.
	fake.saErr = fmt.Errorf("%w: vpp stats socket closed: %w", dataplane.ErrVPPRead, syscall.EPERM)
	showResp = showVPNIPsecAllSAs()
	require.Equal(t, plugin.StatusDone, showResp.Status)
	byPeer = childByPeer(t, showResp)
	for _, peer := range []string{vppTestPeerAlpha, vppTestPeerBeta} {
		require.Equal(t, false, byPeer[peer][vppTestKeyCountersKnow])
		for _, key := range []string{vppTestKeyBytesIn, vppTestKeyPacketsIn, vppTestKeyBytesOut, vppTestKeyPacketsOut} {
			require.Nil(t, byPeer[peer][key])
		}
	}

	driftResp, err = handleShowVPNIPsecDataplaneDrift(nil, commandtest.Args())
	require.NoError(t, err)
	requireVPPReadError(t, driftResp, "SAD", "vpp stats socket closed")
	require.NotContains(t, driftResp.Error, "ipsec dataplane drift:")
}

func childByPeer(t *testing.T, resp *plugin.Response) map[string]map[string]any {
	t.Helper()
	rows := rowsOf(t, resp, jsonKeySAs)
	out := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		name, ok := row[jsonKeyPeerName].(string)
		require.True(t, ok)
		child, ok := row[vppTestKeyChildSA].(map[string]any)
		require.True(t, ok, "missing child-sa for %s", name)
		out[name] = child
	}
	return out
}
