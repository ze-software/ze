package sdk

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestConfigVerifyWithContextPreservesWarningsAndCapabilities verifies that
// OnConfigVerifyWithContext and OnConfigOperationVerifyWithContext receive
// Origin (including SessionRoute), return structured Warnings, preserve
// Warnings when composeCapabilityVerify attaches candidate Capabilities, and
// behave identically across DirectBridge and JSON-RPC MuxConn transports.
//
// VALIDATES: AC-1 and AC-2 across SDK callbacks, composeCapabilityVerify,
// DirectBridge, and JSON-RPC transports.
// PREVENTS: composeCapabilityVerify dropping Warnings or transport divergence
// between internal and external plugins.
func TestConfigVerifyWithContextPreservesWarningsAndCapabilities(t *testing.T) {
	t.Parallel()

	origin := &rpc.VerifyOrigin{
		Surface:         "ssh",
		RemoteAddr:      "198.51.100.7",
		SupportsConfirm: true,
		SessionRoute: &rpc.SessionRoute{
			EgressInterface: "eth0",
			VRF:             "mgmt",
			RoutePrefix:     "198.51.100.0/24",
			RouteProtocol:   "bgp",
			NextHop:         "192.0.2.254",
		},
	}
	wantWarnings := []rpc.VerifyWarning{
		{
			Code:     "bgp-session-path",
			Severity: rpc.VerifyWarningSeverityRisk,
			Subject:  "peer 192.0.2.254",
			Message:  "changing this peer may drop your SSH session",
			Fix:      "run commit confirmed 120",
		},
	}
	capDecl := CapabilityDeclaration{
		Capabilities: []CapabilityDecl{
			{Code: 75, Encoding: CapEncodingHex, Payload: "01", Peers: []string{"a"}},
		},
	}
	sections := declarationSections(t, capDecl)

	verifyInput := rpc.ConfigVerifyInput{Sections: sections, Origin: origin}
	verifyRaw, err := json.Marshal(verifyInput)
	require.NoError(t, err)

	opInput := rpc.ConfigOperationVerifyInput{
		TransactionID: "tx-op-1",
		Operation:     rpc.ConfigOperation{ID: "op-1", Root: "bgp", Owner: "bgp", Verb: rpc.VerbModify},
		Origin:        origin,
	}
	opRaw, err := json.Marshal(opInput)
	require.NoError(t, err)

	// Sub-check 1: composeCapabilityVerify preserves both Warnings and Capabilities.
	p, engine := newTestPair(t)
	p.OnConfigApply(func([]ConfigDiffSection) error { return nil })
	p.DeclareCapabilitiesFrom(declarationExtractor)
	p.OnConfigVerifyWithContext(func(gotSections []ConfigSection, gotOrigin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		assert.Equal(t, origin, gotOrigin)
		assert.Len(t, gotSections, 1)
		return wantWarnings, nil
	})
	p.OnConfigOperationVerifyWithContext(func(got rpc.ConfigOperationVerifyInput) ([]rpc.VerifyWarning, error) {
		assert.Equal(t, origin, got.Origin)
		assert.Equal(t, "op-1", got.Operation.ID)
		return wantWarnings, nil
	})
	p.composeCapabilityVerify()

	p.mu.Lock()
	verifyCB := p.callbacks[callbackConfigVerify]
	opVerifyCB := p.callbacks[callbackOpVerify]
	p.mu.Unlock()

	directAnswer, err := verifyCB(verifyRaw)
	require.NoError(t, err)
	var composedOut rpc.ConfigVerifyOutput
	require.NoError(t, json.Unmarshal(directAnswer, &composedOut))
	assert.Equal(t, rpc.StatusOK, composedOut.Status)
	assert.Equal(t, wantWarnings, composedOut.Warnings)
	require.NotNil(t, composedOut.Capabilities)
	assert.Equal(t, capDecl.Capabilities, composedOut.Capabilities.Capabilities)

	opAnswer, err := opVerifyCB(opRaw)
	require.NoError(t, err)
	var opOut rpc.ConfigOperationVerifyOutput
	require.NoError(t, json.Unmarshal(opAnswer, &opOut))
	assert.Equal(t, rpc.StatusOK, opOut.Status)
	assert.Equal(t, wantWarnings, opOut.Warnings)

	// Sub-check 2: JSON-RPC MuxConn transport parity over full Run loop.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.Run(ctx, &Registration{})
	}()

	completeStartup(t, ctx, engine)

	rpcVerifyRaw, err := engine.mux.CallRPC(ctx, callbackConfigVerify, verifyInput)
	require.NoError(t, err)
	var rpcVerifyOut rpc.ConfigVerifyOutput
	require.NoError(t, json.Unmarshal(rpcVerifyRaw, &rpcVerifyOut))
	assert.Equal(t, composedOut, rpcVerifyOut)

	rpcOpRaw, err := engine.mux.CallRPC(ctx, callbackOpVerify, opInput)
	require.NoError(t, err)
	var rpcOpOut rpc.ConfigOperationVerifyOutput
	require.NoError(t, json.Unmarshal(rpcOpRaw, &rpcOpOut))
	assert.Equal(t, opOut, rpcOpOut)

	byeInput := struct {
		Reason string `json:"reason"`
	}{Reason: "test done"}
	_, _ = engine.mux.CallRPC(ctx, callbackBye, byeInput)
	cancel()
	require.NoError(t, <-errCh)

	// Sub-check 3: DirectBridge transport parity over full BridgedConn Run loop.
	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() {
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})
	bridgedEngine := &engineSide{
		mux: rpc.NewMuxConn(rpc.NewConn(engineEnd, engineEnd)),
	}
	t.Cleanup(func() {
		bridgedEngine.mux.Close() //nolint:errcheck // test cleanup
	})
	pBridge := NewWithConn("bridged-test", rpc.NewBridgedConn(pluginEnd, bridge))
	pBridge.OnConfigApply(func([]ConfigDiffSection) error { return nil })
	pBridge.DeclareCapabilitiesFrom(declarationExtractor)
	pBridge.OnConfigVerifyWithContext(func(gotSections []ConfigSection, gotOrigin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		assert.Equal(t, origin, gotOrigin)
		assert.Len(t, gotSections, 1)
		return wantWarnings, nil
	})
	pBridge.OnConfigOperationVerifyWithContext(func(got rpc.ConfigOperationVerifyInput) ([]rpc.VerifyWarning, error) {
		assert.Equal(t, origin, got.Origin)
		assert.Equal(t, "op-1", got.Operation.ID)
		return wantWarnings, nil
	})

	bridgeCtx, bridgeCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer bridgeCancel()
	bridgeErrCh := make(chan error, 1)
	go func() {
		bridgeErrCh <- pBridge.Run(bridgeCtx, &Registration{})
	}()

	completeStartup(t, bridgeCtx, bridgedEngine)

	bridgeVerifyRaw, err := bridge.SendCallback(bridgeCtx, callbackConfigVerify, verifyRaw)
	require.NoError(t, err)
	var bridgeVerifyOut rpc.ConfigVerifyOutput
	require.NoError(t, json.Unmarshal(bridgeVerifyRaw, &bridgeVerifyOut))
	assert.Equal(t, composedOut, bridgeVerifyOut)

	bridgeOpRaw, err := bridge.SendCallback(bridgeCtx, callbackOpVerify, opRaw)
	require.NoError(t, err)
	var bridgeOpOut rpc.ConfigOperationVerifyOutput
	require.NoError(t, json.Unmarshal(bridgeOpRaw, &bridgeOpOut))
	assert.Equal(t, opOut, bridgeOpOut)

	_, _ = bridgedEngine.mux.CallRPC(bridgeCtx, callbackBye, byeInput)
	bridgeCancel()
	require.NoError(t, <-bridgeErrCh)
}

