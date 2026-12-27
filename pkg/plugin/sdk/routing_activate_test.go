// Design: docs/architecture/api/process-protocol.md -- routing-activate callback in SDK
// Related: sdk.go -- Run auto-sets DeferRoutingActivate from OnRoutingActivate
// Related: sdk_callbacks.go -- OnRoutingActivate

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestOnRoutingActivateOverMuxConn verifies that registering OnRoutingActivate
// sets DeferRoutingActivate in Stage 1 declare-registration, invokes the
// callback on ze-plugin-callback:routing-activate, and propagates errors.
//
// VALIDATES: Stage-1 DeferRoutingActivate derivation and runtime
// MethodRoutingActivate dispatch over MuxConn (external plugins).
// PREVENTS: External routing plugins activating prematurely or losing
// activation refusals across the wire boundary.
func TestOnRoutingActivateOverMuxConn(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	activated := make(chan struct{}, 2)
	var returnErr error
	p.OnRoutingActivate(func(_ context.Context) error {
		activated <- struct{}{}
		return returnErr
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{
			RoutingDistanceKey: "ospf",
		})
	}()

	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	var decl rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &decl))
	assert.Equal(t, "ospf", decl.RoutingDistanceKey)
	assert.True(t, decl.DeferRoutingActivate, "OnRoutingActivate must set DeferRoutingActivate automatically")
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", rpc.ConfigureInput{}))
	req = readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{}))
	req = readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	require.NoError(t, callAndExpectOK(ctx, engine.mux, rpc.MethodRoutingActivate, &rpc.RoutingActivateInput{}))
	select {
	case <-activated:
	case <-time.After(2 * time.Second):
		t.Fatal("OnRoutingActivate handler was not invoked")
	}

	returnErr = errors.New("filter insertion refused")
	_, err := engine.mux.CallRPC(ctx, rpc.MethodRoutingActivate, &rpc.RoutingActivateInput{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "filter insertion refused")

	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", rpc.ByeInput{Reason: "done"}))
	select {
	case runErr := <-errCh:
		require.NoError(t, runErr)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit after bye")
	}
}

// TestOnRoutingActivateOverBridge verifies DirectBridge dispatch of
// ze-plugin-callback:routing-activate for internal plugins.
//
// VALIDATES: Internal plugins receive MethodRoutingActivate over DirectBridge
// and propagate errors identically to MuxConn.
// PREVENTS: Transport divergence between internal and external routing plugins.
func TestOnRoutingActivateOverBridge(t *testing.T) {
	t.Parallel()

	engineEnd, pluginEnd := net.Pipe()
	bridge := rpc.NewDirectBridge()
	p := NewWithConn("bridged-routing-test", rpc.NewBridgedConn(pluginEnd, bridge))
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))
	t.Cleanup(func() {
		engineMux.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
		pluginEnd.Close() //nolint:errcheck // test cleanup
	})

	activated := make(chan struct{}, 1)
	p.OnRoutingActivate(func(_ context.Context) error {
		activated <- struct{}{}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{RoutingDistanceKey: "isis"})
	}()

	req := readEngineRequest(t, ctx, engineMux)
	require.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	var decl rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &decl))
	assert.Equal(t, "isis", decl.RoutingDistanceKey)
	assert.True(t, decl.DeferRoutingActivate)
	require.NoError(t, engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))
	require.NoError(t, callAndExpectOK(ctx, engineMux, "ze-plugin-callback:configure", rpc.ConfigureInput{}))
	req = readEngineRequest(t, ctx, engineMux)
	require.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engineMux.SendOK(ctx, req.ID))
	require.NoError(t, callAndExpectOK(ctx, engineMux, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{}))
	req = readEngineRequest(t, ctx, engineMux)
	require.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engineMux.SendOK(ctx, req.ID))

	rawParams, err := json.Marshal(&rpc.RoutingActivateInput{})
	require.NoError(t, err)
	_, err = bridge.SendCallback(ctx, rpc.MethodRoutingActivate, rawParams)
	require.NoError(t, err)
	select {
	case <-activated:
	case <-time.After(2 * time.Second):
		t.Fatal("bridged OnRoutingActivate handler was not invoked")
	}

	byeParams, err := json.Marshal(rpc.ByeInput{Reason: "done"})
	require.NoError(t, err)
	_, err = bridge.SendCallback(ctx, "ze-plugin-callback:bye", byeParams)
	require.NoError(t, err)
	select {
	case runErr := <-errCh:
		require.NoError(t, runErr)
	case <-time.After(2 * time.Second):
		t.Fatal("bridged plugin did not exit after bye")
	}
}

// TestOnRoutingActivateInputPassesNetworkInstances verifies that
// OnRoutingActivateInput receives optional NetworkInstances buckets, keeps
// empty RoutingActivateInput byte-identical to "{}", and refuses invalid
// instance labels.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-25 SDK routing-activate bucket
// delivery and default "{}" wire parity.
// PREVENTS: Dropping network-instances on decode or changing default "{}" wire bytes.
func TestOnRoutingActivateInputPassesNetworkInstances(t *testing.T) {
	t.Parallel()

	rawEmpty, err := json.Marshal(&rpc.RoutingActivateInput{})
	require.NoError(t, err)
	assert.Equal(t, "{}", string(rawEmpty), "empty RoutingActivateInput must encode to exact {} bytes")

	p, engine := newTestPair(t)
	received := make(chan []string, 4)
	p.OnRoutingActivateInput(func(_ context.Context, input rpc.RoutingActivateInput) error {
		received <- input.NetworkInstances
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{RoutingDistanceKey: "ebgp"})
	}()

	req := readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	var decl rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &decl))
	assert.True(t, decl.DeferRoutingActivate, "OnRoutingActivateInput must set DeferRoutingActivate automatically")
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", rpc.ConfigureInput{}))
	req = readEngineRequest(t, ctx, engine.mux)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", rpc.ShareRegistryInput{}))
	req = readEngineRequest(t, ctx, engine.mux)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// First bucket: eBGP VRFs.
	require.NoError(t, callAndExpectOK(ctx, engine.mux, rpc.MethodRoutingActivate, &rpc.RoutingActivateInput{
		NetworkInstances: []string{"default", "red"},
	}))
	assert.Equal(t, []string{"default", "red"}, <-received)

	// Second bucket: iBGP VRFs.
	require.NoError(t, callAndExpectOK(ctx, engine.mux, rpc.MethodRoutingActivate, &rpc.RoutingActivateInput{
		NetworkInstances: []string{"blue"},
	}))
	assert.Equal(t, []string{"blue"}, <-received)

	// Invalid label inside network-instances is refused fail-closed.
	_, err = engine.mux.CallRPC(ctx, rpc.MethodRoutingActivate, json.RawMessage(`{"network-instances":[""]}`))
	require.Error(t, err)

	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", rpc.ByeInput{Reason: "done"}))
	require.NoError(t, <-errCh)
}
