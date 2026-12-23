// Design: docs/architecture/bgp/filter-irr.md -- a peer waits until its lists are stored
// Related: readiness.go -- the answer under test
// Related: members_test.go -- rangeUnderTest, the listen range these tests ask about

package filter_irr

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// fakeWaitEngine records the notices, and answers the report it holds.
type fakeWaitEngine struct {
	notices [][]string
	report  fetchReport
}

func (e *fakeWaitEngine) announce(_ context.Context, peers []string) error {
	e.notices = append(e.notices, peers)
	return nil
}

func (e *fakeWaitEngine) fetches(context.Context) (fetchReport, error) { return e.report, nil }

// askedPlugin is a started plugin whose three workers are the steps the test runs.
type askedPlugin struct {
	rangeUnderTest
	waitEngine *fakeWaitEngine
}

func askable(t *testing.T, state *fakeConsumerState, root map[string]any) askedPlugin {
	t.Helper()
	under := rangeOn(t, state, root)
	engine := &fakeWaitEngine{}
	under.plug.waits = newPeerWaits(under.plug, engine)
	return askedPlugin{rangeUnderTest: under, waitEngine: engine}
}

// asks puts the engine's question, and requires an answer the engine accepts.
func (a askedPlugin) asks(s session, asn uint32, filters ...string) *sdk.PeerReadyOutput {
	a.t.Helper()
	address := strings.TrimPrefix(s.name, dynamicNamePrefix)
	if !s.dynamic() {
		address = addressOne
	}
	in := &sdk.PeerReadyInput{Peer: s.name, Group: s.group, Address: address, RemoteAS: asn, Filters: filters}
	out := a.plug.answerPeerReady(in)
	require.NoError(a.t, out.Check(in))
	return out
}

// woken runs the pass the plugin asked its wait worker for, and reports whether it
// asked.
func (a askedPlugin) woken() bool {
	select {
	case <-a.plug.waits.wake:
		a.plug.waits.pass(context.Background())
		return true
	default:
		return false
	}
}

// VALIDATES: AC-3, AC-5, AC-6 -- the filter answers ready when every list the peer's
// references need is stored, whatever its age; wait with the AS-SET and the command
// that asks again when one is not; and needs-as when only the peer's AS number names
// the list. An opt-out needs no list, and a range that states its AS-SET needs no AS
// number.
// PREVENTS: a peer that starts with one of two lists missing, and a peer held back
// for a list it does not use.
// MUTATION: return after the first filter in irrSnapshot.readiness.
func TestPeerReadyAnswers(t *testing.T) {
	stated := listenRange("AS-ONE")
	root := ranges(map[string]map[string]any{"ix": listenRange(""), "stated": stated})
	root["peer"] = map[string]any{
		"held":    testPeer(addressOne, "65001", "AS-ONE", pluginName),
		"missing": testPeer("192.0.2.11", "65001", "AS-GONE", pluginName),
		"both":    testPeer("192.0.2.12", "65001", "AS-ONE", pluginName, pluginName+":AS-GONE"),
		"number":  testPeer("192.0.2.13", "65030", "", pluginName),
		"out":     optedOutPeer("192.0.2.14", "65001", pluginName),
		"out-set": optedOutPeer("192.0.2.15", "65001", pluginName, pluginName+":AS-GONE"),
	}
	configured := func(name string) session { return session{name: name} }
	member := func(group string, asn uint32) session {
		return newSession(dynamicNamePrefix+"198.51.100.10", group, asn)
	}
	for _, tc := range []struct {
		name    string
		peer    session
		asn     uint32
		filters []string
		want    rpc.PeerReadyAnswer
		reason  string
		fix     string
	}{
		{"list stored", configured("held"), 65001, []string{filterDefault}, sdk.PeerReadyStart, "", ""},
		{"list stored, AS number not given", configured("held"), 0, []string{filterDefault}, sdk.PeerReadyStart, "", ""},
		{"named set stored, other case", configured("held"), 65001, []string{"DEFAULT"}, sdk.PeerReadyStart, "", ""},
		{"list missing", configured("missing"), 65001, []string{filterDefault}, sdk.PeerReadyWait, "AS-GONE", "ze update irr as-set AS-GONE"},
		{"second of two missing", configured("both"), 65001, []string{filterDefault, "AS-GONE"}, sdk.PeerReadyWait, "AS-GONE", "ze update irr as-set AS-GONE"},
		{"set of the AS number unknown", configured("number"), 65030, []string{filterDefault}, sdk.PeerReadyWait, "AS65030", "ze update irr asn 65030"},
		{"opted out", configured("out"), 65001, []string{filterDefault}, sdk.PeerReadyStart, "", ""},
		{"opted out, named set missing", configured("out-set"), 65001, []string{filterDefault, "AS-GONE"}, sdk.PeerReadyWait, "AS-GONE", "ze update irr as-set AS-GONE"},
		{"range, AS number unknown", member("ix", 0), 0, []string{filterDefault}, sdk.PeerReadyNeedsAS, "", ""},
		{"range, list of the AS missing", member("ix", 65010), 65010, []string{filterDefault}, sdk.PeerReadyWait, "AS65010", "ze update irr asn 65010"},
		{"range that states a stored set", member("stated", 0), 0, []string{filterDefault}, sdk.PeerReadyStart, "", ""},
		{"no policy for the peer", configured("stranger"), 65001, []string{filterDefault}, sdk.PeerReadyWait, "stranger", fixShowBGPIRR},
		{"another AS number than configured", configured("held"), 65009, []string{filterDefault}, sdk.PeerReadyWait, "held", fixShowBGPIRR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			under := askable(t, twoSets(t), root)
			out := under.asks(tc.peer, tc.asn, tc.filters...)
			assert.Equal(t, tc.want, out.Answer, out.Reason)
			assert.Contains(t, out.Reason, tc.reason)
			assert.Equal(t, tc.fix, out.Fix)
		})
	}
}

