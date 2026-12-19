// Design: docs/architecture/bgp/filter-irr.md -- what the worker's timer releases, and what it leaves
// Related: readmit.go -- tick, dropIdlePeers, dropEndedMembers and the two fixes
// Related: members.go -- memberWatch.prune, memberWatch.sweep and memberMark
// Related: readmit_engine.go -- dispatchEngine, which reads the answers given here

package filter_irr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/yang" // the bus block of a peer, which the printed fixes set
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const departedAddress = "198.51.100.10"

// engineRows answers the worker's commands in the shapes the engine gives a plugin:
// `show bgp peer` as a list of rows, the same command limited to one address as that
// list in the pipe envelope, and, for an address no row has, the refusal as an error.
type engineRows struct {
	rows map[string]string // the JSON row of each address
	// answered, when set, runs once after the rows were read and before the worker
	// has them: a peer that comes back meanwhile.
	answered func()
	// refusal, when set, refuses every ROUTE-REFRESH.
	refusal error
}

func (e *engineRows) DispatchCommand(_ context.Context, command string) (string, json.RawMessage, error) {
	data, err := e.answer(command)
	if answered := e.answered; answered != nil {
		e.answered = nil
		answered()
	}
	if err != nil {
		return "", nil, err
	}
	return dispatchStatusDone, json.RawMessage(data), nil
}

func (e *engineRows) answer(command string) (string, error) {
	if command == "show bgp peer" {
		return "[" + strings.Join(slices.Collect(maps.Values(e.rows)), ",") + "]", nil
	}
	if strings.HasPrefix(command, "request peer ") {
		return "{}", e.refusal
	}
	const limit, recursive = "show bgp peer | limit name ", " | recursive"
	address := strings.TrimSuffix(strings.TrimPrefix(command, limit), recursive)
	if command != limit+address+recursive {
		return "", errors.New("the worker sent a command this engine does not know: " + command)
	}
	row, known := e.rows[address]
	if !known {
		return "", errors.New(`no BGP peer matches "` + address + `": no configured BGP peer that you may see matches it, so the answer would hold no rows`)
	}
	return `{"data":[` + row + `],"pipe":[{"op":"limit","arg":"name ` + address + `"}]}`, nil
}

func memberRow(address, number string) string {
	return `{"address":"` + address + `","name":"dyn-` + address + `","group":"ix","state":"established","remote-as":` +
		number + `,"capabilities":{"route-refresh":true}}`
}

func peerRow(address, name, state string) string {
	return `{"address":"` + address + `","name":"` + name + `","state":"` + state + `","capabilities":{"route-refresh":true}}`
}

// onEngine gives the worker of a started plugin the rows of engine to read.
func onEngine(t *testing.T, state *fakeConsumerState, root map[string]any, engine *engineRows) commitDriver {
	t.Helper()
	driver := startedOn(t, state, root)
	reached := dispatchEngine{plugin: engine}
	driver.plug.readmit.engine = reached
	driver.plug.readmit.watch = &memberWatch{plug: driver.plug, engine: reached}
	return driver
}

// tick is one tick of the worker's timer, and the reader pass it asks for.
func (d commitDriver) tick() {
	d.plug.readmit.tick(nil)
	d.read()
}

func (d commitDriver) from(member session, prefix string) sdk.FilterAction {
	return verdictFor(d.plug, member, departedAddress, member.asn, filterDefault, prefix)
}

func onePeer(asSet string, entries ...string) map[string]any {
	return map[string]any{"peer": map[string]any{"one": testPeer(addressOne, "65001", asSet, entries...)}}
}

// VALIDATES: the engine's rows decide what a member that left keeps: nothing. What it
// held, its place under the cap and its AS number in the interest go at the first tick
// after its row is gone, or after a configured peer has its address. A member the rows
// show keeps all three.
// PREVENTS: a commit that narrows the range, or a short idle hold, leaving the member
// behind until the plugin restarts, because the engine refuses its address.
// MUTATION: answer false for every hold in dropEndedMembers.
func TestATickReleasesAMemberThatLeft(t *testing.T) {
	for name, after := range map[string]map[string]string{
		"its session is gone":                {},
		"a configured peer has its address":  {departedAddress: peerRow(departedAddress, "edge", peerStateUp)},
		"another AS came from its address":   {departedAddress: memberRow(departedAddress, "65011")},
		"the rows show other sessions alone": {"198.51.100.11": memberRow("198.51.100.11", "65012")},
	} {
		t.Run(name, func(t *testing.T) {
			engine := &engineRows{rows: map[string]string{departedAddress: memberRow(departedAddress, "65010")}}
			ix := onEngine(t, twoSets(t), ranges(map[string]map[string]any{"ix": listenRange("")}), engine)
			member := memberAt(departedAddress, 65010)
			require.Equal(t, sdk.FilterReject, ix.from(member, prefixOne))
			ix.tick() // promotes it
			ix.tick()
			require.Equal(t, 1, ix.plug.readmit.heldCount(), "its session is up")
			require.Equal(t, []uint32{65010}, ix.plug.interest().ASNs)

			engine.rows = after
			ix.tick()
			assert.Zero(t, ix.plug.readmit.heldCount())
			assert.Empty(t, ix.plug.members)
			assert.Empty(t, ix.plug.interest().ASNs)
		})
	}
}