// TestLegacyOnConfigVerifyRemainsCompatible verifies that existing
// OnConfigVerify and OnConfigOperationVerify handlers ignore the extra origin
// JSON field and emit zero warnings.
//
// VALIDATES: A-1 and AC-2 preservation for legacy verify handlers.
// PREVENTS: Additive Origin field breaking older plugins or emitting stray warnings.
func TestLegacyOnConfigVerifyRemainsCompatible(t *testing.T) {
	t.Parallel()

	p, _ := newTestPair(t)
	p.OnConfigApply(func([]ConfigDiffSection) error { return nil })

	var sawSection bool
	p.OnConfigVerify(func(sections []ConfigSection) error {
		sawSection = len(sections) == 1 && sections[0].Root == "bgp"
		return nil
	})
	var sawOp bool
	p.OnConfigOperationVerify(func(input ConfigOperationVerifyInput) error {
		sawOp = input.Operation.ID == "op-legacy"
		return nil
	})

	verifyParams, err := json.Marshal(rpc.ConfigVerifyInput{
		Sections: []ConfigSection{{Root: "bgp", Data: `{}`}},
		Origin: &rpc.VerifyOrigin{
			Surface:    "ssh",
			RemoteAddr: "198.51.100.7",
		},
	})
	require.NoError(t, err)

	answer, err := p.callbacks[callbackConfigVerify](verifyParams)
	require.NoError(t, err)
	assert.True(t, sawSection)
	var rawMap map[string]any
	require.NoError(t, json.Unmarshal(answer, &rawMap))
	assert.Equal(t, rpc.StatusOK, rawMap["status"])
	assert.NotContains(t, rawMap, "warnings")

	opParams, err := json.Marshal(rpc.ConfigOperationVerifyInput{
		TransactionID: "tx-legacy",
		Operation:     rpc.ConfigOperation{ID: "op-legacy", Root: "bgp", Owner: "bgp", Verb: rpc.VerbModify},
		Origin:        &rpc.VerifyOrigin{Surface: "ssh", RemoteAddr: "198.51.100.7"},
	})
	require.NoError(t, err)

	opAnswer, err := p.callbacks[callbackOpVerify](opParams)
	require.NoError(t, err)
	assert.True(t, sawOp)
	var opMap map[string]any
	require.NoError(t, json.Unmarshal(opAnswer, &opMap))
	assert.Equal(t, rpc.StatusOK, opMap["status"])
	assert.NotContains(t, opMap, "warnings")
}