// VALIDATES: AC-5 -- a list whose last read failed still starts its peer, and while a
// commit applies, every configuration in play needs its list. A restore that holds the
// lists makes the peer wait.
// PREVENTS: a peer that starts on the half of a commit whose list is stored.
// MUTATION: read snap.configs[0] alone in readyUnder.
func TestPeerReadyFollowsEveryConfigurationInPlay(t *testing.T) {
	under := askable(t, twoSets(t), onePeer("AS-ONE", pluginName))
	one := session{name: "one"}
	require.Equal(t, sdk.PeerReadyStart, under.asks(one, 65001, filterDefault).Answer)

	under.plug.mu.Lock()
	under.plug.datasets[datasetRef{asSet: "AS-ONE"}].keep(errors.New("digest mismatch"))
	under.plug.publishLocked()
	under.plug.mu.Unlock()
	assert.Equal(t, sdk.PeerReadyStart, under.asks(one, 65001, filterDefault).Answer, "the list read before stays in force")

	under.apply(onePeer("AS-GONE", pluginName))
	assert.Equal(t, sdk.PeerReadyWait, under.asks(one, 65001, filterDefault).Answer)
	require.NoError(t, under.tx.rollback("t1"))
	under.complete("t1", false)
	assert.Equal(t, sdk.PeerReadyStart, under.asks(one, 65001, filterDefault).Answer)

	under.plug.restore.PrivateStart()
	held := under.asks(one, 65001, filterDefault)
	assert.Equal(t, sdk.PeerReadyWait, held.Answer)
	assert.Contains(t, held.Reason, "restore")
}

// VALIDATES: AC-6 -- the reason says what the IRR server did about the AS-SET, as the
// irr plugin reports it in `show irr`.
// METHOD: the worker reads a `show irr` answer of the irr plugin's shape, then the
// peer is asked about again.
// MUTATION: map a pending row with a later refresh to fetchUnderWay in reportOf.
func TestPeerReadyReasonSaysWhatTheServerDid(t *testing.T) {
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	earlier := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	for _, tc := range []struct{ name, status, next, want string }{
		{"no answer", "failing", later, "did not answer"},
		{"empty answer", "pending", later, "answered with no prefix list"},
		{"empty answer, fetched by hand only", "pending", "manual", "answered with no prefix list"},
		{"not answered yet", "pending", earlier, "has not answered yet"},
		{"cleared", "cleared", "none", "`clear irr` removed it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			under := askable(t, twoSets(t), onePeer("AS-GONE", pluginName))
			answer := `{"server":"192.0.2.43:43","refresh-interval":3600,"datasets":[` +
				`{"as-set":"AS-GONE","status":"` + tc.status + `","next-refresh":"` + tc.next + `"}]}`
			report, err := reportOf(json.RawMessage(answer), time.Now())
			require.NoError(t, err)
			under.waitEngine.report = report

			require.Equal(t, sdk.PeerReadyWait, under.asks(session{name: "one"}, 65001, filterDefault).Answer)
			require.True(t, under.woken(), "a peer that waits makes the worker read what the server did")
			out := under.asks(session{name: "one"}, 65001, filterDefault)
			assert.Contains(t, out.Reason, "AS-GONE")
			assert.Contains(t, out.Reason, tc.want)
			assert.Equal(t, "ze update irr as-set AS-GONE", out.Fix)
		})
	}
	_, err := reportOf(json.RawMessage(`[]`), time.Now())
	assert.Error(t, err, "an answer of another shape says nothing about a set")
}

