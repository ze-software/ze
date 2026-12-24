package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// helper: create a connected PluginConn pair (engine side + plugin side)
// using a single net.Pipe.
func newTestPluginConn(t *testing.T) (engineConn, pluginConn *PluginConn) {
	t.Helper()

	engineEnd, pluginEnd := net.Pipe()
	t.Cleanup(func() {
		engineEnd.Close() //nolint:errcheck // test cleanup
		pluginEnd.Close() //nolint:errcheck // test cleanup
	})

	engineConn = NewPluginConn(engineEnd, engineEnd)
	pluginConn = NewPluginConn(pluginEnd, pluginEnd)

	return engineConn, pluginConn
}

// TestRPCDeclareRegistration verifies Stage 1: plugin declares registration via RPC.
//
// VALIDATES: Plugin sends declare-registration RPC, engine receives and parses it.
// PREVENTS: Registration data lost in transit or mis-parsed.
func TestRPCDeclareRegistration(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	regInput := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Families: []rpc.FamilyDecl{
			{Name: "ipv4/unicast", Mode: "both"},
			{Name: "ipv4/flow", Mode: "decode"},
		},
		Commands: []rpc.CommandDecl{
			{Name: "show-routes"},
		},
		WantsConfig: []string{"bgp"},
		Schemas: []rpc.SchemaDecl{{
			Module:    "ze-test",
			Namespace: "urn:ze:test",
			Handlers:  []string{"test"},
		}},
	}

	// Plugin sends declare-registration via plugin conn (write side)
	done := make(chan error, 1)
	go func() {
		done <- pluginConn.sendDeclareRegistration(context.Background(), regInput)
	}()

	// Engine receives via plugin conn (read side)
	req, err := engineConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)

	// Parse the params
	var received rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &received))
	assert.Equal(t, 2, len(received.Families))
	assert.Equal(t, "ipv4/unicast", received.Families[0].Name)
	assert.Equal(t, "both", received.Families[0].Mode)
	assert.Equal(t, 1, len(received.Commands))
	assert.Equal(t, "show-routes", received.Commands[0].Name)
	assert.Equal(t, []string{"bgp"}, received.WantsConfig)
	require.Len(t, received.Schemas, 1)
	assert.Equal(t, "ze-test", received.Schemas[0].Module)

	// Engine sends response
	require.NoError(t, engineConn.SendResult(context.Background(), req.ID, nil))

	// Plugin should complete without error
	require.NoError(t, <-done)
}

// TestRPCConfigure verifies Stage 2: engine delivers config to plugin via RPC.
//
// VALIDATES: Engine sends configure RPC on callback socket, plugin receives config sections.
// PREVENTS: Config delivery failing or sections being lost.
func TestRPCConfigure(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	sections := []rpc.ConfigSection{
		{Root: "bgp", Data: `{"router-id":"1.2.3.4"}`},
	}

	// Engine sends configure via engine conn (callback write side)
	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendConfigure(context.Background(), sections, nil, nil, nil)
	}()

	// Plugin receives via engine conn (callback read side)
	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:configure", req.Method)

	var input rpc.ConfigureInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, 1, len(input.Sections))
	assert.Equal(t, "bgp", input.Sections[0].Root)
	assert.Equal(t, `{"router-id":"1.2.3.4"}`, input.Sections[0].Data)

	// Plugin sends response
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, nil))

	require.NoError(t, <-done)
}

// TestRPCConfigureCarriesClaims verifies that the exclusive-role claim set
// rides the Stage-2 configure callback.
//
// VALIDATES: SendConfigure puts the claims on the wire, in the same message as
// the config sections. Stage 2 is part of the sequential startup handshake, so
// this is what makes a role decision ordered before the engine starts peers.
// PREVENTS: the claim set silently not reaching the plugin, which would leave
// bgp-adj-rib-in self-replaying alongside bgp-rs and announcing a route twice
// (test/plugin/rfc7606-relay-one-field, test/plugin/llgr-readvertise-multipeer).
func TestRPCConfigureCarriesClaims(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendConfigure(context.Background(),
			[]rpc.ConfigSection{{Root: "bgp", Data: `{}`}},
			[]string{"bgp-peer-up-replay"},
			[]rpc.BusCatalogEntry{{
				Message:     "bgp:update",
				SenderKinds: []string{"bgp"},
				Tags:        []rpc.MessageTagDecl{{Name: "direction", Values: []string{"received", "sent"}}},
			}},
			&rpc.BusParticipantFilter{
				ParticipantPath: "/endpoint/test",
				EndpointName:    "test",
				SendToAll:       true,
				ReceiveFromAll:  true,
			})
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:configure", req.Method)

	var input rpc.ConfigureInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, []string{"bgp-peer-up-replay"}, input.Claims,
		"the claim set must arrive with the Stage-2 configure callback")
	assert.Len(t, input.BusCatalog, 1, "the bus catalog must arrive with the Stage-2 configure callback")
	assert.Equal(t, "bgp:update", input.BusCatalog[0].Message)
	require.NotNil(t, input.ParticipantFilter, "the participant filter must arrive with the Stage-2 configure callback")
	assert.Equal(t, "/endpoint/test", input.ParticipantFilter.ParticipantPath)
	assert.True(t, input.ParticipantFilter.SendToAll)
	assert.True(t, input.ParticipantFilter.ReceiveFromAll)
	assert.Equal(t, 1, len(input.Sections), "claims must not displace the config sections")

	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestRPCDeclareCapabilities verifies Stage 3: plugin declares capabilities via RPC.
