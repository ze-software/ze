package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// engineSide wraps a MuxConn for the engine's perspective on a single connection.
// Uses MuxConn for bidirectional RPC: reads plugin requests via Requests(),
// sends engine callbacks via CallRPC.
type engineSide struct {
	mux *rpc.MuxConn
}

// awaitCanceledLoop joins the SDK loop after cancellation. These tests
// check the callback result, so the loop's exit error is diagnostic only.
func awaitCanceledLoop(t *testing.T, done <-chan error) {
	t.Helper()
	if err := <-done; err != nil {
		t.Logf("SDK loop returned after cancellation: %v", err)
	}
}

// newTestPair creates a connected plugin SDK + engine side using a single net.Pipe.
// Returns the SDK plugin and the engine-side MuxConn helper.
func newTestPair(t *testing.T) (*Plugin, *engineSide) {
	t.Helper()

	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() {
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})

	p := NewWithConn("test-plugin", pluginEnd)

	engineConn := rpc.NewConn(engineEnd, engineEnd)
	engineMux := rpc.NewMuxConn(engineConn)
	t.Cleanup(func() {
		engineMux.Close() //nolint:errcheck // test cleanup
	})

	return p, &engineSide{mux: engineMux}
}

// TestPlugin_IsInternal verifies IsInternal reflects exactly whether conn
// carries a DirectBridge (rpc.Bridger), the same discovery NewWithConn itself
// uses -- a plain net.Pipe() end (external-style transport in this test) is
// not internal; rpc.NewBridgedConn (what process.go's startInternal wraps
// the pipe with) is.
//
// VALIDATES: plugins that call another in-process package's functions
// directly (bypassing DirectBridge) can reliably detect whether they are
// actually running in-process before doing so.
// PREVENTS: a plugin silently treating a forked-subprocess conn as in-process.
func TestPlugin_IsInternal(t *testing.T) {
	t.Parallel()

	t.Run("plain conn is not internal", func(t *testing.T) {
		t.Parallel()
		pluginEnd, engineEnd := net.Pipe()
		t.Cleanup(func() {
			pluginEnd.Close() //nolint:errcheck // test cleanup
			engineEnd.Close() //nolint:errcheck // test cleanup
		})
		p := NewWithConn("test-external", pluginEnd)
		if p.IsInternal() {
			t.Fatal("IsInternal() = true for a plain (non-bridged) conn, want false")
		}
	})

	t.Run("bridged conn is internal", func(t *testing.T) {
		t.Parallel()
		bridge := rpc.NewDirectBridge()
		pluginEnd, engineEnd := net.Pipe()
		t.Cleanup(func() {
			pluginEnd.Close() //nolint:errcheck // test cleanup
			engineEnd.Close() //nolint:errcheck // test cleanup
		})
		p := NewWithConn("test-internal", rpc.NewBridgedConn(pluginEnd, bridge))
		if !p.IsInternal() {
			t.Fatal("IsInternal() = false for a bridged conn, want true")
		}
	})
}

// callAndExpectOK sends an RPC request and expects a successful response.
// CallRPC returns RPC errors as Go errors, so this just forwards the error.
func callAndExpectOK(ctx context.Context, mux *rpc.MuxConn, method string, params any) error {
	_, err := mux.CallRPC(ctx, method, params)
	return err
}

// readEngineRequest reads the next plugin-to-engine request from the MuxConn.
func readEngineRequest(t *testing.T, ctx context.Context, mux *rpc.MuxConn) *rpc.Request {
	t.Helper()
	select {
	case req := <-mux.Requests():
		return req
	case <-ctx.Done():
		t.Fatal("timed out waiting for plugin request")
		return nil
	}
}

// TestSDKStartup verifies the full 5-stage startup protocol via SDK.
//
// VALIDATES: SDK handles all 5 startup stages correctly.
// PREVENTS: Protocol violation during startup sequence.
func TestSDKStartup(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	// Configure SDK
	reg := Registration{
		Families: []FamilyDecl{
			{Name: "ipv4/unicast", Mode: "both"},
		},
		Commands: []CommandDecl{
			{Name: "show-routes"},
		},
		WantsConfig: []string{"bgp"},
	}

	configReceived := make(chan []ConfigSection, 1)
	registryReceived := make(chan []RegistryCommand, 1)

	p.OnConfigure(func(sections []ConfigSection) error {
		configReceived <- sections
		return nil
	})
	p.OnShareRegistry(func(commands []RegistryCommand) {
		registryReceived <- commands
	})

	// Run plugin in background
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &reg)
	}()

	// === Stage 1: Engine reads declare-registration ===
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)

	var regInput Registration
	require.NoError(t, json.Unmarshal(req.Params, &regInput))
	assert.Equal(t, 1, len(regInput.Families))
	assert.Equal(t, "ipv4/unicast", regInput.Families[0].Name)
	assert.Equal(t, 1, len(regInput.Commands))
	assert.Equal(t, []string{"bgp"}, regInput.WantsConfig)

	// Respond
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// === Stage 2: Engine sends configure ===
	sections := []ConfigSection{
		{Root: "bgp", Data: `{"router-id":"1.2.3.4"}`},
	}
	configInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{Sections: sections}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", configInput))

	// Verify callback was called
	select {
	case got := <-configReceived:
		assert.Equal(t, 1, len(got))
		assert.Equal(t, "bgp", got[0].Root)
	case <-time.After(time.Second):
		t.Fatal("configure callback not called")
	}

	// === Stage 3: Engine reads declare-capabilities ===
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// === Stage 4: Engine sends share-registry ===
	commands := []RegistryCommand{
		{Name: "show-routes", Plugin: "test-plugin", Encoding: "text"},
	}
	registryInput := struct {
		Commands []RegistryCommand `json:"commands"`
	}{Commands: commands}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", registryInput))

	select {
	case got := <-registryReceived:
		assert.Equal(t, 1, len(got))
		assert.Equal(t, "show-routes", got[0].Name)
	case <-time.After(time.Second):
		t.Fatal("share-registry callback not called")
	}

	// === Stage 5: Engine reads ready ===
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// === Shutdown: Engine sends bye ===
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "test-complete"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	// Plugin should exit cleanly
	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit after bye")
	}
}

