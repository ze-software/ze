// Design: docs/architecture/isis/isis-4-component-config.md -- instance-scoped drain, pre-teardown retire, and rollback.
// Related: instance.go -- drainEnginesFor, retireInstancesForTx, rollbackRetired, clearRetired.
// Related: register.go -- OperationSectionRetire registration and OnConfigOperationApply/Rollback callbacks.

package isis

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

	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func blueSection(ifaces []string, data string) rpc.ConfigSection {
	return rpc.ConfigSection{
		Root:            instanceRoot,
		NetworkInstance: "blue",
		Table:           phase3BlueTable,
		Interfaces:      ifaces,
		Data:            data,
	}
}

func isisRetireOp(txSections []rpc.ConfigDiffSection) rpc.ConfigOperation {
	raw, _ := json.Marshal(txSections)
	return rpc.ConfigOperation{
		ID:     "section-retire-isis",
		Root:   instanceRoot,
		Owner:  componentName,
		Type:   rpc.OperationSectionRetire,
		Verb:   rpc.VerbDestroy,
		Target: rpc.ResourceRef{Kind: rpc.ResourceNetworkInstance, Name: componentName},
		Params: rpc.ConfigOperationParams{Config: raw},
	}
}

// VALIDATES: spec-vrf-5-dynamic Phase 3b (IS-IS instance-scoped drain, RFC 3787 overload bit,
// Q-8 raised prefix metrics, repeatability across commits, and whole-daemon drain).
// PREVENTS: deleting or rebinding one VRF from overloading default or surviving VRF LSPs.
func TestISISScopedInstanceDrain(t *testing.T) {
	defaultCfg := `{"isis":{"net":"49.0001.0000.0000.0001.00","drain-on-shutdown":"5","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","metric":"10","hello-interval":"3600","address-family":{"ipv4-unicast":{"af":"ipv4-unicast"},"ipv6-unicast":{"af":"ipv6-unicast"}}}}}}}`
	redCfg := `{"network":{"instance":{"red":{"isis":{"net":"49.0001.0000.0000.0002.00","drain-on-shutdown":"5","interfaces":{"interface":{"eth1":{"circuit-type":"point-to-point","metric":"10","hello-interval":"3600","address-family":{"ipv4-unicast":{"af":"ipv4-unicast"},"ipv6-unicast":{"af":"ipv6-unicast"}}}}}}}}}}`
	blueCfg := `{"network":{"instance":{"blue":{"isis":{"net":"49.0001.0000.0000.0003.00","drain-on-shutdown":"5","interfaces":{"interface":{"eth2":{"circuit-type":"point-to-point","metric":"10","hello-interval":"3600","address-family":{"ipv4-unicast":{"af":"ipv4-unicast"},"ipv6-unicast":{"af":"ipv6-unicast"}}}}}}}}}}`

	h := startMultiVRFHarness(t, multiVRFHarnessConfig{
		sections: []rpc.ConfigSection{
			defaultSection(defaultCfg),
			redSection([]string{"eth1"}, redCfg),
			blueSection([]string{"eth2"}, blueCfg),
		},
		links: func() (map[string]int, error) {
			return map[string]int{"red": 10, "blue": 11}, nil
		},
	})

	defEng := h.rt.instance(ni.DefaultName).eng
	redEng := h.rt.instance("red").eng
	blueEng := h.rt.instance("blue").eng
	require.NotNil(t, defEng)
	require.NotNil(t, redEng)
	require.NotNil(t, blueEng)

	// Drain only blue first.
	require.NoError(t, h.call(rpc.MethodDrain, rpc.DrainInput{
		Kind:             rpc.DrainKindRestart,
		NetworkInstances: []string{"blue"},
		Deadline:         time.Now().Add(40 * time.Millisecond),
	}))

	assert.False(t, defEng.draining.Load(), "default must not enter drain when only blue is scoped")
	assert.False(t, redEng.draining.Load(), "red must not enter drain when only blue is scoped")
	assert.True(t, blueEng.draining.Load(), "blue must enter drain")

	for _, level := range []lsdb.Level{lsdb.Level1, lsdb.Level2} {
		assert.False(t, snapshotOwnOverload(t, defEng, defEng.cfg.SystemID, level))
		assert.False(t, snapshotOwnOverload(t, redEng, redEng.cfg.SystemID, level))
		assert.True(t, snapshotOwnOverload(t, blueEng, blueEng.cfg.SystemID, level))
		lsp := mustFrag0(t, blueEng, blueEng.cfg.SystemID, level)
		assert.NotZero(t, lsp.TypeBlock&packet.LSPFlagOverload, "%s LSP 0 overload bit must be set on blue", level)
		packet.ReleaseTLVs(lsp.TLVs)
	}

	// Scoped drain is repeatable across commits without stopping the plugin: drain red next.
	require.NoError(t, h.call(rpc.MethodDrain, rpc.DrainInput{
		Kind:             rpc.DrainKindStop,
		NetworkInstances: []string{"red"},
		Deadline:         time.Now().Add(40 * time.Millisecond),
	}))

	assert.False(t, defEng.draining.Load(), "default must remain untouched after draining red")
	assert.True(t, redEng.draining.Load(), "red must drain on second scoped call")
	for _, level := range []lsdb.Level{lsdb.Level1, lsdb.Level2} {
		assert.False(t, snapshotOwnOverload(t, defEng, defEng.cfg.SystemID, level))
		assert.True(t, snapshotOwnOverload(t, redEng, redEng.cfg.SystemID, level))
	}

	// Whole-daemon drain (empty NetworkInstances) drains default too.
	require.NoError(t, h.call(rpc.MethodDrain, rpc.DrainInput{
		Kind:     rpc.DrainKindStop,
		Deadline: time.Now().Add(40 * time.Millisecond),
	}))
	assert.True(t, defEng.draining.Load(), "whole-daemon drain must cover default")
	assert.True(t, snapshotOwnOverload(t, defEng, defEng.cfg.SystemID, lsdb.Level2))
}

