// Design: docs/architecture/plugin/rib-storage-design.md -- original source catch-up before replay.
// Related: replay_sources.go -- the wait under test.
// Related: ../rr/replay_store_lag_test.go -- the route reflector's test of the same wait.
package rs

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/adj_rib_in"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// isSourceQuestion reports whether a store command asks about source progress
// rather than for a page of routes.
func isSourceQuestion(args []string) bool {
	return slices.Contains(args, ribevents.ReplaySourceProgressArgument)
}

// replayWaitUpdate is one received UPDATE of the transport test: the message a
// typed delivery carries, and what the text and JSON encodings are built from.
func replayWaitUpdate(t *testing.T, peer *plugin.PeerInfo, receipt, id uint64, withdraw bool, octet byte) *bgptypes.RawMessage {
	t.Helper()
	nlri := []byte{24, 10, 0, octet}
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1}
	body := slices.Concat([]byte{0, 0, 0, byte(len(attrs))}, attrs, nlri)
	if withdraw {
		body = slices.Concat([]byte{0, byte(len(nlri))}, nlri, []byte{0, 0})
	}
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	update := wireu.NewWireUpdate(body, encoding)
	wireAttrs, err := update.Attrs()
	require.NoError(t, err)
	return &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, Direction: rpc.DirectionReceived, RawBytes: body, WireUpdate: update,
		AttrsWire: wireAttrs, MessageID: id, SourceOwner: peer.PeerOwner, SourceConnectionID: peer.ConnectionID,
		SourceReceipt: receipt, SourcePolicyEpoch: 5}
}

// VALIDATES: RFC 4271 Section 9.2, a client that comes up is not left with an
// unfeasible route. One source announces a route and withdraws it before the
// client comes up, and the receive store has taken in the announcement alone,
// together with a later UPDATE of another source. The replay reads no page until
// the store has the withdrawal, then sends the other source's route only. The
// registered callbacks of both plugins run: forked, internal with text events,
// and internal with typed events.
// PREVENTS: a client that keeps a withdrawn route until its session ends,
// because the replay sent it from a store that was behind and no rail sends the
// withdrawal to that client.
func TestPeerUpReplaySendsNoRouteItsSourceWithdrew(t *testing.T) {
	for _, test := range []struct {
		name      string
		transport pluginengine.Transport
		typed     bool
	}{
		{name: "forked", transport: pluginengine.TransportWire},
		{name: "internal/text", transport: pluginengine.TransportBridge},
		{name: "internal/typed", transport: pluginengine.TransportBridge, typed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			testReplayOfAWithdrawnRoute(t, test.transport, test.typed)
		})
	}
}