//
// VALIDATES: Plugin sends declare-capabilities RPC with capability list.
// PREVENTS: Capability codes or payloads being corrupted.
func TestRPCDeclareCapabilities(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	caps := &rpc.DeclareCapabilitiesInput{
		Capabilities: []rpc.CapabilityDecl{
			{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "40780078"},
			{Code: 2}, // route-refresh, no payload
		},
	}

	done := make(chan error, 1)
	go func() {
		done <- pluginConn.sendDeclareCapabilities(context.Background(), caps)
	}()

	req, err := engineConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)

	var received rpc.DeclareCapabilitiesInput
	require.NoError(t, json.Unmarshal(req.Params, &received))
	assert.Equal(t, 2, len(received.Capabilities))
	assert.Equal(t, uint8(64), received.Capabilities[0].Code)
	assert.Equal(t, "40780078", received.Capabilities[0].Payload)
	assert.Equal(t, uint8(2), received.Capabilities[1].Code)

	require.NoError(t, engineConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestRPCShareRegistry verifies Stage 4: engine shares command registry via RPC.
//
// VALIDATES: Engine sends share-registry RPC with command list.
// PREVENTS: Registry data being lost during Stage 4.
func TestRPCShareRegistry(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	commands := []rpc.RegistryCommand{
		{Name: "show-routes", Plugin: "flowspec", Encoding: "text"},
		{Name: "clear-rib", Plugin: "rib", Encoding: "text"},
	}

	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendShareRegistry(context.Background(), commands)
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:share-registry", req.Method)

	var input rpc.ShareRegistryInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, 2, len(input.Commands))
	assert.Equal(t, "show-routes", input.Commands[0].Name)
	assert.Equal(t, "flowspec", input.Commands[0].Plugin)

	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestRPCReady verifies Stage 5: plugin signals readiness via RPC.
//
// VALIDATES: Plugin sends ready RPC, engine acknowledges.
// PREVENTS: Ready signal not reaching engine.
func TestRPCReady(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan error, 1)
	go func() {
		done <- pluginConn.SendReady(context.Background())
	}()

	req, err := engineConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)

	require.NoError(t, engineConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestRPCDeliverEvent verifies runtime event delivery via callback RPC.
//
// VALIDATES: Engine delivers BGP event to plugin via deliver-event RPC.
// PREVENTS: Events being lost or malformed during delivery.
func TestRPCDeliverEvent(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	eventJSON := `{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`

	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendDeliverEvent(context.Background(), eventJSON)
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:deliver-event", req.Method)

	var input rpc.DeliverEventInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, eventJSON, input.Event)

	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestRPCEncodeNLRI verifies encode-nlri callback RPC.
//
// VALIDATES: Engine sends encode request, plugin returns hex result.
// PREVENTS: Encode request/response corruption.
func TestRPCEncodeNLRI(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan struct {
		hex string
		err error
	}, 1)
	go func() {
		hex, err := engineConn.SendEncodeNLRI(context.Background(), "ipv4/flow", []string{"match", "source", "10.0.0.0/24"})
		done <- struct {
			hex string
			err error
		}{hex, err}
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:encode-nlri", req.Method)

	// Plugin responds with hex
	result := map[string]string{"hex": "180a0000"}
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, result))

	r := <-done
	require.NoError(t, r.err)
	assert.Equal(t, "180a0000", r.hex)
}

// TestRPCDecodeNLRI verifies decode-nlri callback RPC.
//
// VALIDATES: Engine sends decode request, plugin returns JSON result.
// PREVENTS: Decode request/response corruption.
func TestRPCDecodeNLRI(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan struct {
		json string
		err  error
	}, 1)
	go func() {
		j, err := engineConn.SendDecodeNLRI(context.Background(), "ipv4/flow", "180a0000", false, false)
		done <- struct {
			json string
			err  error
		}{j, err}
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:decode-nlri", req.Method)

	result := rpc.DecodeNLRIOutput{JSON: json.RawMessage(`[{"source":"10.0.0.0/24"}]`)}
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, result))

	r := <-done
	require.NoError(t, r.err)
	assert.Equal(t, `[{"source":"10.0.0.0/24"}]`, r.json)
}

// TestRPCBye verifies clean shutdown via bye RPC.
//
// VALIDATES: Engine sends bye, plugin receives and acknowledges.
// PREVENTS: Shutdown not being communicated to plugin.
func TestRPCBye(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendBye(context.Background(), "shutdown")
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:bye", req.Method)

	var input rpc.ByeInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "shutdown", input.Reason)

	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestSlowPluginFatal verifies that slow event delivery causes a timeout error.