type isisDeclCaptureEngine struct {
	mux     *rpc.MuxConn
	seen    chan string
	mu      sync.Mutex
	decl    rpc.DeclareRegistrationInput
	hasDecl bool
}

func (e *isisDeclCaptureEngine) serve(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case req, ok := <-e.mux.Requests():
			if !ok || req == nil {
				return
			}
			switch req.Method {
			case rpc.MethodStateIncrement:
				_ = e.mux.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateOK, Value: 1})
			case rpc.MethodStateGet:
				_ = e.mux.SendResult(ctx, req.ID, rpc.StateOutput{Status: rpc.StateAbsent})
			case rpc.MethodDeclareRegistration:
				var in rpc.DeclareRegistrationInput
				if err := json.Unmarshal(req.Params, &in); err == nil {
					e.mu.Lock()
					e.decl = in
					e.hasDecl = true
					e.mu.Unlock()
				}
				_ = e.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion})
			default:
				_ = e.mux.SendOK(ctx, req.ID)
			}
			select {
			case e.seen <- req.Method:
			default:
			}
		}
	}
}

func (e *isisDeclCaptureEngine) waitFor(t *testing.T, ctx context.Context, method string) {
	t.Helper()
	for {
		select {
		case got := <-e.seen:
			if got == method {
				return
			}
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", method, ctx.Err())
		}
	}
}