func testReplayOfAWithdrawnRoute(t *testing.T, transport pluginengine.Transport, typed bool) {
	t.Helper()
	const withdrawal = uint64(81)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	inventory := registry.Lookup("bgp-adj-rib-in")
	require.NotNil(t, inventory)
	store := pluginengine.Start(t, transport, inventory.RunEngine)
	server := pluginengine.Start(t, transport, RunRouteServer)

	// The sources take no UPDATE output, so each of their UPDATEs has no target
	// and its worker releases it before it applies it to the inventory. Holding
	// that release keeps the withdrawn route in the inventory, as a busy worker does.
	source := plugin.PeerInfo{Address: netip.MustParseAddr("192.0.2.1"), AddressStr: "192.0.2.1", PeerAS: rpc.RemoteASOf(65001),
		PeerOwner: 701, ConnectionID: 41, SessionGeneration: 1041, DestinationSession: 141, RSClient: true, UpdateSendDenied: true}
	other := plugin.PeerInfo{Address: netip.MustParseAddr("192.0.2.3"), AddressStr: "192.0.2.3", PeerAS: rpc.RemoteASOf(65003),
		PeerOwner: 703, ConnectionID: 43, SessionGeneration: 1043, DestinationSession: 143, RSClient: true, UpdateSendDenied: true}
	client := plugin.PeerInfo{Address: netip.MustParseAddr("192.0.2.2"), AddressStr: "192.0.2.2", PeerAS: rpc.RemoteASOf(65002),
		PeerOwner: 702, ConnectionID: 42, SessionGeneration: 1042, DestinationSession: 142, InitialReplay: 142, RSClient: true}

	held, asked, ready := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	var mu sync.Mutex
	var relayed []string
	server.SetRPCHandler(func(call context.Context, method string, params json.RawMessage) (any, error) {
		switch method {
		case rpc.MethodReleaseCached:
			var input rpc.ReleaseCachedInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			if slices.Contains(input.IDs, withdrawal) {
				held <- struct{}{}
				select {
				case <-release:
				case <-call.Done():
					return nil, call.Err()
				}
			}
			return struct{}{}, nil
		case rpc.MethodDispatchCommandArgs:
			var input rpc.DispatchCommandArgsInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			if input.Command != ribevents.ReplayRoutesCommand {
				return nil, pluginengine.ErrUnhandledRPC
			}
			data, err := store.Execute(call, input.Command, input.Args)
			if err != nil {
				return nil, err
			}
			if isSourceQuestion(input.Args) {
				var progress ribevents.ReplaySourceProgress
				if err := json.Unmarshal(data, &progress); err != nil {
					return nil, err
				}
				if progress.Covered == nil {
					return nil, errors.New("the store omitted its source progress")
				}
				if !*progress.Covered {
					select {
					case asked <- struct{}{}:
					default:
					}
				}
			}
			return &rpc.DispatchCommandOutput{Status: rpc.StatusDone, Data: data}, nil
		case rpc.MethodDispatchCommand:
			var input rpc.DispatchCommandInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			if input.DestinationSession == client.DestinationSession {
				ready <- struct{}{}
			}
			return rsFixtureBoundCommand(input), nil
		case rpc.MethodRelayStoredRoute:
			var input rpc.RelayStoredRouteInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			mu.Lock()
			for i := range input.Routes {
				relayed = append(relayed, hex.EncodeToString(input.Routes[i].NLRI))
			}
			mu.Unlock()
			return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
		}
		return nil, pluginengine.ErrUnhandledRPC
	})
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(relayed)
	}

	up := func(peer *plugin.PeerInfo, reason string) {
		t.Helper()
		if typed {
			require.NoError(t, server.DeliverStructured([]any{&rpc.StructuredEvent{EventType: rpc.EventKindState,
				PeerAddress: peer.Address.String(), PeerOwner: peer.PeerOwner, ConnectionID: peer.ConnectionID, SessionGeneration: peer.SessionGeneration,
				DestinationSession: peer.DestinationSession, InitialReplay: peer.InitialReplay, RSClient: peer.RSClient, UpdateSendDenied: peer.UpdateSendDenied,
				State: rpc.SessionStateUp, Reason: reason}}))
			return
		}
		require.NoError(t, server.Deliver(ctx, string(format.AppendStateChange(nil, peer, rpc.SessionStateUp, reason, nil, plugin.EncodingText))))
	}
	toServer := func(peer *plugin.PeerInfo, update *bgptypes.RawMessage) {
		t.Helper()
		if typed {
			require.NoError(t, server.DeliverStructured([]any{&rpc.StructuredEvent{EventType: rpc.EventKindUpdate, PeerAddress: peer.Address.String(),
				PeerOwner: peer.PeerOwner, ConnectionID: peer.ConnectionID, SourceReceipt: update.SourceReceipt, RawMessage: update}}))
			return
		}
		require.NoError(t, server.Deliver(ctx, string(format.AppendMessage(nil, peer, update,
			bgptypes.ContentConfig{Encoding: plugin.EncodingText, Format: plugin.FormatParsed}))))
	}
	// An internal store takes typed UPDATEs, which is also what moves its
	// position over the whole stream; a forked one takes JSON.
	toStore := func(peer *plugin.PeerInfo, receipt, id uint64, withdraw bool, octet byte) {
		t.Helper()
		update := replayWaitUpdate(t, peer, receipt, id, withdraw, octet)
		if transport == pluginengine.TransportBridge {
			require.NoError(t, store.DeliverStructured([]any{&rpc.StructuredEvent{EventType: rpc.EventKindUpdate, PeerAddress: peer.Address.String(),
				PeerOwner: peer.PeerOwner, ConnectionID: peer.ConnectionID, SourceReceipt: receipt, RawMessage: update}}))
			return
		}
		require.NoError(t, store.Deliver(ctx, string(format.AppendMessage(nil, peer, update,
			bgptypes.ContentConfig{Encoding: plugin.EncodingJSON, Format: plugin.FormatFull}))))
	}

	sourceReceipt := server.IssueSource(source.Address.String(), source.PeerOwner)
	otherReceipt := server.IssueSource(other.Address.String(), other.PeerOwner)
	for _, peer := range []*plugin.PeerInfo{&source, &other} {
		up(peer, rpc.ReasonAttached)
		require.NoError(t, store.Deliver(ctx, fmt.Sprintf(
			`{"type":"state","peer":{"address":"%[1]s","remote":{"address":"%[1]s","as":65001}},"state":"up","peer-owner":%[2]d,"connection-id":"%[3]d"}`,
			peer.Address, peer.PeerOwner, peer.ConnectionID)))
	}
	toServer(&source, replayWaitUpdate(t, &source, sourceReceipt, 80, false, 0))
	toServer(&other, replayWaitUpdate(t, &other, otherReceipt, 85, false, 1))
	toServer(&source, replayWaitUpdate(t, &source, sourceReceipt, withdrawal, true, 0))
	toStore(&source, sourceReceipt, 80, false, 0)
	toStore(&other, otherReceipt, 85, false, 1)
	select {
	case <-held:
	case <-ctx.Done():
		t.Fatal("the withdrawal never reached its source worker")
	}

	up(&client, "")
	finished := false
	select {
	case <-asked:
		require.Empty(t, sent(), "no page may leave while the store is behind")
	case <-ready:
		finished = true // the replay did not wait; what it sent is judged below
	case <-ctx.Done():
		t.Fatal("the replay neither asked the store about its sources nor ended")
	}
	toStore(&source, sourceReceipt, withdrawal, true, 0)
	unblock()
	if !finished {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("the replay never ended after the store had taken in the withdrawal")
		}
	}
	require.Equal(t, []string{"180a0001"}, sent(), "the client holds a route its source had withdrawn, or misses the other source's")
}

