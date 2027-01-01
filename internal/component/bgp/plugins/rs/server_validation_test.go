package rs

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestValidationReplayFollowsBufferedForward observes the commands delivered to
// the engine: a cache-change withdrawal must follow a previously buffered live
// UPDATE, even when its received ID falls below a target's peer-up replay cut.
func TestValidationReplayFollowsBufferedForward(t *testing.T) {
	rs := newTestRouteServer(t)
	source := "10.0.0.1"
	target := "10.0.0.2"
	rs.peers[rsFixtureKey(source, 1, 101)] = &PeerState{Address: source, DestinationSession: 201, SessionGeneration: 3, adoptionOpen: true, Up: true, RSClient: true}
	rs.peers[rsFixtureKey(target, 2, 102)] = &PeerState{Address: target, DestinationSession: 202, SessionGeneration: 3, adoptionOpen: true, Up: true, RSClient: true, ForwardFrom: 100}
	key := rsFixtureKey(source, 1, 101)
	rs.batches.Store(key, &forwardBatch{ids: []uint64{90}, targets: []rpc.ForwardTarget{rsFixtureTarget(target, 2, 202)}})
	var delivered []string
	rs.forwardCachedHook = func(_ []uint64, _ []string) {
		delivered = append(delivered, "announce")
	}
	rs.dispatchCommandHook = func(command string, args []string, _ string) (string, json.RawMessage, error) {
		if command != ribevents.ReplayPathCommand || !slices.Equal(args, []string{target, source, "ipv4/unicast", "192.0.2.0/24", "7", "1", "101"}) {
			t.Errorf("replayed the wrong retained path: %s %v", command, args)
		}
		return statusDone, json.RawMessage(`{"routes":[{"source-peer":"10.0.0.1","family":"ipv4/unicast",` +
			`"nlri":"GMAAAg==","path-id":7,"source-owner":"1","source-connection-id":"101","nlri-framing":"prefix-only","withdraw":true}],"last-index":0,"more":false}`), nil
	}
	// Recorded at the relay, not the read: the store only answers the path,
	// and the route server relays it under its own send grant, so a
	// receive-only store still lets the change reach the target.
	rs.relayStoredRouteHook = func(destination string, routes []rpc.StoredRoute) error {
		if destination != target || len(routes) != 1 || !routes[0].Withdraw || routes[0].InitialUpdate {
			t.Errorf("relayed the wrong revalidated path to %s: %+v", destination, routes)
		}
		delivered = append(delivered, "withdraw")
		return nil
	}
	rs.validationChanged([]ribevents.ValidationRoute{{
		Peer: netip.MustParseAddr(source), PeerOwner: 1, ConnectionID: 101, Family: family.IPv4Unicast,
		Prefix: netip.MustParsePrefix("192.0.2.0/24"), PathID: 7,
	}})
	rs.workers.Stop()
	if !slices.Equal(delivered, []string{"announce", "withdraw"}) {
		t.Fatalf("engine delivery order = %v; stale announcement must precede reconciliation", delivered)
	}
}

// TestValidationDispatchDuringPeerDown keeps a forward in flight while the
// source shuts down. A concurrent validation callback cannot create a second
// source worker and replay an obsolete path ahead of the departing worker.
func TestValidationDispatchDuringPeerDown(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	pool := newWorkerPool(func(_ workerKey, _ workItem) {
		close(started)
		<-release
	}, poolConfig{chanSize: 1})
	defer pool.Stop()
	key := rsFixtureKey("192.0.2.1", 1, 101)
	if !pool.Dispatch(key, workItem{msgID: 1}) {
		t.Fatal("initial forward refused")
	}
	<-started
	pool.mu.Lock()
	closing := pool.workers[key].closeCh
	pool.mu.Unlock()
	down := make(chan struct{})
	go func() {
		pool.PeerDown(key)
		close(down)
	}()
	<-closing
	accepted := pool.Dispatch(key, workItem{validation: ribevents.ValidationRoute{
		Peer: netip.MustParseAddr(key.address.String()), Family: family.IPv4Unicast,
		Prefix: netip.MustParsePrefix("198.51.100.0/24"),
	}})
	close(release)
	<-down
	if accepted {
		t.Fatal("validation replay accepted while source worker was still retiring")
	}
}