//
// VALIDATES: deliver-event with timeout returns error if plugin doesn't respond.
// PREVENTS: Engine hanging indefinitely on slow plugin.
func TestSlowPluginFatal(t *testing.T) {
	t.Parallel()

	engineConn, _ := newTestPluginConn(t)

	// Use a very short timeout
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	// Send event but plugin never reads — should timeout.
	// With net.Pipe, writes block when reader isn't reading,
	// so writeWithContext will return context.DeadlineExceeded.
	err := engineConn.SendDeliverEvent(ctx, `{"type":"bgp"}`)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

// TestRPCRequestIDRoundTrip verifies that request IDs survive the round trip.
//
// VALIDATES: ID set on request is echoed in response.
// PREVENTS: ID correlation breaking.
func TestRPCRequestIDRoundTrip(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan error, 1)
	go func() {
		done <- pluginConn.SendReady(context.Background())
	}()

	req, err := engineConn.ReadRequest(context.Background())
	require.NoError(t, err)

	// Verify request has a non-zero ID
	assert.NotZero(t, req.ID)

	// Send response with same ID
	require.NoError(t, engineConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestRPCErrorResponse verifies that error responses are propagated.
//
// VALIDATES: RPC error from engine is returned as Go error to plugin.
// PREVENTS: Errors being silently swallowed.
func TestRPCErrorResponse(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan error, 1)
	go func() {
		done <- pluginConn.SendReady(context.Background())
	}()

	req, err := engineConn.ReadRequest(context.Background())
	require.NoError(t, err)

	// Send error response
	require.NoError(t, engineConn.SendError(context.Background(), req.ID, "stage-timeout"))

	err = <-done
	require.Error(t, err)
	assert.Contains(t, err.Error(), "stage-timeout")
}

// TestRPCFullStartupCycle verifies the complete 5-stage startup + bye via PluginConn.
//
// VALIDATES: All 5 stages execute in order using typed RPC methods.
// PREVENTS: Protocol violations when stages are chained together.
func TestRPCFullStartupCycle(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Run plugin side in background (simulates a real plugin)
	errCh := make(chan error, 1)
	go func() {
		// Stage 1: plugin sends declare-registration
		if err := pluginConn.sendDeclareRegistration(ctx, &rpc.DeclareRegistrationInput{
			ProtocolVersion: rpc.ProtocolVersion,
			Families:        []rpc.FamilyDecl{{Name: "ipv4/unicast", Mode: "both"}},
			Commands:        []rpc.CommandDecl{{Name: "show-routes"}},
			WantsConfig:     []string{"bgp"},
		}); err != nil {
			errCh <- err
			return
		}

		// Stage 2: plugin receives configure
		req, err := pluginConn.ReadRequest(ctx)
		if err != nil {
			errCh <- err
			return
		}
		if err := pluginConn.SendResult(ctx, req.ID, nil); err != nil {
			errCh <- err
			return
		}

		// Stage 3: plugin sends declare-capabilities
		if err := pluginConn.sendDeclareCapabilities(ctx, &rpc.DeclareCapabilitiesInput{}); err != nil {
			errCh <- err
			return
		}

		// Stage 4: plugin receives share-registry
		req, err = pluginConn.ReadRequest(ctx)
		if err != nil {
			errCh <- err
			return
		}
		if err := pluginConn.SendResult(ctx, req.ID, nil); err != nil {
			errCh <- err
			return
		}

		// Stage 5: plugin sends ready
		if err := pluginConn.SendReady(ctx); err != nil {
			errCh <- err
			return
		}

		// Runtime: plugin receives bye
		req, err = pluginConn.ReadRequest(ctx)
		if err != nil {
			errCh <- err
			return
		}

		var bye rpc.ByeInput
		if err := json.Unmarshal(req.Params, &bye); err != nil {
			errCh <- err
			return
		}
		if err := pluginConn.SendResult(ctx, req.ID, nil); err != nil {
			errCh <- err
			return
		}

		errCh <- nil
	}()

	// Engine side: orchestrate the 5-stage protocol

	// Stage 1: engine reads declare-registration
	req, err := engineConn.ReadRequest(ctx)
	require.NoError(t, err)
	assert.Equal(t, rpc.MethodDeclareRegistration, req.Method)

	var regInput rpc.DeclareRegistrationInput
	require.NoError(t, json.Unmarshal(req.Params, &regInput))
	assert.Equal(t, 1, len(regInput.Families))
	assert.Equal(t, []string{"bgp"}, regInput.WantsConfig)
	require.NoError(t, engineConn.SendResult(ctx, req.ID, nil))

	// Stage 2: engine sends configure
	require.NoError(t, engineConn.SendConfigure(ctx, []rpc.ConfigSection{
		{Root: "bgp", Data: `{"router-id":"1.2.3.4"}`},
	}, nil, nil, nil))

	// Stage 3: engine reads declare-capabilities
	req, err = engineConn.ReadRequest(ctx)
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-engine:declare-capabilities", req.Method)
	require.NoError(t, engineConn.SendResult(ctx, req.ID, nil))

	// Stage 4: engine sends share-registry
	require.NoError(t, engineConn.SendShareRegistry(ctx, []rpc.RegistryCommand{
		{Name: "show-routes", Plugin: "test-plugin", Encoding: "text"},
	}))

	// Stage 5: engine reads ready
	req, err = engineConn.ReadRequest(ctx)
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-engine:ready", req.Method)
	require.NoError(t, engineConn.SendResult(ctx, req.ID, nil))

	// Shutdown: engine sends bye
	require.NoError(t, engineConn.SendBye(ctx, "test-complete"))

	// Plugin should exit cleanly
	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("plugin did not exit after bye")
	}
}

// TestEngineCallRPCIDVerification verifies that engine-side callRPC rejects
// responses with mismatched IDs.
//
// VALIDATES: Engine detects response ID mismatch (same safety as SDK).
// PREVENTS: Buggy plugin sending wrong response ID going undetected.
func TestEngineCallRPCIDVerification(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Engine sends an RPC via callRPC
	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendReady(ctx)
	}()

	// Plugin reads request
	req, err := pluginConn.ReadRequest(ctx)
	require.NoError(t, err)

	// Plugin responds with WRONG ID (original ID + 999)
	wrongID := req.ID + 999
	require.NoError(t, pluginConn.SendResult(ctx, wrongID, nil))

	// Engine should detect the mismatch
	err = <-done
	require.Error(t, err)
	assert.Contains(t, err.Error(), "id mismatch")
}