// VALIDATES: which sources a client's replay waits for, and whom it asks. The
// store is asked about every source that sent an UPDATE and has not ended, its
// state-up event seen or not. A source that ended is waited for only while its
// worker has not applied what it sent.
// PREVENTS: a replay that waits out its whole bound for progress the store
// never reports, and a retained route sent after its source withdrew it.
func TestReplayWaitsOnlyForSourcesThatOweAnUpdate(t *testing.T) {
	client := rsFixtureKey("192.0.2.52", 952, 62)
	for _, test := range []struct {
		name     string
		key      workerKey
		source   *PeerState
		captured bool
		asked    bool // the store owes the answer
		applying bool // the source's worker owes the UPDATE
	}{
		{name: "up and sent an UPDATE", source: &PeerState{Up: true, RSClient: true, StateSeen: true, seenMsgID: 80}, captured: true, asked: true},
		{name: "up and sent nothing", source: &PeerState{Up: true, RSClient: true, StateSeen: true}},
		{name: "not a route-server client", source: &PeerState{Up: true, StateSeen: true, seenMsgID: 80}},
		{name: "another connection of the client itself", key: rsFixtureKey("192.0.2.52", 952, 61), source: &PeerState{Up: true, RSClient: true, StateSeen: true, seenMsgID: 80}},
		{name: "ended", source: &PeerState{RSClient: true, StateSeen: true, seenMsgID: 80}},
		{name: "ended, worker behind", source: &PeerState{RSClient: true, StateSeen: true, seenMsgID: 80, processedMsgID: 79, pendingUpdates: 1}, captured: true, applying: true},
		{name: "ended, worker past it", source: &PeerState{RSClient: true, StateSeen: true, seenMsgID: 80, processedMsgID: 80, pendingUpdates: 1}, captured: true},
		{name: "UPDATE ahead of the state-up event", source: &PeerState{seenMsgID: 80}, captured: true, asked: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			key := test.key
			if key == (workerKey{}) {
				key = rsFixtureKey("192.0.2.51", 951, 61)
			}
			rs := &routeServer{peers: map[workerKey]*PeerState{
				key:    test.source,
				client: {Up: true, RSClient: true, StateSeen: true, ReplayGen: 1},
			}}
			sources := rs.replaySourcesLocked(client)
			rs.peers[client].replaySources = sources
			want := []ribevents.ReplaySource{{Address: key.address, PeerOwner: key.owner, ConnectionID: key.connectionID, MessageID: 80}}
			if test.captured {
				require.Equal(t, want, sources)
			} else {
				require.Empty(t, sources)
			}
			owed, applying, current := rs.owedReplaySources(client, 1)
			require.True(t, current)
			if test.applying {
				require.Equal(t, []netip.Addr{key.address}, applying)
			} else {
				require.Empty(t, applying)
			}
			if test.asked {
				require.Equal(t, want, owed)
			} else {
				require.Empty(t, owed)
			}
		})
	}
}

