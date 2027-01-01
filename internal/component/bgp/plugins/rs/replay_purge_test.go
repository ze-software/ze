// Design: docs/architecture/plugin/plugin-system.md -- RS cleanup admission and settlement
// Related: retained_settlement.go -- the settlement under test
// Related: source_lifetime.go -- retryCurrentReplays, which starts the owed repeats
package rs

import (
	"context"
	"encoding/hex"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// purgeRig is a replayRig whose source is down and left two retained routes:
// rig.member, which stays, and purged, which carries NO_LLGR and which the purge
// under test removes. relayed holds the NLRI of each route the client was sent.
type purgeRig struct {
	*replayRig
	source  workerKey
	purged  rpc.StoredRoute
	relayed []string
}

func newPurgeRig(t *testing.T) *purgeRig {
	t.Helper()
	rig := &purgeRig{replayRig: newReplayRig(t), source: rsFixtureKey("192.0.2.1", 11, 101)}
	rig.rs.peers[rig.source].Up = false
	rig.rs.seenMsgID = replayRigCut
	rig.start = time.Now()
	rig.purged = rig.member
	rig.purged.NLRI = []byte{0x18, 0x0a, 0x00, 0x02}
	rig.purged.MsgID = rig.member.MsgID + 1
	native, err := storedKey(rig.purged, false)
	require.NoError(t, err)
	rig.rs.withdrawalMu.Lock()
	rig.rs.withdrawals.Set(rig.source.address.String(), native, withdrawalEntry{owner: rig.source.owner, connectionID: rig.source.connectionID,
		sourceReceipt: rig.purged.SourceReceipt, sourcePolicyEpoch: rig.purged.SourcePolicyEpoch, msgID: rig.purged.MsgID, retained: true, noLLGR: true})
	rig.rs.withdrawalMu.Unlock()
	rig.rs.relayStoredRouteHook = func(_ string, routes []rpc.StoredRoute) error {
		for i := range routes {
			rig.relayed = append(rig.relayed, hex.EncodeToString(routes[i].NLRI))
		}
		return nil
	}
	return rig
}

// comeUp starts the client's replay the way the state-up event does, and returns
// when that run waits for the store or for the engine.
func (rig *purgeRig) comeUp() {
	rig.rs.handleStateUp(rig.target, replayRigCut+1, 209, 1)
	synctest.Wait()
}

// purge seals the NO_LLGR route and settles, with one second to do it.
func (rig *purgeRig) purge(t *testing.T) error {
	t.Helper()
	retainedRSCleanup(t, rig.rs, rig.source, true)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	return rig.rs.settleRetainedEvents(ctx)
}

func (rig *purgeRig) held(t *testing.T, route rpc.StoredRoute) bool {
	t.Helper()
	native, err := storedKey(route, false)
	require.NoError(t, err)
	rig.rs.withdrawalMu.Lock()
	defer rig.rs.withdrawalMu.Unlock()
	_, present := rig.rs.withdrawals.Get(rig.source.address.String(), native)
	return present
}

// owes reports whether the client's replay is still owed and its gate is open, so
// that a later settlement can repeat it.
func (rig *purgeRig) owes() bool {
	rig.rs.mu.RLock()
	defer rig.rs.mu.RUnlock()
	client := rig.rs.peers[rig.target]
	return client.replayFailure != nil && client.replayDone == nil
}

// VALIDATES: the settlement of a purge waits for no page read of a replay and for
// no repeat. It succeeds within its second, and the purged route is gone. A page
// that was read before the purge and offered after it reaches the client without
// that route. A repeat that fails again, or cannot be started, leaves the
// settlement successful and the replay owed.
// VALIDATES: it still waits for an output that was admitted before the seal. When
// that output ends with no receipt, the settlement is refused and purges nothing,
// and no repeat starts toward a client with such an output.
// PREVENTS: one client that reads slowly, or whose store keeps refusing, making
// bgp-gr drop its purge, so that expired stale routes stay at every client.
func TestPurgeDoesNotWaitForARunningReplay(t *testing.T) {
	refused := errors.New("the receive store refused")
	for _, test := range []struct {
		name string
		run  func(t *testing.T, rig *purgeRig)
	}{
		{name: "page read before the purge", run: func(t *testing.T, rig *purgeRig) {
			rig.pages = []replayRigPage{{at: 10 * time.Second, routes: []rpc.StoredRoute{rig.member, rig.purged}}}
			rig.comeUp()
			require.Len(t, rig.requests, 1, "the replay waits for its page")

			require.NoError(t, rig.purge(t))
			require.False(t, rig.held(t, rig.purged), "the purged route is gone")
			require.True(t, rig.held(t, rig.member), "the purge does not name this route")
			require.Less(t, time.Since(rig.start), 10*time.Second, "the page has not arrived yet")

			require.NoError(t, rig.rs.settleReplays(t.Context()))
			require.Equal(t, []string{hex.EncodeToString(rig.member.NLRI)}, rig.relayed, "the page goes out without the purged route")
			require.Equal(t, []string{"eor", "ready"}, rig.sent())
		}},
		{name: "repeat whose store still refuses", run: func(t *testing.T, rig *purgeRig) {
			rig.pages = []replayRigPage{{refusal: refused}}
			require.ErrorIs(t, rig.replay(t), refused)
			rig.pages = []replayRigPage{{at: 10 * time.Second, refusal: refused}}

			require.NoError(t, rig.purge(t), "a repeat never refuses the settlement")
			require.False(t, rig.held(t, rig.purged), "the purged route is gone")
			require.Less(t, time.Since(rig.start), 10*time.Second, "the store has not answered the repeat yet")

			require.NoError(t, rig.rs.settleReplays(t.Context()))
			require.Len(t, rig.requests, 2, "the settlement started the repeat")
			require.True(t, rig.owes(), "a repeat that fails again stays owed")
		}},
		{name: "repeat that cannot start", run: func(t *testing.T, rig *purgeRig) {
			rig.pages = []replayRigPage{{refusal: refused}}
			require.ErrorIs(t, rig.replay(t), refused)
			rig.rs.replays.stop()

			require.NoError(t, rig.purge(t), "a repeat never refuses the settlement")
			require.False(t, rig.held(t, rig.purged), "the purged route is gone")
			require.Len(t, rig.requests, 1)
			require.True(t, rig.owes(), "the replay stays owed")
		}},
		{name: "admitted page that ends with no receipt", run: func(t *testing.T, rig *purgeRig) {
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member, rig.purged}}}
			rig.rs.relayStoredRouteHook = func(string, []rpc.StoredRoute) error {
				time.Sleep(500 * time.Millisecond)
				return errors.New("the writer gave no receipt")
			}
			rig.comeUp()

			require.ErrorContains(t, rig.purge(t), "output completion unknown")
			require.True(t, rig.held(t, rig.purged), "nothing is purged before the output is known")
			require.NoError(t, rig.rs.settleReplays(t.Context()))
			require.True(t, rig.owes())

			rig.rs.retryCurrentReplays()
			require.NoError(t, rig.rs.settleReplays(t.Context()))
			require.Len(t, rig.requests, 1, "no repeat toward a client whose last write is unknown")
			require.True(t, rig.owes(), "the replay stays owed")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { test.run(t, newPurgeRig(t)) })
		})
	}
}