// TestSDKEventDelivery verifies event delivery via SDK callbacks.
//
// VALIDATES: Events delivered via callback are forwarded to handler.
// PREVENTS: Events lost during runtime.
func TestSDKEventDelivery(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	eventReceived := make(chan string, 1)
	p.OnEvent(func(event string) error {
		eventReceived <- event
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	// Complete startup (stages 1-5)
	completeStartup(t, ctx, engine)

	// === Runtime: deliver event ===
	eventJSON := `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`
	eventInput := struct {
		Event string `json:"event"`
	}{Event: eventJSON}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", eventInput))

	select {
	case got := <-eventReceived:
		assert.Equal(t, eventJSON, got)
	case <-time.After(time.Second):
		t.Fatal("event callback not called")
	}

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKByeCallback verifies bye callback is invoked.
//
// VALIDATES: Bye reason is forwarded to handler.
// PREVENTS: Shutdown reason lost.
func TestSDKByeCallback(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	byeReason := make(chan string, 1)
	p.OnBye(func(reason string) error {
		byeReason <- reason
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send bye
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "shutdown"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case reason := <-byeReason:
		assert.Equal(t, "shutdown", reason)
	case <-time.After(time.Second):
		t.Fatal("bye callback not called")
	}

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// completeStartup runs through all 5 startup stages from the engine side.
func completeStartup(t *testing.T, ctx context.Context, engine *engineSide) {
	t.Helper()

	// Stage 1: read and respond to declare-registration
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Stage 2: send configure
	configInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", configInput))

	// Stage 3: read and respond to declare-capabilities
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// Stage 4: send share-registry
	registryInput := struct {
		Commands []RegistryCommand `json:"commands"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", registryInput))

	// Stage 5: read and respond to ready
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
}

// TestSDKEncodeNLRI verifies encode-nlri dispatch in the event loop.
//
// VALIDATES: Engine can request NLRI encoding and receive hex result.
// PREVENTS: encode-nlri rejected as unknown method during runtime.
func TestSDKEncodeNLRI(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	p.OnEncodeNLRI(func(family string, args []string) (string, error) {
		return "180a0000", nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send encode-nlri request
	encInput := struct {
		Family string   `json:"family"`
		Args   []string `json:"args,omitempty"`
	}{Family: "ipv4/unicast", Args: []string{"10.0.0.0/24"}}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:encode-nlri", encInput)
	require.NoError(t, err)

	// CallRPC returns the result payload directly
	var result struct {
		Hex string `json:"hex"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "180a0000", result.Hex)

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDecodeNLRI verifies decode-nlri dispatch in the event loop.
//
// VALIDATES: Engine can request NLRI decoding and receive JSON result.
// PREVENTS: decode-nlri rejected as unknown method during runtime.
func TestSDKDecodeNLRI(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	p.OnDecodeNLRI(func(family string, hex string, _, _ bool) (any, error) {
		return []string{"10.0.0.0/24"}, nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send decode-nlri request
	decInput := struct {
		Family string `json:"family"`
		Hex    string `json:"hex"`
	}{Family: "ipv4/unicast", Hex: "180a0000"}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:decode-nlri", decInput)
	require.NoError(t, err)

	// CallRPC returns the result payload directly — JSON field is raw JSON, not a quoted string
	var result struct {
		JSON json.RawMessage `json:"json"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.JSONEq(t, `["10.0.0.0/24"]`, string(result.JSON))

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKCapabilities verifies that capabilities declared via Registration are sent in Stage 3.
//
// VALIDATES: Capabilities from Registration are sent in declare-capabilities.
// PREVENTS: Stage 3 always sending empty capabilities.
func TestSDKCapabilities(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	reg := Registration{
		Families: []FamilyDecl{
			{Name: "ipv4/unicast", Mode: "both"},
		},
	}

	caps := []CapabilityDecl{
		{Code: 64, Encoding: CapEncodingHex, Payload: "0001"},
	}
	p.DeclareCapabilitiesFrom(func([]ConfigSection) (CapabilityDeclaration, error) {
		return CapabilityDeclaration{Capabilities: caps}, nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &reg)
	}()

	// Stage 1: read declare-registration
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Stage 2: send configure
	configInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", configInput))

	// Stage 3: read declare-capabilities — should contain our caps
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)

	var capsInput DeclareCapabilitiesInput
	require.NoError(t, json.Unmarshal(req.Params, &capsInput))
	require.Len(t, capsInput.Capabilities, 1)
	assert.Equal(t, uint8(64), capsInput.Capabilities[0].Code)
	assert.Equal(t, CapEncodingHex, capsInput.Capabilities[0].Encoding)
	assert.Equal(t, "0001", capsInput.Capabilities[0].Payload)

	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// Stage 4: send share-registry
	registryInput := struct {
		Commands []RegistryCommand `json:"commands"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", registryInput))

	// Stage 5: read ready
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKExecuteCommand verifies execute-command dispatch in the event loop.
//
// VALIDATES: Engine can request command execution and receive status + data.
// PREVENTS: execute-command rejected as unknown method during runtime.
func TestSDKExecuteCommand(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	p.OnExecuteCommand(func(serial, command string, args []string, peer string, _ []PipeOperation) (string, any, error) {
		return "done", map[string]any{"routes": []any{}}, nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send execute-command request. The plugin declared the record shape at
	// Stage 3, so its answer is a head, its records and a terminator.
	result := executeCommand(t, ctx, engine.mux, rpc.ExecuteCommandInput{
		Serial: "abc123", Command: "show-routes", Args: []string{"ipv4"}, Peer: "10.0.0.1",
	})
	assert.Equal(t, "done", result.Status)
	assert.JSONEq(t, `{"routes":[]}`, string(result.Data))

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDispatchConfigVerify verifies config-verify dispatch in the event loop.
//
// VALIDATES: Engine sends config-verify, SDK dispatches to registered handler.
// PREVENTS: config-verify rejected as unknown method during runtime.
func TestSDKDispatchConfigVerify(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	p.OnConfigApply(func([]ConfigDiffSection) error { return nil })

	verifyReceived := make(chan []ConfigSection, 1)
	p.OnConfigVerify(func(sections []ConfigSection) error {
		verifyReceived <- sections
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send config-verify request
	verifyInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{Sections: []ConfigSection{{Root: "bgp", Data: `{"router-id":"1.2.3.4"}`}}}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:config-verify", verifyInput)
	require.NoError(t, err)

	// CallRPC returns the result payload directly
	var result struct {
		Status string `json:"status"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "ok", result.Status)

	// Verify callback was invoked
	select {
	case got := <-verifyReceived:
		require.Len(t, got, 1)
		assert.Equal(t, "bgp", got[0].Root)
	case <-time.After(time.Second):
		t.Fatal("config-verify callback not called")
	}

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDispatchConfigApply verifies config-apply dispatch in the event loop.
//
// VALIDATES: Engine sends config-apply, SDK dispatches to registered handler.
// PREVENTS: config-apply rejected as unknown method during runtime.
func TestSDKDispatchConfigApply(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	applyReceived := make(chan []ConfigDiffSection, 1)
	p.OnConfigApply(func(sections []ConfigDiffSection) error {
		applyReceived <- sections
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send config-apply request
	applyInput := struct {
		Sections []ConfigDiffSection `json:"sections"`
	}{Sections: []ConfigDiffSection{{Root: "bgp", Added: `{"peer":{"p1":{}}}`, Changed: `{"router-id":"5.6.7.8"}`}}}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:config-apply", applyInput)
	require.NoError(t, err)

	// CallRPC returns the result payload directly
	var result struct {
		Status string `json:"status"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "ok", result.Status)

	// Verify callback was invoked
	select {
	case got := <-applyReceived:
		require.Len(t, got, 1)
		assert.Equal(t, "bgp", got[0].Root)
		assert.Equal(t, `{"peer":{"p1":{}}}`, got[0].Added)
	case <-time.After(time.Second):
		t.Fatal("config-apply callback not called")
	}

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDispatchConfigOperationApply verifies config-operation-apply dispatch
// in the event loop.
//
// VALIDATES: Engine sends config-operation-apply, SDK dispatches to registered handler.
// PREVENTS: External operation callbacks being rejected as unknown methods.
func TestSDKDispatchConfigOperationApply(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	applyReceived := make(chan ConfigOperationApplyInput, 1)
	p.OnConfigOperationApply(func(input ConfigOperationApplyInput) (*ConfigOperationApplyOutput, error) {
		applyReceived <- input
		return &ConfigOperationApplyOutput{Status: "ok"}, nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	applyInput := ConfigOperationApplyInput{
		TransactionID: "tx-1",
		Operation: ConfigOperation{
			ID:     "op-1",
			Root:   "interface",
			Owner:  "interface",
			Type:   ConfigOperationType("add-address"),
			Verb:   VerbCreate,
			Target: ResourceRef{Kind: ResourceAddress, Interface: "eth0", Address: "10.0.0.1/32"},
			Params: ConfigOperationParams{Interface: "eth0", CIDR: "10.0.0.1/32"},
		},
	}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:config-operation-apply", applyInput)
	require.NoError(t, err)

	var result ConfigOperationApplyOutput
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "ok", result.Status)

	select {
	case got := <-applyReceived:
		assert.Equal(t, "tx-1", got.TransactionID)
		assert.Equal(t, ConfigOperationType("add-address"), got.Operation.Type)
		assert.Equal(t, VerbCreate, got.Operation.Verb)
		assert.Equal(t, "eth0", got.Operation.Params.Interface)
	case <-time.After(time.Second):
		t.Fatal("config-operation-apply callback not called")
	}

	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKConfigVerifyReject verifies handler rejection produces status "error" response.
//
// VALIDATES: Handler returning error → SDK sends {status:"error", error:"..."}.
// PREVENTS: Validation rejections being silently swallowed or misformatted.
func TestSDKConfigVerifyReject(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	p.OnConfigApply(func([]ConfigDiffSection) error { return nil })

	p.OnConfigVerify(func(sections []ConfigSection) error {
		return fmt.Errorf("invalid config: missing router-id")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send config-verify — handler will reject
	verifyInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{Sections: []ConfigSection{{Root: "bgp", Data: `{"invalid":true}`}}}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:config-verify", verifyInput)
	require.NoError(t, err, "rejection should be in result status, not RPC error")

	// CallRPC returns the result payload directly -- rejection is status "error" in the payload
	var result struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "error", result.Status)
	assert.Equal(t, "invalid config: missing router-id", result.Error)

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKConfigApplyReject verifies handler rejection produces status "error" response.
//
// VALIDATES: Handler returning error → SDK sends {status:"error", error:"..."}.
// PREVENTS: Apply rejections being silently swallowed or misformatted.
func TestSDKConfigApplyReject(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	p.OnConfigApply(func(sections []ConfigDiffSection) error {
		return fmt.Errorf("cannot apply: peer limit exceeded")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send config-apply — handler will reject
	applyInput := struct {
		Sections []ConfigDiffSection `json:"sections"`
	}{Sections: []ConfigDiffSection{{Root: "bgp", Added: `{"peer":{"p99":{}}}`}}}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:config-apply", applyInput)
	require.NoError(t, err, "rejection should be in result status, not RPC error")

	// CallRPC returns the result payload directly -- rejection is status "error" in the payload
	var result struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "error", result.Status)
	assert.Equal(t, "cannot apply: peer limit exceeded", result.Error)

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKConfigVerifyNoHandler verifies graceful no-op when no config-verify handler is set.
//
// VALIDATES: config-verify with no verify handler returns OK (not error) for
// a plugin that registered an apply handler.
// PREVENTS: Plugins whose apply needs no verify crashing on config-verify.
func TestSDKConfigVerifyNoHandler(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	// No OnConfigVerify registered; the apply handler is what makes the
	// plugin accept a change (TestConfigApplyWithoutHandlerIsRefused).
	p.OnConfigApply(func([]ConfigDiffSection) error { return nil })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send config-verify — no handler should still get OK
	verifyInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{Sections: []ConfigSection{{Root: "bgp", Data: `{}`}}}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:config-verify", verifyInput)
	require.NoError(t, err, "no-handler config-verify should succeed, not error")

	// CallRPC returns the result payload directly
	var result struct {
		Status string `json:"status"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "ok", result.Status)

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKConfigApplyNoHandler verifies, through the engine's RPC, that a
// config-apply reaching a plugin with no apply handler is refused.
//
// VALIDATES: AC-12: config-apply with no handler answers status "error" in
// the result, never OK, and the plugin keeps running.
// PREVENTS: A plugin accepting a change it never applies.
func TestSDKConfigApplyNoHandler(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	// No OnConfigApply registered

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send config-apply: with no handler it is refused in the result status.
	applyInput := struct {
		Sections []ConfigDiffSection `json:"sections"`
	}{Sections: []ConfigDiffSection{{Root: "bgp", Added: `{}`}}}

	raw, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:config-apply", applyInput)
	require.NoError(t, err, "the refusal should be in the result status, not an RPC error")

	// CallRPC returns the result payload directly
	var result struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	assert.Equal(t, "error", result.Status)
	assert.Contains(t, result.Error, "registered no config apply handler")

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKUpdateRoute verifies the plugin can call update-route on the engine.
//
// VALIDATES: SDK UpdateRoute sends RPC to engine and parses response.
// PREVENTS: Plugin unable to inject routes at runtime.
func TestSDKUpdateRoute(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Synchronize: send a no-op event to confirm the event loop is running.
	// This ensures the Stage 5 ready callRPC goroutine on engineConn has
	// completed before we call UpdateRoute on the same connection.
	syncEvent := struct {
		Event string `json:"event"`
	}{Event: "{}"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", syncEvent))

	// Plugin calls UpdateRoute in background (during event loop, we need
	// to handle the engine's response while also keeping the event loop alive)
	routeDone := make(chan error, 1)
	go func() {
		affected, sent, err := p.UpdateRoute(ctx, "*", "announce route 10.0.0.0/24 next-hop 1.1.1.1")
		if err != nil {
			routeDone <- err
			return
		}
		if affected != 3 || sent != 1 {
			routeDone <- fmt.Errorf("unexpected: affected=%d sent=%d", affected, sent)
			return
		}
		routeDone <- nil
	}()

	// Engine reads update-route request via MuxConn
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:update-route", req.Method)

	// Respond with result
	routeResult := struct {
		Announced uint32 `json:"announced"`
		Withdrawn uint32 `json:"withdrawn"`
	}{Announced: 3, Withdrawn: 1}
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, routeResult))

	require.NoError(t, <-routeDone)

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDispatchCommand verifies the plugin can call dispatch-command on the engine
// and receive the full {status, data} response.
//
// VALIDATES: SDK DispatchCommand sends RPC to engine and parses response.
// PREVENTS: Plugin unable to dispatch commands to other plugins at runtime.
func TestSDKDispatchCommand(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Synchronize: confirm event loop is running.
	syncEvent := struct {
		Event string `json:"event"`
	}{Event: "{}"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", syncEvent))

	// Plugin calls DispatchCommand in background
	dispatchDone := make(chan error, 1)
	go func() {
		status, data, err := p.DispatchCommand(ctx, "bgp rib list")
		if err != nil {
			dispatchDone <- err
			return
		}
		if status != "done" {
			dispatchDone <- fmt.Errorf("unexpected status: %s", status)
			return
		}
		if string(data) != `{"last-index":42}` {
			dispatchDone <- fmt.Errorf("unexpected data: %s", string(data))
			return
		}
		dispatchDone <- nil
	}()

	// Engine reads dispatch-command request via MuxConn
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:dispatch-command", req.Method)

	// Answer it as the engine answers every peer: a head, the one document this
	// bounded walk collapsed to, and the terminator. The plugin still sees the
	// value byte for byte.
	require.NoError(t, writeAnswerLines(ctx, engine.mux, documentAnswerLines(req.ID, `{"last-index":42}`, 1, 0)))

	require.NoError(t, <-dispatchDone)

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDispatchCommandArgs verifies socket-path typed command dispatch sends
// command name, args, and peer as separate fields and preserves status/data.
//
// VALIDATES: DispatchCommandArgs socket path preserves pre-tokenized args and raw response data.
// PREVENTS: typed dispatch falling back to full command strings for external plugins.
func TestSDKDispatchCommandArgs(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	syncEvent := struct {
		Event string `json:"event"`
	}{Event: "{}"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", syncEvent))

	args := []string{"peer key with spaces", `quote"inside`, `slash\inside`}
	dispatchDone := make(chan error, 1)
	go func() {
		status, data, err := p.DispatchCommandArgs(ctx, "bgp rib accept-routes", args, "peer selector")
		if err != nil {
			dispatchDone <- err
			return
		}
		if status != rpc.StatusDone {
			dispatchDone <- fmt.Errorf("unexpected status: %s", status)
			return
		}
		if string(data) != `{"accepted":3}` {
			dispatchDone <- fmt.Errorf("unexpected data: %s", string(data))
			return
		}
		dispatchDone <- nil
	}()

	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:dispatch-command-args", req.Method)

	var input rpc.DispatchCommandArgsInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "bgp rib accept-routes", input.Command)
	assert.Equal(t, args, input.Args)
	assert.Equal(t, "peer selector", input.Peer)

	require.NoError(t, writeAnswerLines(ctx, engine.mux, documentAnswerLines(req.ID, `{"accepted":3}`, 1, 0)))

	require.NoError(t, <-dispatchDone)

	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDispatchCommandArgsDirectError verifies the DirectBridge fast path
// preserves typed args and maps DispatchCommandOutput.Error to a Go error.
//
// VALIDATES: DispatchCommandArgs DirectBridge path preserves args and error status.
// PREVENTS: internal plugins losing typed args or status when bypassing socket RPC.
func TestSDKDispatchCommandArgsDirectError(t *testing.T) {
	t.Parallel()

	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() {
		_ = pluginEnd.Close()
		_ = engineEnd.Close()
	})

	p := NewWithConn("test-bridged", rpc.NewBridgedConn(pluginEnd, bridge))
	args := []string{"peer key with spaces", `slash\inside`}

	var gotCommand string
	var gotArgs []string
	var gotPeer string
	completed := false
	bridge.SetDispatchCommandArgs(func(_ context.Context, command string, got []string, peer string) (*rpc.DispatchCommandOutput, error) {
		gotCommand = command
		gotArgs = append(gotArgs, got...)
		gotPeer = peer
		out := &rpc.DispatchCommandOutput{
			Status: rpc.StatusError,
			Error:  "target rejected",
		}
		out.OnTransportComplete(func() { completed = true })
		return out, nil
	})
	bridge.SetReady()

	status, data, err := p.DispatchCommandArgs(context.Background(), "bgp rib reject-routes", args, "peer selector")
	require.Error(t, err)
	assert.Equal(t, rpc.StatusError, status)
	assert.Nil(t, data)
	assert.True(t, completed, "the SDK must complete the action after it projects the direct result")
	assert.EqualError(t, err, "target rejected")
	assert.Equal(t, "bgp rib reject-routes", gotCommand)
	assert.Equal(t, args, gotArgs)
	assert.Equal(t, "peer selector", gotPeer)
}

// TestSDKCloseUnblocksRead verifies that Close() unblocks goroutines waiting on Read().
//
// VALIDATES: Close() causes blocked ReadRequest to return an error promptly.
// PREVENTS: Goroutine leaks when plugin is shut down via Close().
func TestSDKCloseUnblocksRead(t *testing.T) {
	t.Parallel()

	p, _ := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Start a goroutine that blocks on readCallback (no data will ever arrive).
	readDone := make(chan error, 1)
	go func() {
		_, err := p.readCallback(ctx)
		readDone <- err
	}()

	// Verify the goroutine is blocked (not completing before Close).
	require.Never(t, func() bool {
		select {
		case err := <-readDone:
			t.Logf("readCallback returned before Close: %v", err)
			return true
		default:
			return false
		}
	}, 50*time.Millisecond, 10*time.Millisecond, "readCallback should be blocked")

	// Close should unblock the read.
	require.NoError(t, p.Close())

	select {
	case err := <-readDone:
		// We expect an error (io.EOF or "use of closed network connection").
		require.Error(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Close() did not unblock ReadRequest")
	}
}

// TestSDKConnectionCloseCleanShutdown verifies that closing the callback connection
// causes Run() to return nil (clean shutdown), not an error.
//
// VALIDATES: Connection close during event loop is treated as clean shutdown.
// PREVENTS: Scary "plugin failed" ERROR logs when engine shuts down normally.
func TestSDKConnectionCloseCleanShutdown(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() {
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})

	p := NewWithConn("test-plugin", pluginEnd)
	engine := &engineSide{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))}
	t.Cleanup(func() { engine.mux.Close() }) //nolint:errcheck // test cleanup

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Simulate engine shutdown: close the connection.
	require.NoError(t, engine.mux.Close())

	select {
	case err := <-errCh:
		// Must be nil -- connection close is a clean shutdown, not an error.
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit after connection close")
	}
}

// TestSDKCallbackReplyDuringShutdown interrupts the reply after the SDK
// accepts a callback. Only cancellation of Run makes that write a clean stop.
func TestSDKCallbackReplyDuringShutdown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		cancelRun bool
	}{
		{"owner cancels Run", true},
		{"live run loses writer", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, engine := newTestPair(t)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			runCtx, stop := context.WithCancel(ctx)
			defer stop()
			called := make(chan string, 1)
			p.OnDriftCheck(func(subsystem string) (rpc.DriftCheckOutput, error) {
				called <- subsystem
				if tc.cancelRun {
					stop()
				} else {
					_ = engine.mux.Close() // Interrupt the reply while Run is live.
				}
				return rpc.DriftCheckOutput{Status: "clean"}, nil
			})
			done := make(chan error, 1)
			go func() {
				err := p.Run(runCtx, &Registration{DriftSubsystems: []string{"probe"}})
				_ = p.Close() // Release the engine waiting for the unsent answer.
				done <- err
			}()
			completeStartup(t, ctx, engine)
			_, err := engine.mux.CallRPC(ctx, callbackDriftCheck, rpc.DriftCheckInput{Subsystem: "probe"})
			require.Error(t, err)
			require.NoError(t, ctx.Err())
			select {
			case subsystem := <-called:
				require.Equal(t, "probe", subsystem)
			case <-ctx.Done():
				t.Fatal("engine call did not reach the registered drift callback")
			}
			select {
			case runErr := <-done:
				if tc.cancelRun {
					require.NoError(t, runErr)
				} else {
					require.ErrorIs(t, runErr, io.ErrClosedPipe)
				}
			case <-ctx.Done():
				t.Fatal("SDK did not exit after the failed callback reply")
			}
		})
	}
}

// TestSDKStage5ConnectionCloseCleanShutdown verifies that closing the connection
// during stage 5 (after reading the ready request but before responding) causes
// Run() to return nil (clean shutdown), not a "stage 5 (ready)" error.
//
// VALIDATES: Connection close at any startup stage is treated as clean shutdown.
// PREVENTS: "stage 5 (ready)" error logged when engine shuts down mid-handshake.
func TestSDKStage5ConnectionCloseCleanShutdown(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() {
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})

	p := NewWithConn("test-plugin", pluginEnd)
	engine := &engineSide{mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd))}
	t.Cleanup(func() { engine.mux.Close() }) //nolint:errcheck // test cleanup

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	// Stage 1: read and respond to declare-registration
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Stage 2: send configure
	configInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", configInput))

	// Stage 3: read and respond to declare-capabilities
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// Stage 4: send share-registry
	registryInput := struct {
		Commands []RegistryCommand `json:"commands"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", registryInput))

	// Stage 5: read the ready request but close BEFORE responding.
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)

	// Close the engine connection instead of sending OK.
	require.NoError(t, engine.mux.Close())

	select {
	case err := <-errCh:
		// Must be nil -- connection close during stage 5 is a clean shutdown, not an error.
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit after connection close during stage 5")
	}
}

// TestSDKDispatchValidateOpen verifies validate-open dispatch in the event loop.
//
// VALIDATES: Engine sends validate-open, SDK dispatches to registered handler, returns accept.
// PREVENTS: validate-open rejected as unknown method during runtime.
func TestSDKDispatchValidateOpen(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	type validateOpenCall struct {
		input rpc.ValidateOpenInput
	}
	received := make(chan validateOpenCall, 1)

	p.OnValidateOpen(func(input *rpc.ValidateOpenInput) *rpc.ValidateOpenOutput {
		received <- validateOpenCall{input: *input}
		return &rpc.ValidateOpenOutput{Accept: true}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	// Verify WantsValidateOpen is auto-set in Stage 1
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)

	var regInput rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &regInput))
	assert.True(t, regInput.WantsValidateOpen, "WantsValidateOpen should be auto-set")
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Complete remaining startup stages (2-5)
	configInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", configInput))

	req = readEngineRequest(t, ctx, engine.mux)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	registryInput := struct {
		Commands []RegistryCommand `json:"commands"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", registryInput))

	req = readEngineRequest(t, ctx, engine.mux)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// Send validate-open request
	voInput := rpc.ValidateOpenInput{
		Peer: "10.0.0.1",
		Local: rpc.ValidateOpenMessage{
			ASN:      65000,
			RouterID: "1.2.3.4",
			HoldTime: 180,
			Capabilities: []rpc.ValidateOpenCapability{
				{Code: 9, Hex: "03"},
			},
		},
		Remote: rpc.ValidateOpenMessage{
			ASN:      65001,
			RouterID: "5.6.7.8",
			HoldTime: 90,
			Capabilities: []rpc.ValidateOpenCapability{
				{Code: 9, Hex: "00"},
			},
		},
	}
	result, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:validate-open", voInput)
	require.NoError(t, err)

	var output rpc.ValidateOpenOutput
	require.NoError(t, json.Unmarshal(result, &output))
	assert.True(t, output.Accept)

	// Verify callback was invoked
	select {
	case got := <-received:
		assert.Equal(t, "10.0.0.1", got.input.Peer)
		assert.Equal(t, uint32(65000), got.input.Local.ASN)
		assert.Equal(t, uint8(9), got.input.Local.Capabilities[0].Code)
	case <-time.After(time.Second):
		t.Fatal("validate-open callback not called")
	}

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKValidateOpenReject verifies validate-open reject response.
//
// VALIDATES: SDK returns reject with NOTIFICATION codes when callback rejects.
// PREVENTS: Rejection codes not propagating through SDK layer.
func TestSDKValidateOpenReject(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	p.OnValidateOpen(func(input *rpc.ValidateOpenInput) *rpc.ValidateOpenOutput {
		return &rpc.ValidateOpenOutput{
			Accept:        false,
			NotifyCode:    2,
			NotifySubcode: 11,
			Reason:        "role mismatch",
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Send validate-open request
	voInput := rpc.ValidateOpenInput{
		Peer: "10.0.0.2",
		Local: rpc.ValidateOpenMessage{
			ASN: 65000, RouterID: "1.2.3.4", HoldTime: 180,
			Capabilities: []rpc.ValidateOpenCapability{{Code: 9, Hex: "03"}},
		},
		Remote: rpc.ValidateOpenMessage{
			ASN: 65002, RouterID: "9.8.7.6", HoldTime: 90,
			Capabilities: []rpc.ValidateOpenCapability{{Code: 9, Hex: "03"}},
		},
	}
	result, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:validate-open", voInput)
	require.NoError(t, err)

	var output rpc.ValidateOpenOutput
	require.NoError(t, json.Unmarshal(result, &output))
	assert.False(t, output.Accept)
	assert.Equal(t, uint8(2), output.NotifyCode)
	assert.Equal(t, uint8(11), output.NotifySubcode)
	assert.Equal(t, "role mismatch", output.Reason)

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDecodeNLRIEngineCall verifies plugin→engine decode-nlri RPC.
//
// VALIDATES: Plugin calls DecodeNLRI() and receives JSON result from engine.
// PREVENTS: Plugin unable to request NLRI decoding from the engine.
func TestSDKDecodeNLRIEngineCall(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Synchronize: send a no-op event to confirm the event loop is running.
	syncEvent := struct {
		Event string `json:"event"`
	}{Event: "{}"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", syncEvent))

	// Plugin calls DecodeNLRI in background
	decodeDone := make(chan struct {
		json json.RawMessage
		err  error
	}, 1)
	go func() {
		j, err := p.DecodeNLRI(ctx, "ipv4/flow", "0701180A0000", false, false)
		decodeDone <- struct {
			json json.RawMessage
			err  error
		}{j, err}
	}()

	// Engine reads decode-nlri request via MuxConn
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:decode-nlri", req.Method)

	// Verify params
	var input rpc.DecodeNLRIInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "ipv4/flow", input.Family)
	assert.Equal(t, "0701180A0000", input.Hex)

	// Respond with JSON result
	decodeResult := struct {
		JSON json.RawMessage `json:"json"`
	}{JSON: json.RawMessage(`[{"source":"10.0.0.0/24"}]`)}
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, decodeResult))

	r := <-decodeDone
	require.NoError(t, r.err)
	assert.JSONEq(t, `[{"source":"10.0.0.0/24"}]`, string(r.json))

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKEncodeNLRIEngineCall verifies plugin→engine encode-nlri RPC.
//
// VALIDATES: Plugin calls EncodeNLRI() and receives hex result from engine.
// PREVENTS: Plugin unable to request NLRI encoding from the engine.
func TestSDKEncodeNLRIEngineCall(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Synchronize: send a no-op event to confirm the event loop is running.
	syncEvent := struct {
		Event string `json:"event"`
	}{Event: "{}"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", syncEvent))

	// Plugin calls EncodeNLRI in background
	encodeDone := make(chan struct {
		hex string
		err error
	}, 1)
	go func() {
		h, err := p.EncodeNLRI(ctx, "ipv4/flow", []string{"match", "source", "10.0.0.0/24"})
		encodeDone <- struct {
			hex string
			err error
		}{h, err}
	}()

	// Engine reads encode-nlri request via MuxConn
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:encode-nlri", req.Method)

	// Verify params
	var input rpc.EncodeNLRIInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "ipv4/flow", input.Family)
	assert.Equal(t, []string{"match", "source", "10.0.0.0/24"}, input.Args)

	// Respond with hex result
	encodeResult := struct {
		Hex string `json:"hex"`
	}{Hex: "0701180A0000"}
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, encodeResult))

	r := <-encodeDone
	require.NoError(t, r.err)
	assert.Equal(t, "0701180A0000", r.hex)

	// Shutdown
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDecodeMPReachEngineCall verifies plugin→engine decode-mp-reach RPC.
//
// VALIDATES: Plugin calls DecodeMPReach() and receives structured result from engine.
// PREVENTS: Plugin unable to decode MP_REACH_NLRI via engine.
func TestSDKDecodeMPReachEngineCall(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Synchronize: send a no-op event to confirm the event loop is running.
	syncEvent := struct {
		Event string `json:"event"`
	}{Event: "{}"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", syncEvent))

	// Plugin calls DecodeMPReach in background
	type mpReachResult struct {
		output *rpc.DecodeMPReachOutput
		err    error
	}
	decodeDone := make(chan mpReachResult, 1)
	go func() {
		out, err := p.DecodeMPReach(ctx, "00010104C0A8010100180A0000", false)
		decodeDone <- mpReachResult{out, err}
	}()

	// Engine reads decode-mp-reach request via MuxConn
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:decode-mp-reach", req.Method)

	// Verify params
	var input rpc.DecodeMPReachInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "00010104C0A8010100180A0000", input.Hex)
	assert.False(t, input.AddPath)

	// Respond with structured result
	decodeResult := rpc.DecodeMPReachOutput{
		Family:  "ipv4/unicast",
		NextHop: "192.168.1.1",
		NLRI:    json.RawMessage(`["10.0.0.0/24"]`),
	}
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, decodeResult))

	mpR := <-decodeDone
	require.NoError(t, mpR.err)
	assert.Equal(t, "ipv4/unicast", mpR.output.Family)
	assert.Equal(t, "192.168.1.1", mpR.output.NextHop)
	assert.JSONEq(t, `["10.0.0.0/24"]`, string(mpR.output.NLRI))

	// Shutdown
	byeInput2 := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput2))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDecodeMPUnreachEngineCall verifies plugin→engine decode-mp-unreach RPC.
//
// VALIDATES: Plugin calls DecodeMPUnreach() and receives structured result from engine.
// PREVENTS: Plugin unable to decode MP_UNREACH_NLRI via engine.
func TestSDKDecodeMPUnreachEngineCall(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	syncEvent := struct {
		Event string `json:"event"`
	}{Event: "{}"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", syncEvent))

	// Plugin calls DecodeMPUnreach in background
	type mpUnreachResult struct {
		output *rpc.DecodeMPUnreachOutput
		err    error
	}
	decodeDone := make(chan mpUnreachResult, 1)
	go func() {
		out, err := p.DecodeMPUnreach(ctx, "00010118C0A800", false)
		decodeDone <- mpUnreachResult{out, err}
	}()

	// Engine reads decode-mp-unreach request via MuxConn
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:decode-mp-unreach", req.Method)

	var input rpc.DecodeMPUnreachInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "00010118C0A800", input.Hex)
	assert.False(t, input.AddPath)

	decodeResult := rpc.DecodeMPUnreachOutput{
		Family: "ipv4/unicast",
		NLRI:   json.RawMessage(`["192.168.0.0/24"]`),
	}
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, decodeResult))

	mpR := <-decodeDone
	require.NoError(t, mpR.err)
	assert.Equal(t, "ipv4/unicast", mpR.output.Family)
	assert.JSONEq(t, `["192.168.0.0/24"]`, string(mpR.output.NLRI))

	// Shutdown
	byeInput2 := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput2))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKDecodeUpdateEngineCall verifies plugin→engine decode-update RPC.
//
// VALIDATES: Plugin calls DecodeUpdate() and receives ze-bgp JSON from engine.
// PREVENTS: Plugin unable to decode full UPDATE message via engine.
func TestSDKDecodeUpdateEngineCall(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	syncEvent := struct {
		Event string `json:"event"`
	}{Event: "{}"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:deliver-event", syncEvent))

	// Plugin calls DecodeUpdate in background
	type updateResult struct {
		json string
		err  error
	}
	decodeDone := make(chan updateResult, 1)
	go func() {
		j, err := p.DecodeUpdate(ctx, "0000000B40010100400304C0A80101180A0000", false)
		decodeDone <- updateResult{j, err}
	}()

	// Engine reads decode-update request via MuxConn
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:decode-update", req.Method)

	var input rpc.DecodeUpdateInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "0000000B40010100400304C0A80101180A0000", input.Hex)
	assert.False(t, input.AddPath)

	// Respond with ze-bgp JSON
	decodeResult := struct {
		JSON string `json:"json"`
	}{JSON: `{"update":{"attr":{"origin":"igp"},"nlri":{"ipv4/unicast":[{"next-hop":"192.168.1.1","action":"add","nlri":["10.0.0.0/24"]}]}}}`}
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, decodeResult))

	upR := <-decodeDone
	require.NoError(t, upR.err)
	assert.Contains(t, upR.json, "update")
	assert.Contains(t, upR.json, "10.0.0.0/24")

	// Shutdown
	byeInput2 := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput2))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// newBridgedTestPair creates a connected plugin SDK + engine side using net.Pipe,
// with the plugin side wrapped in BridgedConn for direct transport testing.
func newBridgedTestPair(t *testing.T) (*Plugin, *engineSide, *rpc.DirectBridge) {
	t.Helper()

	bridge := rpc.NewDirectBridge()

	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() {
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})

	// Wrap plugin-side connection with bridge reference.
	bridgedConn := rpc.NewBridgedConn(pluginEnd, bridge)
	p := NewWithConn("test-bridged", bridgedConn)

	engineConn := rpc.NewConn(engineEnd, engineEnd)
	engineMux := rpc.NewMuxConn(engineConn)
	t.Cleanup(func() { engineMux.Close() }) //nolint:errcheck // test cleanup

	return p, &engineSide{mux: engineMux}, bridge
}

// TestDirectBridgeCallbackPanicReturnsPromptError verifies that a bridged
// callback panic is reported to the waiting engine caller without waiting for
// context timeout.
//
// VALIDATES: AC-1, bridge-mode plugin callback panic returns a non-timeout error promptly.
// PREVENTS: DirectBridge callback panics leaving SendCallback blocked until context deadline.
func TestDirectBridgeCallbackPanicReturnsPromptError(t *testing.T) {
	t.Parallel()

	p, _, bridge := newBridgedTestPair(t)
	p.OnEvent(func(string) error {
		panic("bridge boom")
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	t.Cleanup(cancel)
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- p.bridgeEventLoop(ctx)
	}()

	_, err := bridge.SendCallback(ctx, callbackDeliverEvent, json.RawMessage(`{"event":"x"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bridge callback panic")
	assert.False(t, errors.Is(err, context.DeadlineExceeded), "panic must not wait for caller timeout")

	select {
	case loopErr := <-loopDone:
		require.Error(t, loopErr)
		assert.Contains(t, loopErr.Error(), "bridge callback panic")
	case <-time.After(time.Second):
		t.Fatal("bridge event loop did not exit after callback panic")
	}
}

// TestDirectBridgeCallbackAfterPanicFailsFast verifies that a bridge whose
// callback loop panicked is no longer usable for later callbacks.
//
// VALIDATES: AC-2, callback panic marks the bridge failed so later callbacks fail fast.
// PREVENTS: DirectBridge callers reusing stale callback state after plugin callback panic.
func TestDirectBridgeCallbackAfterPanicFailsFast(t *testing.T) {
	t.Parallel()

	p, _, bridge := newBridgedTestPair(t)
	p.OnEvent(func(string) error {
		panic("bridge boom")
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	t.Cleanup(cancel)
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- p.bridgeEventLoop(ctx)
	}()

	_, err := bridge.SendCallback(ctx, callbackDeliverEvent, json.RawMessage(`{"event":"x"}`))
	require.Error(t, err)

	select {
	case loopErr := <-loopDone:
		t.Logf("bridge loop exited after panic: %v", loopErr)
	case <-time.After(time.Second):
		t.Fatal("bridge event loop did not exit after callback panic")
	}

	fastCtx, fastCancel := context.WithTimeout(context.Background(), time.Second)
	defer fastCancel()
	start := time.Now()
	_, err = bridge.SendCallback(fastCtx, callbackDeliverEvent, json.RawMessage(`{"event":"y"}`))
	require.ErrorIs(t, err, rpc.ErrBridgeFailed)
	assert.Less(t, time.Since(start), 100*time.Millisecond, "failed bridge callback should not wait for context timeout")
}

// TestDirectBridgeTypedCallbackPanicReturnsPromptError verifies typed callback
// wrappers get the same bridge panic recovery as the event callback path.
//
// VALIDATES: AC-3, typed bridge callback panic returns a non-timeout error promptly.
// PREVENTS: OnConfigApply panics leaving SendCallback blocked until context deadline.
func TestDirectBridgeTypedCallbackPanicReturnsPromptError(t *testing.T) {
	t.Parallel()

	p, _, bridge := newBridgedTestPair(t)
	p.OnConfigApply(func([]ConfigDiffSection) error {
		panic("typed bridge boom")
	})

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	t.Cleanup(cancel)
	loopDone := make(chan error, 1)
	go func() {
		loopDone <- p.bridgeEventLoop(ctx)
	}()

	params := json.RawMessage(`{"sections":[]}`)
	_, err := bridge.SendCallback(ctx, callbackConfigApply, params)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bridge callback panic")
	assert.False(t, errors.Is(err, context.DeadlineExceeded), "typed panic must not wait for caller timeout")

	select {
	case loopErr := <-loopDone:
		require.Error(t, loopErr)
		assert.Contains(t, loopErr.Error(), "bridge callback panic")
	case <-time.After(time.Second):
		t.Fatal("bridge event loop did not exit after typed callback panic")
	}
}

// TestCallEngineRawDirect verifies callEngineRaw dispatches through bridge.
//
// VALIDATES: AC-2 — Engine dispatcher called directly without JSON marshal or net.Pipe I/O.
// PREVENTS: Plugin→engine RPCs going through socket when bridge is available.
func TestCallEngineRawDirect(t *testing.T) {
	t.Parallel()

	p, engine, bridge := newBridgedTestPair(t)

	// Register engine-side RPC handler on bridge.
	// In production, the engine sets this after startup completes.
	var dispatchCalled bool
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		dispatchCalled = true
		assert.Equal(t, "ze-plugin-engine:update-route", method)
		// Return a valid UpdateRouteOutput response wrapped in result envelope
		return json.RawMessage(`{"result":{"announced":2,"withdrawn":3}}`), nil
	})
	// Note: bridge.SetReady() is called by SDK's Run() after startup.
	// DispatchRPC must be registered before that.

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Wait for bridge event loop to start. With bridge transport, the pipe is
	// closed after startup so we sync via bridge readiness instead.
	require.Eventually(t, func() bool { return bridge.Ready() }, 2*time.Second, 10*time.Millisecond,
		"bridge should be ready after startup")

	// Call UpdateRoute — should go through bridge, not socket
	routeDone := make(chan error, 1)
	go func() {
		_, _, err := p.UpdateRoute(ctx, "*", "update text origin set igp")
		routeDone <- err
	}()

	select {
	case err := <-routeDone:
		require.NoError(t, err)
		assert.True(t, dispatchCalled, "bridge.DispatchRPC should have been called")
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for UpdateRoute")
	}

	// Shutdown via bridge (pipe is closed).
	byeParams, _ := json.Marshal(struct {
		Reason string `json:"reason"`
	}{Reason: "done"})
	_, byeErr := bridge.SendCallback(ctx, "ze-plugin-callback:bye", byeParams)
	require.NoError(t, byeErr)

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKExecuteCommandDirectBridge verifies the SDK wires OnExecuteCommand to
// DirectBridge so internal engine callbacks avoid JSON input envelopes.
//
// VALIDATES: bridge.ExecuteCommand reaches the SDK command handler with typed args.
// PREVENTS: internal execute-command callbacks being forced through bridge callback JSON.
func TestSDKExecuteCommandDirectBridge(t *testing.T) {
	t.Parallel()

	p, engine, bridge := newBridgedTestPair(t)
	args := []string{"peer key with spaces", `quote"inside`, `slash\inside`}

	var gotSerial string
	var gotCommand string
	var gotArgs []string
	var gotPeer string
	p.OnExecuteCommand(func(serial, command string, args []string, peer string, _ []PipeOperation) (string, any, error) {
		gotSerial = serial
		gotCommand = command
		gotArgs = append(gotArgs, args...)
		gotPeer = peer
		return rpc.StatusDone, map[string]any{"routes": []any{}}, nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)
	require.Eventually(t, func() bool { return bridge.HasExecuteCommand() }, 2*time.Second, 10*time.Millisecond,
		"execute-command bridge handler should be ready after startup")

	out, err := bridge.ExecuteCommand(ctx, "serial-1", "show-routes", args, "peer selector", nil)
	require.NoError(t, err)
	require.NotNil(t, out)
	assert.Equal(t, rpc.StatusDone, out.Status)
	assert.JSONEq(t, `{"routes":[]}`, string(out.Data))
	assert.Equal(t, "serial-1", gotSerial)
	assert.Equal(t, "show-routes", gotCommand)
	assert.Equal(t, args, gotArgs)
	assert.Equal(t, "peer selector", gotPeer)

	byeParams, err := json.Marshal(struct {
		Reason string `json:"reason"`
	}{Reason: "done"})
	require.NoError(t, err)
	_, err = bridge.SendCallback(ctx, callbackBye, byeParams)
	require.NoError(t, err)

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestCallEngineRawDirectError verifies error propagation from bridge dispatch.
//
// VALIDATES: AC-6 — Error propagated to SDK caller correctly.
// PREVENTS: Errors from direct RPC dispatch being lost.
func TestCallEngineRawDirectError(t *testing.T) {
	t.Parallel()

	p, engine, bridge := newBridgedTestPair(t)

	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		return nil, fmt.Errorf("dispatch failed")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// Wait for bridge event loop to start.
	require.Eventually(t, func() bool { return bridge.Ready() }, 2*time.Second, 10*time.Millisecond,
		"bridge should be ready after startup")

	// Call UpdateRoute — bridge returns error response
	routeDone := make(chan error, 1)
	go func() {
		_, _, err := p.UpdateRoute(ctx, "*", "update text origin set igp")
		routeDone <- err
	}()

	select {
	case err := <-routeDone:
		require.Error(t, err)
		assert.Contains(t, err.Error(), "dispatch failed")
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for UpdateRoute")
	}

	// Shutdown via bridge (pipe is closed).
	byeParams, _ := json.Marshal(struct {
		Reason string `json:"reason"`
	}{Reason: "done"})
	_, byeErr := bridge.SendCallback(ctx, "ze-plugin-callback:bye", byeParams)
	require.NoError(t, byeErr)

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKSingleConnStartup verifies that NewWithConn creates a plugin
// that completes the full 5-stage startup over a single bidirectional connection.
//
// VALIDATES: Single-conn mode works end-to-end with MuxConn.
// PREVENTS: Single-conn plugin failing during startup or event loop.
func TestSDKSingleConnStartup(t *testing.T) {
	t.Parallel()

	pluginEnd, engineEnd := net.Pipe()
	defer pluginEnd.Close() //nolint:errcheck // test cleanup
	defer engineEnd.Close() //nolint:errcheck // test cleanup

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	p := NewWithConn("test-single-conn", pluginEnd)

	var receivedEvent string
	p.OnEvent(func(event string) error {
		receivedEvent = event
		return nil
	})

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	// Engine side: single connection, use MuxConn for bidirectional.
	engineConn := rpc.NewConn(engineEnd, engineEnd)
	engineMux := rpc.NewMuxConn(engineConn)
	defer engineMux.Close() //nolint:errcheck // test cleanup

	// Stage 1: Read declare-registration from plugin.
	req := readMuxRequest(t, ctx, engineMux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engineMux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Stage 2: Send configure to plugin.
	configInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{}
	_, configErr := engineMux.CallRPC(ctx, "ze-plugin-callback:configure", configInput)
	require.NoError(t, configErr)

	// Stage 3: Read declare-capabilities from plugin.
	req = readMuxRequest(t, ctx, engineMux)
	assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engineMux.SendOK(ctx, req.ID))

	// Stage 4: Send share-registry to plugin.
	registryInput := struct {
		Commands []RegistryCommand `json:"commands"`
	}{}
	_, regErr := engineMux.CallRPC(ctx, "ze-plugin-callback:share-registry", registryInput)
	require.NoError(t, regErr)

	// Stage 5: Read ready from plugin.
	req = readMuxRequest(t, ctx, engineMux)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engineMux.SendOK(ctx, req.ID))

	// Post-startup: send an event to the plugin.
	eventInput := struct {
		Event string `json:"event"`
	}{Event: `{"type":"bgp","peer":"1.2.3.4"}`}
	_, eventErr := engineMux.CallRPC(ctx, "ze-plugin-callback:deliver-event", eventInput)
	require.NoError(t, eventErr)
	assert.Equal(t, `{"type":"bgp","peer":"1.2.3.4"}`, receivedEvent)

	// Shutdown.
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "test-done"}
	_, byeErr := engineMux.CallRPC(ctx, "ze-plugin-callback:bye", byeInput)
	require.NoError(t, byeErr)

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit after bye")
	}
}

// readMuxRequest reads the next inbound request from MuxConn.Requests().
func readMuxRequest(t *testing.T, ctx context.Context, mux *rpc.MuxConn) *rpc.Request {
	t.Helper()
	select {
	case req := <-mux.Requests():
		return req
	case <-ctx.Done():
		t.Fatal("timed out waiting for request from plugin")
		return nil
	}
}

// TestRegistrationWantsConfig verifies WantsConfig is included in Stage 1 registration.
//
// VALIDATES: AC-9 - WantsConfig declared in Stage 1.
// PREVENTS: Read-only config interest lost during registration.
func TestRegistrationWantsConfig(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	reg := Registration{
		WantsConfig: []string{"bgp", "interface"},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &reg)
	}()

	// Stage 1: read declare-registration and verify WantsConfig
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)

	var regInput rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &regInput))
	assert.Equal(t, []string{"bgp", "interface"}, regInput.WantsConfig)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Complete remaining stages and shutdown
	completeStartupFromStage2(t, ctx, engine)
	shutdownPlugin(t, ctx, engine, errCh)
}

// TestRegistrationBudgets verifies VerifyBudget and ApplyBudget in Stage 1 registration.
//
// VALIDATES: AC-10 - Plugin estimates apply budget at registration.
// PREVENTS: Budget fields missing from wire protocol.
func TestRegistrationBudgets(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	reg := Registration{
		VerifyBudget: 5,
		ApplyBudget:  30,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &reg)
	}()

	// Stage 1: read declare-registration and verify budgets
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)

	var regInput rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &regInput))
	assert.Equal(t, 5, regInput.VerifyBudget)
	assert.Equal(t, 30, regInput.ApplyBudget)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Complete remaining stages and shutdown
	completeStartupFromStage2(t, ctx, engine)
	shutdownPlugin(t, ctx, engine, errCh)
}

// TestOnConfigRollbackCallback verifies SDK dispatches rollback to registered handler.
//
// VALIDATES: AC-5 - OnConfigRollback callback invoked during rollback.
// PREVENTS: Rollback events ignored by plugins that registered a handler.
func TestOnConfigRollbackCallback(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	p.OnConfigApply(func([]ConfigDiffSection) error { return nil })

	rollbackCalled := make(chan string, 1)
	p.OnConfigRollback(func(txID string) error {
		rollbackCalled <- txID
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	// A rollback undoes an accepted apply, so the transaction applies first:
	// a rollback with no open apply is a no-op that never reaches the handler
	// (TestConfigRollbackOwedOnlyForUncommittedApply).
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:config-apply", struct {
		Sections []ConfigDiffSection `json:"sections"`
	}{}))

	// Send config-rollback callback
	rollbackInput := struct {
		TransactionID string `json:"transaction-id"`
	}{TransactionID: "tx-001"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:config-rollback", rollbackInput))

	select {
	case txID := <-rollbackCalled:
		assert.Equal(t, "tx-001", txID)
	case <-time.After(time.Second):
		t.Fatal("rollback callback not called")
	}

	shutdownPlugin(t, ctx, engine, errCh)
}

// completeStartupFromStage2 completes stages 2-5 from the engine side.
func completeStartupFromStage2(t *testing.T, ctx context.Context, engine *engineSide) {
	t.Helper()

	// Stage 2: send configure
	configInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", configInput))

	// Stage 3: read and respond to declare-capabilities
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// Stage 4: send share-registry
	registryInput := struct {
		Commands []RegistryCommand `json:"commands"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", registryInput))

	// Stage 5: read and respond to ready
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))
}

// shutdownPlugin sends bye and waits for clean exit.
func shutdownPlugin(t *testing.T, ctx context.Context, engine *engineSide, errCh <-chan error) {
	t.Helper()
	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// TestSDKOnAllPluginsReadyFires verifies the OnAllPluginsReady handler runs
// when the engine sends the post-startup callback via the event loop.
//
// VALIDATES: AC-1 -- OnAllPluginsReady handler fires after post-startup
//
//	AC-6 -- external pipe plugins dispatch the callback via the
//	normal event loop, so the handler runs AFTER OnStarted returns.
//
// PREVENTS: bgp-rpki-style races where an OnStarted dispatch hits a
//
//	dispatcher registry that does not yet contain cross-phase
//	plugin commands.
func TestSDKOnAllPluginsReadyFires(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	onStartedFired := make(chan struct{}, 1)
	onAllReadyFired := make(chan struct{}, 1)

	p.OnStarted(func(context.Context) error {
		onStartedFired <- struct{}{}
		return nil
	})
	p.OnAllPluginsReady(func() error {
		onAllReadyFired <- struct{}{}
		return nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	// Stage 1: declare-registration
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Complete stages 2-5.
	completeStartupFromStage2(t, ctx, engine)

	// OnStarted must fire synchronously after stage 5 and BEFORE the event
	// loop starts processing callbacks. Drain it first.
	select {
	case <-onStartedFired:
	case <-time.After(2 * time.Second):
		t.Fatal("OnStarted did not fire after stage 5")
	}

	// OnAllPluginsReady must NOT have fired yet -- post-startup hasn't been
	// sent by the engine. Sanity check with a short poll.
	select {
	case <-onAllReadyFired:
		t.Fatal("OnAllPluginsReady fired before engine sent post-startup")
	case <-time.After(50 * time.Millisecond):
	}

	// Engine sends post-startup callback via the event loop path.
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:post-startup", nil))

	// Handler should fire now.
	select {
	case <-onAllReadyFired:
	case <-time.After(2 * time.Second):
		t.Fatal("OnAllPluginsReady did not fire after post-startup callback")
	}

	shutdownPlugin(t, ctx, engine, errCh)
}

// TestSDKOnAllPluginsReadyPropagatesError verifies that an error returned from
// the OnAllPluginsReady handler surfaces as an RPC error response to the
// engine, without crashing the plugin. The plugin continues running and
// receives subsequent callbacks (like bye) normally.
//
// VALIDATES: AC-3 -- errors from the handler do not kill the plugin.
// PREVENTS: regression where a DispatchCommand failure tears down bgp-rpki.
func TestSDKOnAllPluginsReadyPropagatesError(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	p.OnAllPluginsReady(func() error {
		return fmt.Errorf("synthetic handler failure")
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	completeStartupFromStage2(t, ctx, engine)

	// Post-startup arrives; the handler returns an error; the engine sees
	// an RPC error response, not a transport failure.
	_, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:post-startup", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "synthetic handler failure")

	// Plugin is still alive: bye works.
	shutdownPlugin(t, ctx, engine, errCh)
}

// TestSDKOnAllPluginsReadyNoHandlerIsNoop verifies that plugins that never
// register a handler accept the post-startup callback silently. This lets the
// engine fan-out the callback to every plugin without first asking which ones
// care.
//
// VALIDATES: default initCallbackDefaults entry for callbackPostStartup.
// PREVENTS: engine SendPostStartup returning "unknown method" for plugins
//
//	that do not need cross-plugin coordination.
func TestSDKOnAllPluginsReadyNoHandlerIsNoop(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	// Intentionally do NOT register OnAllPluginsReady.

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	completeStartupFromStage2(t, ctx, engine)

	// Post-startup MUST succeed against a plugin with no registered handler.
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:post-startup", nil))

	shutdownPlugin(t, ctx, engine, errCh)
}

// TestPluginAnswersRecordsWithoutDeclaringAShape checks that an SDK plugin
// writes the record sequence with nothing negotiated. The method: drive the
// five-stage startup against a fake engine, read the Stage 3 message and check
// it names no wire shape, then ask the running plugin to run one command and
// read the answer it writes.
//
// The two halves belong in one test because the second is what the first is
// for. A Stage 3 message carrying no protocol key proves only that a field
// left the wire; the answer that follows it is what proves nothing was
// negotiated away with it.
//
// VALIDATES: AC-1 in the plugin-to-engine direction -- a plugin that declares
// no protocol name still answers execute-command with a head, its records and a
// terminator.
// PREVENTS: the negotiation returning as a per-plugin setting, which would put
// two encodings of one answer back on the wire and let the engine read either.
func TestPluginAnswersRecordsWithoutDeclaringAShape(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)
	p.OnExecuteCommand(func(serial, command string, args []string, peer string, _ []PipeOperation) (string, any, error) {
		return rpc.StatusDone, map[string]any{"peers": 5}, nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	// Stage 1: declare-registration.
	req := readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)
	require.NoError(t, engine.mux.SendResult(ctx, req.ID, &rpc.DeclareRegistrationOutput{ProtocolVersion: rpc.ProtocolVersion}))

	// Stage 2: configure.
	configInput := struct {
		Sections []ConfigSection `json:"sections"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:configure", configInput))

	// Stage 3: the declaration under test.
	req = readEngineRequest(t, ctx, engine.mux)
	require.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	assert.NotContains(t, string(req.Params), "protocol",
		"stage 3 names no wire shape: one answer has one encoding")
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// Stage 4: share-registry.
	registryInput := struct {
		Commands []RegistryCommand `json:"commands"`
	}{}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:share-registry", registryInput))

	// Stage 5: ready.
	req = readEngineRequest(t, ctx, engine.mux)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engine.mux.SendOK(ctx, req.ID))

	// The answer this plugin writes, having declared nothing.
	answer, err := engine.mux.CallAnswer(ctx, "ze-plugin-callback:execute-command",
		rpc.ExecuteCommandInput{Command: "show peers"})
	require.NoError(t, err)
	assert.Equal(t, rpc.AnswerTypeDocument, answer.Type)

	items := make([]string, 0, 1)
	for record := range answer.Records {
		require.Empty(t, record.Fault)
		items = append(items, string(record.Item))
	}
	require.NoError(t, answer.Err(), "the answer must reach its terminator")
	assert.Equal(t, rpc.VerdictDone, answer.Verdict())
	require.Len(t, items, 1)
	assert.JSONEq(t, `{"peers":5}`, items[0])

	shutdownPlugin(t, ctx, engine, errCh)
}

// TestPluginRecordEnvelopeErrorsRefused checks that a command handler naming
// the envelope the rejected rows travel under is refused on BOTH transports.
// The method: one plugin over the socket and one over the direct bridge answer
// with a walk whose Key is rpc.AnswerErrorsKey, and each engine call is
// expected to come back with the reserved-envelope refusal.
//
// The two transports carry the answer differently -- the socket writes a record
// for each row, the bridge marshals one value -- so a refusal in one producer
// only would let the same handler be accepted in process and refused over the
// wire. Both reach the one refusal in pkg/plugin/rpc.
//
// VALIDATES: AC-9 of spec-record-answers-1-sdk-path -- a handler naming "errors"
// as its record envelope is refused, on the socket and on the bridge.
// PREVENTS: the rows a command produced and the rows it rejected landing under
// one key, where one collection overwrites the other and the terminator's two
// counts stop describing the document.
func TestPluginRecordEnvelopeErrorsRefused(t *testing.T) {
	t.Parallel()

	answerWithReservedEnvelope := func(serial, command string, args []string, peer string, _ []PipeOperation) (string, any, error) {
		rows := func(yield func(Record) bool) {
			yield(Record{Item: reservedEnvelopeRow(`{"peer":"10.0.0.1"}`)})
		}
		return rpc.StatusDone, Records{Key: rpc.AnswerErrorsKey, Rows: rows}, nil
	}

	t.Run("over the socket", func(t *testing.T) {
		t.Parallel()
		p, engine := newTestPair(t)
		p.OnExecuteCommand(answerWithReservedEnvelope)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		errCh := make(chan error, 1)
		go func() { errCh <- p.Run(ctx, &Registration{}) }()
		completeStartup(t, ctx, engine)

		_, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:execute-command",
			rpc.ExecuteCommandInput{Command: "show peers"})
		require.Error(t, err, "a handler naming the reserved envelope must be refused")
		assert.ErrorContains(t, err, rpc.ErrReservedEnvelopeKey.Error())

		cancel()
		awaitCanceledLoop(t, errCh)
	})

	t.Run("over the direct bridge", func(t *testing.T) {
		t.Parallel()
		p, engine, bridge := newBridgedTestPair(t)
		p.OnExecuteCommand(answerWithReservedEnvelope)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		errCh := make(chan error, 1)
		go func() { errCh <- p.Run(ctx, &Registration{}) }()
		completeStartup(t, ctx, engine)
		require.Eventually(t, func() bool { return bridge.HasExecuteCommand() }, 2*time.Second, 10*time.Millisecond,
			"the bridge's execute-command handler is set after startup")

		_, err := bridge.ExecuteCommand(ctx, "serial-1", "show peers", nil, "", nil)
		require.Error(t, err, "a handler naming the reserved envelope must be refused")
		assert.ErrorIs(t, err, rpc.ErrReservedEnvelopeKey,
			"the in-process refusal is the same error the wire producer returns")

		byeParams, marshalErr := json.Marshal(struct {
			Reason string `json:"reason"`
		}{Reason: "done"})
		require.NoError(t, marshalErr)
		_, sendErr := bridge.SendCallback(ctx, callbackBye, byeParams)
		require.NoError(t, sendErr)

		select {
		case err := <-errCh:
			require.NoError(t, err)
		case <-time.After(2 * time.Second):
			t.Fatal("plugin did not exit")
		}
	})
}

// reservedEnvelopeRow is one row of the answer above, appended into whatever
// buffer the SDK offers it. No row of that answer ever reaches the wire: the
// envelope is refused before the first line.
type reservedEnvelopeRow string

// AppendTo appends the row's JSON to buf and returns the extended slice.
func (r reservedEnvelopeRow) AppendTo(buf []byte) []byte { return append(buf, r...) }

// TestSDKPluginWithoutOperationCallbacksAnswersUnknownMethod is the reason a
// coarse root node is applied through config-apply rather than through
// config-operation-apply. A plugin that registers no operation callback still
// answers config-apply, because initCallbackDefaults registers a default for
// it. None of the five config-operation-* methods has a default, so the same
// plugin answers "unknown method" to each of them.
//
// VALIDATES: A-3 of spec-config-apply-ordering-covers-every-root, at the
// dispatcher rather than by reading it.
// PREVENTS: a later change routing an uncovered participant's node to
// config-operation-apply, which would abort every reload touching a root that
// decomposes nothing.
func TestSDKPluginWithoutOperationCallbacksAnswersUnknownMethod(t *testing.T) {
	t.Parallel()

	p, engine := newTestPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	operation := ConfigOperation{
		ID:     "op-1",
		Root:   "rsvp-te",
		Owner:  "test-plugin",
		Type:   ConfigOperationType("add-tunnel"),
		Verb:   VerbCreate,
		Target: ResourceRef{Kind: ResourceKind("tunnel"), Name: "lsp1"},
	}
	for _, method := range []string{
		"ze-plugin-callback:config-operation-decompose",
		"ze-plugin-callback:config-operation-verify",
		"ze-plugin-callback:config-operation-apply",
		"ze-plugin-callback:config-operation-rollback",
		"ze-plugin-callback:config-operation-commit",
	} {
		_, err := engine.mux.CallRPC(ctx, method, ConfigOperationApplyInput{TransactionID: "tx-1", Operation: operation})
		require.Error(t, err, "%s answered without a registered callback", method)
		assert.Contains(t, err.Error(), "unknown method", "%s", method)
	}

	// The section route the coarse node takes is answered by the same plugin.
	applyInput := struct {
		Sections []ConfigDiffSection `json:"sections"`
	}{Sections: []ConfigDiffSection{{Root: "rsvp-te", Changed: `{"rsvp-te/lsp/lsp1":{}}`}}}
	_, err := engine.mux.CallRPC(ctx, "ze-plugin-callback:config-apply", applyInput)
	require.NoError(t, err, "config-apply has an SDK default, which is what the coarse node relies on")

	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "done"}
	require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", byeInput))

	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit")
	}
}

