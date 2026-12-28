// Design: docs/architecture/ospf/ospf-4-component-config.md -- instance-scoped drain, pre-teardown retire, and rollback.
// Related: vrf_runtime.go -- drainTargetsFor, retireInstancesForTx, rollbackRetired, clearRetired.
// Related: register.go -- OperationSectionRetire registration and OnConfigOperationApply/Rollback callbacks.

package ospf

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func seedDynamicDrainV2Engine(t *testing.T, e *engine, ifName string, rid, peerRID types.RouterID, peerAddr netip.Addr) {
	t.Helper()
	e.mu.Lock()
	e.cfg.present = true
	e.cfg.RouterID = rid
	e.cfg.Timers.MinLSIntervalMS = 1
	e.cfg.DrainOnShutdownSec = 1
	e.cfg.Areas = []areaConfig{{AreaID: types.BackboneArea, AreaType: types.AreaTypeNormal}}
	ic := interfaceConfig{
		Name:        ifName,
		AreaID:      types.BackboneArea,
		Enabled:     true,
		NetworkType: types.NetworkPointToPoint,
		Cost:        10,
		HasCost:     true,
	}
	e.cfg.Interfaces = []interfaceConfig{ic}
	e.running[ifName] = ic
	e.mu.Unlock()
	e.lsdb.SetSelfRouterID(rid)
	e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
	e.neighbors.SetEventSink(nil)
	driveDrainNeighborFull(t, e, ifName, rid, peerRID, peerAddr, false)
	e.originateSelfLSAs()
}

func seedDynamicDrainV3Engine(t *testing.T, e *engine, ifName string, rid, peerRID types.RouterID) {
	t.Helper()
	e.mu.Lock()
	e.cfg.present = true
	e.cfg.RouterID = rid
	e.cfg.Timers.MinLSIntervalMS = 1
	e.cfg.DrainOnShutdownSec = 1
	e.cfg.Areas = []areaConfig{{AreaID: types.BackboneArea, AreaType: types.AreaTypeNormal}}
	ic := interfaceConfig{
		Name:        ifName,
		AreaID:      types.BackboneArea,
		Enabled:     true,
		NetworkType: types.NetworkPointToPoint,
		Cost:        10,
		HasCost:     true,
	}
	e.cfg.Interfaces = []interfaceConfig{ic}
	e.running[ifName] = ic
	e.mu.Unlock()
	e.lsdb.SetSelfRouterID(rid)
	e.lsdb.SetTimers(ospflsdb.TimerConfig{MinLSInterval: time.Nanosecond})
	e.restoreInterfaceIDs(map[string]uint32{ifName: 1})
	e.neighbors.SetEventSink(nil)
	driveDrainNeighborFull(t, e, ifName, rid, peerRID, netip.MustParseAddr("fe80::2"), false)
	e.originateSelfLSAs()
}

func routerLSAP2PMetric(t *testing.T, e *engine, rid types.RouterID) uint16 {
	t.Helper()
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		body := decodeV6SelfRouter(t, e, rid)
		for _, link := range body.Links {
			if link.Type == ospfv3packet.RouterLinkTypeP2P {
				return link.Metric
			}
		}
		t.Fatalf("OSPFv3 Router-LSA %s has no P2P link", rid)
		return 0
	}
	body := decodeV4SelfRouter(t, e, rid)
	for _, link := range body.Links {
		if link.Type == packet.RouterLinkTypeP2P {
			return uint16(link.Metric)
		}
	}
	t.Fatalf("OSPFv2 Router-LSA %s has no P2P link", rid)
	return 0
}