// VALIDATES: a member that comes back while the worker has the rows in hand loses
// nothing: not the prefix it holds again, the same one as before, and not its record
// when its UPDATE was accepted, so its list stays in force.
// PREVENTS: a sweep that takes the routes or the list of a live session away.
// MUTATION: drop holds whatever their seq in dropEndedMembers, or ignore the answer of
// memberMark.end in dropEnded.
func TestAMemberThatCameBackDuringTheSweepStays(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prefix string
		want   sdk.FilterAction
		held   int
	}{
		{"its route is refused again", prefixTwo, sdk.FilterReject, 1},
		{"its route is accepted", prefixOne, sdk.FilterAccept, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := twoSets(t)
			bindTo(t, state, 65010, "AS-ONE")
			engine := &engineRows{rows: map[string]string{departedAddress: memberRow(departedAddress, "65010")}}
			ix := onEngine(t, state, ranges(map[string]map[string]any{"ix": listenRange("")}), engine)
			member := memberAt(departedAddress, 65010)
			ix.from(member, prefixTwo)
			ix.tick()
			ix.tick()
			require.Equal(t, 1, ix.plug.readmit.heldCount())

			engine.rows = nil
			engine.answered = func() { assert.Equal(t, tc.want, ix.from(member, tc.prefix)) }
			ix.tick()
			assert.Equal(t, tc.held, ix.plug.readmit.heldCount())
			assert.Contains(t, ix.plug.members, member)
			assert.Equal(t, sdk.FilterAccept, ix.from(member, prefixOne), "its list was taken away")
		})
	}
}

// VALIDATES: a verdict that still reads the snapshot from before the sweep records the
// member the sweep dropped, so the filter follows it again.
// PREVENTS: a live member that `show bgp irr` never shows, with its AS number gone from
// the interest, when its only UPDATE met the sweep.
// MUTATION: answer memberKnown from meetSession for every marked member.
func TestAVerdictOnAMemberJustDroppedRecordsIt(t *testing.T) {
	ix := onEngine(t, twoSets(t), ranges(map[string]map[string]any{"ix": listenRange("AS-ONE")}), &engineRows{})
	member := memberAt(departedAddress, 65010)
	require.Equal(t, sdk.FilterAccept, ix.from(member, prefixOne))
	ix.plug.readmit.promoteMembers()
	before := ix.plug.snapshot.Load()
	require.NotNil(t, before.markOf(member))

	ix.plug.readmit.watch.sweep()
	require.Empty(t, ix.plug.members)
	ix.plug.meetSession(before, member, departedAddress)
	ix.plug.readmit.promoteMembers()
	assert.Contains(t, ix.plug.members, member)
}

// VALIDATES: a configured peer that is down loses what it held before the worker asked
// the engine, and keeps what a session that came up meanwhile holds, the same prefix
// included.
// PREVENTS: a prefix of a new session dropped on the answer about the old one.
// MUTATION: ignore the mark in dropPeer.
func TestAPeerThatCameBackDuringTheReadKeepsItsHolds(t *testing.T) {
	engine := &engineRows{rows: map[string]string{addressOne: peerRow(addressOne, "one", "idle")}}
	one := onEngine(t, twoSets(t), onePeer("AS-ONE", pluginName), engine)
	require.Equal(t, sdk.FilterReject, bareVerdict(one.plug, "one", addressOne, prefixTwo))
	require.Equal(t, sdk.FilterReject, bareVerdict(one.plug, "one", addressOne, prefixBound))
	engine.answered = func() { bareVerdict(one.plug, "one", addressOne, prefixTwo) }
	one.tick()
	assert.Equal(t, 1, one.plug.readmit.heldCount())
	one.tick()
	assert.Zero(t, one.plug.readmit.heldCount(), "the peer is still down at the next tick")
}

