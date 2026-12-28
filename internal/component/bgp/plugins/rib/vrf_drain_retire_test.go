// Design: docs/architecture/plugin/rib-storage-design.md — instance-scoped drain replay and pre-Zone-2 SectionRetire
// RFC: standards/rfc/short/rfc8326.md — Section 4.2 graceful shutdown re-advertisement
// Related: rib_drain.go — parseDrainReplayArgs, drainReplayCommand
// Related: rib_vrf_runtime.go — ribPlugin.drainReplayCommand, handleConfigOperationApply, handleConfigOperationRollback

package rib

import (
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func testDrainBody(localPref uint32, nlri []byte) []byte {
	var lp [4]byte
	binary.BigEndian.PutUint32(lp[:], localPref)
	attrs := []byte{
		0x40, 1, 1, 0, // ORIGIN IGP
		0x40, 2, 0, // AS_PATH empty
		0x40, 3, 4, 192, 0, 2, 1, // NEXT_HOP 192.0.2.1
		0x40, 5, 4, lp[0], lp[1], lp[2], lp[3], // LOCAL_PREF
	}
	body := make([]byte, 4+len(attrs)+len(nlri))
	binary.BigEndian.PutUint16(body[2:4], uint16(len(attrs)))
	copy(body[4:], attrs)
	copy(body[4+len(attrs):], nlri)
	return body
}

// TestRIBDrainReplayInstanceFilter verifies that request bgp rib drain-replay
// accepts optional trailing "instance <name...>", scopes replay to only named
// VRFs without touching default or surviving VRFs, skips unconfigured names
// cleanly, and walks all configured VRFs when instance is omitted.
//
// VALIDATES: spec-vrf-5-dynamic.md Phase 3a, RFC 8326 Section 4.2
// PREVENTS: Instance-scoped drain walking default/other VRFs or whole-daemon drain missing named VRFs.
func TestRIBDrainReplayInstanceFilter(t *testing.T) {
	prevPlugin := activePlugin.Load()
	prevManager := activeManager.Load()
	prevMetrics := metricsPtr.Load()
	t.Cleanup(func() {
		activePlugin.Store(prevPlugin)
		activeManager.Store(prevManager)
		metricsPtr.Store(prevMetrics)
	})
	SetMetricsRegistry(metrics.NewPrometheusRegistry())

	// parseDrainReplayArgs accepts space-separated rest-of-line and separate tokens.
	req, err := parseDrainReplayArgs([]string{"generation", "1", "epoch", "2", "cut", "5", "instance", "blue red"})
	require.NoError(t, err)
	assert.Equal(t, []string{"blue", "red"}, req.instances)

	req, err = parseDrainReplayArgs([]string{"generation", "1", "epoch", "2", "instance", "blue", "red", "blue"})
	require.NoError(t, err)
	assert.Equal(t, []string{"blue", "red"}, req.instances)

	_, err = parseDrainReplayArgs([]string{"generation", "1", "epoch", "2", "instance"})
	require.Error(t, err)

	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	t.Cleanup(rp.shutdown)

	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), []sdk.ConfigSection{
		{Root: configRootBGP, Data: `{"bgp":{"router-id":"192.0.2.1","local-as":65000}}`},
		{Root: instanceRootBGP, NetworkInstance: "blue", Table: 1021, Data: `{"network":{"instance":{"blue":{"bgp":{"router-id":"192.0.2.1","local-as":65000}}}}}`},
		{Root: instanceRootBGP, NetworkInstance: "red", Table: 1022, Data: `{"network":{"instance":{"red":{"bgp":{"router-id":"192.0.2.1","local-as":65000}}}}}`},
	})
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfg))

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	replayed := make(map[string]int)
	seedPeer := func(inst string, owner, session uint64, peerStr string, pfxByte byte) *RIBManager {
		mgr, ok := rp.ribForInstance(inst)
		require.True(t, ok, "missing RIBManager for %q", inst)
		peer := netip.MustParseAddr(peerStr)
		mgr.peerMeta[owner] = &peerMetadata{Address: peer, Session: session, refreshOwner: owner, refreshSession: session}
		mgr.peerUp[owner] = true
		mgr.updateHook = func(cmd string, _ map[string]any) {
			if cmd != "update cursor done" {
				replayed[inst]++
			}
		}
		body := testDrainBody(100, []byte{24, 203, 0, pfxByte})
		wu := wireu.NewWireUpdate(body, ctxID)
		aw, err := wu.Attrs()
		require.NoError(t, err)
		mgr.handleSentStructured(&rpc.StructuredEvent{
			NetworkInstance:    inst,
			PeerAddress:        peer.String(),
			PeerOwner:          owner,
			DestinationSession: session,
			MessageID:          10,
			RawMessage:         &bgptypes.RawMessage{WireUpdate: wu, AttrsWire: aw},
		})
		return mgr
	}

	defMgr := seedPeer("", 1, 101, "192.0.2.11", 1)
	blueMgr := seedPeer("blue", 2, 202, "192.0.2.12", 2)
	redMgr := seedPeer("red", 3, 303, "192.0.2.13", 3)

	// Instance-scoped replay targets ONLY blue (missing VRF "missing" is ignored cleanly).
	status, ans, err := rp.handleExecuteCommand(sdk.CommandInstance{}, "", cmdDrainReplay,
		[]string{"generation", "1", "epoch", "1", "cut", "10", "instance", "blue", "missing"}, "", nil)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok := ans.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 1, ansMap["resent"])
	assert.Equal(t, 1, ansMap[jsonKeyPeers])
	assert.Equal(t, 1, replayed["blue"])
	assert.Equal(t, 0, replayed[""])
	assert.Equal(t, 0, replayed["red"])
	assert.True(t, blueMgr.drainSnapshotTaken)
	assert.False(t, defMgr.drainSnapshotTaken)
	assert.False(t, redMgr.drainSnapshotTaken)

	// Whole-daemon replay (no instance filter) walks default, blue, and red.
	status, ans, err = rp.handleExecuteCommand(sdk.CommandInstance{}, "", cmdDrainReplay,
		[]string{"generation", "1", "epoch", "2", "cut", "10"}, "", nil)
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)
	ansMap, ok = ans.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 3, ansMap["resent"])
	assert.Equal(t, 3, ansMap[jsonKeyPeers])
	assert.Equal(t, 1, replayed[""])
	assert.Equal(t, 2, replayed["blue"])
	assert.Equal(t, 1, replayed["red"])
}