// TestOSPFScopedInstanceDrain proves AC-2 and AC-5 for OSPF:
// an instance-scoped OnDrain (`NetworkInstances: ["blue"]`) activates RFC 6987
// MaxLinkMetric (0xffff) on `blue`'s OSPFv2 and OSPFv3 engines while leaving
// `default` and surviving instances (`red`) untouched, supports repeated scoped
// drains across commits, and still supports whole-daemon drain when
// `NetworkInstances` is empty.
//
// VALIDATES: spec-vrf-5-dynamic AC-2, AC-5 (OSPF scoped drain isolation & repeatability).
// PREVENTS: deleting one named VRF flooding MaxLinkMetric across `default` or other VRFs.
func TestOSPFScopedInstanceDrain(t *testing.T) {
	installDrainAddressBackend(t)

	prevDefault, hadDefault := configredist.LookupConsumer(ni.DefaultTableID, ospfredistribute.ConsumerName)
	t.Cleanup(func() {
		if hadDefault {
			configredist.ReregisterConsumer(ni.DefaultTableID, prevDefault)
		}
	})

	rt := newOSPFRuntimeWithOptions(nil, ospfRuntimeOptions{})
	t.Cleanup(rt.shutdownAll)

	defVRF, err := rt.newVRF(ni.DefaultName, ni.DefaultTableID)
	require.NoError(t, err)
	blueVRF, err := rt.newVRF("blue", 1001)
	require.NoError(t, err)
	redVRF, err := rt.newVRF("red", 1002)
	require.NoError(t, err)

	rt.mu.Lock()
	rt.instances[ni.DefaultName] = defVRF
	rt.instances["blue"] = blueVRF
	rt.instances["red"] = redVRF
	rt.mu.Unlock()

	defRID := types.RouterID{1, 1, 1, 1}
	blueRID := types.RouterID{2, 2, 2, 2}
	redRID := types.RouterID{3, 3, 3, 3}
	peerRID := types.RouterID{9, 9, 9, 9}

	seedDynamicDrainV2Engine(t, defVRF.base, "eth0", defRID, peerRID, netip.MustParseAddr("192.0.2.2"))
	seedDynamicDrainV2Engine(t, blueVRF.base, "eth1", blueRID, peerRID, netip.MustParseAddr("198.51.100.2"))
	seedDynamicDrainV2Engine(t, redVRF.base, "eth0", redRID, peerRID, netip.MustParseAddr("192.0.2.3"))

	blueV6 := blueVRF.v6set.spawn(afIPv6Unicast)
	blueVRF.v6set.mu.Lock()
	blueVRF.v6set.engines[afIPv6Unicast] = blueV6
	blueVRF.v6set.mu.Unlock()
	seedDynamicDrainV3Engine(t, blueV6, "eth1", blueRID, peerRID)

	defV6 := defVRF.v6set.spawn(afIPv6Unicast)
	defVRF.v6set.mu.Lock()
	defVRF.v6set.engines[afIPv6Unicast] = defV6
	defVRF.v6set.mu.Unlock()
	seedDynamicDrainV3Engine(t, defV6, "eth0", defRID, peerRID)

	require.Equal(t, uint16(10), routerLSAP2PMetric(t, defVRF.base, defRID))
	require.Equal(t, uint16(10), routerLSAP2PMetric(t, defV6, defRID))
	require.Equal(t, uint16(10), routerLSAP2PMetric(t, blueVRF.base, blueRID))
	require.Equal(t, uint16(10), routerLSAP2PMetric(t, blueV6, blueRID))
	require.Equal(t, uint16(10), routerLSAP2PMetric(t, redVRF.base, redRID))

	cfg := ospfTransactionConfig{
		hasDefault: true,
		cfg:        ospfConfig{DrainOnShutdownSec: 1},
		instances: map[string]ospfInstanceTxConfig{
			"blue": {instance: "blue", table: 1001, cfg: ospfConfig{DrainOnShutdownSec: 1}},
			"red":  {instance: "red", table: 1002, cfg: ospfConfig{DrainOnShutdownSec: 1}},
		},
	}
	// Force immediate return after originating MaxLinkMetric by passing an
	// already-due deadline so the test exercises origination without sleeping 1s.
	pastDeadline := time.Now().Add(-time.Millisecond)

	// 1. Scoped drain targeting `blue` only.
	blueTargets := rt.drainTargetsFor(&cfg, []string{"blue"})
	require.Len(t, blueTargets, 1)
	require.NoError(t, drainVRFs(context.Background(), rpc.DrainInput{
		Kind:             rpc.DrainKindStop,
		Deadline:         pastDeadline,
		NetworkInstances: []string{"blue"},
	}, blueTargets))

	assert.True(t, blueVRF.base.draining.Load(), "blue OSPFv2 must enter draining")
	assert.True(t, blueV6.draining.Load(), "blue OSPFv3 must enter draining")
	assert.Equal(t, uint16(ospflsdb.LSInfinity), routerLSAP2PMetric(t, blueVRF.base, blueRID))
	assert.Equal(t, uint16(ospflsdb.LSInfinity), routerLSAP2PMetric(t, blueV6, blueRID))

	assert.False(t, defVRF.base.draining.Load(), "default OSPFv2 must NOT drain during scoped blue drain")
	assert.False(t, defV6.draining.Load(), "default OSPFv3 must NOT drain during scoped blue drain")
	assert.False(t, redVRF.base.draining.Load(), "red OSPFv2 must NOT drain during scoped blue drain")
	assert.Equal(t, uint16(10), routerLSAP2PMetric(t, defVRF.base, defRID))
	assert.Equal(t, uint16(10), routerLSAP2PMetric(t, defV6, defRID))
	assert.Equal(t, uint16(10), routerLSAP2PMetric(t, redVRF.base, redRID))

	// 2. Repeated scoped drain targeting `red` leaves `default` intact.
	redTargets := rt.drainTargetsFor(&cfg, []string{"red"})
	require.Len(t, redTargets, 1)
	require.NoError(t, drainVRFs(context.Background(), rpc.DrainInput{
		Kind:             rpc.DrainKindStop,
		Deadline:         pastDeadline,
		NetworkInstances: []string{"red"},
	}, redTargets))
	assert.True(t, redVRF.base.draining.Load(), "red OSPFv2 must enter draining on second scoped drain")
	assert.Equal(t, uint16(ospflsdb.LSInfinity), routerLSAP2PMetric(t, redVRF.base, redRID))
	assert.False(t, defVRF.base.draining.Load(), "default OSPFv2 must still NOT drain")

	// 3. Whole-daemon drain (empty NetworkInstances) drains `default` too.
	allTargets := rt.drainTargetsFor(&cfg, nil)
	require.NoError(t, drainVRFs(context.Background(), rpc.DrainInput{
		Kind:     rpc.DrainKindStop,
		Deadline: pastDeadline,
	}, allTargets))
	assert.True(t, defVRF.base.draining.Load(), "whole-daemon drain must drain default OSPFv2")
	assert.True(t, defV6.draining.Load(), "whole-daemon drain must drain default OSPFv3")
	assert.Equal(t, uint16(ospflsdb.LSInfinity), routerLSAP2PMetric(t, defVRF.base, defRID))
	assert.Equal(t, uint16(ospflsdb.LSInfinity), routerLSAP2PMetric(t, defV6, defRID))
}

