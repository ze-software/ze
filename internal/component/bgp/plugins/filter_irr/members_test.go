// Design: docs/architecture/bgp/filter-irr.md -- the members of listen ranges the filter follows
// Related: members.go -- what records, promotes and drops a member
// Related: readmission.go -- what a listen range needs for its members to be asked again

package filter_irr

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// fakeMemberEngine answers the sweep's one read of the peer rows.
type fakeMemberEngine struct {
	live map[session]netip.Addr
	err  error
}

func (e *fakeMemberEngine) members(context.Context) (map[session]netip.Addr, error) {
	return e.live, e.err
}

// rangeUnderTest is a started plugin whose one group is a listen range, and the
// worker's two steps on its members, run by hand.
type rangeUnderTest struct {
	commitDriver
	engine *fakeMemberEngine
}

func rangeOn(t *testing.T, state *fakeConsumerState, root map[string]any) rangeUnderTest {
	t.Helper()
	driver := startedOn(t, state, root)
	engine := &fakeMemberEngine{live: map[session]netip.Addr{}}
	driver.plug.readmit.watch = &memberWatch{plug: driver.plug, engine: engine}
	return rangeUnderTest{commitDriver: driver, engine: engine}
}

func ranges(named map[string]map[string]any) map[string]any {
	groups := make(map[string]any, len(named))
	for name, group := range named {
		groups[name] = group
	}
	return map[string]any{"group": groups}
}

func memberAt(address string, number uint32) session {
	return newSession(dynamicNamePrefix+address, "ix", number)
}

// announces is the verdict on one prefix the member sends, from its own address.
func (r rangeUnderTest) announces(member session, prefix string) sdk.FilterAction {
	address := strings.TrimPrefix(member.name, dynamicNamePrefix)
	return verdictFor(r.plug, member, address, member.asn, filterDefault, prefix)
}

func (r rangeUnderTest) promote() {
	r.plug.readmit.watch.promote()
	r.read()
}

func (r rangeUnderTest) sweep() {
	r.plug.readmit.watch.sweep()
	r.read()
}

// VALIDATES: AC-22, AC-32 -- a member's first routes are rejected and held, its AS
// number enters the interest, and the routes are due once the set PeeringDB binds
// to it is read. Another AS from the same address is judged by its own set from its
// first UPDATE and replaces the first at once. An ended member is dropped with its
// AS number and what it held, and a failed read drops nothing.
// PREVENTS: a listen range that rejects every route of its members, one AS judged
// by the list of the AS that held the address before, and an interest that grows
// with every AS number that ever connected.
// MUTATION: answer memberKnown from meetSession before it queues the member.
func TestDynamicMemberLearnedAndForgotten(t *testing.T) {
	const address = "198.51.100.10"
	state := twoSets(t)
	ix := rangeOn(t, state, ranges(map[string]map[string]any{"ix": listenRange("")}))
	first, second := memberAt(address, 65010), memberAt(address, 65011)
	asns := func() []uint32 { return ix.plug.interest().ASNs }
	require.Empty(t, asns())

	assert.Equal(t, sdk.FilterReject, ix.announces(first, prefixOne))
	assert.Equal(t, 1, ix.plug.readmit.heldCount())
	ix.promote()
	assert.Equal(t, map[session]netip.Addr{first: netip.MustParseAddr(address)}, ix.plug.members)
	assert.Equal(t, []uint32{65010}, asns())
	assert.Empty(t, ix.plug.readmit.due(), "nothing is bound to the AS number yet")

	bindTo(t, state, 65010, "AS-ONE")
	deliver(ix.plug, state.storeList(t, "AS-ONE", prefixOne))
	assert.Len(t, ix.plug.readmit.due(), 1)
	assert.Equal(t, sdk.FilterAccept, ix.announces(first, prefixOne))
	require.Zero(t, ix.plug.readmit.heldCount())

	assert.Equal(t, sdk.FilterReject, ix.announces(second, prefixOne), "the first AS number's set judges the second")
	ix.promote()
	assert.Equal(t, map[session]netip.Addr{second: netip.MustParseAddr(address)}, ix.plug.members)
	assert.Equal(t, []uint32{65011}, asns())

	ix.engine.err = errors.New("no answer")
	ix.sweep()
	assert.Len(t, ix.plug.members, 1, "a read that failed says nothing about the session")
	assert.Equal(t, 1, ix.plug.readmit.heldCount(), "nor about what it holds")
	ix.engine.err = nil
	ix.engine.live = map[session]netip.Addr{second: netip.MustParseAddr(address)}
	ix.sweep()
	assert.Len(t, ix.plug.members, 1, "its session is up")
	assert.Equal(t, 1, ix.plug.readmit.heldCount())
	ix.engine.live = nil
	ix.sweep()
	assert.Empty(t, ix.plug.members)
	assert.Empty(t, asns())
	assert.Zero(t, ix.plug.readmit.heldCount(), "nobody can be asked for the routes of an ended session")
}