func TestPeerUpReplaysExistingFlowSpecBeforeEOR(t *testing.T) {
	for _, optionalStore := range []bool{true, false} {
		name := "without optional store"
		if optionalStore {
			name = "with optional store"
		}
		t.Run(name, func(t *testing.T) {
			const source, target = "192.0.2.1", "192.0.2.2"
			fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
			key := ribevents.ValidationRoute{Peer: netip.MustParseAddr(source), PeerOwner: 1, ConnectionID: 101, Family: fam,
				NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
			// The selecting RIB can be one event ahead of this forwarding
			// consumer. The post-cut sibling (43) is the live rail's: the
			// source worker relays it once it handles UPDATE 43, after the
			// unicast routes sent before it, so the replay MUST NOT carry it
			// (TestPeerUpReplaysFlowSpecJudgedBeforeTheTargetWasUp).
			newer := key
			newer.PathID = 7
			attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11,
				0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}
			ribevents.RegisterFlowSpecLookup(
				func(route ribevents.ValidationRoute, id uint64) bool {
					return route == key && id == 42 || route == newer && id == 43
				},
				func(route ribevents.ValidationRoute) bool { return route == key || route == newer },
				func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
					if route == newer {
						return ribevents.FlowSpecPath{Attributes: attrs, SourceReceipt: 301, SourcePolicyEpoch: 5, MsgID: 43}, true
					}
					return ribevents.FlowSpecPath{Attributes: attrs, SourceReceipt: 301, SourcePolicyEpoch: 5, MsgID: 42}, route == key
				},
				func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{key, newer} }, rsFixtureSourceProgress)
			t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })
			bridge := rpc.NewDirectBridge()
			rsFixtureSourceLeaseEvaluator(bridge)
			pluginEnd, engineEnd := net.Pipe()
			t.Cleanup(func() { _ = engineEnd.Close() })
			plugin := sdk.NewWithConn("rs-flowspec-replay-test", rpc.NewBridgedConn(pluginEnd, bridge))
			t.Cleanup(func() { _ = plugin.Close() })
			var delivered []string
			done := make(chan struct{}, 2)
			bridge.SetDispatchCommandArgs(func(_ context.Context, command string, _ []string, _ string) (*rpc.DispatchCommandOutput, error) {
				if command != cmdAdjRIBInReplay {
					t.Errorf("unexpected replay command %q", command)
				}
				if !optionalStore {
					return nil, errors.New("unknown command: request bgp adj-rib-in replay routes")
				}
				return &rpc.DispatchCommandOutput{Status: statusDone, Data: json.RawMessage(`{"last-index":0,"replayed":0,"ingested-msg-id":42}`)}, nil
			})
			bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
				destination, routes := input.Destination, input.Routes
				if destination != target || len(routes) != 1 || routes[0].SourcePeer != source ||
					!bytes.Equal(routes[0].NLRI, []byte{0x05, 0x01, 0x18, 0x0a, 0x00, 0x00}) || routes[0].Withdraw {
					t.Errorf("wrong pre-existing FlowSpec replay: %s %+v", destination, routes)
				}
				delivered = append(delivered, "rule-"+strconv.FormatUint(routes[0].MsgID, 10))
				return &rpc.CachedWriteOutput{Completed: true, DeadlineMS: input.DeadlineMS}, nil
			})
			bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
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
			bridge.SetDispatchNative(func(ctx context.Context, method string, value any) (any, bool, error) {
				if method != rpc.MethodDispatchCommand {
					return rsFixtureNativeOperation(ctx, method, value)
				}
				input, err := rsFixtureCommandInput(value)
				if err != nil {
					return nil, true, err
				}
				delivered = append(delivered, "ready")
				done <- struct{}{}
				return rsFixtureBoundCommand(input), true, nil
			})
			bridge.SetReady()
			rs := &routeServer{plugin: plugin, seenMsgID: 42, peers: map[workerKey]*PeerState{
				rsFixtureKey(source, 1, 101): {Address: source, DestinationSession: 201, SessionGeneration: 3, adoptionOpen: true, Up: true, RSClient: true},
				rsFixtureKey(target, 2, 102): {Address: target, DestinationSession: 202, SessionGeneration: 3, Families: map[family.Family]bool{fam: true}},
			}}
			rsFixtureCurrentFlowSpec(t, rs, rsFixtureKey(source, 1, 101), 301, 5, 42, fam, "0501180a0000")
			rs.handleState(&Event{PeerAddr: target, PeerOwner: 2, ConnectionID: 102, DestinationSession: 202, State: "up", InitialReplay: 17, RSClient: true})
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("peer-up replay never completed")
			}
			if !slices.Equal(delivered, []string{"rule-42", "eor", "ready"}) {
				t.Fatalf("initial FlowSpec delivery order = %v; want only the rule at or below the cut", delivered)
			}
			rs.mu.Lock()
			rs.peers[rsFixtureKey(target, 2, 102)].ReplayGen++
			rs.mu.Unlock()
			rs.replayForPeer(context.WithValue(context.Background(), replayTargetKey{}, rsFixtureTarget(target, 2, 202)), rsFixtureKey(target, 2, 102), 1, 42, 17, make(chan struct{}))
			if !slices.Equal(delivered, []string{"rule-42", "eor", "ready"}) {
				t.Fatalf("old-session replay reached reconnected peer: %v", delivered)
			}
		})
	}
}

