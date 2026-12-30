// Design: docs/architecture/plugin/rib-storage-design.md -- source-policy lifecycle owner
// Related: source_lifetime.go -- rememberRelayResult and repeatOwed, under test
// Related: replay_budget_test.go -- replayRig, the scripted engine and receive store
package rs

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestReplayDoesNotFailThePolicyChange replays a table to a client while the engine
// replaces the import policy of the source. The page names the earlier policy, so the
// engine refuses it.
//
// VALIDATES: the change is applied, and its abort succeeds. The replay stays owed, and
// its repeat sends the client the route that the abort restored.
// PREVENTS: a commit that is refused, with an abort that is refused too, because a
// client loads its table at that moment.
func TestReplayDoesNotFailThePolicyChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		source := rsFixtureKey("192.0.2.1", 11, 101)
		rig.rs.peers[source].SessionGeneration = 3
		// The change drops the FlowSpec rule of the rig, and no store here answers for it.
		rig.rs.peers[rig.target].Families = map[family.Family]bool{family.IPv4Unicast: true}
		rig.rs.workers = newWorkerPool(rig.rs.processForward, poolConfig{chanSize: 4, idleTimeout: time.Second})
		defer rig.rs.workers.Stop()
		phase := func(op rpc.SourcePolicyOperation, next uint64) error {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			return rig.rs.handleSourcePolicy(ctx, rpc.SourcePolicyInput{TransactionID: "tx1", Operation: op,
				Source: rpc.SourcePolicyIdentity{Peer: source.address.String(), PeerOwner: source.owner, SessionGeneration: 3,
					PolicyEpoch: rig.member.SourcePolicyEpoch, ReceiveFrontier: 9, TemplateGeneration: 1},
				NextPolicyEpoch: next, DeadlineMS: time.Now().Add(time.Minute).UnixMilli()})
		}
		refused := fmt.Errorf("outbound path was admitted under an import policy that is no longer current%w", &rpc.CachedWriteJoinedError{})
		var relayed []uint64
		rig.rs.relayStoredRouteHook = func(_ string, routes []rpc.StoredRoute) error {
			if routes[0].Family != family.IPv4Unicast.String() {
				return nil
			}
			if routes[0].SourcePolicyEpoch == rig.member.SourcePolicyEpoch {
				return refused
			}
			relayed = append(relayed, routes[0].SourcePolicyEpoch)
			return nil
		}
		page := rig.member
		page.InitialUpdate = true

		require.NoError(t, phase(rpc.SourcePolicyPrepare, 0))
		rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{page}}}
		require.ErrorIs(t, rig.replay(t), refused)
		require.NoError(t, phase(rpc.SourcePolicyApply, 6))
		require.NoError(t, phase(rpc.SourcePolicyAbort, 7))
		require.Empty(t, relayed)

		page.SourcePolicyEpoch = 7
		rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{page}}}
		require.NoError(t, repeatOwedReplays(t, rig.rs))
		require.Equal(t, []uint64{7}, relayed)
	})
}

// TestOwedReplayRepeatsItselfInAQuietNetwork fails the replay of a client twice, and
// then sends the plugin no event at all.
//
// VALIDATES: the plugin repeats the replay by itself until it is complete and reported.
// Once the plugin stops, it repeats nothing.
// PREVENTS: a healthy client that misses its table until a graceful restart of another
// peer happens to settle.
func TestOwedReplayRepeatsItselfInAQuietNetwork(t *testing.T) {
	refused := errors.New("the receive store refused")
	for name, stops := range map[string]bool{"plugin runs": false, "plugin stops": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				rig.rs.downCtx = ctx
				rig.pages = []replayRigPage{{refusal: refused}, {refusal: refused}, {routes: []rpc.StoredRoute{rig.member}}}
				require.ErrorIs(t, rig.replay(t), refused)
				if stops {
					stop()
				}
				time.Sleep(5 * time.Second)
				synctest.Wait()
				rig.rs.mu.RLock()
				defer rig.rs.mu.RUnlock()
				failure := rig.rs.peers[rig.target].replayFailure
				if stops {
					require.ErrorIs(t, failure, refused)
					require.Len(t, rig.requests, 1)
					return
				}
				require.NoError(t, failure)
				require.Contains(t, rig.sent(), "ready")
			})
		})
	}
}