// VALIDATES: the engine's refusal of an address no peer has reads as an absent peer,
// and a configured peer it refuses loses what it held at the tick.
// PREVENTS: a peer that is gone read as one ze cannot read for now, for ever.
// MUTATION: answer the error of show as it is in dispatchEngine.session.
func TestARefusedAddressIsAnAbsentPeer(t *testing.T) {
	engine := &engineRows{rows: map[string]string{addressOne: peerRow(addressOne, "one", peerStateUp)}}
	reached := dispatchEngine{plugin: engine}
	sess, err := reached.session(t.Context(), netip.MustParseAddr(addressOne))
	require.NoError(t, err)
	assert.Equal(t, peerSession{established: true, routeRefresh: true}, sess)
	_, err = reached.session(t.Context(), netip.MustParseAddr(addressTwo))
	require.ErrorIs(t, err, errReadmitPeerAbsent)

	one := onEngine(t, twoSets(t), onePeer("AS-ONE", pluginName), engine)
	require.Equal(t, sdk.FilterReject, bareVerdict(one.plug, "one", addressOne, prefixTwo))
	one.tick()
	require.Equal(t, 1, one.plug.readmit.heldCount())
	engine.rows = nil
	one.tick()
	assert.Zero(t, one.plug.readmit.heldCount())
}

// VALIDATES: the text the worker knows an absent peer by is the engine's own, and no
// other error is taken for it.
// PREVENTS: a reworded refusal that keeps the prefixes of every peer that is gone.
// MUTATION: reword peerAbsentText.
func TestAbsentTextIsTheEnginesOwn(t *testing.T) {
	source, err := os.ReadFile("../cmd/peer/selector_refusal.go")
	require.NoError(t, err)
	assert.Contains(t, string(source), `problem.Str("`+peerAbsentText+`").Quoted(selector)`)
	require.ErrorIs(t, absentOr(errors.New(`no BGP peer matches "192.0.2.1"`)), errReadmitPeerAbsent)
	assert.NotErrorIs(t, absentOr(context.DeadlineExceeded), errReadmitPeerAbsent)
	assert.NotErrorIs(t, absentOr(errors.New(peersUnsettledText+"a config transaction is in flight")), errReadmitPeerAbsent)
}

// VALIDATES: a commit whose chain no longer names the filter keeps what the session
// held while it applies, drops it when the commit is accepted, and keeps it when the
// commit is refused.
// PREVENTS: prefixes that no list can release any more, counted against the shared cap.
// MUTATION: leave out retainHeld in completeTransaction.
func TestACompletionDropsWhatNoConfigurationFilters(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		commit := startedOn(t, twoSets(t), onePeer("AS-ONE", pluginName))
		require.Equal(t, sdk.FilterReject, bareVerdict(commit.plug, "one", addressOne, prefixTwo))
		commit.apply(onePeer("AS-ONE"))
		require.Equal(t, 1, commit.plug.readmit.heldCount(), "BGP may still run the old chain")
		want := 1
		if accepted {
			commit.tx.committed("t1")
			want = 0
		} else {
			require.NoError(t, commit.tx.rollback("t1"))
		}
		commit.complete("t1", accepted)
		assert.Equal(t, want, commit.plug.readmit.heldCount(), "accepted=%t", accepted)
	}
}

// VALIDATES: a prefix held by a verdict that read the snapshot from before a
// completion goes at the next tick, although the peer is up. The tick drops nothing
// while a restore holds the cutover, nor anything of a session that is still filtered.
// PREVENTS: that hold staying until the next commit.
// MUTATION: skip memberWatch.prune in tick.
func TestATickDropsAHoldTheCompletionMissed(t *testing.T) {
	engine := &engineRows{rows: map[string]string{
		addressOne: peerRow(addressOne, "one", peerStateUp), addressTwo: peerRow(addressTwo, "two", peerStateUp),
	}}
	commit := onEngine(t, twoSets(t), twoSetsOneASN(), engine)
	before := commit.plug.snapshot.Load()
	next := twoSetsOneASN()
	next["peer"] = map[string]any{
		"one": testPeer(addressOne, "65001", "AS-ONE"), "two": testPeer(addressTwo, "65001", "AS-TWO", pluginName),
	}
	commit.apply(next)
	commit.tx.committed("t1")
	commit.complete("t1", true)

	after := commit.plug.snapshot.Load()
	commit.plug.snapshot.Store(before)
	bareVerdict(commit.plug, "one", addressOne, prefixTwo)
	commit.plug.snapshot.Store(after)
	bareVerdict(commit.plug, "two", addressTwo, prefixOne)
	require.Equal(t, 2, commit.plug.readmit.heldCount())

	staged := newFakeConsumerState()
	require.NoError(t, commit.plug.prepareRestore(t.Context(), "restore", &irrConfig{}, staged))
	require.NoError(t, commit.plug.applyRestore(t.Context(), "restore"))
	commit.tick()
	assert.Equal(t, 2, commit.plug.readmit.heldCount(), "a refused restore puts back what judged before it")
	require.NoError(t, commit.plug.restore.Rollback(t.Context(), "restore", commit.plug.leaveRestore("restore")))
	_, err := commit.plug.restore.Complete(t.Context(), "restore", false, commit.plug.leaveRestore("restore"), nil)
	require.NoError(t, err)
	commit.tick()
	assert.Equal(t, 1, commit.plug.readmit.heldCount())
	assert.Equal(t, []netip.Addr{netip.MustParseAddr(addressTwo)}, commit.plug.readmit.heldPeers())
}