// TestPeerUpReplaysFlowSpecJudgedBeforeTheTargetWasUp proves that a FlowSpec
// rule received after a target's peer-up cut reaches that target exactly once,
// by the live rail and after the replay. The RIB's ValidationChange is not
// ordered against this route server's peer-up event, so it can reach the source
// worker while the target is not yet a forward target and before the worker
// has handled the rule's UPDATE. The worker parks it until that UPDATE, which
// arrives after the cut, so the target is then a target. Replaying the rule as
// well sent it twice, and the replayed copy passed the target's replay fence
// ahead of the live unicast UPDATEs the source sent before the rule (handover
// 03, "FlowSpec ordering race"). Method: process the ValidationChange first (it
// must reach nobody), bring the target up with a cut below the rule's
// MessageID, then let the worker handle UPDATE 43, and require End-of-RIB
// followed by one relay of the rule.
func TestPeerUpReplaysFlowSpecJudgedBeforeTheTargetWasUp(t *testing.T) {
	const source, target = "192.0.2.1", "192.0.2.2"
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	rule := ribevents.ValidationRoute{Peer: netip.MustParseAddr(source), PeerOwner: 1, ConnectionID: 101, Family: fam,
		NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11,
		0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}
	ribevents.RegisterFlowSpecLookup(
		func(route ribevents.ValidationRoute, id uint64) bool { return route == rule && id == 43 },
		func(route ribevents.ValidationRoute) bool { return route == rule },
		func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
			return ribevents.FlowSpecPath{Attributes: attrs, SourceReceipt: 301, SourcePolicyEpoch: 5, MsgID: 43}, route == rule
		},
		func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{rule} }, rsFixtureSourceProgress)
	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })
	bridge := rpc.NewDirectBridge()
	rsFixtureSourceLeaseEvaluator(bridge)
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	plugin := sdk.NewWithConn("rs-flowspec-cut-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = plugin.Close() })
	var mu sync.Mutex
	var delivered []string
	record := func(item string) {
		mu.Lock()
		delivered = append(delivered, item)
		mu.Unlock()
	}
	done := make(chan struct{}, 1)
	bridge.SetDispatchCommandArgs(func(context.Context, string, []string, string) (*rpc.DispatchCommandOutput, error) {
		return nil, errors.New("unknown command: request bgp adj-rib-in replay routes")
	})
	bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
		destination, routes := input.Destination, input.Routes
		for _, route := range routes {
			record(destination + " rule-" + strconv.FormatUint(route.MsgID, 10))
		}
		return &rpc.CachedWriteOutput{Completed: true, DeadlineMS: input.DeadlineMS}, nil
	})
	bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		record(target + " eor")
		return json.RawMessage(`{"result":{"announced":0,"withdrawn":0}}`), nil
	})
	bridge.SetDispatchNative(func(ctx context.Context, method string, value any) (any, bool, error) {
		if method != rpc.MethodDispatchCommand {
			return rsFixtureNativeOperation(ctx, method, value)
		}
		input, err := rsFixtureCommandInput(value)
		if err != nil {
			return nil, true, err
		}
		done <- struct{}{}
		return rsFixtureBoundCommand(input), true, nil
	})
	bridge.SetReady()
	// seenMsgID 42: this route server has not yet seen the UPDATE (43) the
	// RIB has already judged, so the target's cut lands below the rule.
	rs := &routeServer{plugin: plugin, seenMsgID: 42, peers: map[workerKey]*PeerState{
		rsFixtureKey(source, 1, 101): {Address: source, DestinationSession: 201, SessionGeneration: 3, adoptionOpen: true, Up: true, RSClient: true, StateSeen: true},
		rsFixtureKey(target, 2, 102): {Address: target, DestinationSession: 202, SessionGeneration: 3, Families: map[family.Family]bool{fam: true}},
	}}
	rsFixtureCurrentFlowSpec(t, rs, rsFixtureKey(source, 1, 101), 301, 5, 43, fam, "0501180a0000")
	rs.processValidation(rsFixtureKey(source, 1, 101), rule)
	mu.Lock()
	early := slices.Clone(delivered)
	mu.Unlock()
	if len(early) != 0 {
		t.Fatalf("validation change reached a peer that was not up: %v", early)
	}
	rs.handleState(&Event{PeerAddr: target, PeerOwner: 2, ConnectionID: 102, DestinationSession: 202, State: "up", InitialReplay: 17, RSClient: true})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("peer-up replay never completed")
	}
	rs.markProcessed(rsFixtureKey(source, 1, 101), 43)
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(delivered, []string{target + " eor", target + " rule-43"}) {
		t.Fatalf("rule judged before peer-up reached the target as %v; want End-of-RIB, then one live relay", delivered)
	}
}

