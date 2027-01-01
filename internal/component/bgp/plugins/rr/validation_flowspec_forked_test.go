package rr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestForkedRRReflectsFlowSpecThroughGate proves a route reflector holding no
// FlowSpec lookup of its own (bgp-rib runs in another process) replays the
// RIB's authorized rules to a peer coming up, by asking through the command
// bgp-rib announced. Method: no lookup is registered here; the enveloped
// bgp-rib/flowspec-gate reaches dispatchText, the gate dispatch is the route
// reflector's own (as Run registers it), and the engine's dispatch-command-args
// answers the FlowSpec command from canned verdicts. The replay must carry the
// rule at or below the cut, then End-of-RIB. Without the gate it carries none.
func TestForkedRRReflectsFlowSpecThroughGate(t *testing.T) {
	const source, target = "192.0.2.1", "192.0.2.2"
	const gateCommand = "request bgp rib flowspec-gate"
	// The FlowSpec route crosses as JSON, which names its family. In ze the
	// FlowSpec plugin registers it; this test binary links no such plugin.
	fam, err := family.RegisterFamily(family.AFIIPv4, family.SAFIFlowSpec, "ipv4", "flow")
	if err != nil {
		t.Fatal(err)
	}
	key := ribevents.ValidationRoute{Peer: netip.MustParseAddr(source), PeerOwner: 701, ConnectionID: 41, Family: fam,
		NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11,
		0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}
	ribevents.RegisterFlowSpecRedirectLookup(nil)
	ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil)
	t.Cleanup(func() { ribevents.NoteFlowSpecGate(ribevents.FlowSpecGateState{}) })

	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	plugin := sdk.NewWithConn("rr-flowspec-forked-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = plugin.Close() })
	var delivered []string
	done := make(chan struct{}, 2)
	bridge.SetDispatchCommandArgs(func(_ context.Context, command string, args []string, _ string) (*rpc.DispatchCommandOutput, error) {
		if command != gateCommand {
			return nil, errors.New("unknown command: " + command)
		}
		var request ribevents.FlowSpecRequest
		if err := json.Unmarshal([]byte(args[0]), &request); err != nil {
			return nil, err
		}
		answer := ribevents.FlowSpecAnswer{Results: make([]ribevents.FlowSpecResult, len(request.Queries))}
		if request.Routes {
			answer.Routes = []ribevents.ValidationRoute{key}
		}
		for i, query := range request.Queries {
			if query.Route != key {
				continue
			}
			switch query.Operation {
			case ribevents.FlowSpecPathOf:
				answer.Results[i] = ribevents.FlowSpecResult{Verdict: true, Path: ribevents.FlowSpecPath{Attributes: attrs, MsgID: 42, SourceReceipt: 70, SourcePolicyEpoch: 5}}
			case ribevents.FlowSpecEligible, ribevents.FlowSpecPresent:
				answer.Results[i].Verdict = true
			case ribevents.FlowSpecRedirect:
			}
		}
		data, err := json.Marshal(answer)
		if err != nil {
			return nil, err
		}
		return &rpc.DispatchCommandOutput{Status: statusDone, Data: data}, nil
	})
	bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
		destination, routes := input.Destination, input.Routes
		if destination != target || len(routes) != 1 || routes[0].SourcePeer != source ||
			!bytes.Equal(routes[0].NLRI, []byte{0x05, 0x01, 0x18, 0x0a, 0x00, 0x00}) || routes[0].Withdraw {
			t.Errorf("wrong FlowSpec replay: %s %+v", destination, routes)
		}
		delivered = append(delivered, "rule-"+strconv.FormatUint(routes[0].MsgID, 10))
		return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
	})
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if result, handled, err := rrFixtureLeaseRPC(method, params); handled {
			return result, err
		}
		if method == rpc.MethodDispatchCommand {
			var ready rpc.DispatchCommandInput
			if err := json.Unmarshal(params, &ready); err != nil {
				return nil, err
			}
			delivered = append(delivered, "ready")
			done <- struct{}{}
			return json.Marshal(rpc.DispatchCommandOutput{Status: statusDone, DestinationOwner: ready.DestinationOwner, DestinationSession: ready.DestinationSession, DeadlineMS: ready.DeadlineMS})
		}
		var input rpc.UpdateRouteInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		if method != rpc.MethodUpdateRoute || input.PeerSelector != target ||
			input.Command != "update text mp "+fam.String()+" eor" {
			t.Errorf("unexpected route RPC %q: %+v", method, input)
		}
		delivered = append(delivered, "eor")
		return json.RawMessage(`{"result":{"announced":0,"withdrawn":0}}`), nil
	})
	bridge.SetDispatchCommand(func(context.Context, string) (*rpc.DispatchCommandOutput, error) {
		delivered = append(delivered, "ready")
		done <- struct{}{}
		return &rpc.DispatchCommandOutput{Status: statusDone}, nil
	})
	bridge.SetReady()
	original := rrOriginalFixture(t, source, 701, 41)
	recipient := rrOriginalFixture(t, target, 702, 42)
	rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	rrFixtureStart(t, rr, original, 70, 7, 141)
	rr.peers[recipient] = &peerState{Identity: recipient, Address: target, Families: map[family.Family]bool{fam: true}}
	t.Cleanup(func() { rr.replays.stop() })
	t.Cleanup(ribevents.RegisterGateDispatch(rr.dispatchCommand))

	payload, err := json.Marshal(ribevents.FlowSpecGateState{Command: gateCommand})
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := json.Marshal(rpc.EventEnvelope{Namespace: ribevents.Namespace, Event: ribevents.EventFlowSpecGate, Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	mustDispatchText(t, rr, string(envelope))

	mustHandleState(t, rr, &rpc.StructuredEvent{PeerAddress: target, PeerOwner: 702, ConnectionID: 42, SessionGeneration: 7, DestinationSession: 142, State: rpc.SessionStateUp, InitialReplay: 17, IsIBGP: true, RouteReflectorClient: true})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("peer-up reflection never completed")
	}
	if !slices.Equal(delivered, []string{"rule-42", "eor", "ready"}) {
		t.Fatalf("forked FlowSpec replay = %v; want the RIB's rule, then End-of-RIB", delivered)
	}
}
