// Design: docs/architecture/plugin/plugin-system.md -- RS applied lifecycle joins.
// Related: source_lifetime.go -- definite non-delivery versus unknown output.

package rs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// retiredTargetRouteServer is a route server whose engine answers every bound
// update-route toward retiredSession as the engine op does once the reactor
// refused it with the retired-session error, and every other one as done.
// It returns the server and the destination sessions each departure reached.
func retiredTargetRouteServer(t *testing.T, retiredSession uint64) (*routeServer, func() []uint64) {
	t.Helper()
	rs := newTestRouteServer(t)
	retired, err := json.Marshal(&rpc.UpdateRouteOutput{Failure: rpc.ErrTargetSessionRetired.Error(), FailureCause: rpc.UpdateRouteFailureTargetRetired})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var reached []uint64
	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	p := sdk.NewWithConn("rs-retired-target-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = p.Close() })
	bridge.SetDispatchNative(rsFixtureNativeOperation)
	bridge.SetDispatchRPC(func(_ context.Context, method string, raw json.RawMessage) (json.RawMessage, error) {
		switch method {
		case rpc.MethodUpdateRoute:
			var input rpc.UpdateRouteInput
			if err := json.Unmarshal(raw, &input); err != nil {
				return nil, err
			}
			mu.Lock()
			reached = append(reached, input.DestinationSession)
			mu.Unlock()
			if input.DestinationSession == retiredSession {
				return retired, nil
			}
			return json.RawMessage(`{"announced":0,"withdrawn":1}`), nil
		case rpc.MethodReleaseCached:
			return json.RawMessage(`{}`), nil
		}
		return nil, fmt.Errorf("retired-target fixture has no evaluator for %s", method)
	})
	bridge.SetDispatchCommand(func(context.Context, string) (*rpc.DispatchCommandOutput, error) {
		return &rpc.DispatchCommandOutput{Status: statusDone}, nil
	})
	bridge.SetReady()
	rs.plugin = p
	rs.sourceLeaseHook = func(context.Context, rpc.SourceLeaseInput) error { return nil }
	t.Cleanup(rs.stopDepartures)
	return rs, func() []uint64 {
		mu.Lock()
		defer mu.Unlock()
		return append([]uint64(nil), reached...)
	}
}

func rsUp(rs *routeServer, key workerKey, destinationSession uint64) {
	rs.handleState(&Event{PeerAddr: key.address.String(), PeerOwner: key.owner, ConnectionID: key.connectionID, DestinationSession: destinationSession,
		SessionGeneration: 7, State: "up", Reason: rpc.ReasonAttached, RSClient: true})
}

// TestRSRetiredSessionRefusalDoesNotStickInUnknownOutputs reproduces the race of
// role-incoming-open-isolation.ci: a destination's session ends in the engine
// just before a source's, so the source's departure toward it is refused as
// belonging to a retired session while this plugin still sees the destination
// up, because its DOWN has not reached the plugin yet.
//
// VALIDATES: the engine's typed retired-session refusal, carried through the
// SDK as rpc.ErrTargetSessionRetired, is a definite non-delivery. It records no
// unknown output, leaves no departure owed, the applied-event settlement that
// `request quiesce` runs succeeds, and a later source's lease release, which
// refuses while any unknown output to a live target remains, succeeds. The
// departure still reached the other live destination.
// PREVENTS: the refusal kept in rs.unknownOutputs for the process lifetime, so
// every later settlement and quiesce fails "output completion unknown".
func TestRSRetiredSessionRefusalDoesNotStickInUnknownOutputs(t *testing.T) {
	const retiredSession, liveSession = 21, 22
	rs, reached := retiredTargetRouteServer(t, retiredSession)
	destination := rsFixtureKey("192.0.2.3", 5, 105)
	live := rsFixtureKey("192.0.2.4", 6, 106)
	source := rsFixtureKey("192.0.2.1", 7, 10)
	rsUp(rs, destination, retiredSession)
	rsUp(rs, live, liveSession)
	rsUp(rs, source, 20)
	rs.withdrawalMu.Lock()
	rs.withdrawals.SetPeerMap(source.address.String(), map[withdrawalKey]withdrawalEntry{
		{owner: source.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("10.0.0.0/24")}: {owner: source.owner, connectionID: source.connectionID},
	})
	rs.withdrawalMu.Unlock()

	rs.handleStateDown(source, 7)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rs.settleRetainedEvents(ctx); err != nil {
		t.Fatalf("settlement after a retired destination refused the departure: %v", err)
	}
	rs.outputMu.Lock()
	unknown := len(rs.unknownOutputs)
	rs.outputMu.Unlock()
	if unknown != 0 {
		t.Fatalf("%d unknown outputs remain after a definite retired-session refusal", unknown)
	}
	rs.mu.RLock()
	actor := rs.peers[source]
	owed := actor != nil && actor.departure != nil
	rs.mu.RUnlock()
	if owed {
		t.Fatal("the departure stays owed to a destination whose session retired")
	}
	sessions := reached()
	reachedRetired, reachedLive := false, false
	for _, session := range sessions {
		switch session {
		case retiredSession:
			reachedRetired = true
		case liveSession:
			reachedLive = true
		}
	}
	if !reachedRetired {
		t.Fatalf("the departure never reached the retired destination, so the race was not reproduced: %v", sessions)
	}
	if !reachedLive {
		t.Fatalf("the departure never reached the live destination: %v", sessions)
	}

	later := rsFixtureKey("192.0.2.5", 8, 11)
	rsUp(rs, later, 23)
	if err := rs.acquireSource(later, 99); err != nil {
		t.Fatal(err)
	}
	if err := rs.releaseEmptySource(ctx, later); err != nil {
		t.Fatalf("later source work is gated by the retired destination: %v", err)
	}
}

// TestRSUnknownOutputDroppedWhenItsTargetEnds records a genuinely unknown
// outcome toward a live destination, then ends that destination's session.
//
// VALIDATES: while the destination session is live the unknown outcome gates
// cleanup; the destination's DOWN drops it at once; and settlement drops an
// entry whose target has no live session at all.
// PREVENTS: an unknown outcome toward an ended session gating every later
// source's work until the process restarts.
func TestRSUnknownOutputDroppedWhenItsTargetEnds(t *testing.T) {
	rs, _ := retiredTargetRouteServer(t, 0)
	destination := rsFixtureKey("192.0.2.3", 5, 105)
	rsUp(rs, destination, 21)
	target := rpc.ForwardTarget{Destination: destination.address.String(), DestinationOwner: destination.owner, DestinationSession: 21}
	rs.rememberUnknownOutput([]rpc.ForwardTarget{target}, errors.New("captured writer completion unknown"))
	if err := rs.unknownOutputFailure(); err == nil {
		t.Fatal("an unknown outcome toward a live destination session must gate cleanup")
	}

	rs.handleStateDown(destination, 7)
	rs.outputMu.Lock()
	_, kept := rs.unknownOutputs[target]
	rs.outputMu.Unlock()
	if kept {
		t.Fatal("the destination's DOWN left the unknown outcome toward its ended session")
	}

	gone := rpc.ForwardTarget{Destination: "192.0.2.9", DestinationOwner: 9, DestinationSession: 99}
	rs.rememberUnknownOutput([]rpc.ForwardTarget{gone}, errors.New("captured writer completion unknown"))
	if err := rs.unknownOutputFailure(); err != nil {
		t.Fatalf("an unknown outcome toward a session that no longer exists gates cleanup: %v", err)
	}
	rs.outputMu.Lock()
	remaining := len(rs.unknownOutputs)
	rs.outputMu.Unlock()
	if remaining != 0 {
		t.Fatalf("%d unknown outputs toward ended sessions survive settlement", remaining)
	}
}

// TestRSUntypedRetiredTextStaysUnknown sends the retired-session text without
// the engine's typed cause.
//
// VALIDATES: only the typed cause makes a refusal definite; the same words in
// an unclassified failure stay an unknown outcome toward a live target.
// PREVENTS: classifying delivery from error text.
func TestRSUntypedRetiredTextStaysUnknown(t *testing.T) {
	rs, _ := retiredTargetRouteServer(t, 0)
	destination := rsFixtureKey("192.0.2.3", 5, 105)
	rsUp(rs, destination, 21)
	target := rpc.ForwardTarget{Destination: destination.address.String(), DestinationOwner: destination.owner, DestinationSession: 21}
	untyped := (&rpc.UpdateRouteOutput{Failure: rpc.ErrTargetSessionRetired.Error()}).Err()
	rs.rememberUnknownOutput([]rpc.ForwardTarget{target}, untyped)
	if err := rs.unknownOutputFailure(); err == nil {
		t.Fatal("an unclassified failure toward a live destination must stay unknown")
	}
}