// flowSpecOrderFixture records, in one sequence, what a source worker sends:
// "forward <ids>" for a live batch flush and "relay rule-<id>" for a FlowSpec
// validation relay, so a test can assert their relative order.
type flowSpecOrderFixture struct {
	rs   *routeServer
	key  workerKey
	rule ribevents.ValidationRoute
	mu   sync.Mutex
	seen []string
}

func (f *flowSpecOrderFixture) record(item string) {
	f.mu.Lock()
	f.seen = append(f.seen, item)
	f.mu.Unlock()
}

func (f *flowSpecOrderFixture) sequence() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.seen)
}

// forward hands the worker the live UPDATE msgID from the source, as
// dispatchText would.
func (f *flowSpecOrderFixture) forward(t *testing.T, msgID uint64) {
	t.Helper()
	_, id, peer, payload, err := quickParseTextEvent(buildTestUpdate(f.key, msgID))
	if err != nil {
		t.Fatalf("test UPDATE %d does not parse: %v", msgID, err)
	}
	f.rs.processForward(f.key, workItem{msgID: id, sourcePeer: peer, textPayload: payload, sourceOwner: f.key.owner, sourceReceipt: 301, sourcePolicyEpoch: 5})
}

// newFlowSpecOrderFixture builds a route server whose RIB holds one FlowSpec
// rule from source, received in the UPDATE numbered ruleMsgID, and whose one
// target is up for every family.
func newFlowSpecOrderFixture(t *testing.T, ruleMsgID uint64) *flowSpecOrderFixture {
	t.Helper()
	const source, target = "192.0.2.1", "192.0.2.2"
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	f := &flowSpecOrderFixture{key: rsFixtureKey(source, 1, 101), rule: ribevents.ValidationRoute{
		Peer: netip.MustParseAddr(source), PeerOwner: 1, ConnectionID: 101, Family: fam, NLRI: string([]byte{5, 1, 24, 10, 0, 0})}}
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11, 0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}
	ribevents.RegisterFlowSpecLookup(
		func(route ribevents.ValidationRoute, id uint64) bool { return route == f.rule && id == ruleMsgID },
		func(route ribevents.ValidationRoute) bool { return route == f.rule },
		func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
			return ribevents.FlowSpecPath{Attributes: attrs, SourceReceipt: 301, SourcePolicyEpoch: 5, MsgID: ruleMsgID}, route == f.rule
		},
		func() []ribevents.ValidationRoute { return []ribevents.ValidationRoute{f.rule} }, rsFixtureSourceProgress)
	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })
	bridge := rpc.NewDirectBridge()
	rsFixtureSourceLeaseEvaluator(bridge)
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	plugin := sdk.NewWithConn("rs-flowspec-order-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = plugin.Close() })
	bridge.SetRelayStoredRoute(func(_ context.Context, input rpc.RelayStoredRouteInput) (*rpc.CachedWriteOutput, error) {
		routes := input.Routes
		for i := range routes {
			route := &routes[i]
			// Every relay of this fixture answers a ValidationChange.
			if !route.ValidationChange || route.InitialUpdate {
				t.Errorf("relayed rule %+v, want it marked as a live validation change", *route)
			}
			f.record("relay rule-" + strconv.FormatUint(route.MsgID, 10))
		}
		return &rpc.CachedWriteOutput{Completed: true, DeadlineMS: input.DeadlineMS}, nil
	})
	bridge.SetReady()
	f.rs = &routeServer{plugin: plugin, peers: map[workerKey]*PeerState{
		rsFixtureKey(source, 1, 101): {Address: source, DestinationSession: 201, SessionGeneration: 3, adoptionOpen: true, Up: true, RSClient: true, StateSeen: true},
		rsFixtureKey(target, 2, 102): {Address: target, DestinationSession: 202, SessionGeneration: 3, adoptionOpen: true, Up: true, RSClient: true, StateSeen: true},
	}}
	rsFixtureCurrentFlowSpec(t, f.rs, f.key, 301, 5, ruleMsgID, fam, "0501180a0000")
	f.rs.forwardCachedHook = func(ids []uint64, _ []string) {
		item := "forward"
		for _, id := range ids {
			item += " " + strconv.FormatUint(id, 10)
		}
		f.record(item)
	}
	return f
}