// atRejectLog runs once, at the log line of a reject: after the verdict read its
// snapshot, and before it holds what it refused.
type atRejectLog struct{ run func() }

func (h *atRejectLog) Enabled(context.Context, slog.Level) bool { return true }
func (h *atRejectLog) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h *atRejectLog) WithGroup(string) slog.Handler            { return h }

func (h *atRejectLog) Handle(_ context.Context, record slog.Record) error { //nolint:gocritic // slog.Handler interface requires value receiver for Record.
	run := h.run
	if run == nil {
		return nil
	}
	if record.Message == "irr filter reject" {
		h.run = nil
		run()
	}
	return nil
}

// VALIDATES: AC-32 -- a member's refused prefix is asked for again when the list that
// admits it is published, and the worker passes, while the verdict is still running:
// the verdict wakes the worker again once it holds the prefix.
// PREVENTS: a hold made after the last wake, whose ROUTE-REFRESH waits for the
// worker's timer, up to a minute later.
// MUTATION: skip readmitIfRepublished in handleFilterUpdate.
func TestAListPublishedDuringTheVerdictStillWakesTheWorker(t *testing.T) {
	const address = "198.51.100.10"
	state := twoSets(t)
	bindTo(t, state, 65010, "AS-ONE")
	ix := rangeOn(t, state, ranges(map[string]map[string]any{"ix": listenRange("")}))
	worker := ix.plug.readmit
	woken := func() bool {
		select {
		case <-worker.wake:
			return true
		default:
			return false
		}
	}

	served := false
	handler := &atRejectLog{run: func() {
		ix.promote()
		served = woken()
		assert.Empty(t, worker.due(), "the verdict has held nothing yet")
	}}
	previous := logger
	logger = func() *slog.Logger { return slog.New(handler) }
	t.Cleanup(func() { logger = previous })

	require.Equal(t, sdk.FilterReject, ix.announces(memberAt(address, 65010), prefixOne))
	require.True(t, served, "the worker was woken, and passed, during the verdict")
	require.Len(t, worker.due(), 1, "the published list admits what the verdict held")
	assert.True(t, woken(), "nothing else asks the worker to look at it")
}

// VALIDATES: AC-32 -- what a member held is dropped by the sweep once another
// session holds its address, and what the new session holds stays.
// PREVENTS: a hold no list can release, and a ROUTE-REFRESH to one AS for the
// routes of another.
// MUTATION: skip dropEndedMembers in memberWatch.sweep.
func TestSweepDropsWhatAReplacedMemberHeld(t *testing.T) {
	const address = "198.51.100.10"
	ix := rangeOn(t, twoSets(t), ranges(map[string]map[string]any{"ix": listenRange("")}))
	first, second := memberAt(address, 65010), memberAt(address, 65011)
	require.Equal(t, sdk.FilterReject, ix.announces(first, prefixOne))
	require.Equal(t, sdk.FilterReject, ix.announces(second, prefixTwo))
	require.Equal(t, 2, ix.plug.readmit.heldCount())
	ix.promote()
	ix.engine.live = map[session]netip.Addr{second: netip.MustParseAddr(address)}
	ix.sweep()
	assert.Equal(t, map[session]netip.Addr{second: netip.MustParseAddr(address)}, ix.plug.readmit.memberHolders())
	assert.Equal(t, 1, ix.plug.readmit.heldCount())
}

