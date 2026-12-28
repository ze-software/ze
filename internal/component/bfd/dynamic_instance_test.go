// Design: docs/architecture/bfd.md -- pre-teardown AdminDown flush, vrffollow retire, and rollback.
// Related: bfd.go -- retireInstancesForTx, rollbackRetired, clearRetired, ConfigOperations.
// Related: register.go -- ConfigReads declaration for network instance changes.
// Related: reopen.go -- retireInstanceLoop.

package bfd

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func bfdRetireOp(sections []rpc.ConfigDiffSection) rpc.ConfigOperation {
	raw, _ := json.Marshal(sections)
	return rpc.ConfigOperation{
		ID:     "section-retire-bfd",
		Root:   configRoot,
		Owner:  "bfd",
		Type:   rpc.OperationSectionRetire,
		Verb:   rpc.VerbDestroy,
		Target: rpc.ResourceRef{Kind: rpc.ResourceNetworkInstance, Name: "bfd"},
		Params: rpc.ConfigOperationParams{Config: raw},
	}
}

type bfdControlEngine struct {
	mux     *rpc.MuxConn
	seen    chan string
	mu      sync.Mutex
	decl    rpc.DeclareRegistrationInput
	hasDecl bool
}

func (e *bfdControlEngine) serve(ctx context.Context) {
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

func (e *bfdControlEngine) waitFor(t *testing.T, ctx context.Context, method string) {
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

func (e *bfdControlEngine) call(t *testing.T, ctx context.Context, method string, input any) {
	t.Helper()
	raw, err := e.mux.CallRPC(ctx, method, input)
	require.NoError(t, err, "%s call", method)
	if len(raw) == 0 {
		return
	}
	var out struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &out), "%s answer %s", method, raw)
	require.NotEqual(t, rpc.StatusError, out.Status, "%s refused: %s", method, out.Error)
}

func drainInboundAdminDown(far *transport.Loopback) bool {
	found := false
	for {
		select {
		case msg := <-far.RX():
			ctrl, _, err := packet.ParseControl(msg.Bytes)
			if err == nil && ctrl.State == packet.StateAdminDown && ctrl.Diag == packet.DiagAdminDown {
				found = true
			}
			msg.Release()
		default:
			return found
		}
	}
}

// VALIDATES: spec-vrf-5-dynamic Phase 3b (bfd registry declares ConfigReads on network so
// table-id rebinds re-apply pinned sessions even when bfd config text is unchanged).
// PREVENTS: a table-id change silently leaving BFD without a post-teardown OnConfigApply.
func TestBFDRegistryConfigReadsIncludesNetwork(t *testing.T) {
	reg := registry.LookupWithoutYANG("bfd")
	require.NotNil(t, reg, "bfd plugin registration must exist")
	assert.True(t, slices.Contains(reg.ConfigReads, ni.ConfigRoot),
		"bfd ConfigReads = %v, want %q included", reg.ConfigReads, ni.ConfigRoot)
}

