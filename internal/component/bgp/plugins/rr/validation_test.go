package rr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// validationEvent is the bgp-rib/validation-change event as bgp-rr's SDK
// subscription delivers it, enveloped, on either transport.
func validationEvent(t *testing.T, routes ...ribevents.ValidationRoute) string {
	t.Helper()
	batch, err := json.Marshal(routes)
	if err != nil {
		t.Fatal(err)
	}
	return `{"namespace":"` + ribevents.Namespace + `","event":"` + ribevents.EventValidationChange +
		`","payload":` + string(batch) + `}`
}

// A unicast eligibility event must reconcile its ADD-PATH identity. An RPC can
// itself trigger a burst of validation events; the synchronous publisher must
// return so that this RPC and the coalesced recovery replay can finish. The
// store answers the path and the reflector relays it itself: a store with no
// send grant (receive-only adj-rib-in) still lets the change reach the target.
func TestValidationReplaysRetainedUnicastDuringReentrantBurst(t *testing.T) {
	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	plugin := sdk.NewWithConn("rr-validation-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = plugin.Close() })
	calls := make(chan replayDispatchCall, 4)
	var rr *routeReflector
	key := ribevents.ValidationRoute{
		Peer: netip.MustParseAddr("192.0.2.1"), PeerOwner: 701, ConnectionID: 41, Family: family.IPv4Unicast,
		Prefix: netip.MustParsePrefix("203.0.113.0/24"), PathID: 7,
	}
	first := true
	bridge.SetDispatchCommandArgs(func(_ context.Context, command string, args []string, peer string) (*rpc.DispatchCommandOutput, error) {
		if first {
			first = false
			for range 65 {
				mustDispatchText(t, rr, validationEvent(t, key))
			}
		}
		calls <- replayDispatchCall{command: command, args: slices.Clone(args), peer: peer}
		return &rpc.DispatchCommandOutput{Status: statusDone, Data: json.RawMessage(
			`{"routes":[{"source-peer":"192.0.2.1","source-owner":"701","source-connection-id":"41","source-receipt":"70","msg-id":80,"nlri-framing":"prefix-only","family":"ipv4/unicast","nlri":"GMsAcQ==","path-id":7,"withdraw":true}],"last-index":0,"more":false}`)}, nil
	})
	// The store only answers the path: the reflector itself relays it, under
	// the send grant the operator gave the reflector, not the store.
	relays := make(chan string, 4)
	bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
		destination, routes := input.Destination, input.Routes
		if len(routes) != 1 || routes[0].SourcePeer != "192.0.2.1" || !routes[0].Withdraw || routes[0].InitialUpdate || !routes[0].ValidationChange {
			t.Errorf("relayed the wrong revalidated path to %s: %+v", destination, routes)
		}
		relays <- destination
		return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
	})
	bridge.SetReady()
	rrFixtureLease(bridge)
	original := rrOriginalFixture(t, "192.0.2.1", 701, 41)
	target := rrOriginalFixture(t, "192.0.2.2", 702, 42)
	down := rrOriginalFixture(t, "192.0.2.3", 703, 43)
	rr = &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	rrFixtureStart(t, rr, original, 70, 7, 141)
	rrFixtureStart(t, rr, target, 0, 7, 142)
	rr.peers[original].Families = map[family.Family]bool{family.IPv4Unicast: true}
	rr.peers[target].Families = map[family.Family]bool{family.IPv4Unicast: true}
	rr.peers[down] = &peerState{Identity: down, Up: false, Families: map[family.Family]bool{family.IPv4Unicast: true}}
	rrFixtureInventory(t, rr, original, rpc.StoredRoute{Family: "ipv4/unicast", NLRI: []byte{0x18, 0xcb, 0x00, 0x71}, PathID: 7, SourceReceipt: 70, MsgID: 80})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stop := rr.startValidation(ctx)
	defer stop()
	mustDispatchText(t, rr, validationEvent(t, key))
	for range 2 {
		select {
		case call := <-calls:
			want := []string{"192.0.2.2", "192.0.2.1", "ipv4/unicast", "203.0.113.0/24", "7", "701", "41"}
			if call.command != "request bgp adj-rib-in replay path" || !slices.Equal(call.args, want) {
				t.Fatalf("wrong retained-path reconciliation: %+v", call)
			}
		case <-ctx.Done():
			t.Fatal("unicast eligibility change never reached the receive store")
		}
		select {
		case destination := <-relays:
			if destination != "192.0.2.2" {
				t.Fatalf("revalidated path relayed to %s, want 192.0.2.2", destination)
			}
		case <-ctx.Done():
			t.Fatal("the reflector never relayed the revalidated path the store answered")
		}
	}
}