// VALIDATES: AC-39 and the boundary of memberMax -- the last member with room is
// held, the next one has every route rejected and none held, however many it sends,
// and is counted once; with room again the count is zero and it is recorded.
// PREVENTS: a listen range filling the shared limit of held prefixes with routes no
// list will ever release.
// MUTATION: answer true from memberQueue.room.
func TestMemberCapRejectsAndHoldsNothing(t *testing.T) {
	ix := rangeOn(t, twoSets(t), ranges(map[string]map[string]any{"ix": listenRange("")}))
	addressOf := func(i int) string {
		return netip.AddrFrom4([4]byte{100, 64, byte(i >> 8), byte(i)}).String()
	}
	for i := range memberMax {
		require.Equal(t, sdk.FilterReject, ix.announces(memberAt(addressOf(i), 70000+uint32(i)), prefixOne))
	}
	require.Equal(t, memberMax, ix.plug.readmit.heldCount())
	ix.promote()
	require.Len(t, ix.plug.members, memberMax)
	require.Zero(t, ix.plug.memberRefused.Load())

	late := memberAt(addressOf(memberMax), 80000)
	for _, prefix := range []string{prefixOne, prefixTwo, prefixBound} {
		assert.Equal(t, sdk.FilterReject, ix.announces(late, prefix))
	}
	assert.Equal(t, memberMax, ix.plug.readmit.heldCount())
	assert.Equal(t, uint64(1), ix.plug.memberRefused.Load())

	gone := memberAt(addressOf(0), 70000)
	ix.plug.readmit.dropPeer(netip.MustParseAddr(addressOf(0)), ix.plug.readmit.mark())
	for member, address := range ix.plug.members {
		if member != gone {
			ix.engine.live[member] = address
		}
	}
	ix.sweep()
	assert.Zero(t, ix.plug.memberRefused.Load())
	assert.Equal(t, sdk.FilterReject, ix.announces(late, prefixOne))
	assert.Equal(t, memberMax, ix.plug.readmit.heldCount(), "one left, and the late member is held")
}

// VALIDATES: every member a policy filters is followed, so show and check know it:
// one whose group states the set, one whose AS number has a list already, and one
// whose group is opted out. Each is judged from its first UPDATE, and the list of
// an AS number outlives the member that brought it. Past memberMax such a member is
// still judged, and one that waits for a list takes the place of one that does not.
// PREVENTS: members missing from `show bgp irr`, and a list dropped under a live
// session because the first member of that AS left.
// MUTATION: answer memberKnown from meetSession when the member waits for no list.
func TestEveryFilteredMemberIsFollowed(t *testing.T) {
	optedOut := listenRange("")
	optedOut["session"] = map[string]any{"irr": map[string]any{"enable": "disable"}}
	state := twoSets(t)
	bindTo(t, state, 65010, "AS-TWO")
	ix := rangeOn(t, state, ranges(map[string]map[string]any{
		"ix": listenRange(""), "customers": listenRange("AS-ONE"), "open": optedOut,
	}))
	customer := newSession("dyn-198.51.100.1", "customers", 65020)
	passed := newSession("dyn-198.51.100.2", "open", 65021)
	early, late := memberAt("198.51.100.3", 65010), memberAt("198.51.100.4", 65010)

	assert.Equal(t, sdk.FilterAccept, ix.announces(customer, prefixOne))
	assert.Equal(t, sdk.FilterReject, ix.announces(customer, prefixTwo))
	assert.Equal(t, sdk.FilterAccept, ix.announces(passed, prefixTwo))
	require.Equal(t, sdk.FilterReject, ix.announces(early, prefixTwo))
	ix.promote()
	assert.Equal(t, sdk.FilterAccept, ix.announces(early, prefixTwo))
	assert.Equal(t, sdk.FilterAccept, ix.announces(late, prefixTwo), "its AS number has a list already")
	ix.promote()
	assert.Len(t, ix.plug.members, 4)
	assert.Equal(t, []uint32{65010}, ix.plug.interest().ASNs, "only an AS number that names a list is asked about")

	ix.plug.readmit.dropPeer(netip.MustParseAddr("198.51.100.1"), ix.plug.readmit.mark())
	ix.engine.live = map[session]netip.Addr{late: netip.MustParseAddr("198.51.100.4")}
	ix.sweep()
	assert.Len(t, ix.plug.members, 1)
	assert.Equal(t, sdk.FilterAccept, ix.announces(late, prefixTwo), "the first member of the AS took its list away")

	for i := range memberMax {
		address := netip.AddrFrom4([4]byte{100, 64, byte(i >> 8), byte(i)}).String()
		require.Equal(t, sdk.FilterAccept, ix.announces(newSession(dynamicNamePrefix+address, "customers", 65020), prefixOne))
	}
	ix.promote()
	require.Len(t, ix.plug.members, memberMax)
	assert.Equal(t, sdk.FilterAccept, ix.announces(customer, prefixOne), "past the cap a known list still judges")
	assert.Zero(t, ix.plug.memberRefused.Load())
	waiting := memberAt("198.51.100.5", 65012)
	require.Equal(t, sdk.FilterReject, ix.announces(waiting, prefixOne))
	ix.promote()
	assert.Len(t, ix.plug.members, memberMax)
	assert.Contains(t, ix.plug.members, waiting)
}