// TestEngineExecuteCommand verifies execute-command RPC from engine to plugin.
//
// It runs over a multiplexed connection, which is how production wires every
// plugin (Process.attachConn): an answer is many lines routed by id, and only
// MuxConn routes them.
//
// VALIDATES: Engine sends execute-command, plugin answers with a head, an item
// and a terminator, and the engine reads the status and the data out of it.
// PREVENTS: execute-command not being available on engine side.
func TestEngineExecuteCommand(t *testing.T) {
	t.Parallel()

	engineConn, pluginEnd := newMuxEnginePluginConn(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	done := make(chan struct {
		output *rpc.ExecuteCommandOutput
		err    error
	}, 1)
	go func() {
		input := &rpc.ExecuteCommandInput{Serial: "abc123", Command: "show-routes", Args: []string{"ipv4"}, Peer: "10.0.0.1"}
		out, err := engineConn.SendExecuteCommand(ctx, input)
		done <- struct {
			output *rpc.ExecuteCommandOutput
			err    error
		}{out, err}
	}()

	req, err := pluginEnd.ReadRequest(ctx)
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:execute-command", req.Method)

	var input rpc.ExecuteCommandInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "abc123", input.Serial)
	assert.Equal(t, "show-routes", input.Command)
	assert.Equal(t, []string{"ipv4"}, input.Args)
	assert.Equal(t, "10.0.0.1", input.Peer)

	head := rpc.AnswerTail{}
	require.NoError(t, rpc.WriteDocumentAnswer(pluginEnd.AnswerWriter(ctx), req.ID, head,
		json.RawMessage(`{"routes":[]}`)))

	r := <-done
	require.NoError(t, r.err)
	assert.Equal(t, "done", r.output.Status)
	assert.JSONEq(t, `{"routes":[]}`, string(r.output.Data))
}

