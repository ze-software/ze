// Design: docs/guide/route-reflection.md -- a departure owes nothing to an ended destination session
// Related: rr.go -- sendDepartureBatch classifies the engine's retired-session refusal

package rr

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// The two destination sessions of the departure under test.
const (
	retiredTargetSession uint64 = 142
	liveTargetSession    uint64 = 143
)

// retiredTargetReflector returns a route reflector holding one source and two
// destinations, whose engine answers every departure bound to
// retiredTargetSession with refusal and every other one as done. It also
// returns the destination sessions the departure requests reached.
func retiredTargetReflector(t *testing.T, source, retired peerIdentity, refusal json.RawMessage) (*routeReflector, func() []uint64) {
	t.Helper()
	var mu sync.Mutex
	var reached []uint64
	bridge := rpc.NewDirectBridge()
	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() { _ = engineEnd.Close() })
	p := sdk.NewWithConn("rr-retired-target-test", rpc.NewBridgedConn(pluginEnd, bridge))
	t.Cleanup(func() { _ = p.Close() })
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if result, handled, err := rrFixtureLeaseRPC(method, params); handled {
			return result, err
		}
		if method != rpc.MethodUpdateRoute {
			return nil, fmt.Errorf("retired-target fixture has no evaluator for %s", method)
		}
		var input rpc.UpdateRouteInput
		if err := json.Unmarshal(params, &input); err != nil {
			return nil, err
		}
		mu.Lock()
		reached = append(reached, input.DestinationSession)
		mu.Unlock()
		if input.DestinationSession == retiredTargetSession {
			return refusal, nil
		}
		return json.Marshal(rpc.UpdateRouteOutput{Withdrawn: 1})
	})
	bridge.SetReady()
	rr := &routeReflector{plugin: p, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
	rrFixtureStart(t, rr, source, 70, 7, 141)
	rrFixtureStart(t, rr, retired, 0, 7, retiredTargetSession)
	rrFixtureStart(t, rr, rrOriginalFixture(t, "192.0.2.3", 703, 43), 0, 7, liveTargetSession)
	t.Cleanup(rr.stopDepartures)
	return rr, func() []uint64 {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(reached)
	}
}

// TestDepartureToRetiredTargetOwesNothing takes down a source whose departure
// goes to two destinations, one of whose sessions the engine already retired
// while this plugin has not yet seen that destination's DOWN.
//
// VALIDATES: the engine's typed retired-session refusal of a departure is a
// definite non-delivery. The reflector records no destination debt, its
// settlement finds no unsettled work, and the other destination still receives
// the departure. The same failure text without the typed cause is not
// believed: that departure stays owed.
// PREVENTS: the refusal kept as "original source departure remains owed" on a
// session that ended, which no later request can settle, so every later
// settlement and quiesce of the plugin fails. Peers leaving together produce
// it (test/plugin/bgp-policy-diagnostics-internal.ci at teardown).
func TestDepartureToRetiredTargetOwesNothing(t *testing.T) {
	tests := []struct {
		name    string
		refusal *rpc.UpdateRouteOutput
		owed    bool
	}{
		{
			name:    "typed retired cause settles",
			refusal: &rpc.UpdateRouteOutput{Failure: rpc.ErrTargetSessionRetired.Error(), FailureCause: rpc.UpdateRouteFailureTargetRetired},
		},
		{
			name:    "same text without the cause stays owed",
			refusal: &rpc.UpdateRouteOutput{Failure: rpc.ErrTargetSessionRetired.Error()},
			owed:    true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
			retired := rrOriginalFixture(t, "192.0.2.2", 702, 42)
			refusal, err := json.Marshal(tt.refusal)
			require.NoError(t, err)
			rr, reached := retiredTargetReflector(t, source, retired, refusal)
			rrOriginalWire(t, rr, source, 70, 80, rrAddPathUpdate(t, nil, []byte{0x40, 1, 1, 0}, []byte{0, 0, 0, 11, 8, 10}))

			rr.handleStateDown(source, 7)
			// stopDepartures returns once the queued departure was sent.
			rr.stopDepartures()

			rr.mu.RLock()
			state := rr.peers[retired]
			rr.mu.RUnlock()
			require.NotNil(t, state, "the retired destination left the reflector before its DOWN was delivered")
			rr.mu.RLock()
			debt := state.targetOutputDebt
			rr.mu.RUnlock()
			require.Contains(t, reached(), retiredTargetSession, "the departure never reached the retired destination, so its refusal was not exercised")
			if tt.owed {
				require.ErrorContains(t, debt, "original source departure remains owed")
				require.ErrorContains(t, rr.unsettledWork(), "original source departure remains owed")
				return
			}
			require.NoError(t, debt, "a departure refused for a retired session stayed owed on that session")
			require.NoError(t, rr.unsettledWork(), "settlement still finds work owed to a session that ended")
			require.ElementsMatch(t, []uint64{retiredTargetSession, liveTargetSession}, reached(),
				"the retired destination's refusal held the departure back from the live destination")
		})
	}
}