// TestValidationRelayMarksFlowSpecRule relays a FlowSpec rule the selecting RIB
// judged, through the real relay path of the reflector.
//
// VALIDATES: the relay is marked ValidationChange and not InitialUpdate, so the
// engine holds it behind a peer-up replay and does not send the rule twice when
// that replay carried it.
// PREVENTS: the reflector's own FlowSpec relay losing the mark the store's
// answer gets in ribevents.RelayReplayPath.
func TestValidationRelayMarksFlowSpecRule(t *testing.T) {
	const source, target = "192.0.2.1", "192.0.2.2"
	fam, err := family.RegisterFamily(family.AFIIPv4, family.SAFIFlowSpec, "ipv4", "flow")
	if err != nil {
		t.Fatal(err)
	}
	key := ribevents.ValidationRoute{Peer: netip.MustParseAddr(source), PeerOwner: 701, ConnectionID: 41, Family: fam,
		NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11,
		0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}
	ribevents.RegisterFlowSpecLookup(
		func(route ribevents.ValidationRoute, id uint64) bool { return route == key && id == 42 },
		func(route ribevents.ValidationRoute) bool { return route == key },
		func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
			return ribevents.FlowSpecPath{Attributes: attrs, MsgID: 42, SourceReceipt: 70, SourcePolicyEpoch: 5}, route == key
		},
		func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{key} },
		func(route ribevents.ValidationRoute, minimum uint64) (bool, error) {
			return route == key && minimum <= 42, nil
		})
	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })

	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	plugin := sdk.NewWithConn("rr-flowspec-validation-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = plugin.Close() })
	var relayed []rpc.StoredRoute
	bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
		if input.Destination != target {
			t.Errorf("relayed to %s, want %s", input.Destination, target)
		}
		relayed = append(relayed, input.Routes...)
		return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
	})
	bridge.SetReady()
	rrFixtureLease(bridge)
	original := rrOriginalFixture(t, source, 701, 41)
	recipient := rrOriginalFixture(t, target, 702, 42)
	rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	rrFixtureStart(t, rr, original, 70, 7, 141)
	rrFixtureStart(t, rr, recipient, 0, 7, 142)
	rr.peers[original].Families = map[family.Family]bool{fam: true}
	rr.peers[recipient].Families = map[family.Family]bool{fam: true}

	if err := rr.relayValidationChange(t.Context(), peerTarget{identity: recipient, session: 142}, key); err != nil {
		t.Fatal(err)
	}
	if len(relayed) != 1 {
		t.Fatalf("relayed %+v, want the one judged rule", relayed)
	}
	rule := relayed[0]
	if rule.MsgID != 42 || rule.Withdraw {
		t.Errorf("relayed %+v, want the rule the RIB holds", rule)
	}
	if !rule.ValidationChange || rule.InitialUpdate {
		t.Errorf("relayed %+v, want it marked as a live validation change", rule)
	}
}