// VALIDATES: spec-vrf-5-dynamic Phase 3b (retireInstancesForTx flushes AdminDown on target VRF
// loops, unregisters vrffollow device watches, stops target loops, drops target pinned entries,
// preserves default and surviving VRFs, and restores cleanly on rollback).
// PREVENTS: Zone 2 VRF deletion closing sockets before peers see AdminDown, leaving stale
// vrffollow bindings, or tearing down default / surviving VRF sessions.
func TestBFDPreTeardownRetireFlushesAdminDownAndRollback(t *testing.T) {
	state := newRuntimeState()
	indexes := map[string]int{"red": 7, "blue": 8}
	far := make(map[loopKey]*transport.Loopback)
	state.linkIndexes = func() (map[string]int, error) { return indexes, nil }
	state.newSockets = func(key loopKey, _ string, _ bool) (control, echo transport.Transport) {
		near, peer := transport.Pair(key.mode, netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.7"))
		far[key] = peer
		return near, nil
	}
	t.Cleanup(func() {
		runtimeStateGuard.Lock()
		defer runtimeStateGuard.Unlock()
		state.stopAll()
	})

	cfgJSON := `{"bfd":{"enabled":"true","multi-hop-session":{` +
		`"192.0.2.10":{"local":"192.0.2.1"},` +
		`"192.0.2.7":{"local":"192.0.2.1","network-instance":"red"},` +
		`"192.0.2.8":{"local":"192.0.2.1","network-instance":"blue"}` +
		`}}}`
	cfg, err := parseSections([]sdk.ConfigSection{{Root: configRoot, Data: cfgJSON}})
	require.NoError(t, err)

	runtimeStateGuard.Lock()
	applyErr := state.applyConfig(cfg)
	loopsLen := len(state.loops)
	pinnedLen := len(state.pinned)
	redDevice := state.loopDevices[loopKey{vrf: "red", mode: api.MultiHop}]
	blueDevice := state.loopDevices[loopKey{vrf: "blue", mode: api.MultiHop}]
	runtimeStateGuard.Unlock()

	require.NoError(t, applyErr)
	require.Equal(t, 3, loopsLen, "default, red, and blue loops must be active")
	require.Equal(t, 3, pinnedLen, "all 3 pinned sessions must be active")
	require.Equal(t, "red", redDevice, "red must register vrffollow device")
	require.Equal(t, "blue", blueDevice, "blue must register vrffollow device")

	blueKey := loopKey{vrf: "blue", mode: api.MultiHop}
	redKey := loopKey{vrf: "red", mode: api.MultiHop}
	defKey := loopKey{vrf: api.DefaultVRF, mode: api.MultiHop}
	blueFar := far[blueKey]
	require.NotNil(t, blueFar)
	drainInboundAdminDown(blueFar)

	// Retire only blue.
	runtimeStateGuard.Lock()
	state.retireInstancesForTx("tx-bfd-1", []string{"blue"})
	_, hasBlueLoop := state.loops[blueKey]
	_, hasRedLoop := state.loops[redKey]
	_, hasDefLoop := state.loops[defKey]
	_, hasBlueDevice := state.loopDevices[blueKey]
	_, hasRedDevice := state.loopDevices[redKey]
	bluePinnedCount := 0
	for k := range state.pinned {
		if k.VRF == "blue" {
			bluePinnedCount++
		}
	}
	pinnedCount := len(state.pinned)
	runtimeStateGuard.Unlock()

	assert.False(t, hasBlueLoop, "blue loop must stop and be forgotten on retire")
	assert.True(t, hasRedLoop, "red loop must remain open")
	assert.True(t, hasDefLoop, "default loop must remain open")
	assert.False(t, hasBlueDevice, "blue vrffollow device watch must be cleared")
	assert.True(t, hasRedDevice, "red vrffollow device watch must remain")
	assert.Zero(t, bluePinnedCount, "blue pinned handles must be dropped")
	assert.Equal(t, 2, pinnedCount, "default and red pinned handles must stay intact")
	assert.True(t, drainInboundAdminDown(blueFar), "retire must synchronously flush AdminDown on blue before stopping its loop")

	// Rollback when OnConfigApply has not run restores blue's pinned session and loop.
	runtimeStateGuard.Lock()
	rbErr := state.rollbackRetired("tx-bfd-1")
	_, hasBlueLoop = state.loops[blueKey]
	_, hasBlueDevice = state.loopDevices[blueKey]
	pinnedAfterRollback := len(state.pinned)
	retiredLen := len(state.retired)
	runtimeStateGuard.Unlock()

	require.NoError(t, rbErr)
	assert.True(t, hasBlueLoop, "blue loop must be restored on rollback")
	assert.True(t, hasBlueDevice, "blue vrffollow device watch must be restored on rollback")
	assert.Equal(t, 3, pinnedAfterRollback, "all 3 pinned sessions must exist after rollback")
	assert.Zero(t, retiredLen, "retired snapshot must be cleared after rollback")
}

// VALIDATES: spec-vrf-5-dynamic Phase 3b (Stage 1 declares OperationSectionRetire on configRoot
// and OnConfigOperationApply / OnConfigOperationRollback RPC callbacks are wired cleanly).
// PREVENTS: Stage 1 missing OperationSectionRetire on BFD or rollback refusing retired ops.
func TestBFDSectionRetireStage1AndCallbacks(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	pluginEnd, engineEnd := net.Pipe()
	ctrl := &bfdControlEngine{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)), seen: make(chan string, 64)}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		ctrl.serve(ctx)
	}()

	pluginDone := make(chan int, 1)
	go func() {
		pluginDone <- runBFDPlugin(pluginEnd)
	}()

	t.Cleanup(func() {
		cancel()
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
		Root:       configRoot,
		Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
	})

	disabledCfg := rpc.ConfigSection{Root: configRoot, Data: `{"bfd":{"enabled":"false"}}`}
	ctrl.call(t, ctx, "ze-plugin-callback:configure", rpc.ConfigureInput{Sections: []rpc.ConfigSection{disabledCfg}})
	ctrl.waitFor(t, ctx, "ze-plugin-engine:declare-capabilities")
	ctrl.call(t, ctx, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{})
	ctrl.waitFor(t, ctx, "ze-plugin-engine:ready")

	retireOp := bfdRetireOp([]rpc.ConfigDiffSection{
		{Root: configRoot, NetworkInstance: "blue", Table: 1002, Removed: `{}`},
	})
	ctrl.call(t, ctx, "ze-plugin-callback:config-operation-apply", rpc.ConfigOperationApplyInput{
		TransactionID: "tx-bfd-rpc",
		Operation:     retireOp,
	})
	ctrl.call(t, ctx, "ze-plugin-callback:config-operation-rollback", rpc.ConfigOperationRollbackInput{
		TransactionID: "tx-bfd-rpc",
		Operations:    []rpc.ConfigOperation{retireOp},
	})
}