// TestEngineExecuteCommandDirectBridge verifies execute-command uses the typed
// DirectBridge handler when available instead of sending a JSON callback frame.
//
// VALIDATES: internal engine-to-plugin command forwarding bypasses socket RPC.
// PREVENTS: command forwarding reintroducing JSON marshal/unmarshal on DirectBridge.
func TestEngineExecuteCommandDirectBridge(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)
	bridge := rpc.NewDirectBridge()
	args := []string{"peer key with spaces", `quote"inside`, `slash\inside`}

	var gotSerial string
	var gotCommand string
	var gotArgs []string
	var gotPeer string
	bridge.SetExecuteCommand(func(serial, command string, args []string, peer string, _ []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		gotSerial = serial
		gotCommand = command
		gotArgs = append(gotArgs, args...)
		gotPeer = peer
		return &rpc.ExecuteCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{"routes":[]}`)}, nil
	})
	bridge.SetReady()
	engineConn.SetBridge(bridge)
	go func() {
		req := <-bridge.ExecuteCommandRequests()
		out, err := bridge.RunExecuteCommand(req)
		req.Result <- rpc.ExecuteCommandResult{Output: out, Err: err}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	input := &rpc.ExecuteCommandInput{Serial: "abc123", Command: "show-routes", Args: args, Peer: "peer selector"}
	out, err := engineConn.SendExecuteCommand(ctx, input)
	require.NoError(t, err)
	require.NotNil(t, out)
	assert.Equal(t, rpc.StatusDone, out.Status)
	assert.JSONEq(t, `{"routes":[]}`, string(out.Data))
	assert.Equal(t, "abc123", gotSerial)
	assert.Equal(t, "show-routes", gotCommand)
	assert.Equal(t, args, gotArgs)
	assert.Equal(t, "peer selector", gotPeer)

	readCtx, readCancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer readCancel()
	_, readErr := pluginConn.ReadRequest(readCtx)
	assert.ErrorIs(t, readErr, context.DeadlineExceeded)
}

// VALIDATES: spec-vrf-4a AC-2: over the in-process bridge, a request that names
// a network instance takes the generic callback, which carries the name and the
// table, though the typed slot is set.
// PREVENTS: the typed slot, which has no place for an instance, running the
// bare command for a line that names one.
//
// MUTATION: remove `typed = false` from bridgeAnswer; the typed slot answers.
func TestEngineExecuteInstanceCommandOverBridge(t *testing.T) {
	t.Parallel()

	engineConn, _ := newTestPluginConn(t)
	bridge := rpc.NewDirectBridge()
	bridge.SetExecuteCommand(func(string, string, []string, string, []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		return &rpc.ExecuteCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`"typed slot"`)}, nil
	})
	bridge.SetReady()
	engineConn.SetBridge(bridge)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	received := make(chan json.RawMessage, 1)
	go func() {
		select {
		case req := <-bridge.CallbackCh():
			received <- req.Params
			req.Result <- rpc.BridgeCallbackResult{Data: json.RawMessage(`{"status":"done","data":"generic"}`)}
		case req := <-bridge.ExecuteCommandRequests():
			out, err := bridge.RunExecuteCommand(req)
			req.Result <- rpc.ExecuteCommandResult{Output: out, Err: err}
		case <-ctx.Done():
		}
	}()

	out, err := engineConn.SendExecuteCommand(ctx, &rpc.ExecuteCommandInput{
		Serial: "1", Command: "show x", Instance: "red", InstanceTable: 1001,
	})
	require.NoError(t, err)
	require.JSONEq(t, `"generic"`, string(out.Data))
	var input rpc.ExecuteCommandInput
	require.NoError(t, json.Unmarshal(<-received, &input))
	assert.Equal(t, "show x", input.Command)
	assert.Equal(t, rpc.CommandInstance{Name: "red", TableID: 1001}, input.NamedInstance())
}

// TestSendConfigVerifyOK verifies config-verify RPC with successful response.
//
// VALIDATES: Engine sends config-verify, plugin responds OK with status "ok".
// PREVENTS: Config verify RPC not being available on engine side.
func TestSendConfigVerifyOK(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan struct {
		output *rpc.ConfigVerifyOutput
		err    error
	}, 1)
	go func() {
		out, err := engineConn.SendConfigVerify(context.Background(), []rpc.ConfigSection{
			{Root: "bgp", Data: `{"router-id":"1.2.3.4"}`},
		})
		done <- struct {
			output *rpc.ConfigVerifyOutput
			err    error
		}{out, err}
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:config-verify", req.Method)

	var input rpc.ConfigVerifyInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, 1, len(input.Sections))
	assert.Equal(t, "bgp", input.Sections[0].Root)

	result := &rpc.ConfigVerifyOutput{Status: rpc.StatusOK}
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, result))

	r := <-done
	require.NoError(t, r.err)
	assert.Equal(t, "ok", r.output.Status)
	assert.Empty(t, r.output.Error)
}

// TestSendConfigVerifyError verifies config-verify RPC with rejection response.
//
// VALIDATES: Engine sends config-verify, plugin responds with status "error".
// PREVENTS: Config verify errors not being propagated to engine.
func TestSendConfigVerifyError(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan struct {
		output *rpc.ConfigVerifyOutput
		err    error
	}, 1)
	go func() {
		out, err := engineConn.SendConfigVerify(context.Background(), []rpc.ConfigSection{
			{Root: "bgp", Data: `{"invalid":true}`},
		})
		done <- struct {
			output *rpc.ConfigVerifyOutput
			err    error
		}{out, err}
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:config-verify", req.Method)

	result := &rpc.ConfigVerifyOutput{Status: rpc.StatusError, Error: "invalid config: missing router-id"}
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, result))

	r := <-done
	require.NoError(t, r.err)
	assert.Equal(t, "error", r.output.Status)
	assert.Equal(t, "invalid config: missing router-id", r.output.Error)
}

// TestSendConfigApplyOK verifies config-apply RPC with successful response.
//
// VALIDATES: Engine sends config-apply with diff sections, plugin responds OK.
// PREVENTS: Config apply RPC not being available on engine side.
func TestSendConfigApplyOK(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan struct {
		output *rpc.ConfigApplyOutput
		err    error
	}, 1)
	go func() {
		out, err := engineConn.SendConfigApply(context.Background(), []rpc.ConfigDiffSection{
			{Root: "bgp", Added: `{"peer":{"p1":{}}}`, Changed: `{"router-id":"5.6.7.8"}`},
		})
		done <- struct {
			output *rpc.ConfigApplyOutput
			err    error
		}{out, err}
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:config-apply", req.Method)

	var input rpc.ConfigApplyInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, 1, len(input.Sections))
	assert.Equal(t, "bgp", input.Sections[0].Root)
	assert.Equal(t, `{"peer":{"p1":{}}}`, input.Sections[0].Added)
	assert.Equal(t, `{"router-id":"5.6.7.8"}`, input.Sections[0].Changed)

	result := &rpc.ConfigApplyOutput{Status: rpc.StatusOK}
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, result))

	r := <-done
	require.NoError(t, r.err)
	assert.Equal(t, "ok", r.output.Status)
}

// TestSendValidateOpenAccept verifies validate-open RPC when plugin accepts.
//
// VALIDATES: Engine sends validate-open, plugin responds with accept=true.
// PREVENTS: validate-open RPC not being available on engine side.
func TestSendValidateOpenAccept(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan struct {
		output *rpc.ValidateOpenOutput
		err    error
	}, 1)
	go func() {
		out, err := engineConn.SendValidateOpen(context.Background(), &rpc.ValidateOpenInput{
			Peer: "10.0.0.1",
			Local: rpc.ValidateOpenMessage{
				ASN:      65000,
				RouterID: "1.2.3.4",
				HoldTime: 180,
				Capabilities: []rpc.ValidateOpenCapability{
					{Code: 9, Hex: "03"}, // customer
				},
			},
			Remote: rpc.ValidateOpenMessage{
				ASN:      65001,
				RouterID: "5.6.7.8",
				HoldTime: 90,
				Capabilities: []rpc.ValidateOpenCapability{
					{Code: 9, Hex: "00"}, // provider
				},
			},
		})
		done <- struct {
			output *rpc.ValidateOpenOutput
			err    error
		}{out, err}
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:validate-open", req.Method)

	var input rpc.ValidateOpenInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "10.0.0.1", input.Peer)
	assert.Equal(t, uint32(65000), input.Local.ASN)
	assert.Equal(t, "1.2.3.4", input.Local.RouterID)
	assert.Equal(t, uint16(180), input.Local.HoldTime)
	require.Equal(t, 1, len(input.Local.Capabilities))
	assert.Equal(t, uint8(9), input.Local.Capabilities[0].Code)
	assert.Equal(t, "03", input.Local.Capabilities[0].Hex)
	assert.Equal(t, uint32(65001), input.Remote.ASN)
	assert.Equal(t, "00", input.Remote.Capabilities[0].Hex)

	result := &rpc.ValidateOpenOutput{Accept: true}
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, result))

	r := <-done
	require.NoError(t, r.err)
	assert.True(t, r.output.Accept)
	assert.Equal(t, uint8(0), r.output.NotifyCode)
}

// TestSendValidateOpenReject verifies validate-open RPC when plugin rejects.
//
// VALIDATES: Engine sends validate-open, plugin responds with reject + NOTIFICATION codes.
// PREVENTS: Rejection reason/codes not propagating through RPC.
func TestSendValidateOpenReject(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan struct {
		output *rpc.ValidateOpenOutput
		err    error
	}, 1)
	go func() {
		out, err := engineConn.SendValidateOpen(context.Background(), &rpc.ValidateOpenInput{
			Peer: "10.0.0.2",
			Local: rpc.ValidateOpenMessage{
				ASN:          65000,
				RouterID:     "1.2.3.4",
				HoldTime:     180,
				Capabilities: []rpc.ValidateOpenCapability{{Code: 9, Hex: "03"}},
			},
			Remote: rpc.ValidateOpenMessage{
				ASN:          65002,
				RouterID:     "9.8.7.6",
				HoldTime:     90,
				Capabilities: []rpc.ValidateOpenCapability{{Code: 9, Hex: "03"}},
			},
		})
		done <- struct {
			output *rpc.ValidateOpenOutput
			err    error
		}{out, err}
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:validate-open", req.Method)

	// RFC 9234: Role Mismatch → NOTIFICATION 2/11.
	result := &rpc.ValidateOpenOutput{
		Accept:        false,
		NotifyCode:    2,
		NotifySubcode: 11,
		Reason:        "role mismatch: customer↔customer",
	}
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, result))

	r := <-done
	require.NoError(t, r.err)
	assert.False(t, r.output.Accept)
	assert.Equal(t, uint8(2), r.output.NotifyCode)
	assert.Equal(t, uint8(11), r.output.NotifySubcode)
	assert.Equal(t, "role mismatch: customer↔customer", r.output.Reason)
}

// TestCapabilityCodeBoundary verifies boundary values for capability codes.
//
// VALIDATES: Capability code 0 and 255 are valid, no overflow.
// PREVENTS: Off-by-one errors in capability code handling.
// BOUNDARY: 0 (valid min), 255 (valid max uint8).
func TestCapabilityCodeBoundary(t *testing.T) {
	t.Parallel()

	// Test boundary values in a DeclareCapabilitiesInput
	caps := &rpc.DeclareCapabilitiesInput{
		Capabilities: []rpc.CapabilityDecl{
			{Code: 0, Encoding: rpc.CapEncodingHex, Payload: ""},
			{Code: 255, Encoding: rpc.CapEncodingHex, Payload: "FF"},
		},
	}

	data, err := json.Marshal(caps)
	require.NoError(t, err)

	var decoded rpc.DeclareCapabilitiesInput
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, uint8(0), decoded.Capabilities[0].Code)
	assert.Equal(t, uint8(255), decoded.Capabilities[1].Code)
}

// TestRPCDeliverBatch verifies batched event delivery via callback RPC.
//
// VALIDATES: AC-2 — N events delivered in one batch write, one ack.
// PREVENTS: Events lost or reordered during batch delivery.
func TestRPCDeliverBatch(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	events := []string{
		`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`,
		`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.2"}}}`,
		`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.3"}}}`,
	}

	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendDeliverBatch(context.Background(), events)
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:deliver-batch", req.Method)

	var input struct {
		Events []json.RawMessage `json:"events"`
	}
	require.NoError(t, json.Unmarshal(req.Params, &input))
	require.Len(t, input.Events, 3)

	for i, raw := range input.Events {
		var eventStr string
		require.NoError(t, json.Unmarshal(raw, &eventStr), "event %d must be a JSON string", i)
		assert.JSONEq(t, events[i], eventStr)
	}

	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestRPCDeliverBatchSingle verifies batch delivery with one event.
//
// VALIDATES: AC-1 — single event delivered as batch of 1.
// PREVENTS: Edge case where batch of 1 fails.
func TestRPCDeliverBatchSingle(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	events := []string{`{"type":"bgp","bgp":{"peer":{"address":"10.0.0.1"}}}`}

	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendDeliverBatch(context.Background(), events)
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:deliver-batch", req.Method)

	var input struct {
		Events []json.RawMessage `json:"events"`
	}
	require.NoError(t, json.Unmarshal(req.Params, &input))
	require.Len(t, input.Events, 1)

	var eventStr string
	require.NoError(t, json.Unmarshal(input.Events[0], &eventStr))
	assert.JSONEq(t, events[0], eventStr)

	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

// TestRPCDeliverBatchTextEvents verifies batch delivery of text-format events.
//
// VALIDATES: Text events (non-JSON) survive batch framing and produce valid JSON.
// PREVENTS: Text events producing invalid JSON in batch frame (startup race crash).
func TestRPCDeliverBatchTextEvents(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	events := []string{
		"peer 10.0.0.1 received update 42 announce origin igp ipv4/unicast next-hop 10.0.0.1 nlri 192.168.1.0/24\n",
		"peer 10.0.0.2 state up\n",
	}

	done := make(chan error, 1)
	go func() {
		done <- engineConn.SendDeliverBatch(context.Background(), events)
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err, "text events must produce a valid JSON-RPC frame")
	assert.Equal(t, "ze-plugin-callback:deliver-batch", req.Method)

	// Parse batch — each event must be a valid JSON string that unwraps to the original text
	var input struct {
		Events []json.RawMessage `json:"events"`
	}
	require.NoError(t, json.Unmarshal(req.Params, &input))
	require.Len(t, input.Events, 2)

	for i, raw := range input.Events {
		var eventStr string
		require.NoError(t, json.Unmarshal(raw, &eventStr), "event %d must be a JSON string", i)
		assert.Equal(t, events[i], eventStr)
	}

	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, nil))
	require.NoError(t, <-done)
}