// capturedWarnings answers what the plugin logs at WARN during the test.
func capturedWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	logs := &bytes.Buffer{}
	testLog := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	previous := logger
	logger = func() *slog.Logger { return testLog }
	t.Cleanup(func() { logger = previous })
	return logs
}

// VALIDATES: the warning about a route ze cannot ask for again names a command of the
// session's own configuration, which the configuration grammar takes: the peer by its
// name, under its group when it has one, and a listen-range member by its group. When
// the configuration has the setting already, or names the session no more, it names
// the command that shows the peer.
// PREVENTS: `set bgp peer 192.0.2.1 ...`, which the configuration refuses.
// MUTATION: print the peer's address in capabilityFix or permissionFix.
func TestRefreshWarningsNameTheSessionsOwnCommand(t *testing.T) {
	const capability = " session capability route-refresh enable"
	const grant = " bus receive from " + busFilterIRREndpoint
	settings := func(level map[string]any, refresh, permitted bool) map[string]any {
		block, _ := level["session"].(map[string]any)
		if block == nil {
			block = map[string]any{}
			level["session"] = block
		}
		if refresh {
			block["capability"] = map[string]any{"route-refresh": "enable"}
		}
		if !permitted {
			level["bus"] = map[string]any{"receive": map[string]any{"from": []any{"none"}}}
		}
		return level
	}
	one := session{name: "one"}
	member := memberAt(departedAddress, 65010)
	alone := func(refresh, permitted bool) map[string]any {
		return map[string]any{"peer": map[string]any{"one": settings(testPeer(addressOne, "65001", "AS-ONE", pluginName), refresh, permitted)}}
	}
	grouped := func(refresh, permitted bool) map[string]any {
		peer := settings(testPeer(addressOne, "65001", "AS-ONE", pluginName), refresh, permitted)
		return map[string]any{"group": map[string]any{"customers": map[string]any{"peer": map[string]any{"one": peer}}}}
	}
	ranged := func(refresh, permitted bool) map[string]any {
		return ranges(map[string]map[string]any{"ix": settings(listenRange("AS-ONE"), refresh, permitted)})
	}
	for _, tc := range []struct {
		name          string
		root          func(refresh, permitted bool) map[string]any
		from          session
		address       string
		refresh, sent bool // what the configuration states
		negotiated    bool // what the engine reads of the session
		fix           string
	}{
		{"peer, capability", alone, one, addressOne, false, true, false, "set bgp peer one" + capability},
		{"grouped peer, capability", grouped, one, addressOne, false, true, false, "set bgp group customers peer one" + capability},
		{"member, capability", ranged, member, departedAddress, false, true, false, "set bgp group ix" + capability},
		{"the peer does not advertise it", alone, one, addressOne, true, true, false, fixShowBGPPeerDetail(addressOne)},
		{"peer, permission", alone, one, addressOne, true, false, true, "set bgp peer one" + grant},
		{"grouped peer, permission", grouped, one, addressOne, true, false, true, "set bgp group customers peer one" + grant},
		{"member, permission", ranged, member, departedAddress, true, false, true, "set bgp group ix" + grant},
		{"another bus block refuses", alone, one, addressOne, true, true, true, fixShowBGPPeerDetail(addressOne)},
		{"no configuration names it, capability", alone, session{name: "gone"}, addressTwo, true, true, false, fixShowBGPPeerDetail(addressTwo)},
		{"no configuration names it, permission", alone, session{name: "gone"}, addressTwo, true, false, true, fixShowBGPPeerDetail(addressTwo)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := &engineRows{refusal: errors.New(sendNotPermittedText)}
			driver := onEngine(t, twoSets(t), tc.root(tc.refresh, tc.sent), engine)
			logs := capturedWarnings(t)
			worker := driver.plug.readmit
			peer := netip.MustParseAddr(tc.address)
			key := heldKey{peer: peer, family: "ipv4/unicast", prefix: netip.MustParsePrefix(prefixOne)}
			worker.mu.Lock()
			worker.insert(key, tc.from)
			worker.changed()
			worker.mu.Unlock()
			worker.ask(t.Context(), peerFamily{peer: peer, family: key.family}, []heldKey{key},
				peerSession{established: true, routeRefresh: tc.negotiated})
			assert.Zero(t, worker.heldCount(), "asking again cannot work before the fix")

			var line struct{ Code, Fix string }
			require.NoError(t, json.Unmarshal(logs.Bytes(), &line), logs.String())
			assert.Equal(t, codeIRRNoRefresh, line.Code)
			assert.Equal(t, tc.fix, line.Fix)
			if !strings.HasPrefix(line.Fix, "set ") {
				return
			}
			schema, err := config.YANGSchema()
			require.NoError(t, err)
			_, err = config.NewSetParser(schema).Parse(line.Fix + "\n")
			assert.NoError(t, err, "the configuration refuses the fix")
		})
	}
}