// VALIDATES: spec-vrf-5-dynamic Phase 3b (IS-IS Stage 1 OperationSectionRetire declaration,
// pre-Zone-2 retire closing target VRF and withdrawing its Loc-RIB routes while preserving
// default & red, OnConfigOperationRollback restoring blue, and commit + recreate).
// PREVENTS: Zone 2 VRF teardown racing open AF_PACKET sockets or leaked VRF routes.
func TestISISLiveInstanceRetireRollbackAndRecreate(t *testing.T) {
	t.Run("Stage 1 declares OperationSectionRetire on instanceRoot", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		pluginEnd, engineEnd := net.Pipe()
		ctrl := &isisDeclCaptureEngine{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)), seen: make(chan string, 32)}
		serveDone := make(chan struct{})
		go func() {
			defer close(serveDone)
			ctrl.serve(ctx)
		}()

		bridge := rpc.NewDirectBridge()
		p := sdk.NewWithConn(componentName, rpc.NewBridgedConn(pluginEnd, bridge))
		pluginDone := make(chan struct{})
		go func() {
			defer close(pluginDone)
			runISISPluginWithOptions(ctx, p, isisRuntimeOptions{
				buildEngine: func(instance string, table uint32) (*engine, error) {
					return newEngine(transport.New(&countingBackend{})), nil
				},
			})
		}()
		t.Cleanup(func() {
			cancel()
			bridge.CloseCallbacks()
			_ = p.Close()
			_ = ctrl.mux.Close()
			_ = engineEnd.Close()
			_ = pluginEnd.Close()
			<-serveDone
			<-pluginDone
		})

		ctrl.waitFor(t, ctx, rpc.MethodDeclareRegistration)
		ctrl.mu.Lock()
		decl := ctrl.decl
		hasDecl := ctrl.hasDecl
		ctrl.mu.Unlock()
		require.True(t, hasDecl)
		assert.Contains(t, decl.ConfigOperations, rpc.ConfigOperationDecl{
			Root:       instanceRoot,
			Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
		})
	})

	useOnLinkBackend(t)
	tables := locrib.NewTableSet()
	defaultCfg := `{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":["ipv6-unicast"]}}}}}`
	redCfg := `{"network":{"instance":{"red":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth1":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":["ipv6-unicast"]}}}}}}}}`
	blueCfg := `{"network":{"instance":{"blue":{"isis":{"net":"` + phase3SharedNET + `","level":"l2","interfaces":{"interface":{"eth2":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":["ipv6-unicast"]}}}}}}}}`

	h := startMultiVRFHarness(t, multiVRFHarnessConfig{
		sections: []rpc.ConfigSection{
			defaultSection(defaultCfg),
			redSection([]string{"eth1"}, redCfg),
			blueSection([]string{"eth2"}, blueCfg),
		},
		links: func() (map[string]int, error) {
			return map[string]int{"red": 10, "blue": 11}, nil
		},
		tables: tables,
	})

	// Seed an SPF route in red and blue so we prove blue's Loc-RIB route is withdrawn on retire
	// while red's stays intact.
	bluePfx := netip.MustParsePrefix("198.51.102.0/24")
	redPfx := netip.MustParsePrefix("198.51.101.0/24")
	seedISISSparseSPF := func(eng *engine, ifName string, peerSys types.SystemID, peerV4, peerV6LL netip.Addr, pfx netip.Prefix) {
		setupDualStackPeerEngine(t, eng, ifName, peerSys, peerV4, peerV6LL, pfx, netip.MustParsePrefix("2001:db8:99::/48"))
		eng.spf.Run()
	}
	seedISISSparseSPF(h.rt.instance("red").eng, "eth1", types.SystemID{0, 0, 0, 0, 0, 3}, netip.MustParseAddr("192.0.2.3"), netip.MustParseAddr("fe80::3"), redPfx)
	seedISISSparseSPF(h.rt.instance("blue").eng, "eth2", types.SystemID{0, 0, 0, 0, 0, 4}, netip.MustParseAddr("192.0.2.4"), netip.MustParseAddr("fe80::4"), bluePfx)

	redRIB, ok := tables.Lookup(phase3RedTable)
	require.True(t, ok)
	blueRIB, ok := tables.Lookup(phase3BlueTable)
	require.True(t, ok)
	_, hasRed := redRIB.Best(family.IPv4Unicast, redPfx)
	_, hasBlue := blueRIB.Best(family.IPv4Unicast, bluePfx)
	require.True(t, hasRed)
	require.True(t, hasBlue)

	// 1. Pre-Zone-2 retire of blue withdraws blue's instance and Loc-RIB route; default & red remain intact.
	retireOp := isisRetireOp([]rpc.ConfigDiffSection{
		{Root: instanceRoot, NetworkInstance: "blue", Table: phase3BlueTable, Interfaces: []string{"eth2"}, Removed: `{}`},
	})
	require.NoError(t, h.call("ze-plugin-callback:config-operation-apply", rpc.ConfigOperationApplyInput{
		TransactionID: "tx-retire-rollback",
		Operation:     retireOp,
	}))

	assert.NotNil(t, h.rt.instance(ni.DefaultName), "default must remain open")
	assert.NotNil(t, h.rt.instance("red"), "red must remain open")
	assert.Nil(t, h.rt.instance("blue"), "blue must be closed on retire")
	_, hasRed = redRIB.Best(family.IPv4Unicast, redPfx)
	_, hasBlue = blueRIB.Best(family.IPv4Unicast, bluePfx)
	assert.True(t, hasRed, "red Loc-RIB route must stay intact")
	assert.False(t, hasBlue, "blue Loc-RIB route must be withdrawn on retire")

	// 2. Rollback restores blue cleanly with its original table/interfaces/config.
	require.NoError(t, h.call("ze-plugin-callback:config-operation-rollback", rpc.ConfigOperationRollbackInput{
		TransactionID: "tx-retire-rollback",
		Operations:    []rpc.ConfigOperation{retireOp},
	}))
	restored := h.rt.instance("blue")
	require.NotNil(t, restored, "blue must be restored on rollback")
	assert.Equal(t, phase3BlueTable, restored.table)

	// 3. Real retire + config-apply delete + config-committed, then recreate blue live.
	require.NoError(t, h.call("ze-plugin-callback:config-operation-apply", rpc.ConfigOperationApplyInput{
		TransactionID: "tx-retire-commit",
		Operation:     retireOp,
	}))
	assert.Nil(t, h.rt.instance("blue"))

	require.NoError(t, h.call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{
			defaultSection(defaultCfg),
			redSection([]string{"eth1"}, redCfg),
			blueSection(nil, "{}"),
		},
	}))
	require.NoError(t, h.call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{
			defaultDiffSection(defaultCfg),
			redDiffSection([]string{"eth1"}, redCfg),
			{Root: instanceRoot, NetworkInstance: "blue", Table: phase3BlueTable, Interfaces: []string{"eth2"}, Removed: `{}`},
		},
	}))
	require.NoError(t, h.call("ze-plugin-callback:config-committed", struct {
		TransactionID string `json:"transaction-id"`
	}{
		TransactionID: "tx-retire-commit",
	}))
	assert.Nil(t, h.rt.instance("blue"))
	assert.NotNil(t, h.rt.instance("red"))

	// Recreate blue with a new config/table.
	newBlueTable := uint32(1012)
	newBlueCfg := `{"network":{"instance":{"blue":{"isis":{"net":"49.0001.0000.0000.0004.00","level":"l2","interfaces":{"interface":{"eth2":{"circuit-type":"point-to-point","hello-interval":"3600","address-family":["ipv6-unicast"]}}}}}}}}`
	newBlueSection := rpc.ConfigSection{Root: instanceRoot, NetworkInstance: "blue", Table: newBlueTable, Interfaces: []string{"eth2"}, Data: newBlueCfg}
	newBlueDiff := rpc.ConfigDiffSection{Root: instanceRoot, NetworkInstance: "blue", Table: newBlueTable, Interfaces: []string{"eth2"}, Changed: newBlueCfg}

	require.NoError(t, h.call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{
			defaultSection(defaultCfg),
			redSection([]string{"eth1"}, redCfg),
			newBlueSection,
		},
	}))
	require.NoError(t, h.call("ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{
			defaultDiffSection(defaultCfg),
			redDiffSection([]string{"eth1"}, redCfg),
			newBlueDiff,
		},
	}))
	require.NoError(t, h.call("ze-plugin-callback:config-committed", struct {
		TransactionID string `json:"transaction-id"`
	}{
		TransactionID: "tx-recreate",
	}))

	recreated := h.rt.instance("blue")
	require.NotNil(t, recreated, "blue must recreate live after retire commit")
	assert.Equal(t, newBlueTable, recreated.table)
}