// VALIDATES: a client that comes up is sent the FlowSpec rule that bgp-rib holds,
// whether or not the receive store answers. After a complete replay the End-of-RIB and
// the session-ready report follow the rule, in this order. After a page that was
// refused neither is sent, and the failure is raised for the operator. A run of an
// earlier session sends nothing.
// PREVENTS: a store that refuses its page from keeping the rules back, and a client
// told that its table is complete while stored routes are missing.
func TestPeerUpReflectsExistingFlowSpecBeforeEOR(t *testing.T) {
	for _, optionalReplayFails := range []bool{false, true} {
		name := "optional replay succeeds"
		if optionalReplayFails {
			name = "optional replay fails"
		}
		want := []string{"rule", "eor", "ready"}
		if optionalReplayFails {
			want = []string{"rule"}
		}
		t.Run(name, func(t *testing.T) {
			const source, target = "192.0.2.1", "192.0.2.2"
			fam, err := family.RegisterFamily(family.AFIIPv4, family.SAFIFlowSpec, "ipv4", "flow")
			if err != nil {
				t.Fatal(err)
			}
			key := ribevents.ValidationRoute{Peer: netip.MustParseAddr(source), PeerOwner: 701, ConnectionID: 41, Family: fam,
				NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
			attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11,
				0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}
			ribevents.RegisterFlowSpecLookup(
				func(route ribevents.ValidationRoute, id uint64) bool { return route == key && id == 42 },
				func(route ribevents.ValidationRoute) bool { return route == key },
				func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
					return ribevents.FlowSpecPath{Attributes: attrs, MsgID: 42, SourceReceipt: 70, SourcePolicyEpoch: 5}, route == key
				},
				func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{key} },
				func(route ribevents.ValidationRoute, minimum uint64) (bool, error) {
					return route == key && minimum <= 42, nil
				})
			t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })
			bridge := rpc.NewDirectBridge()
			pluginEnd, engineEnd := net.Pipe()
			t.Cleanup(func() { _ = engineEnd.Close() })
			plugin := sdk.NewWithConn("rr-flowspec-replay-test", rpc.NewBridgedConn(pluginEnd, bridge))
			t.Cleanup(func() { _ = plugin.Close() })
			var delivered []string
			bridge.SetDispatchCommandArgs(func(_ context.Context, command string, _ []string, _ string) (*rpc.DispatchCommandOutput, error) {
				if command != ribevents.ReplayRoutesCommand {
					t.Errorf("unexpected replay command %q", command)
				}
				if optionalReplayFails {
					return nil, errors.New("adj-rib-in replay refused")
				}
				return &rpc.DispatchCommandOutput{Status: statusDone, Data: json.RawMessage(`{"last-index":0,"replayed":0}`)}, nil
			})
			bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
				destination, routes := input.Destination, input.Routes
				if destination != target || len(routes) != 1 || routes[0].SourcePeer != source ||
					routes[0].MsgID != 42 || !bytes.Equal(routes[0].NLRI, []byte{0x05, 0x01, 0x18, 0x0a, 0x00, 0x00}) || routes[0].Withdraw {
					t.Errorf("wrong pre-existing FlowSpec reflection: %s %+v", destination, routes)
				}
				delivered = append(delivered, "rule")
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
				return &rpc.DispatchCommandOutput{Status: statusDone}, nil
			})
			bridge.SetReady()
			original := rrOriginalFixture(t, source, 701, 41)
			recipient := rrOriginalFixture(t, target, 702, 42)
			rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
			rrFixtureStart(t, rr, original, 70, 7, 141)
			rr.peers[recipient] = &peerState{Identity: recipient, Address: target, Families: map[family.Family]bool{fam: true}}
			t.Cleanup(func() { rr.replays.stop() })
			mustHandleState(t, rr, &rpc.StructuredEvent{PeerAddress: target, PeerOwner: 702, ConnectionID: 42, SessionGeneration: 7, DestinationSession: 142, State: rpc.SessionStateUp, InitialReplay: 17, IsIBGP: true, RouteReflectorClient: true})
			joined, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := rr.settleReplays(joined); err != nil {
				t.Fatalf("peer-up reflection never completed: %v", err)
			}
			if !slices.Equal(delivered, want) {
				t.Fatalf("initial FlowSpec reflection = %v, want %v", delivered, want)
			}
			rr.mu.RLock()
			failure := rr.peers[recipient].optionalReplayErr
			rr.mu.RUnlock()
			if optionalReplayFails {
				if failure == nil || !strings.Contains(failure.Error(), "adj-rib-in replay refused") {
					t.Fatalf("raised failure = %v, want the refusal of the store", failure)
				}
			} else if failure != nil {
				t.Fatalf("a complete replay raised %v", failure)
			}
			rr.mu.Lock()
			rr.peers[recipient].ReplayGen++
			rr.mu.Unlock()
			rr.replayForPeer(context.Background(), peerTarget{identity: recipient, session: 142, generation: 1}, 17, make(chan struct{}))
			if !slices.Equal(delivered, want) {
				t.Fatalf("old-session reflection reached reconnected peer: %v", delivered)
			}
		})
	}
}