// VALIDATES: AC-3, AC-15 -- a question that carries the AS number of a listen-range
// member puts it in the interest key, before any UPDATE. The member stays for 10
// minutes after the last question with no session, and as long as its session is up.
// PREVENTS: the minute sweep dropping a member that waits, whose list would then never
// be fetched, and an interest that keeps each AS number that ever connected.
// MUTATION: drop the askedWithin check of dropEnded.
func TestPeerReadyRecordsMember(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const address = "198.51.100.10"
		state := twoSets(t)
		under := askable(t, state, ranges(map[string]map[string]any{"ix": listenRange("")}))
		member := memberAt(address, 65010)
		asns := func() []uint32 { return under.plug.interest().ASNs }

		require.Equal(t, sdk.PeerReadyNeedsAS, under.asks(memberAt(address, 0), 0, filterDefault).Answer)
		under.promote()
		require.Empty(t, asns(), "a question with no AS number names no list")

		require.Equal(t, sdk.PeerReadyWait, under.asks(member, 65010, filterDefault).Answer)
		under.promote()
		require.Equal(t, []uint32{65010}, asns())

		time.Sleep(memberUnusedMax - time.Second)
		under.sweep()
		require.Equal(t, []uint32{65010}, asns(), "asked about less than 10 minutes ago")
		under.asks(member, 65010, filterDefault)
		under.sweep()
		time.Sleep(memberUnusedMax - time.Second)
		under.sweep()
		require.Equal(t, []uint32{65010}, asns(), "the second question counts from its own time")

		bindTo(t, state, 65010, "AS-ONE")
		deliver(under.plug, state.storeList(t, "AS-ONE", prefixOne))
		require.Equal(t, sdk.PeerReadyStart, under.asks(member, 65010, filterDefault).Answer)

		under.engine.live = map[session]netip.Addr{member: netip.MustParseAddr(address)}
		time.Sleep(2 * memberUnusedMax)
		under.sweep()
		require.Equal(t, []uint32{65010}, asns(), "its session is up")
		under.engine.live = nil
		under.sweep()
		assert.Empty(t, asns())
	})
}

// VALIDATES: AC-15 -- past 4096 followed AS numbers a new member waits, and the reason
// says so. It is followed once another member goes. The members followed already are
// answered as before.
// MUTATION: answer memberKnown for a refused member in askMember.
func TestPeerReadyWaitsPastTheMemberCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		under := askable(t, twoSets(t), ranges(map[string]map[string]any{"ix": listenRange("")}))
		nth := func(i int) session {
			address := netip.AddrFrom4([4]byte{100, 64, byte(i >> 8), byte(i)}).String()
			// The refused member is AS104097: a 4096 in its reason is the cap, not its number.
			return memberAt(address, uint32(100_001+i))
		}
		for i := range memberMax {
			under.asks(nth(i), nth(i).asn, filterDefault)
		}
		under.promote()
		require.Len(t, under.plug.members, memberMax)
		require.NotContains(t, under.asks(nth(0), nth(0).asn, filterDefault).Reason, "4096")

		last := nth(memberMax)
		refused := under.asks(last, last.asn, filterDefault)
		assert.Equal(t, sdk.PeerReadyWait, refused.Answer)
		assert.Contains(t, refused.Reason, "4096")
		assert.Contains(t, refused.Fix, "ze set bgp group ix session irr as-set")
		under.promote()
		assert.NotContains(t, under.plug.members, last)

		time.Sleep(memberUnusedMax)
		under.sweep()
		require.Empty(t, under.plug.members)
		again := under.asks(last, last.asn, filterDefault)
		assert.NotContains(t, again.Reason, "4096")
		under.promote()
		assert.Contains(t, under.plug.members, last)
	})
}

