// Design: docs/architecture/bgp/filter-irr.md -- the notice that a waiting peer has its lists
// Related: peer_waits.go -- the worker under test
// Related: readiness_test.go -- askedPlugin, which puts the questions and runs the worker's pass

package filter_irr

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: a commit that makes a ready peer need a list that is not stored sends no
// notice, and the engine's next question about the peer is answered wait. The rollback
// then names the peer.
// PREVENTS: a session that comes up without its list, because the last question before
// Established gets the answer from before the commit.
// MUTATION: name every recorded peer in judge.
func TestPeerReadyWithdrawnByCommit(t *testing.T) {
	under := askable(t, twoSets(t), onePeer("AS-ONE", pluginName))
	one := session{name: "one"}
	require.Equal(t, sdk.PeerReadyStart, under.asks(one, 65001, filterDefault).Answer)

	under.apply(onePeer("AS-GONE", pluginName))
	require.True(t, under.woken(), "a commit wakes the worker")
	require.Empty(t, under.waitEngine.notices, "a ready peer is not remembered")

	require.Equal(t, sdk.PeerReadyWait, under.asks(one, 65001, filterDefault).Answer)
	require.True(t, under.woken())
	require.Empty(t, under.waitEngine.notices, "the peer waits")

	require.NoError(t, under.tx.rollback("t1"))
	under.complete("t1", false)
	require.True(t, under.woken(), "a rollback wakes the worker")
	assert.Equal(t, [][]string{{"one"}}, under.waitEngine.notices)
}

// VALIDATES: a peer that waited and was then answered ready is not named any more.
// PREVENTS: a notice, and a question from the engine, about a peer that waits for
// nothing.
// MUTATION: drop the forget call of answerPeerReady.
func TestPeerReadyForgetsReadyPeer(t *testing.T) {
	state := twoSets(t)
	under := askable(t, state, onePeer("AS-LATER", pluginName))
	one := session{name: "one"}
	require.Equal(t, sdk.PeerReadyWait, under.asks(one, 65001, filterDefault).Answer)
	require.True(t, under.woken())

	deliver(under.plug, state.storeList(t, "AS-LATER", prefixOne))
	require.Equal(t, sdk.PeerReadyStart, under.asks(one, 65001, filterDefault).Answer)
	require.True(t, under.woken(), "a stored list wakes the worker")
	assert.Empty(t, under.waitEngine.notices)
}

// VALIDATES: a restore that holds the lists names no peer, neither one that was
// answered ready nor one that waits.
// PREVENTS: a notice that a list is stored while the restore is replacing it.
// MUTATION: count readyRestoring as a start in readyVerdict.starts.
func TestPeerReadyNoNoticeDuringRestore(t *testing.T) {
	under := askable(t, twoSets(t), map[string]any{"peer": map[string]any{
		"one": testPeer(addressOne, "65001", "AS-ONE", pluginName),
		"two": testPeer("192.0.2.11", "65001", "AS-GONE", pluginName),
	}})
	require.Equal(t, sdk.PeerReadyStart, under.asks(session{name: "one"}, 65001, filterDefault).Answer)
	require.Equal(t, sdk.PeerReadyWait, under.asks(session{name: "two"}, 65001, filterDefault).Answer)

	under.plug.restore.PrivateStart()
	under.plug.waits.pass(context.Background())
	assert.Empty(t, under.waitEngine.notices)
}

// VALIDATES: a peer nobody asks about any more is still named when its list is stored
// within 10 minutes of its last question, and not after. The worker stops reading
// `show irr` for it after one minute.
// PREVENTS: a `show doctor` row that stays for a listen-range member that left while
// it waited, because no notice says that its list is stored now.
// MUTATION: expire on peerWaitKept in judge.
func TestPeerReadyNoticeAfterPeerLeft(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stored time.Duration // after the last question
		want   [][]string
	}{
		{"within 10 minutes", memberUnusedMax - time.Second, [][]string{{"one"}}},
		{"later", memberUnusedMax + time.Second, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				state := twoSets(t)
				under := askable(t, state, onePeer("AS-LATER", pluginName))
				require.Equal(t, sdk.PeerReadyWait, under.asks(session{name: "one"}, 65001, filterDefault).Answer)
				require.True(t, under.plug.waits.pass(t.Context()), "the peer waits")

				time.Sleep(tc.stored)
				require.False(t, under.plug.waits.pass(t.Context()), "no peer waits any more")
				deliver(under.plug, state.storeList(t, "AS-LATER", prefixOne))
				require.True(t, under.woken())
				assert.Equal(t, tc.want, under.waitEngine.notices)
			})
		})
	}
}

// VALIDATES: a listen-range member that waited for the list of its AS number and left
// is named once that list is stored, although the engine asked about its address with
// no AS number since.
// PREVENTS: that question, which the engine puts as soon as the connection is gone,
// erasing the one before it.
// MUTATION: delete the peer's record on a needs-as answer in answerPeerReady.
func TestPeerReadyNoticeAfterQuestionWithNoASNumber(t *testing.T) {
	const address = "198.51.100.10"
	state := twoSets(t)
	under := askable(t, state, ranges(map[string]map[string]any{"ix": listenRange("")}))
	member := memberAt(address, 65010)
	require.Equal(t, sdk.PeerReadyWait, under.asks(member, 65010, filterDefault).Answer)
	under.promote()
	require.True(t, under.woken())
	require.Equal(t, sdk.PeerReadyNeedsAS, under.asks(memberAt(address, 0), 0, filterDefault).Answer)

	bindTo(t, state, 65010, "AS-ONE")
	deliver(under.plug, state.storeList(t, "AS-ONE", prefixOne))
	require.True(t, under.woken())
	assert.Equal(t, [][]string{{member.name}}, under.waitEngine.notices)
}