// TestFlowSpecValidationWaitsForItsUpdate proves that a FlowSpec rule leaves
// after the UPDATEs its source sent before it. The RIB and the route server
// take the source's UPDATEs on independent deliveries, so the RIB can judge the
// rule (UPDATE 43) and its ValidationChange can reach the source worker before
// that worker has seen the unicast UPDATE 42 sent ahead of the rule. Method:
// process the validation first, then the live UPDATEs 42 and 43, and require
// the live forward of 42 to precede the relay of rule 43.
func TestFlowSpecValidationWaitsForItsUpdate(t *testing.T) {
	f := newFlowSpecOrderFixture(t, 43)
	f.rs.processForward(f.key, workItem{sourcePeer: f.key.address.String(), validation: f.rule})
	if early := f.sequence(); len(early) != 0 {
		t.Fatalf("rule 43 left before the worker had seen its UPDATE: %v", early)
	}
	f.forward(t, 42)
	f.forward(t, 43)
	f.rs.flushWorkerBatch(f.key)
	if got, want := f.sequence(), []string{"forward 42 43", "relay rule-43"}; !slices.Equal(got, want) {
		t.Fatalf("worker sent %v; want the live forward of 42 before the relay of rule 43 (%v)", got, want)
	}
}

// startWorkers gives the fixture's route server a worker pool wired as
// production wires it, with the idle and close callbacks recorded in the
// sequence before they run. handled receives once per processed item.
func (f *flowSpecOrderFixture) startWorkers(t *testing.T, idle time.Duration) <-chan struct{} {
	t.Helper()
	handled := make(chan struct{}, 16)
	f.rs.workers = newWorkerPool(func(key workerKey, item workItem) {
		f.rs.processForward(key, item)
		handled <- struct{}{}
	}, poolConfig{
		chanSize: 64, idleTimeout: idle, onDrained: f.rs.flushWorkerBatch,
		onIdle: func(key workerKey) {
			f.record("idle")
			f.rs.releaseParkedValidations(key)
		},
		onClose: func(key workerKey) {
			f.record("close")
			f.rs.dropParkedValidations(key)
		},
	})
	t.Cleanup(f.rs.workers.Stop)
	return handled
}