// Both callback transports propagate the absolute owner deadline, refuse an
// already-expired request before mutation, and acknowledge only handler return.
func TestConfigCompleteDeadlineAndReceipt(t *testing.T) {
	for _, bridged := range []bool{false, true} {
		t.Run(fmt.Sprintf("bridge=%t", bridged), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var p *Plugin
			var engine *engineSide
			var bridge *rpc.DirectBridge
			if bridged {
				p, _, bridge = newBridgedTestPair(t)
			} else {
				p, engine = newTestPair(t)
			}
			entered := make(chan struct{}, 1)
			released := make(chan struct{})
			p.OnConfigComplete(func(ownerCtx context.Context, input ConfigCompleteInput) error {
				deadline, ok := ownerCtx.Deadline()
				if !ok || deadline.UnixMilli() != input.DeadlineMS {
					return errors.New("owner did not receive the request deadline")
				}
				entered <- struct{}{}
				<-ownerCtx.Done()
				close(released)
				return ownerCtx.Err()
			})
			done := make(chan error, 1)
			if bridged {
				go func() { done <- p.bridgeEventLoop(ctx) }()
			} else {
				go func() { done <- p.Run(ctx, &Registration{}) }()
				completeStartup(t, ctx, engine)
			}
			call := func(input ConfigCompleteInput) rpc.ConfigCompleteOutput {
				t.Helper()
				var raw json.RawMessage
				var err error
				if bridged {
					params, marshalErr := json.Marshal(input)
					require.NoError(t, marshalErr)
					raw, err = bridge.SendCallback(ctx, callbackConfigComplete, params)
				} else {
					raw, err = engine.mux.CallRPC(ctx, callbackConfigComplete, input)
				}
				require.NoError(t, err)
				var out rpc.ConfigCompleteOutput
				require.NoError(t, json.Unmarshal(raw, &out))
				return out
			}
			input := ConfigCompleteInput{TransactionID: "original", Accepted: true, DeadlineMS: time.Now().Add(time.Second).UnixMilli()}
			out := call(input)
			require.Equal(t, input.TransactionID, out.TransactionID)
			require.True(t, out.Accepted)
			require.Equal(t, rpc.StatusError, out.Status)
			require.Contains(t, out.Error, context.DeadlineExceeded.Error())
			select {
			case <-released:
			default:
				t.Fatal("receipt arrived before cleanup returned")
			}
			<-entered
			input.TransactionID = "expired"
			out = call(input)
			require.Equal(t, "expired", out.TransactionID)
			require.Equal(t, rpc.StatusError, out.Status)
			select {
			case <-entered:
				t.Fatal("expired completion mutated owner state")
			default:
			}
			cancel()
			awaitCanceledLoop(t, done)
		})
	}
}

