// Design: docs/architecture/static-routes.md -- pre-teardown section retire and rollback for dynamic network instances.
// Related: inject.go -- retireInstancesForTx, rollbackRetired, clearRetired.
// Related: register.go -- OperationSectionRetire registration and OnConfigOperationApply/Rollback callbacks.

package static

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
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func staticRetireOp(sections []rpc.ConfigDiffSection) rpc.ConfigOperation {
	raw, _ := json.Marshal(sections)
	return rpc.ConfigOperation{
		ID:     "section-retire-static",
		Root:   instanceRoot,
		Owner:  pluginName,
		Type:   rpc.OperationSectionRetire,
		Verb:   rpc.VerbDestroy,
		Target: rpc.ResourceRef{Kind: rpc.ResourceNetworkInstance, Name: pluginName},
		Params: rpc.ConfigOperationParams{Config: raw},
	}
}

type staticControlEngine struct {
	mux     *rpc.MuxConn
	seen    chan string
	mu      sync.Mutex
	decl    rpc.DeclareRegistrationInput
	hasDecl bool
}

func (e *staticControlEngine) serve(ctx context.Context) {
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

func (e *staticControlEngine) waitFor(t *testing.T, ctx context.Context, method string) {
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

func (e *staticControlEngine) call(t *testing.T, ctx context.Context, method string, input any) {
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

// VALIDATES: spec-vrf-5-dynamic Phase 3b (static routeManager pre-Zone-2 retire withdraws target
// instance Loc-RIB routes, releases BFD sessions, drops rm.opened[table], leaves default & surviving
// instances untouched, and restores cleanly on rollback).
// PREVENTS: Zone 2 VRF teardown leaving stale Loc-RIB paths, open table stores, or unreleased BFD
// sessions for a deleted or rebound network instance.
func TestStaticRouteManagerRetireAndRollback(t *testing.T) {
	tables := locrib.NewTableSet()
	rm := newRouteManager(&mockStaticBackend{})
	rm.setLocRIB(tables.Main(), nil)
	rm.setInstanceStores(localInstanceStores(tables))
	svc := &recordingBFDService{}
	rm.setBFD(svc)
	t.Cleanup(rm.shutdown)

	peerDef := netip.MustParseAddr("192.0.2.1")
	peerRed := netip.MustParseAddr("192.0.2.2")
	peerBlue := netip.MustParseAddr("192.0.2.3")
	pfxDef := netip.MustParsePrefix("10.254.0.0/24")
	pfxRed := netip.MustParsePrefix("10.101.0.0/24")
	pfxBlue := netip.MustParsePrefix("10.102.0.0/24")

	require.NoError(t, rm.applyRoutes([]staticRoute{
		{
			Prefix:   pfxDef,
			Action:   actionForward,
			NextHops: []nextHop{{Address: peerDef, Weight: 1, BFDEnabled: true}},
		},
		{
			Prefix:          pfxRed,
			Table:           1001,
			TableName:       "red",
			NetworkInstance: "red",
			Action:          actionForward,
			NextHops:        []nextHop{{Address: peerRed, Weight: 1, BFDEnabled: true}},
		},
		{
			Prefix:          pfxBlue,
			Table:           1002,
			TableName:       "blue",
			NetworkInstance: "blue",
			Action:          actionForward,
			NextHops:        []nextHop{{Address: peerBlue, Weight: 1, BFDEnabled: true}},
		},
	}))

	redRIB, ok := tables.Lookup(1001)
	require.True(t, ok)
	blueRIB, ok := tables.Lookup(1002)
	require.True(t, ok)
	_, hasDef := tables.Main().Best(family.IPv4Unicast, pfxDef)
	_, hasRed := redRIB.Best(family.IPv4Unicast, pfxRed)
	_, hasBlue := blueRIB.Best(family.IPv4Unicast, pfxBlue)
	require.True(t, hasDef)
	require.True(t, hasRed)
	require.True(t, hasBlue)

	svc.mu.Lock()
	ensureBefore := len(svc.handles)
	releasedBefore := len(svc.released)
	svc.mu.Unlock()
	require.Equal(t, 3, ensureBefore)
	require.Equal(t, 0, releasedBefore)

	// Retire only blue.
	rm.retireInstancesForTx("tx-1", []retiredInstanceTarget{{name: "blue", table: 1002}})

	_, hasDef = tables.Main().Best(family.IPv4Unicast, pfxDef)
	_, hasRed = redRIB.Best(family.IPv4Unicast, pfxRed)
	_, hasBlue = blueRIB.Best(family.IPv4Unicast, pfxBlue)
	assert.True(t, hasDef, "default Loc-RIB route must stay installed")
	assert.True(t, hasRed, "red Loc-RIB route must stay installed")
	assert.False(t, hasBlue, "blue Loc-RIB route must be withdrawn on retire")

	rm.mu.Lock()
	_, blueOpened := rm.opened[1002]
	_, redOpened := rm.opened[1001]
	rm.mu.Unlock()
	assert.False(t, blueOpened, "rm.opened[1002] must be dropped on retire")
	assert.True(t, redOpened, "rm.opened[1001] must stay open")

	svc.mu.Lock()
	releasedAfterRetire := len(svc.released)
	svc.mu.Unlock()
	assert.Equal(t, 1, releasedAfterRetire, "only blue's BFD session must be released on retire")

	// Rollback restores blue's route, re-opens table 1002, and re-ensures its BFD session.
	rm.rollbackRetired("tx-1")
	_, hasBlue = blueRIB.Best(family.IPv4Unicast, pfxBlue)
	assert.True(t, hasBlue, "blue Loc-RIB route must be restored on rollback")

	rm.mu.Lock()
	_, blueOpened = rm.opened[1002]
	hasSnap := len(rm.retired) > 0
	rm.mu.Unlock()
	assert.True(t, blueOpened, "rm.opened[1002] must be re-opened on rollback")
	assert.False(t, hasSnap, "retired snapshot must be cleared after rollback")

	svc.mu.Lock()
	ensureAfterRollback := len(svc.handles)
	svc.mu.Unlock()
	assert.Equal(t, 4, ensureAfterRollback, "rollback must re-ensure blue's BFD session")
}

// VALIDATES: spec-vrf-5-dynamic Phase 3b (Stage 1 declares OperationSectionRetire on instanceRoot,
// OnConfigOperationApply withdraws retired instance routes, OnConfigOperationRollback restores them,
// and committed delete + live recreate works end-to-end).
// PREVENTS: Stage 1 missing OperationSectionRetire or pre-teardown retire leaking routes into recreated VRF tables.
func TestStaticSectionRetireRollbackAndRecreate(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	tables := locrib.NewTableSet()
	pluginEnd, engineEnd := net.Pipe()
	ctrl := &staticControlEngine{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)), seen: make(chan string, 64)}
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		ctrl.serve(ctx)
	}()

	pluginDone := make(chan int, 1)
	go func() {
		pluginDone <- runStaticPluginWithStores(ctx, pluginEnd, tables.Main, func() *locrib.TableSet { return tables })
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
		Root:       instanceRoot,
		Operations: []rpc.ConfigOperationType{rpc.OperationSectionRetire},
	})

	defaultSec := rpc.ConfigSection{Root: pluginName, Data: `{"static":{"table":{"default":{"route":{"10.254.0.0/24":{"blackhole":{}}}}}}}`}
	redSec := instanceSection("red", 1001, `"10.101.0.0/24":{"next":{"hop":{"192.0.2.2":{}}}}`)
	blueSec := instanceSection("blue", 1002, `"10.102.0.0/24":{"next":{"hop":{"192.0.2.3":{}}}}`)

	ctrl.call(t, ctx, "ze-plugin-callback:configure", rpc.ConfigureInput{
		Sections: []rpc.ConfigSection{defaultSec, redSec, blueSec},
	})
	ctrl.waitFor(t, ctx, "ze-plugin-engine:declare-capabilities")
	ctrl.call(t, ctx, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{})
	ctrl.waitFor(t, ctx, "ze-plugin-engine:ready")
	ctrl.call(t, ctx, rpc.MethodRoutingActivate, struct{}{})

	redRIB, ok := tables.Lookup(1001)
	require.True(t, ok)
	blueRIB, ok := tables.Lookup(1002)
	require.True(t, ok)

	pfxDef := netip.MustParsePrefix("10.254.0.0/24")
	pfxRed := netip.MustParsePrefix("10.101.0.0/24")
	pfxBlue := netip.MustParsePrefix("10.102.0.0/24")

	_, hasDef := tables.Main().Best(family.IPv4Unicast, pfxDef)
	_, hasRed := redRIB.Best(family.IPv4Unicast, pfxRed)
	_, hasBlue := blueRIB.Best(family.IPv4Unicast, pfxBlue)
	require.True(t, hasDef)
	require.True(t, hasRed)
	require.True(t, hasBlue)

	// 1. OperationSectionRetire for blue + rollback restores blue while keeping default & red untouched.
	retireOp := staticRetireOp([]rpc.ConfigDiffSection{
		{Root: instanceRoot, NetworkInstance: "blue", Table: 1002, Removed: `{}`},
	})
	ctrl.call(t, ctx, "ze-plugin-callback:config-operation-apply", rpc.ConfigOperationApplyInput{
		TransactionID: "tx-static-rollback",
		Operation:     retireOp,
	})
	_, hasDef = tables.Main().Best(family.IPv4Unicast, pfxDef)
	_, hasRed = redRIB.Best(family.IPv4Unicast, pfxRed)
	_, hasBlue = blueRIB.Best(family.IPv4Unicast, pfxBlue)
	assert.True(t, hasDef)
	assert.True(t, hasRed)
	assert.False(t, hasBlue, "blue static route must withdraw on OperationSectionRetire")

	ctrl.call(t, ctx, "ze-plugin-callback:config-operation-rollback", rpc.ConfigOperationRollbackInput{
		TransactionID: "tx-static-rollback",
		Operations:    []rpc.ConfigOperation{retireOp},
	})
	_, hasBlue = blueRIB.Best(family.IPv4Unicast, pfxBlue)
	assert.True(t, hasBlue, "blue static route must restore on OperationSectionRollback")

	// 2. Real commit deleting blue, followed by recreating blue with a new table 1012.
	ctrl.call(t, ctx, "ze-plugin-callback:config-operation-apply", rpc.ConfigOperationApplyInput{
		TransactionID: "tx-static-commit",
		Operation:     retireOp,
	})
	ctrl.call(t, ctx, "ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{defaultSec, redSec, instanceSection("blue", 1002, "")},
	})
	ctrl.call(t, ctx, "ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{
			{Root: instanceRoot, NetworkInstance: "blue", Table: 1002, Removed: `{}`},
		},
	})
	ctrl.call(t, ctx, "ze-plugin-callback:config-committed", struct {
		TransactionID string `json:"transaction-id"`
	}{
		TransactionID: "tx-static-commit",
	})

	_, hasBlue = blueRIB.Best(family.IPv4Unicast, pfxBlue)
	assert.False(t, hasBlue)
	_, hasRed = redRIB.Best(family.IPv4Unicast, pfxRed)
	assert.True(t, hasRed)

	// Recreate blue in new table 1012.
	newBlueSec := instanceSection("blue", 1012, `"10.112.0.0/24":{"next":{"hop":{"192.0.2.4":{}}}}`)
	ctrl.call(t, ctx, "ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{defaultSec, redSec, newBlueSec},
	})
	ctrl.call(t, ctx, "ze-plugin-callback:config-apply", rpc.ConfigApplyInput{
		Sections: []rpc.ConfigDiffSection{
			{Root: instanceRoot, NetworkInstance: "blue", Table: 1012, Added: newBlueSec.Data},
		},
	})
	ctrl.call(t, ctx, "ze-plugin-callback:config-committed", struct {
		TransactionID string `json:"transaction-id"`
	}{
		TransactionID: "tx-static-recreate",
	})

	newBlueRIB, ok := tables.Lookup(1012)
	require.True(t, ok, "table 1012 Loc-RIB must exist after live recreate")
	_, hasNewBlue := newBlueRIB.Best(family.IPv4Unicast, netip.MustParsePrefix("10.112.0.0/24"))
	assert.True(t, hasNewBlue, "recreated blue static route must install into new table 1012")
}