// TestFlowSpecValidationReleasedWhenItsUpdateNeverArrives proves a parked rule
// is not withheld for ever when its UPDATE never reaches the route server (a
// route server started after the UPDATE, or one the engine did not deliver).
// Method: dispatch the validation and send no UPDATE; the rule must leave once
// the source worker goes idle, and not before.
func TestFlowSpecValidationReleasedWhenItsUpdateNeverArrives(t *testing.T) {
	f := newFlowSpecOrderFixture(t, 43)
	f.startWorkers(t, 50*time.Millisecond)
	f.rs.validationChanged([]ribevents.ValidationRoute{f.rule})
	deadline := time.Now().Add(5 * time.Second)
	for len(f.sequence()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got, want := f.sequence(), []string{"idle", "relay rule-43"}; !slices.Equal(got[:min(2, len(got))], want) {
		t.Fatalf("worker sent %v; want the parked rule relayed when the idle source worker gave up waiting (%v)", got, want)
	}
}

// TestFlowSpecValidationDroppedWhenSourceGoesDown proves a parked rule whose
// source goes down before its UPDATE arrives is dropped, not relayed, and
// leaves no parked state behind: the source's peer-down withdraws its routes.
// Method: park the rule, take the source down, and close its worker.
func TestFlowSpecValidationDroppedWhenSourceGoesDown(t *testing.T) {
	f := newFlowSpecOrderFixture(t, 43)
	handled := f.startWorkers(t, 5*time.Second)
	f.rs.validationChanged([]ribevents.ValidationRoute{f.rule})
	select {
	case <-handled:
	case <-time.After(5 * time.Second):
		t.Fatal("source worker never processed the validation")
	}
	f.rs.mu.Lock()
	f.rs.peers[f.key].Up = false
	f.rs.mu.Unlock()
	f.rs.workers.PeerDown(f.key)
	if got, want := f.sequence(), []string{"close"}; !slices.Equal(got, want) {
		t.Fatalf("worker sent %v; want the parked rule dropped when its source went down (%v)", got, want)
	}
	if parked := f.rs.workerBatch(f.key).parked; len(parked) != 0 {
		t.Fatalf("source down left %d parked validations behind", len(parked))
	}
}

// parkedRules is the order fixture with several FlowSpec rules parked on its
// source worker, in the order of the MessageIDs given to newParkedRules. Each
// relay is recorded under the MessageID its rule is judged at, so the sequence
// names the rules.
type parkedRules struct {
	*flowSpecOrderFixture
	rules  []ribevents.ValidationRoute
	judged map[ribevents.ValidationRoute]uint64
	// broken is a rule whose next lookup panics, once. Its zero value names none.
	broken ribevents.ValidationRoute
	// batch is held from the start: workerBatch could answer a fresh one later.
	batch *forwardBatch
}

func newParkedRules(t *testing.T, msgIDs ...uint64) *parkedRules {
	t.Helper()
	p := &parkedRules{flowSpecOrderFixture: newFlowSpecOrderFixture(t, 1), judged: make(map[ribevents.ValidationRoute]uint64)}
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x80, 14, 11, 0, 1, 133, 0, 0, 5, 1, 24, 10, 0, 0}
	present := func(route ribevents.ValidationRoute) bool { return p.judged[route] != 0 }
	// newFlowSpecOrderFixture registered the cleanup of this provider.
	ribevents.RegisterFlowSpecLookup(
		func(route ribevents.ValidationRoute, id uint64) bool { return present(route) && p.judged[route] == id },
		present,
		func(route ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) {
			if route == p.broken {
				p.broken = ribevents.ValidationRoute{}
				panic("relay broken by the test")
			}
			return ribevents.FlowSpecPath{Attributes: attrs, SourceReceipt: 301, SourcePolicyEpoch: 5, MsgID: p.judged[route]}, present(route)
		},
		func() []ribevents.ValidationRoute { return p.rules }, rsFixtureSourceProgress)
	p.batch = p.rs.workerBatch(p.key)
	for i, msgID := range msgIDs {
		rule := p.rule
		rule.NLRI = string([]byte{5, 1, 24, 10, 1, byte(i)})
		p.rules = append(p.rules, rule)
		p.judge(t, i, msgID)
		p.rs.processValidation(p.key, rule)
	}
	if sent := p.sequence(); len(sent) != 0 {
		t.Fatalf("rules left before the worker handled their UPDATEs: %v", sent)
	}
	if got := p.parked(); !slices.Equal(got, msgIDs) {
		t.Fatalf("parked rules = %v, want %v", got, msgIDs)
	}
	return p
}