func TestSendDoctorCheckRoundTrip(t *testing.T) {
	t.Parallel()

	engineConn, pluginConn := newTestPluginConn(t)

	done := make(chan struct {
		output *rpc.DoctorCheckOutput
		err    error
	}, 1)
	go func() {
		out, err := engineConn.SendDoctorCheck(context.Background(), "rpki-cache-reachable")
		done <- struct {
			output *rpc.DoctorCheckOutput
			err    error
		}{out, err}
	}()

	req, err := pluginConn.ReadRequest(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "ze-plugin-callback:doctor-check", req.Method)

	var input rpc.DoctorCheckInput
	require.NoError(t, json.Unmarshal(req.Params, &input))
	assert.Equal(t, "rpki-cache-reachable", input.Name)

	result := &rpc.DoctorCheckOutput{
		Diagnostics: []rpc.DoctorCheckDiagnostic{
			{Code: "doctor-rpki-cache-unreachable", Severity: "warning", Message: "cache not responding"},
		},
	}
	require.NoError(t, pluginConn.SendResult(context.Background(), req.ID, result))

	r := <-done
	require.NoError(t, r.err)
	require.Len(t, r.output.Diagnostics, 1)
	assert.Equal(t, "doctor-rpki-cache-unreachable", r.output.Diagnostics[0].Code)
	assert.Equal(t, "warning", r.output.Diagnostics[0].Severity)
	assert.Equal(t, "cache not responding", r.output.Diagnostics[0].Message)
}