// VALIDATES: a warning is logged once for each peer and reason, the memory of them is
// bounded by readmitWarnedMax, and the sweep forgets those about a member that left.
// PREVENTS: one entry for each address that ever connected to a listen range.
// MUTATION: write r.warned in warnOnce itself.
func TestWarningsAreRememberedWithinABound(t *testing.T) {
	logs := capturedWarnings(t)
	ix := onEngine(t, twoSets(t), ranges(map[string]map[string]any{"ix": listenRange("AS-ONE")}), &engineRows{})
	worker := ix.plug.readmit
	logs.Reset()
	for i := range readmitWarnedMax + 10 {
		worker.warnOnce(netip.AddrFrom4([4]byte{100, 64, byte(i >> 8), byte(i)}), "capability", "about a peer")
	}
	assert.Len(t, worker.warned, readmitWarnedMax)
	assert.Equal(t, readmitWarnedMax+10, strings.Count(logs.String(), "about a peer"))

	address := netip.MustParseAddr(departedAddress)
	ix.from(memberAt(departedAddress, 65010), prefixOne)
	worker.promoteMembers()
	logs.Reset()
	for range 2 {
		worker.warnOnce(address, "capability", "about a member")
	}
	assert.Equal(t, 1, strings.Count(logs.String(), "about a member"))
	ix.tick()
	assert.NotContains(t, worker.warned, address)
}

// slowStore holds each interest write until it is released.
type slowStore struct {
	*fakeConsumerState
	entered, release chan struct{}
}

func (s slowStore) StatePut(ctx context.Context, key string, data []byte) error {
	s.entered <- struct{}{}
	<-s.release
	return s.fakeConsumerState.StatePut(ctx, key, data)
}

// VALIDATES: a config-complete ends while the store is busy with the interest write,
// and the interest of the configuration it left in force is stored after the older one.
// PREVENTS: a slow store that holds every commit for the SDK's timeout.
// MUTATION: write the interest inside the restore gate.
func TestAnInterestWriteHoldsNoCompletion(t *testing.T) {
	state := twoSets(t)
	commit := startedOn(t, state, onePeer("AS-ONE", pluginName))
	store := slowStore{fakeConsumerState: state, entered: make(chan struct{}), release: make(chan struct{})}
	commit.plug.reader.state = store
	require.NoError(t, commit.tx.verify(bgpSections(t, onePeer("AS-TWO", pluginName))))
	require.NoError(t, commit.tx.apply())
	commit.tx.committed("t1")

	passes := make(chan struct{})
	go func() {
		defer close(passes)
		commit.read()
		commit.read()
	}()
	<-store.entered
	completed := make(chan error, 1)
	go func() {
		err := commit.plug.completeRestore(t.Context(), "t1", true)
		commit.plug.completeTransaction("t1", true)
		completed <- err
	}()
	select {
	case err := <-completed:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the completion waited for the store")
	}
	store.release <- struct{}{}
	<-store.entered
	store.release <- struct{}{}
	<-passes
	assert.Equal(t, []string{"AS-TWO"}, commit.sets())
}