// VALIDATES: how a replay's wait for its sources ends. Each row scripts what
// the store answers, and the test reads the pages asked for, End-of-RIB, the
// recorded failure and the raised event. A store that stays behind is reported
// and the client is told nothing is complete. So is it after a refused question,
// a read that failed. A source that goes down ends its part of the wait.
// PREVENTS: a wait that gives up without a word, or that never gives up.
func TestReplaySourceWaitEnds(t *testing.T) {
	const cut = uint64(80)
	const resetBoth = "ze request peer 192.0.2.51 teardown 4 && ze request peer 192.0.2.52 teardown 4"
	source := rsFixtureKey("192.0.2.51", 951, 61)
	client := rsFixtureKey("192.0.2.52", 952, 62)
	behind := func(*routeServer) (bool, error) { return false, nil }
	for _, test := range []struct {
		name     string
		sent     bool          // the source had sent an UPDATE
		ended    bool          // it then ended, and its worker has not applied the UPDATE
		bound    time.Duration // of the whole replay
		answer   func(*routeServer) (bool, error)
		asked    int // questions to the store; -1 is more than one
		page     bool
		endOfRIB bool
		failure  string // of the replay
		raised   bool   // an error event says that the replay failed
		refused  bool   // it failed because the store refused, not because a source stayed behind
	}{
		{name: "nothing sent", bound: 5 * time.Second, answer: behind, page: true, endOfRIB: true},
		{name: "covered", sent: true, bound: 5 * time.Second, answer: func(*routeServer) (bool, error) { return true, nil }, asked: 1, page: true, endOfRIB: true},
		{name: "source goes down", sent: true, bound: 5 * time.Second, answer: func(rs *routeServer) (bool, error) {
			rs.mu.Lock()
			defer rs.mu.Unlock()
			rs.peers[source].Up = false
			return false, nil
		}, asked: 1, page: true, endOfRIB: true},
		{name: "client replaced", sent: true, bound: 5 * time.Second, answer: func(rs *routeServer) (bool, error) {
			rs.mu.Lock()
			defer rs.mu.Unlock()
			rs.peers[client].ReplayGen++
			return false, nil
		}, asked: 1},
		{name: "store stays behind", sent: true, bound: 100 * time.Millisecond, answer: behind, asked: -1, failure: "the receive store has not confirmed the last UPDATE of 192.0.2.51", raised: true},
		{name: "source ended, its worker stays behind", sent: true, ended: true, bound: 100 * time.Millisecond, answer: behind, failure: "this plugin has not applied the last UPDATE of 192.0.2.51", raised: true},
		{name: "question refused", sent: true, bound: 5 * time.Second, answer: func(*routeServer) (bool, error) {
			return false, errors.New("receive store stopped")
		}, asked: 1, failure: "receive store stopped", raised: true, refused: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			logs := captureRSDoctorLogs(t)
			rs := newTestRouteServer(t)
			published, queue := startRSDoctorQueue(t, rs)
			actor := &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 161}
			if test.sent {
				actor.seenMsgID = cut
			}
			if test.ended {
				actor.Up = false
				actor.pendingUpdates = 1
			}
			rs.peers[source] = actor
			rs.peers[client] = &PeerState{Up: true, RSClient: true, StateSeen: true, DestinationSession: 162, ForwardFrom: cut,
				InitialReplay: cut + 1, ReplayGen: 1, Families: map[family.Family]bool{family.IPv4Unicast: true}}
			rs.peers[client].replaySources = rs.replaySourcesLocked(client)
			asked, pages, markers := 0, 0, 0
			rs.dispatchCommandHook = func(_ string, args []string, _ string) (string, json.RawMessage, error) {
				if !isSourceQuestion(args) {
					pages++
					return statusDone, json.RawMessage(`{"routes":[],"last-index":0,"more":false,"ingested-msg-id":80}`), nil
				}
				asked++
				covered, err := test.answer(rs)
				if err != nil {
					return statusError, nil, err
				}
				return statusDone, json.RawMessage(fmt.Sprintf(`{"covered":%t}`, covered)), nil
			}
			rs.updateRouteHook = func(string, string) { markers++ }

			ctx, cancel := context.WithTimeout(t.Context(), test.bound)
			defer cancel()
			ctx = context.WithValue(ctx, replayTargetKey{}, rsFixtureTarget(client.address.String(), client.owner, 162))
			rs.replayForPeer(ctx, client, 1, cut, cut+1, make(chan struct{}))

			if test.asked < 0 {
				require.Greater(t, asked, 1, "the wait asks again while the store is behind")
			} else {
				require.Equal(t, test.asked, asked, "questions to the store")
			}
			require.Equal(t, test.page, pages > 0, "a page was read")
			require.Equal(t, test.endOfRIB, markers > 0, "End-of-RIB was sent")
			failure := rs.peers[client].replayFailure
			if test.failure == "" {
				require.NoError(t, failure)
			} else {
				require.ErrorContains(t, failure, test.failure)
			}
			queue.Flush()
			raised := false
			for _, issue := range published.snapshot() {
				if issue.Code != lifecycleDoctorCode || issue.Subject != client.address.String() {
					continue
				}
				raised = issue.Severity == rpc.ReportError
				require.Contains(t, issue.Message, test.failure)
				if test.refused {
					require.Contains(t, issue.Message, "misses stored routes")
					require.Equal(t, lifecycleDoctorFix, issue.Fix)
					continue
				}
				require.Contains(t, issue.Message, "was sent no stored route")
				require.Equal(t, resetBoth, issue.Fix)
			}
			require.Equal(t, test.raised, raised, "an error event names the client")
			if test.refused {
				rows, err := rs.lifecycleDoctorCheck(lifecycleDoctorName)
				require.NoError(t, err)
				require.Len(t, rows, 1)
				require.Equal(t, lifecycleDoctorFix, rows[0].Fix)
				return
			}
			if test.raised {
				require.ErrorIs(t, failure, context.DeadlineExceeded)
				require.Contains(t, logs.String(), "gave up waiting for its sources")
				require.Contains(t, logs.String(), resetBoth)
				require.ErrorContains(t, failure, "were not up to date")
				rows, err := rs.lifecycleDoctorCheck(lifecycleDoctorName)
				require.NoError(t, err)
				require.Len(t, rows, 1)
				require.Equal(t, resetBoth, rows[0].Fix)
			}
		})
	}
}