// VALIDATES: AC-28 -- once the filter follows a member, an accepted UPDATE of it
// with nothing held takes no lock.
// METHOD: judge it while the test holds the readmitter's lock.
// MUTATION: leave the members out of the snapshot.
func TestAFollowedMemberTakesNoLock(t *testing.T) {
	ix := rangeOn(t, twoSets(t), ranges(map[string]map[string]any{"ix": listenRange("AS-ONE")}))
	member := memberAt("198.51.100.10", 65010)
	require.Equal(t, sdk.FilterAccept, ix.announces(member, prefixOne))
	ix.promote()

	ix.plug.readmit.mu.Lock()
	defer ix.plug.readmit.mu.Unlock()
	judged := make(chan sdk.FilterAction, 1)
	go func() { judged <- ix.announces(member, prefixOne) }()
	select {
	case got := <-judged:
		assert.Equal(t, sdk.FilterAccept, got)
	case <-time.After(5 * time.Second):
		t.Fatal("the verdict waited for the readmitter's lock")
	}
}

// VALIDATES: a commit that keeps the listen range keeps its members and their
// lists, throughout; one that removes the range, or its IRR reference, drops them
// when it completes, and keeps them when it is refused.
// PREVENTS: every member of a listen range rejected again by an unrelated commit.
// MUTATION: start plug.members from nothing in followLocked.
func TestCommitKeepsTheMembersOfAKeptRange(t *testing.T) {
	member := memberAt("198.51.100.10", 65010)
	kept := ranges(map[string]map[string]any{"ix": listenRange("")})
	kept["peer"] = map[string]any{"one": testPeer(addressOne, "65001", "AS-TWO", pluginName)}
	unfiltered := listenRange("")
	delete(unfiltered, "filter")
	for _, tc := range []struct {
		name     string
		root     map[string]any
		accepted bool
		stays    bool
	}{
		{"kept", kept, true, true},
		{"range removed", map[string]any{}, true, false},
		{"reference removed", ranges(map[string]map[string]any{"ix": unfiltered}), true, false},
		{"removal refused", map[string]any{}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := twoSets(t)
			bindTo(t, state, 65010, "AS-ONE")
			ix := rangeOn(t, state, ranges(map[string]map[string]any{"ix": listenRange("")}))
			ix.announces(member, prefixOne)
			ix.promote()
			require.Equal(t, sdk.FilterAccept, ix.announces(member, prefixOne))

			ix.apply(tc.root)
			assert.Contains(t, ix.plug.members, member, "BGP may still run the range")
			assert.Equal(t, sdk.FilterAccept, ix.announces(member, prefixOne))
			if tc.accepted {
				ix.tx.committed("t1")
			} else {
				require.NoError(t, ix.tx.rollback("t1"))
			}
			ix.complete("t1", tc.accepted)
			if tc.stays {
				assert.Contains(t, ix.plug.members, member)
				assert.Equal(t, sdk.FilterAccept, ix.announces(member, prefixOne))
				return
			}
			assert.Empty(t, ix.plug.members)
			assert.Empty(t, ix.plug.interest().ASNs)
			assert.Equal(t, sdk.FilterReject, ix.announces(member, prefixOne))
		})
	}
}