// judge makes the RIB and the inventory hold rule i as UPDATE msgID carried it.
func (p *parkedRules) judge(t *testing.T, i int, msgID uint64) {
	t.Helper()
	rule := p.rules[i]
	p.judged[rule] = msgID
	rsFixtureCurrentFlowSpec(t, p.rs, p.key, 301, 5, msgID, rule.Family, hex.EncodeToString([]byte(rule.NLRI)))
}

// parked lists the MessageIDs the worker still waits for, in list order.
func (p *parkedRules) parked() []uint64 {
	ids := make([]uint64, 0, len(p.batch.parked))
	for i := range p.batch.parked {
		ids = append(ids, p.batch.parked[i].msgID)
	}
	return ids
}

func (p *parkedRules) require(t *testing.T, when string, sent []string, parked []uint64) {
	t.Helper()
	if got := p.sequence(); !slices.Equal(got, sent) {
		t.Fatalf("%s: worker sent %v, want %v", when, got, sent)
	}
	if got := p.parked(); !slices.Equal(got, parked) {
		t.Fatalf("%s: rules still parked = %v, want %v", when, got, parked)
	}
}

// TestParkedFlowSpecRulesReleasedTogether releases several rules of an idle
// source at once.
//
// VALIDATES: every rule is relayed once, in the order it was parked, with one
// warning each and one report that counts them all; no rule stays parked, and the
// list no longer holds the NLRI of a released one.
// PREVENTS: a drain that skips, repeats or reorders a rule, or counts the rules
// left rather than the rules released.
func TestParkedFlowSpecRulesReleasedTogether(t *testing.T) {
	p := newParkedRules(t, 42, 41, 44, 43)
	logs := captureRSDoctorLogs(t)
	pub, queue := startRSDoctorQueue(t, p.rs)
	slots := p.batch.parked

	p.rs.releaseParkedValidations(p.key)

	p.require(t, "idle release", []string{"relay rule-42", "relay rule-41", "relay rule-44", "relay rule-43"}, nil)
	for i := range slots {
		if slots[i] != (parkedValidation{}) {
			t.Errorf("slot %d still holds the released rule %+v", i, slots[i])
		}
	}
	var warned []string
	for line := range strings.Lines(logs.String()) {
		if !strings.Contains(line, "code="+codeDoctorBGPRSFlowSpecOutOfOrder) {
			continue
		}
		_, after, _ := strings.Cut(line, " msg-id=")
		msgID, _, _ := strings.Cut(after, " ")
		warned = append(warned, msgID)
	}
	if want := []string{"42", "41", "44", "43"}; !slices.Equal(warned, want) {
		t.Errorf("warnings name UPDATEs %v, want %v", warned, want)
	}
	queue.Flush()
	var reports []string
	for _, issue := range pub.snapshot() {
		if issue.Code == codeDoctorBGPRSFlowSpecOutOfOrder {
			reports = append(reports, issue.Message)
		}
	}
	if len(reports) != 1 {
		t.Fatalf("reports = %q, want one for the whole release", reports)
	}
	if !strings.Contains(reports[0], " 4 FlowSpec rules ") {
		t.Errorf("report %q does not count the 4 released rules", reports[0])
	}
}

// TestOneUpdateReleasesEveryDueFlowSpecRule handles one UPDATE that several
// parked rules wait for, with a rule that waits for a later one between them.
//
// VALIDATES: the due rules are relayed in the order they were parked, and the
// other one stays parked until its own UPDATE.
// PREVENTS: a release that skips the rule after a released one, or that takes a
// waiting rule along.
func TestOneUpdateReleasesEveryDueFlowSpecRule(t *testing.T) {
	p := newParkedRules(t, 42, 60, 41, 61, 43)

	p.rs.markProcessed(p.key, 40)
	p.require(t, "UPDATE 40", nil, []uint64{42, 60, 41, 61, 43})

	due := []string{"relay rule-42", "relay rule-41", "relay rule-43"}
	p.rs.markProcessed(p.key, 43)
	p.require(t, "UPDATE 43", due, []uint64{60, 61})

	p.rs.markProcessed(p.key, 61)
	p.require(t, "UPDATE 61", append(due, "relay rule-60", "relay rule-61"), nil)
}