// TestRPCDeliverBatchTimeout verifies batch delivery respects context deadline.
//
// VALIDATES: AC-5 — batch write respects context deadline.
// PREVENTS: Engine hanging on slow plugin during batch delivery.
func TestRPCDeliverBatchTimeout(t *testing.T) {
	t.Parallel()

	engineConn, _ := newTestPluginConn(t)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	// Plugin never reads — should timeout.
	// Under load, the timeout may surface as context.DeadlineExceeded (read phase)
	// or os.ErrDeadlineExceeded / i/o timeout (write phase, kernel deadline fires
	// before Go runtime context timer). Both are correct timeout behavior.
	err := engineConn.SendDeliverBatch(ctx, []string{`{"type":"bgp"}`})
	require.Error(t, err)
	isCtxTimeout := errors.Is(err, context.DeadlineExceeded)
	isIOTimeout := errors.Is(err, os.ErrDeadlineExceeded)
	assert.True(t, isCtxTimeout || isIOTimeout, "expected timeout error, got: %v", err)
}

// newMuxEnginePluginConn returns the engine end of a plugin connection wired the
// way production wires one -- through a MuxConn, which is what routes an
// answer's lines by id -- and the plugin end of the same socket.
func newMuxEnginePluginConn(t *testing.T) (engineConn *PluginConn, pluginEnd *rpc.Conn) {
	t.Helper()

	engineSide, pluginSide := net.Pipe()
	t.Cleanup(func() {
		engineSide.Close() //nolint:errcheck // test cleanup
		pluginSide.Close() //nolint:errcheck // test cleanup
	})

	mux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	t.Cleanup(func() { mux.Close() }) //nolint:errcheck // test cleanup
	return NewMuxPluginConn(mux), rpc.NewConn(pluginSide, pluginSide)
}

// answerPeerRows is the walk a test plugin answers with: one self-describing row
// for each of count peers, produced one at a time. The walk states every row
// through one value, which the writer appends before the yield returns.
func answerPeerRows(count int) iter.Seq[rpc.RowRecord] {
	return func(yield func(rpc.RowRecord) bool) {
		var row rpc.RawRow
		for i := range count {
			row = rpc.RawRow(`{"peer":"10.0.0.` + strconv.Itoa(i) + `"}`)
			if !yield(rpc.RowRecord{Item: &row}) {
				return
			}
		}
	}
}

// TestSendExecuteCommandReadsRecords checks that the engine reads one frame for
// every execute-command answer, whatever the peer declared and whatever the
// payload turns out to be. The method: one plugin end writes a long walk and a
// second writes one built document, and the engine reads both as the sequence.
//
// VALIDATES: AC-1 in the plugin-to-engine direction -- a peer that names no
// wire shape has its execute-command answer read as a head, its records and a
// terminator.
// VALIDATES: AC-8 of spec-record-answers-1-sdk-path -- the document a bounded
// answer carries reaches the engine byte for byte.
// PREVENTS: the engine taking a head line's positional tail for an
// execute-command result, which is what a single-frame read does to an answer
// sequence (R-1).
func TestSendExecuteCommandReadsRecords(t *testing.T) {
	t.Parallel()

	input := &rpc.ExecuteCommandInput{Serial: "s-1", Command: "show peers", Peer: "10.0.0.1"}

	t.Run("a long walk reads as a record sequence", func(t *testing.T) {
		t.Parallel()

		// Past the buffer threshold, so the answer is streamed rather than
		// collapsed into one document.
		const rows = rpc.AnswerBufferThreshold + 3

		engineConn, pluginConn := newMuxEnginePluginConn(t)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		served := make(chan error, 1)
		go func() {
			req, readErr := pluginConn.ReadRequest(ctx)
			if readErr != nil {
				served <- readErr
				return
			}
			if req.Method != "ze-plugin-callback:execute-command" {
				served <- fmt.Errorf("unexpected method %q", req.Method)
				return
			}
			head := rpc.AnswerTail{Key: "peers"}
			served <- rpc.WriteRecordAnswer(pluginConn.AnswerWriter(ctx), req.ID, head, answerPeerRows(rows))
		}()

		answer, err := engineConn.SendExecuteCommandAnswer(ctx, input)
		require.NoError(t, err)
		require.NotNil(t, answer)
		assert.Equal(t, rpc.AnswerTypeMap, answer.Type, "a walk past the threshold is streamed")
		assert.Equal(t, "peers", answer.Key)

		got := make([]string, 0, rows)
		for record := range answer.Records {
			require.Empty(t, record.Fault, "this walk rejects no row")
			got = append(got, string(record.Item))
		}
		require.NoError(t, answer.Err())
		assert.Equal(t, rpc.VerdictDone, answer.Verdict())
		require.Len(t, got, rows)
		assert.Equal(t, `{"peer":"10.0.0.0"}`, got[0], "the records arrive in walk order")
		assert.Equal(t, `{"peer":"10.0.0.`+strconv.Itoa(rows-1)+`"}`, got[rows-1])

		require.NoError(t, <-served)
	})

	t.Run("a built document reads as a record sequence", func(t *testing.T) {
		t.Parallel()

		engineConn, pluginConn := newMuxEnginePluginConn(t)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		served := make(chan error, 1)
		go func() {
			req, readErr := pluginConn.ReadRequest(ctx)
			if readErr != nil {
				served <- readErr
				return
			}
			head := rpc.AnswerTail{}
			served <- rpc.WriteDocumentAnswer(pluginConn.AnswerWriter(ctx), req.ID, head,
				json.RawMessage(`{"peers":[]}`))
		}()

		out, err := engineConn.SendExecuteCommand(ctx, input)
		require.NoError(t, err)
		require.NotNil(t, out)
		assert.Equal(t, rpc.StatusDone, out.Status)
		assert.Equal(t, `{"peers":[]}`, string(out.Data),
			"the document a bounded answer carries reaches the engine as the bytes it always did")

		require.NoError(t, <-served)
	})
}