// TestRIBSectionRetireWithdrawsAndRestoresOnRollback verifies that
// OperationSectionRetire for network-instances/network-instance/bgp tears down
// ONLY the retired instance's RIBManager and withdraws its leaked/installed
// routes pre-Zone-2, restores the retired instance on OnConfigOperationRollback
// (even when ConfigTx.Apply never ran), recreates it on interface-only rebind
// when ConfigTx.Apply skips unchanged ribPluginConfig, and removes it cleanly on
// removal commit.
//
// VALIDATES: spec-vrf-5-dynamic.md Phase 3a
// PREVENTS: Stale VRF BGP routes surviving Zone 2 teardown or missing after Zone 2 rollback / rebind.
func TestRIBSectionRetireWithdrawsAndRestoresOnRollback(t *testing.T) {
	prevPlugin := activePlugin.Load()
	prevManager := activeManager.Load()
	prevMetrics := metricsPtr.Load()
	t.Cleanup(func() {
		activePlugin.Store(prevPlugin)
		activeManager.Store(prevManager)
		metricsPtr.Store(prevMetrics)
	})
	SetMetricsRegistry(metrics.NewPrometheusRegistry())

	const (
		tableBlue = uint32(1031)
		tableRed  = uint32(1032)
	)
	tables := locrib.DefaultTables()
	locBlue, err := tables.Table(tableBlue)
	require.NoError(t, err)
	locRed, err := tables.Table(tableRed)
	require.NoError(t, err)

	connectedProto := redistevents.RegisterProtocol("connected")
	blueCover := netip.MustParsePrefix("198.51.131.0/24")
	redCover := netip.MustParsePrefix("198.51.132.0/24")
	bluePfx := netip.MustParsePrefix("10.131.0.0/16")
	redPfx := netip.MustParsePrefix("10.132.0.0/16")

	locBlue.Insert(family.IPv4Unicast, blueCover, locrib.Path{Source: connectedProto, Interface: "vrf-blue0", Metric: 10})
	locRed.Insert(family.IPv4Unicast, redCover, locrib.Path{Source: connectedProto, Interface: "vrf-red0", Metric: 10})
	locBlue.Insert(family.IPv4Unicast, bluePfx, locrib.Path{Source: bgpProtocolID, AdminDistance: 20, Metric: 10})
	locRed.Insert(family.IPv4Unicast, redPfx, locrib.Path{Source: bgpProtocolID, AdminDistance: 20, Metric: 10})
	t.Cleanup(func() {
		locBlue.Remove(family.IPv4Unicast, blueCover, connectedProto, 0)
		locRed.Remove(family.IPv4Unicast, redCover, connectedProto, 0)
		locBlue.Remove(family.IPv4Unicast, bluePfx, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, redPfx, bgpProtocolID, 0)
	})

	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	t.Cleanup(rp.shutdown)

	initialSections := vrfLeakSections(
		map[string]uint32{"blue": tableBlue, "red": tableRed},
		nil,
		map[string]map[string]any{
			"red": {"from": map[string]any{"blue": map[string]any{"ipv4": true}}},
		},
		nil,
	)
	tx := rp.newConfigTx()
	require.NoError(t, tx.Configure(initialSections))

	// Inject a real cross-VRF leaked BGP route from blue (1031) into red (1032) owned by rp.
	leakedPfx := netip.MustParsePrefix("172.16.131.0/24")
	blueMgr, ok := rp.ribForInstance("blue")
	require.True(t, ok)
	peerBlue := netip.MustParseAddr("192.0.2.10")
	rp.dispatchStructured(&rpc.StructuredEvent{
		NetworkInstance:    "blue",
		EventType:          rpc.EventKindState,
		PeerOwner:          1,
		DestinationSession: 101,
		PeerAddress:        peerBlue.String(),
		State:              rpc.SessionStateUp,
	})
	rp.dispatchStructured(vrfLeakUpdateEvent(t, "blue", 1, 1, peerBlue, netip.MustParseAddr("198.51.131.1"), leakedPfx))
	t.Cleanup(func() {
		locBlue.Remove(family.IPv4Unicast, leakedPfx, bgpProtocolID, 0)
		locRed.Remove(family.IPv4Unicast, leakedPfx, bgpProtocolID, 0)
	})
	require.NotNil(t, blueMgr)
	_, leakedBeforeRetire := locRed.Best(family.IPv4Unicast, leakedPfx)
	require.True(t, leakedBeforeRetire, "blue->red leak must appear in red Loc-RIB before SectionRetire")

	retireDiff, err := json.Marshal([]rpc.ConfigDiffSection{
		{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Table:           tableBlue,
			Removed:         "{}",
		},
	})
	require.NoError(t, err)
	retireInput := sdk.ConfigOperationApplyInput{
		TransactionID: "tx-1",
		Operation: rpc.ConfigOperation{
			ID:              "section-retire-bgp-rib",
			Root:            ni.ConfigRoot,
			Owner:           pluginName,
			Type:            rpc.OperationSectionRetire,
			Verb:            rpc.VerbDestroy,
			NetworkInstance: "blue",
			Params:          rpc.ConfigOperationParams{Config: retireDiff},
		},
	}

	// 1. SectionRetire tears down blue and withdraws its leaked routes while leaving default + red intact.
	out, err := rp.handleConfigOperationApply(&retireInput)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusOK, out.Status)
	_, blueExists := rp.ribForInstance("blue")
	assert.False(t, blueExists)
	_, redExists := rp.ribForInstance("red")
	assert.True(t, redExists)
	_, defExists := rp.ribForInstance("")
	assert.True(t, defExists)
	_, leakedStillInRed := locRed.Best(family.IPv4Unicast, leakedPfx)
	assert.False(t, leakedStillInRed, "SectionRetire must withdraw routes leaked from retired VRF before Zone 2 teardown")
	_, redStillInRed := locRed.Best(family.IPv4Unicast, redPfx)
	assert.True(t, redStillInRed, "surviving VRF red routes must remain intact")

	// 2. Rollback before Zone 3 (Zone 2 failure) restores blue RIBManager cleanly.
	require.NoError(t, rp.handleConfigOperationRollback(sdk.ConfigOperationRollbackInput{TransactionID: "tx-1"}))
	restoredBlue, ok := rp.ribForInstance("blue")
	require.True(t, ok, "OnConfigOperationRollback must restore retired VRF RIBManager")
	assert.Equal(t, tableBlue, restoredBlue.tableNumber())

	// 3. Rebind with identical ribPluginConfig (e.g. interface-only rebind): SectionRetire + Verify + applyConfigTx
	// must recreate blue even though candidate ribPluginConfig matches runningConfig.
	_, err = rp.handleConfigOperationApply(&retireInput)
	require.NoError(t, err)
	_, blueExists = rp.ribForInstance("blue")
	assert.False(t, blueExists)
	require.NoError(t, tx.Verify(initialSections))
	require.NoError(t, rp.applyConfigTx(tx))
	reboundBlue, ok := rp.ribForInstance("blue")
	require.True(t, ok, "surviving rebound VRF must regain its RIBManager after Zone 2 even when bgp RIB config is unchanged")
	assert.Equal(t, tableBlue, reboundBlue.tableNumber())
	require.NoError(t, rp.handleConfigOperationCommit(sdk.ConfigOperationCommitInput{TransactionID: "tx-1"}))

	// 4. Full removal commit removes blue and cleans retired snapshots.
	_, err = rp.handleConfigOperationApply(&retireInput)
	require.NoError(t, err)
	removedSections := []sdk.ConfigSection{
		{Root: configRootBGP, Data: `{"bgp":{"router-id":"192.0.2.1","local-as":65000}}`},
		{Root: instanceRootBGP, NetworkInstance: "red", Table: tableRed, Data: `{"network":{"instance":{"red":{"bgp":{"router-id":"192.0.2.1","local-as":65000}}}}}`},
	}
	require.NoError(t, tx.Verify(removedSections))
	require.NoError(t, rp.applyConfigTx(tx))
	require.NoError(t, rp.handleConfigOperationCommit(sdk.ConfigOperationCommitInput{TransactionID: "tx-2"}))
	_, blueExists = rp.ribForInstance("blue")
	assert.False(t, blueExists)
	_, redExists = rp.ribForInstance("red")
	assert.True(t, redExists)
}