// TestReleasedFlowSpecRuleJudgedAgainParksAgain has the RIB judge a parked rule
// again, from a later UPDATE, before the worker handles the first one.
//
// VALIDATES: the release parks that rule again, for the later UPDATE and behind
// the rules still waiting, and relays the other due rule.
// PREVENTS: a rule relayed ahead of the UPDATE it was last received in, or lost
// because its old entry was still in the list when it parked again.
func TestReleasedFlowSpecRuleJudgedAgainParksAgain(t *testing.T) {
	p := newParkedRules(t, 42, 60, 43)
	p.judge(t, 0, 50)

	p.rs.markProcessed(p.key, 43)
	p.require(t, "UPDATE 43", []string{"relay rule-43"}, []uint64{60, 50})

	p.rs.markProcessed(p.key, 60)
	p.require(t, "UPDATE 60", []string{"relay rule-43", "relay rule-60", "relay rule-50"}, nil)
}

// TestPanickingFlowSpecRelayKeepsLaterRulesParked breaks the relay of the second
// of three due rules. The worker recovers the panic and handles the next item.
//
// VALIDATES: the rule after the broken one is still parked, in both releases, and
// the next one relays it.
// PREVENTS: one broken relay that loses every rule released with it.
func TestPanickingFlowSpecRelayKeepsLaterRulesParked(t *testing.T) {
	for _, test := range []struct {
		name    string
		release func(p *parkedRules)
	}{
		{"idle", func(p *parkedRules) { p.rs.releaseParkedValidations(p.key) }},
		{"update", func(p *parkedRules) { p.rs.markProcessed(p.key, 43) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := newParkedRules(t, 41, 42, 43)
			p.broken = p.rules[1]
			func() {
				defer func() {
					if recover() == nil {
						t.Error("the broken relay did not panic")
					}
				}()
				test.release(p)
			}()
			p.require(t, "after the panic", []string{"relay rule-41"}, []uint64{43})

			test.release(p)
			p.require(t, "next release", []string{"relay rule-41", "relay rule-43"}, nil)
		})
	}
}

// validationEvent is the bgp-rib/validation-change event as bgp-rs's SDK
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

// TestValidationChangeArrivesThroughEventDelivery proves the revalidation
// relay starts from the event delivery bgp-rs receives on both transports
// (D-13), not from a daemon-only bus handle a forked process never holds.
// Method: deliver the enveloped event through dispatchText, the handler the
// SDK calls, and observe the retained-path replay the worker asks for.
// PREVENTS: a forked bgp-rs that never relays an RPKI revalidation (AC-17).
func TestValidationChangeArrivesThroughEventDelivery(t *testing.T) {
	rs := newTestRouteServer(t)
	source := "10.0.0.1"
	target := "10.0.0.2"
	rs.peers[rsFixtureKey(source, 1, 101)] = &PeerState{Address: source, DestinationSession: 201, SessionGeneration: 3, adoptionOpen: true, Up: true, RSClient: true}
	rs.peers[rsFixtureKey(target, 2, 102)] = &PeerState{Address: target, DestinationSession: 202, SessionGeneration: 3, adoptionOpen: true, Up: true, RSClient: true}
	var replayed []string
	rs.dispatchCommandHook = func(command string, args []string, _ string) (string, json.RawMessage, error) {
		replayed = append(replayed, command+" "+strings.Join(args, " "))
		return statusDone, json.RawMessage(`{"routes":[],"last-index":0,"more":false}`), nil
	}
	rs.dispatchText(validationEvent(t, ribevents.ValidationRoute{
		Peer: netip.MustParseAddr(source), PeerOwner: 1, ConnectionID: 101, Family: family.IPv4Unicast,
		Prefix: netip.MustParsePrefix("192.0.2.0/24"), PathID: 7,
	}))
	rs.workers.Stop()
	want := ribevents.ReplayPathCommand + " " + target + " " + source + " ipv4/unicast 192.0.2.0/24 7 1 101"
	if !slices.Equal(replayed, []string{want}) {
		t.Fatalf("replays = %q, want %q", replayed, want)
	}
}