// TestValueAnswerCarriesAFailureOnItsTerminator checks that a transport
// carrying one marshaled value states a failing status where the wire states
// one: on the terminator, which is the one line an answer states an outcome on.
// The method: the three shapes a value frame can take are turned into answers
// and each is read back the way its caller reads it.
//
// VALIDATES: AC-11 -- the in-process bridge and the socket report one outcome
// one way, so a plugin that failed reaches its caller as a failure whichever
// transport carried it.
// PREVENTS: a failing value reaching the engine as a completed answer once the
// head stops stating a status. rpc.Verdict reads an empty message with zero
// counts as done, so a value frame that dropped its status would report a
// failed plugin command as a success.
func TestValueAnswerCarriesAFailureOnItsTerminator(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		out         *rpc.ExecuteCommandOutput
		wantVerdict string
		wantMessage string
		wantRecords int
	}{
		{
			name:        "a value the plugin built",
			out:         &rpc.ExecuteCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{"peers":2}`)},
			wantVerdict: rpc.VerdictDone,
			wantRecords: 1,
		},
		{
			name:        "a plugin that answered with no data",
			out:         &rpc.ExecuteCommandOutput{Status: rpc.StatusDone},
			wantVerdict: rpc.VerdictDone,
		},
		{
			name:        "a failure naming its reason",
			out:         &rpc.ExecuteCommandOutput{Status: rpc.StatusError, Data: json.RawMessage("the registry is not ready")},
			wantVerdict: rpc.VerdictError,
			wantMessage: "the registry is not ready",
		},
		{
			name:        "a failure naming no reason",
			out:         &rpc.ExecuteCommandOutput{Status: rpc.StatusError},
			wantVerdict: rpc.VerdictError,
			wantMessage: rpc.AnswerFailureUnstated,
		},
		{
			name:        "a transport that reported nothing at all",
			out:         nil,
			wantVerdict: rpc.VerdictDone,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			answer := valueAnswer(tc.out)
			require.NotNil(t, answer, "every path gives its caller one answer to read")

			records := 0
			for range answer.Records {
				records++
			}
			require.NoError(t, answer.Err())
			assert.Equal(t, tc.wantRecords, records)
			assert.Equal(t, tc.wantMessage, answer.Message())
			assert.Equal(t, tc.wantVerdict, answer.Verdict())

			value, err := ExecuteCommandValue(answer)
			require.NoError(t, err)
			if tc.wantMessage == "" {
				assert.Equal(t, rpc.StatusDone, value.Status)
				return
			}
			assert.Equal(t, rpc.StatusError, value.Status,
				"the caller rebuilds the value form's status from the terminator")
			assert.Equal(t, tc.wantMessage, string(value.Data))
		})
	}
}

// A success status from a different transaction or phase is not a receipt.
func TestConfigCompleteRejectsForeignReceipt(t *testing.T) {
	for _, fault := range []string{"transaction", "decision", "status", "success"} {
		t.Run(fault, func(t *testing.T) {
			engine, plugin := newTestPluginConn(t)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			input := &rpc.ConfigCompleteInput{TransactionID: "original", Accepted: true, DeadlineMS: time.Now().Add(time.Second).UnixMilli()}
			result := make(chan error, 1)
			go func() { result <- engine.SendConfigComplete(ctx, input) }()
			req, err := plugin.ReadRequest(ctx)
			require.NoError(t, err)
			require.Equal(t, "ze-plugin-callback:config-complete", req.Method)
			out := rpc.ConfigCompleteOutput{TransactionID: input.TransactionID, Accepted: true, Status: rpc.StatusOK}
			switch fault {
			case "transaction":
				out.TransactionID = "newer"
			case "decision":
				out.Accepted = false
			case "status":
				out.Status = ""
			case "success":
			}
			require.NoError(t, plugin.SendResult(ctx, req.ID, out))
			err = <-result
			if fault == "success" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

// A success receipt must explicitly echo its decision, including rejection.
func TestConfigCompleteReceiptRequiresDecision(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		for _, decision := range []string{"missing", "null", "false", "true"} {
			t.Run(fmt.Sprintf("accepted=%t/%s", accepted, decision), func(t *testing.T) {
				engine, plugin := newMuxEnginePluginConn(t)
				ctx, cancel := context.WithTimeout(t.Context(), time.Second)
				defer cancel()
				input := &rpc.ConfigCompleteInput{TransactionID: "original", Accepted: accepted, DeadlineMS: time.Now().Add(time.Second).UnixMilli()}
				result := make(chan error, 1)
				go func() { result <- engine.SendConfigComplete(ctx, input) }()
				req, err := plugin.ReadRequest(ctx)
				require.NoError(t, err)
				require.Equal(t, "ze-plugin-callback:config-complete", req.Method)
				field := ""
				if decision != "missing" {
					field = `,"accepted":` + decision
				}
				out := json.RawMessage(`{"transaction-id":"original","status":"ok"` + field + `}`)
				require.NoError(t, plugin.SendResult(ctx, req.ID, out))
				err = <-result
				if decision == fmt.Sprint(accepted) {
					require.NoError(t, err)
				} else {
					require.Error(t, err, "missing, null or mismatched decisions must not acknowledge completion")
				}
			})
		}
	}
}