// TestOSPFLiveInstanceRetireRollbackAndRecreate drives the real OSPF SDK
// lifecycle over net.Pipe() to prove:
//   - Stage 1 Registration declares OperationSectionRetire on instanceRoot
//   - OnConfigOperationApply retires `blue` and withdraws `blue`'s Loc-RIB
//     routes BEFORE Zone 2 while keeping `default` and `red` intact
//   - OnConfigOperationRollback restores `blue` cleanly if the tx aborts
//   - Committing deletion and then re-adding `blue` (reusing table 1001) works
//     with zero leaks or errors.
//
// VALIDATES: spec-vrf-5-dynamic AC-1, AC-2, AC-3 (OSPF Phase 2 pre-teardown retire & rollback).
// PREVENTS: Zone 2 deleting VRFs before OSPF withdraws routes, or rollback leaving a deleted VRF un-restored.
func TestOSPFLiveInstanceRetireRollbackAndRecreate(t *testing.T) {
	installVRFRouterIDBackend(t, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	prevDefault, hadDefault := configredist.LookupConsumer(ni.DefaultTableID, ospfredistribute.ConsumerName)
	t.Cleanup(func() {
		if hadDefault {
			configredist.ReregisterConsumer(ni.DefaultTableID, prevDefault)
		}
	})

	pluginEnd, engineEnd := net.Pipe()
	var (
		regMu sync.Mutex
		regIn rpc.DeclareRegistrationInput
	)
	mux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	seen := make(chan string, 64)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case req, ok := <-mux.Requests():
				if !ok || req == nil {
					return
				}
				switch req.Method {
				case rpc.MethodDeclareRegistration:
					var in rpc.DeclareRegistrationInput
					_ = json.Unmarshal(req.Params, &in)
					regMu.Lock()
					regIn = in
					regMu.Unlock()
					_ = mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion})
				case rpc.MethodStateIncrement:
					_ = mux.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateOK, Value: 1})
				case rpc.MethodStateGet:
					_ = mux.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateAbsent})
				default:
					_ = mux.SendOK(ctx, req.ID)
				}
				select {
				case seen <- req.Method:
				default:
				}
			}
		}
	}()

	rtCh := make(chan *ospfRuntime, 1)
	done := make(chan struct{})
	go func() {
		runOSPFEngineWithOptions(pluginEnd, ospfRuntimeOptions{
			onRuntime: func(rt *ospfRuntime) {
				select {
				case rtCh <- rt:
				default:
				}
			},
		})
		close(done)
	}()
	t.Cleanup(func() {
		_ = mux.Close()
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("OSPF engine did not exit after transport close")
		}
	})

	waitMethod := func(want string) {
		t.Helper()
		for {
			select {
			case got := <-seen:
				if got == want {
					return
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s", want)
			}
		}
	}
	call := func(method string, payload any) {
		t.Helper()
		_, err := mux.CallRPC(ctx, method, payload)
		require.NoError(t, err)
	}

	defJSON, err := json.Marshal(map[string]any{"ospf": vrfBodyWithExport("1.1.1.1", "accept")})
	require.NoError(t, err)
	blueJSON, err := json.Marshal(map[string]any{"network": map[string]any{"instance": map[string]any{"blue": map[string]any{"ospf": vrfBodyWithExport("2.2.2.2", "accept")}}}})
	require.NoError(t, err)
	redJSON, err := json.Marshal(map[string]any{"network": map[string]any{"instance": map[string]any{"red": map[string]any{"ospf": vrfBodyWithExport("3.3.3.3", "accept")}}}})
	require.NoError(t, err)

	initial := []rpc.ConfigSection{
		{Root: Namespace, Data: string(defJSON)},
		{Root: instanceRoot, NetworkInstance: "blue", Table: 1001, Data: string(blueJSON)},
		{Root: instanceRoot, NetworkInstance: "red", Table: 1002, Data: string(redJSON)},
	}

	waitMethod(rpc.MethodDeclareRegistration)
	regMu.Lock()
	gotDecls := regIn.ConfigOperations
	regMu.Unlock()
	require.Contains(t, gotDecls, rpc.ConfigOperationDecl{
		Root:       instanceRoot,
		Decompose:  false,
		Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
	}, "Stage 1 must declare OperationSectionRetire on instanceRoot")

	call("ze-plugin-callback:configure", rpc.ConfigureInput{Sections: initial})
	waitMethod("ze-plugin-engine:declare-capabilities")
	call("ze-plugin-callback:share-registry", rpc.ShareRegistryInput{})
	waitMethod("ze-plugin-engine:ready")
	call(rpc.MethodRoutingActivate, struct{}{})

	var rt *ospfRuntime
	select {
	case rt = <-rtCh:
	case <-ctx.Done():
		t.Fatal("ospfRuntime was never initialized")
	}

	require.NotNil(t, rt.instance(ni.DefaultName))
	require.NotNil(t, rt.instance("blue"))
	require.NotNil(t, rt.instance("red"))

	// Seed a Loc-RIB route in default (254) and blue (1001).
	defLoc, err := locrib.DefaultTables().Table(ni.DefaultTableID)
	require.NoError(t, err)
	blueLoc, err := locrib.DefaultTables().Table(1001)
	require.NoError(t, err)
	defPfx := netip.MustParsePrefix("203.0.113.0/24")
	bluePfx := netip.MustParsePrefix("198.51.100.0/24")
	seedV4StubSPFTopology(t, rt.instance(ni.DefaultName).base, [4]byte{203, 0, 113, 0})
	seedV4StubSPFTopology(t, rt.instance("blue").base, [4]byte{198, 51, 100, 0})
	rt.instance(ni.DefaultName).base.spf.Run()
	rt.instance("blue").base.spf.Run()
	require.True(t, locRIBHasOSPFPrefix(defLoc, family.IPv4Unicast, defPfx))
	require.True(t, locRIBHasOSPFPrefix(blueLoc, family.IPv4Unicast, bluePfx))

	retireDiffs, err := json.Marshal([]rpc.ConfigDiffSection{{
		Root:            instanceRoot,
		NetworkInstance: "blue",
		Table:           1001,
		Removed:         "{}",
	}})
	require.NoError(t, err)
	retireOp := rpc.ConfigOperation{
		ID:    "section-retire-ospf",
		Owner: Namespace,
		Root:  instanceRoot,
		Type:  rpc.OperationSectionRetire,
		Verb:  rpc.VerbDestroy,
		Target: rpc.ResourceRef{
			Kind: rpc.ResourceNetworkInstance,
			Name: Namespace,
		},
		Params: rpc.ConfigOperationParams{Config: retireDiffs},
	}

	// 1. Pre-teardown retire withdraws blue's Loc-RIB route and removes blue's
	// runtime while keeping default and red intact.
	call("ze-plugin-callback:config-operation-apply", rpc.ConfigOperationApplyInput{
		TransactionID: "tx-rb",
		Operation:     retireOp,
	})
	assert.Nil(t, rt.instance("blue"), "blue must be retired in Phase 2 before Zone 2")
	assert.False(t, locRIBHasOSPFPrefix(blueLoc, family.IPv4Unicast, bluePfx), "blue route must be withdrawn before Zone 2")
	assert.NotNil(t, rt.instance(ni.DefaultName), "default must survive blue retire")
	assert.NotNil(t, rt.instance("red"), "red must survive blue retire")
	assert.True(t, locRIBHasOSPFPrefix(defLoc, family.IPv4Unicast, defPfx), "default route must remain intact")

	// 2. Rollback restores blue cleanly (even when ConfigApply never ran).
	call("ze-plugin-callback:config-operation-rollback", rpc.ConfigOperationRollbackInput{
		TransactionID: "tx-rb",
		Operations:    []rpc.ConfigOperation{retireOp},
	})
	require.NotNil(t, rt.instance("blue"), "blue must be restored on OperationSectionRetire rollback")
	assert.Equal(t, uint32(1001), rt.instance("blue").table)
	assert.NotNil(t, rt.instance(ni.DefaultName))
	assert.NotNil(t, rt.instance("red"))

	// 3. Full retire + config-apply deletion + commit + live recreate of blue (same table 1001).
	call("ze-plugin-callback:config-operation-apply", rpc.ConfigOperationApplyInput{
		TransactionID: "tx-del",
		Operation:     retireOp,
	})
	assert.Nil(t, rt.instance("blue"))

	withoutBlue := []rpc.ConfigSection{
		{Root: Namespace, Data: string(defJSON)},
		{Root: instanceRoot, NetworkInstance: "blue", Table: 1001, Data: "{}"},
		{Root: instanceRoot, NetworkInstance: "red", Table: 1002, Data: string(redJSON)},
	}
	call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: withoutBlue})
	call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{
		{Root: instanceRoot, NetworkInstance: "blue", Table: 1001, Removed: "{}"},
	}})
	call("ze-plugin-callback:config-committed", struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: "tx-del"})
	assert.Nil(t, rt.instance("blue"))
	assert.NotNil(t, rt.instance(ni.DefaultName))
	assert.NotNil(t, rt.instance("red"))

	// Recreate blue at table 1001.
	call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{Sections: initial})
	call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{Sections: []rpc.ConfigDiffSection{
		{Root: instanceRoot, NetworkInstance: "blue", Table: 1001, Added: string(blueJSON)},
	}})
	call("ze-plugin-callback:config-committed", struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: "tx-add"})
	require.NotNil(t, rt.instance("blue"), "recreated blue must start cleanly")
	assert.Equal(t, uint32(1001), rt.instance("blue").table)
}
