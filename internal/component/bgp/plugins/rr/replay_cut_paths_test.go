// Design: docs/architecture/plugin/rib-storage-design.md -- the cut of a peer-up replay, and the live path above it
// Related: replay_sources.go -- captureReplaySources, which takes the floor of the cut
// Related: reflect.go -- reflectWire, the live path
// Related: replay_budget_test.go -- replayRig and replayRigStore, the scripted engine and receive store
package rr

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// cutUpdate is one UPDATE of the test below. The UPDATE id announces 10.0.<id>.0/24, so
// its route names it.
type cutUpdate struct {
	id    uint64
	ended bool // from the source that ends before the client comes up
}

// nlri is what the UPDATE announces, as a stored route carries it.
func (u cutUpdate) nlri() []byte { return []byte{0x18, 0x0a, 0x00, byte(u.id)} }

// VALIDATES: child 2 A-3: a client that comes up between two UPDATEs gets every route,
// for each way the cut is taken. An UPDATE that the reflector handles after the peer-up
// goes to it on the live path. One at or below the cut comes with the replay, also the
// last UPDATE of a source that ended while the store lacked it. An UPDATE that the store
// took in before the reflector did comes on both paths. A client that was up all along
// gets each UPDATE once, on the live path.
// PREVENTS: a route on neither path, which the client then misses until its source
// announces it again.
// METHOD: UPDATEs and the peer-up enter through the handlers of the event goroutine, in
// its order. The replay runs on its own goroutine, and the clock of the bubble moves only
// while every goroutine waits.
func TestEveryUpdateReachesTheClientOnOneSideOfTheCut(t *testing.T) {
	const (
		oldSession, newSession = uint64(142), uint64(144)
		lateStore              = time.Second // when the store takes in what it lacks at the peer-up
	)
	for _, test := range []struct {
		name     string
		before   []cutUpdate // handled by the reflector before the client comes up
		after    []cutUpdate // handled once the replay waits for the store, or has ended
		stored   []cutUpdate // in the store at the first page
		later    []cutUpdate // taken in by the store after lateStore
		replayed []string
		live     []uint64
	}{
		{
			name:     "the store lacks the last UPDATE of a source that ended",
			before:   []cutUpdate{{id: 81}, {id: 82, ended: true}, {id: 83, ended: true}},
			after:    []cutUpdate{{id: 84}},
			stored:   []cutUpdate{{id: 81}, {id: 82, ended: true}},
			later:    []cutUpdate{{id: 83, ended: true}, {id: 84}},
			replayed: []string{"180a0051", "180a0052", "180a0053"},
			live:     []uint64{84},
		},
		{
			name:     "the store took in an UPDATE before the reflector",
			before:   []cutUpdate{{id: 81}},
			after:    []cutUpdate{{id: 82}, {id: 83}},
			stored:   []cutUpdate{{id: 81}, {id: 82}},
			replayed: []string{"180a0051", "180a0052"},
			live:     []uint64{82, 83},
		},
		{
			name:     "the reflector started after the routes",
			after:    []cutUpdate{{id: 83}},
			stored:   []cutUpdate{{id: 81}, {id: 82}},
			replayed: []string{"180a0051", "180a0052"},
			live:     []uint64{83},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				rr := rig.rr
				ctx, stop := context.WithCancel(t.Context())
				rr.downCtx = ctx
				rr.forwardDispatch = newRRForwardDispatcher(rr.runForwardTask)
				defer func() {
					stop()
					rr.replays.stop()
					rr.forwardDispatch.stop()
				}()
				// The reflector asks the store about a route that it did not handle itself.
				rr.receiveGate = replayRigGate
				rig.eligible = func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"answers":[true]}`), nil }
				// The first page has the last UPDATE of each source that is up.
				rig.question = func(context.Context) (bool, error) { return true, nil }
				var liveMu sync.Mutex // guards live: each source has a lane of its own
				live := make(map[uint64][]uint64)
				rig.bridge.SetForwardCached(func(_ context.Context, input rpc.ForwardCachedInput) (*rpc.CachedWriteOutput, error) {
					liveMu.Lock()
					defer liveMu.Unlock()
					for _, target := range input.Targets {
						live[target.DestinationSession] = append(live[target.DestinationSession], input.IDs...)
					}
					return rpc.CompletedCachedWrite(input.DeadlineMS, nil), nil
				})

				ended := rrOriginalFixture(t, "192.0.2.3", 703, 43)
				rrFixtureStart(t, rr, ended, 73, 7, 143)
				client := rrOriginalFixture(t, "192.0.2.4", 704, 44)
				from := func(sent cutUpdate) (peerIdentity, uint64) {
					if sent.ended {
						return ended, 73
					}
					return rig.source, 70
				}
				receive := func(sent cutUpdate) {
					t.Helper()
					source, receipt := from(sent)
					event := rrUpdateEvent(t, source, receipt, sent.id, byte(sent.id))
					msg, ok := event.RawMessage.(*bgptypes.RawMessage)
					require.True(t, ok)
					msg.SourcePolicyEpoch = rig.member.SourcePolicyEpoch
					require.NoError(t, rr.reflectWire(event, msg))
				}
				rows := func(updates []cutUpdate) []rpc.StoredRoute {
					stored := make([]rpc.StoredRoute, 0, len(updates))
					for _, sent := range updates {
						source, receipt := from(sent)
						row := rig.member
						row.SourcePeer, row.SourceOwner, row.SourceConnectionID = source.address.String(), source.owner, source.connection
						row.SourceReceipt, row.MsgID, row.NLRI = receipt, sent.id, sent.nlri()
						stored = append(stored, row)
					}
					return stored
				}

				for _, sent := range test.before {
					receive(sent)
				}
				synctest.Wait()
				rr.mu.Lock()
				rr.peers[ended].Up = false
				rr.peers[ended].DownSeen = true
				rr.mu.Unlock()

				position, caughtUp := test.stored[len(test.stored)-1].id, false
				later := rows(test.later)
				store := &replayRigStore{rows: rows(test.stored), position: &position}
				store.read = func() {
					if caughtUp {
						return
					}
					if time.Since(rig.start) < lateStore {
						return
					}
					caughtUp = true
					store.rows = append(store.rows, later...)
					for i := range later {
						position = max(position, later[i].MsgID)
					}
				}
				rig.store = store.page

				rig.start = time.Now()
				require.NoError(t, rr.handleStructuredState(&rpc.StructuredEvent{PeerAddress: client.address.String(), PeerOwner: client.owner,
					ConnectionID: client.connection, State: rpc.SessionStateUp, SessionGeneration: 7, DestinationSession: newSession,
					IsIBGP: true, RouteReflectorClient: true, InitialReplay: 17}))
				synctest.Wait()
				for _, sent := range test.after {
					receive(sent)
				}
				require.NoError(t, rr.settleReplays(ctx))
				synctest.Wait()

				liveMu.Lock()
				defer liveMu.Unlock()
				var all []uint64
				for _, sent := range slices.Concat(test.before, test.after) {
					all = append(all, sent.id)
					if slices.Contains(rig.relayed, hex.EncodeToString(sent.nlri())) {
						continue
					}
					require.Contains(t, live[newSession], sent.id, "the client was not sent this UPDATE on either path")
				}
				require.Equal(t, test.replayed, rig.relayed, "the routes of the replay")
				require.Equal(t, test.live, live[newSession], "the UPDATEs of the live path")
				require.ElementsMatch(t, all, live[oldSession], "a client that was up all along gets each UPDATE once")
				require.Equal(t, "ready", rig.sent()[len(rig.sent())-1], "the replay is complete and reported")
			})
		})
	}
}