// VALIDATES: AC-9 -- when a list is stored, the notice names the peers it completes,
// once, and no peer that still waits for another list.
// PREVENTS: a peer that waits for the engine's next question although its list is
// here, and a notice that makes the engine ask about every waiting peer.
// MUTATION: announce every waiting peer in settle.
func TestPeerReadyNamesOnlyReadyPeers(t *testing.T) {
	state := twoSets(t)
	root := ranges(map[string]map[string]any{"ix": listenRange("")})
	root["peer"] = map[string]any{
		"soon":  testPeer(addressOne, "65001", "AS-SOON", pluginName),
		"later": testPeer("192.0.2.11", "65001", "AS-LATER", pluginName),
		"both":  testPeer("192.0.2.12", "65001", "AS-SOON", pluginName, pluginName+":AS-LATER"),
	}
	under := askable(t, state, root)
	member := memberAt("198.51.100.10", 65010)
	under.asks(session{name: "soon"}, 65001, filterDefault)
	under.asks(session{name: "later"}, 65001, filterDefault)
	under.asks(session{name: "both"}, 65001, filterDefault, "AS-LATER")
	under.asks(member, 65010, filterDefault)
	under.promote()
	require.True(t, under.woken())
	require.Empty(t, under.waitEngine.notices, "nothing is stored yet")

	deliver(under.plug, state.storeList(t, "AS-SOON", prefixOne))
	require.True(t, under.woken(), "a stored list wakes the worker")
	assert.Equal(t, [][]string{{"soon"}}, under.waitEngine.notices)

	bindTo(t, state, 65010, "AS-ONE")
	deliver(under.plug, state.storeList(t, "AS-LATER", prefixTwo))
	require.True(t, under.woken())
	assert.Equal(t, [][]string{{"soon"}, {"both", member.name, "later"}}, under.waitEngine.notices)

	deliver(under.plug, state.storeList(t, "AS-LATER", prefixOne))
	under.woken()
	assert.Len(t, under.waitEngine.notices, 2, "a peer is named once")
}

// VALIDATES: AC-9 -- a question the engine puts while the worker is between judging a
// peer and dropping it stays recorded, and the peer is not named for the old one.
// PREVENTS: a peer that waits for the engine's next question, up to 10 seconds,
// because the notice for its second list has no one to name.
// MUTATION: delete by name alone in drop.
func TestPeerReadyKeepsQuestionAskedDuringPass(t *testing.T) {
	state := twoSets(t)
	under := askable(t, state, map[string]any{"peer": map[string]any{
		"both": testPeer("192.0.2.12", "65001", "AS-SOON", pluginName, pluginName+":AS-LATER"),
	}})
	both := session{name: "both"}
	require.Equal(t, sdk.PeerReadyWait, under.asks(both, 65001, filterDefault).Answer)
	deliver(under.plug, state.storeList(t, "AS-SOON", prefixOne))

	judged := under.plug.waits.judge()
	require.Contains(t, judged, "both")
	require.Equal(t, sdk.PeerReadyWait, under.asks(both, 65001, filterDefault, "AS-LATER").Answer)
	completed, waiting := under.plug.waits.drop(judged)
	assert.Empty(t, completed, "the peer waits for its second list")
	assert.True(t, waiting)

	deliver(under.plug, state.storeList(t, "AS-LATER", prefixTwo))
	require.True(t, under.woken())
	assert.Equal(t, [][]string{{"both"}}, under.waitEngine.notices)
}

// VALIDATES: the filter asks the engine to hold its peers back, in the Stage 1
// declaration and in the compiled one, and declares the notice it sends.
// MUTATION: drop PeersWait from the AS-SET form of filterDecls.
func TestFilterIRRDeclaresPeersWait(t *testing.T) {
	for _, filter := range filterDecls() {
		assert.True(t, filter.PeersWait, "%s%s", filter.Name, filter.NamePattern)
	}
	var sends []string
	for _, declared := range filterIRRBusSends() {
		sends = append(sends, declared.Message)
	}
	assert.Contains(t, sends, "bgp:peer-readiness-changed")
	assert.Contains(t, sends, "cli:show irr")
}