// VALIDATES: the sweep reads the established members of listen ranges from a
// `show bgp peer` answer, the AS number in either notation, and refuses a row that
// does not say which member it is.
// PREVENTS: a row read as "no member here", which would drop a live member.
// MUTATION: skip a member row with no remote-as in place of refusing it.
func TestMembersFromPeerAnswer(t *testing.T) {
	const up = `{"address":"198.51.100.10","name":"dyn-198.51.100.10","group":"ix","state":"established","remote-as":`
	live, err := membersFromPeerAnswer(json.RawMessage(`[` + up + `65010},` +
		`{"address":"198.51.100.11","name":"dyn-198.51.100.11","group":"ix","state":"idle"},` +
		`{"address":"192.0.2.1","name":"edge","state":"established","remote-as":65001},` +
		`{"address":"192.0.2.2","state":"established"}]`))
	require.NoError(t, err)
	assert.Equal(t, map[session]netip.Addr{memberAt("198.51.100.10", 65010): netip.MustParseAddr("198.51.100.10")}, live)

	live, err = membersFromPeerAnswer(json.RawMessage(`[` + up + `"1.10"}]`))
	require.NoError(t, err)
	assert.Contains(t, live, memberAt("198.51.100.10", 65546))

	for _, answer := range []string{
		`[{"address":"198.51.100.10","name":"dyn-198.51.100.10","group":"ix","state":"established"}]`,
		`[{"address":"198.51.100.10","name":"dyn-198.51.100.10","state":"established","remote-as":65010}]`,
		`[{"name":"dyn-198.51.100.10","group":"ix","state":"established","remote-as":65010}]`,
		`[{"address":"198.51.100.10","name":"dyn-198.51.100.10"}]`,
		`{}`,
	} {
		_, err := membersFromPeerAnswer(json.RawMessage(answer))
		assert.Error(t, err, answer)
	}
}

// VALIDATES: `ze doctor` warns for a listen range, by its group, when its members
// cannot be asked for their routes again: no grant for the refresh, or no Route
// Refresh; a range that states both, and one that is opted out, are quiet.
// PREVENTS: members whose first routes stay rejected with nothing said, while the
// same gap on a configured peer is reported.
// MUTATION: leave cfg.Groups out of irrConfigFindings.
func TestListenRangeWithoutRefreshIsReported(t *testing.T) {
	group := func(change func(group, session map[string]any)) map[string]any {
		listen := listenRange("")
		settings := map[string]any{"capability": map[string]any{"route-refresh": "enable"}}
		listen["session"] = settings
		if change != nil {
			change(listen, settings)
		}
		return ranges(map[string]map[string]any{"ix": listen})
	}
	assert.Empty(t, irrConfigFindings(group(nil)))
	assert.Empty(t, irrConfigFindings(group(func(_, session map[string]any) {
		delete(session, "capability")
		session["irr"] = map[string]any{"enable": "disable"}
	})))

	for _, tc := range []struct {
		name, fix string
		change    func(group, session map[string]any)
	}{
		{"no capability", "set bgp group ix session capability route-refresh enable",
			func(_, session map[string]any) { delete(session, "capability") }},
		{"no grant", "set bgp group ix bus receive from " + busFilterIRREndpoint,
			func(group, _ map[string]any) {
				group["bus"] = map[string]any{"receive": map[string]any{"from": []any{"none"}}}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			findings := irrConfigFindings(group(tc.change))
			require.Len(t, findings, 1)
			assert.Equal(t, codeIRRNoRefresh, findings[0].Code)
			assert.Contains(t, findings[0].Message, "group ix")
			assert.Equal(t, tc.fix, findings[0].Fix)
		})
	}
}