// A missing or null decision must never turn into rejected cleanup on either
// transport; explicit false and true still reach the owner and get receipts.
func TestConfigCompleteRequiresDecision(t *testing.T) {
	for _, bridged := range []bool{false, true} {
		t.Run(fmt.Sprintf("bridge=%t", bridged), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var p *Plugin
			var engine *engineSide
			var bridge *rpc.DirectBridge
			if bridged {
				p, _, bridge = newBridgedTestPair(t)
			} else {
				p, engine = newTestPair(t)
			}
			calls := make(chan ConfigCompleteInput, 4)
			p.OnConfigComplete(func(_ context.Context, input ConfigCompleteInput) error {
				calls <- input
				return nil
			})
			done := make(chan error, 1)
			if bridged {
				go func() { done <- p.bridgeEventLoop(ctx) }()
			} else {
				go func() { done <- p.Run(ctx, &Registration{}) }()
				completeStartup(t, ctx, engine)
			}
			defer func() {
				cancel()
				awaitCanceledLoop(t, done)
			}()
			for _, decision := range []string{"missing", "null", "false", "true"} {
				t.Run(decision, func(t *testing.T) {
					deadline := time.Now().Add(time.Second).UnixMilli()
					field := ""
					if decision != "missing" {
						field = `,"accepted":` + decision
					}
					params := json.RawMessage(fmt.Sprintf(`{"transaction-id":"original","deadline-ms":%d%s}`, deadline, field))
					var raw json.RawMessage
					var err error
					if bridged {
						raw, err = bridge.SendCallback(ctx, callbackConfigComplete, params)
					} else {
						raw, err = engine.mux.CallRPC(ctx, callbackConfigComplete, params)
					}
					if decision == "missing" || decision == "null" {
						assert.Error(t, err, "malformed completion must be refused")
						select {
						case input := <-calls:
							t.Errorf("malformed completion invoked cleanup: %+v", input)
						default:
						}
						return
					}
					require.NoError(t, err)
					var out rpc.ConfigCompleteOutput
					require.NoError(t, json.Unmarshal(raw, &out))
					require.Equal(t, "original", out.TransactionID)
					require.Equal(t, decision == "true", out.Accepted)
					require.Equal(t, rpc.StatusOK, out.Status)
					select {
					case input := <-calls:
						require.Equal(t, "original", input.TransactionID)
						require.Equal(t, decision == "true", input.Accepted)
						require.Equal(t, deadline, input.DeadlineMS)
					default:
						t.Fatal("explicit decision did not invoke cleanup")
					}
				})
			}
		})
	}
}
