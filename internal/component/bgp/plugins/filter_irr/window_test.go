// Design: docs/architecture/bgp/filter-irr.md -- what judges a route while a commit applies
// Related: window.go -- the kept configurations under test
// Related: config_tx.go -- irrTransaction, the callbacks these tests drive

package filter_irr

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const prefixBound = "198.51.100.0/24"

// commitDriver sends the plugin the callbacks the engine sends, in its order.
type commitDriver struct {
	t    *testing.T
	tx   irrTransaction
	plug *irrPlugin
}

// startedOn is a started plugin over state, configured at boot with root, whose
// workers are the steps the test runs.
func startedOn(t *testing.T, state *fakeConsumerState, root map[string]any) commitDriver {
	t.Helper()
	plug := configured(state, map[string]any{})
	driver := commitDriver{t: t, tx: irrTransaction{plug: plug, config: newIRRConfigTx(plug)}, plug: plug}
	require.NoError(t, driver.tx.config.Configure(bgpSections(t, root)))
	plug.started = true
	readStored(plug)
	return driver
}

func bgpSections(t *testing.T, root map[string]any) []sdk.ConfigSection {
	t.Helper()
	data, err := json.Marshal(map[string]any{configRootBGP: root})
	require.NoError(t, err)
	return []sdk.ConfigSection{{Root: configRootBGP, Data: string(data)}}
}

// read runs the pass the plugin asked its reader for, if it asked.
func (d commitDriver) read() { d.plug.reader.pass(context.Background()) }

func (d commitDriver) apply(root map[string]any) {
	d.t.Helper()
	require.NoError(d.t, d.tx.verify(bgpSections(d.t, root)))
	require.NoError(d.t, d.tx.apply())
	d.read()
}

func (d commitDriver) complete(id string, accepted bool) {
	d.plug.completeTransaction(id, accepted)
	d.read()
}

// sets is the AS-SETs the filter's stored interest key names.
func (d commitDriver) sets() []string {
	d.t.Helper()
	value, found, err := d.plug.reader.state.StateGet(d.t.Context(), zefs.KeyIRRInterest.Key(pluginName))
	require.NoError(d.t, err)
	require.True(d.t, found)
	in, err := store.DecodeInterest(value)
	require.NoError(d.t, err)
	return in.ASSets
}

// windowPolicy is one row of the resolution table, for the peer "one" of AS 65001.
type windowPolicy struct {
	name   string
	filter string // what the engine asks for when BGP runs this configuration's chain
	lists  string // the one prefix its set holds, empty for the opt-out
	root   map[string]any
}

func (p windowPolicy) accepts(prefix string) bool { return p.lists == "" || p.lists == prefix }

func windowPolicies() []windowPolicy {
	with := func(asSet, entry string, change func(session map[string]any)) map[string]any {
		peer := testPeer(addressOne, "65001", asSet, entry)
		if session, ok := peer["session"].(map[string]any); ok && change != nil {
			change(session)
		}
		return map[string]any{"peer": map[string]any{"one": peer}}
	}
	disable := func(session map[string]any) { session["irr"] = map[string]any{"enable": "disable"} }
	return []windowPolicy{
		{name: "peer set", filter: filterDefault, lists: prefixOne, root: with("AS-ONE", pluginName, nil)},
		{name: "other peer set", filter: filterDefault, lists: prefixTwo, root: with("AS-TWO", pluginName, nil)},
		{name: "discovered", filter: filterDefault, lists: prefixBound, root: with("", pluginName, nil)},
		{name: "opted out", filter: filterDefault, root: with("", pluginName, disable)},
		{name: "named", filter: "AS-TWO", lists: prefixTwo, root: with("AS-ONE", pluginName+":AS-TWO", nil)},
		{name: "named, opted out", filter: "AS-ONE", lists: prefixOne, root: with("", pluginName+":AS-ONE", disable)},
	}
}

// windowState stores the three sets, the third bound to AS 65001 by PeeringDB.
func windowState(t *testing.T) *fakeConsumerState {
	t.Helper()
	state := twoSets(t)
	state.bind(t, "AS-BOUND")
	state.storeList(t, "AS-BOUND", prefixBound)
	return state
}

// VALIDATES: AC-36, AC-37 -- for every pair of policies of the resolution table,
// from the filter's apply to the completion, BGP running the old chain or the new
// one gets an accept only when every configuration that has the reference accepts
// the prefix; after the completion the accepted configuration, or after a refusal
// the previous one, decides alone.
// PREVENTS: a commit that swaps the opt-out for a stricter chain, or a wider set
// for a narrower one, accepting a route neither configuration accepts.
// MUTATION: in commitWindow.judging, answer only the running configuration.
func TestCommitWindowAcceptsNeitherHalf(t *testing.T) {
	prefixes := []string{prefixOne, prefixTwo, prefixBound, "203.0.113.0/24"}
	verdicts := func(t *testing.T, plug *irrPlugin, filter string, judging ...windowPolicy) {
		t.Helper()
		for _, prefix := range prefixes {
			want, has := sdk.FilterAccept, false
			for _, policy := range judging {
				if policy.filter != filter {
					continue
				}
				has = true
				if !policy.accepts(prefix) {
					want = sdk.FilterReject
				}
			}
			if !has {
				want = sdk.FilterReject
			}
			got := verdictFor(plug, session{name: "one"}, addressOne, boundASN, filter, prefix)
			assert.Equal(t, want, got, "filter %s, prefix %s", filter, prefix)
		}
	}
	for _, before := range windowPolicies() {
		for _, after := range windowPolicies() {
			t.Run(before.name+" to "+after.name, func(t *testing.T) {
				for _, accepted := range []bool{true, false} {
					commit := startedOn(t, windowState(t), before.root)
					verdicts(t, commit.plug, before.filter, before)

					commit.apply(after.root)
					verdicts(t, commit.plug, before.filter, before, after)
					verdicts(t, commit.plug, after.filter, before, after)
					decided := after
					if accepted {
						commit.tx.committed("t1")
					} else {
						require.NoError(t, commit.tx.rollback("t1"))
						decided = before
					}
					verdicts(t, commit.plug, before.filter, before, after)
					verdicts(t, commit.plug, after.filter, before, after)

					commit.complete("t1", accepted)
					verdicts(t, commit.plug, before.filter, decided)
					verdicts(t, commit.plug, after.filter, decided)
				}
			})
		}
	}
}

// VALIDATES: AC-40, AC-18 -- with two transactions in flight, each completion drops
// only what its own transaction decided, in every order, and the stored interest
// names the sets of exactly the configurations still kept. An unknown or repeated
// id, and a transaction that changes nothing the filter reads, change nothing.
// PREVENTS: the completion of one commit ending the window of another, and a set
// only a dropped configuration named staying in the interest key.
// MUTATION: in commitWindow.complete, drop every entry but the last.
func TestOverlappingCommitsCompleteSeparately(t *testing.T) {
	root := func(asSet string) map[string]any {
		return map[string]any{"peer": map[string]any{"one": testPeer(addressOne, "65001", asSet, pluginName)}}
	}
	type step struct {
		id       string
		accepted bool
		want     []string
	}
	for _, tc := range []struct {
		name   string
		second string
		undone bool // t2 is rolled back before its completion
		steps  []step
	}{
		{"second refused, first accepted", "AS-THREE", true, []step{
			{"t2", false, []string{"AS-ONE", "AS-TWO"}}, {"t1", true, []string{"AS-TWO"}}}},
		{"second refused, first refused", "AS-THREE", true, []step{
			{"t2", false, []string{"AS-ONE", "AS-TWO"}}, {"t1", false, []string{"AS-ONE"}}}},
		{"first accepted, second accepted", "AS-THREE", false, []step{
			{"t1", true, []string{"AS-THREE", "AS-TWO"}}, {"t2", true, []string{"AS-THREE"}}}},
		{"first accepted, second refused", "AS-THREE", true, []step{
			{"t1", true, []string{"AS-THREE", "AS-TWO"}}, {"t2", false, []string{"AS-TWO"}}}},
		{"first refused, second accepted", "AS-THREE", false, []step{
			{"t1", false, []string{"AS-ONE", "AS-THREE"}}, {"t2", true, []string{"AS-THREE"}}}},
		{"second accepted decides the first", "AS-THREE", false, []step{
			{"t2", true, []string{"AS-THREE"}}, {"t1", true, []string{"AS-THREE"}}, {"t1", false, []string{"AS-THREE"}}}},
		{"unknown and repeated", "AS-THREE", false, []step{
			{"t9", true, []string{"AS-ONE", "AS-THREE", "AS-TWO"}}, {"t9", false, []string{"AS-ONE", "AS-THREE", "AS-TWO"}},
			{"t2", true, []string{"AS-THREE"}}, {"t2", true, []string{"AS-THREE"}}, {"t2", false, []string{"AS-THREE"}}}},
		{"second changes nothing here", "AS-TWO", true, []step{
			{"t2", false, []string{"AS-ONE", "AS-TWO"}}, {"t1", true, []string{"AS-TWO"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const shared = "203.0.113.0/24"
			state := newFakeConsumerState()
			own := map[string]string{"AS-ONE": prefixOne, "AS-TWO": prefixTwo, "AS-THREE": prefixBound}
			for asSet, prefix := range own {
				state.storeList(t, asSet, prefix+" "+shared)
			}
			commit := startedOn(t, state, root("AS-ONE"))
			commit.apply(root("AS-TWO"))
			commit.tx.committed("t1")
			commit.apply(root(tc.second))
			if tc.undone {
				require.NoError(t, commit.tx.rollback("t2"))
			} else {
				commit.tx.committed("t2")
			}
			for _, step := range tc.steps {
				commit.complete(step.id, step.accepted)
				assert.Equal(t, step.want, commit.sets(), "after %s accepted=%t", step.id, step.accepted)
				assert.Equal(t, sdk.FilterAccept, bareVerdict(commit.plug, "one", addressOne, shared))
				for asSet, prefix := range own {
					want := sdk.FilterReject
					if slices.Equal(step.want, []string{asSet}) {
						want = sdk.FilterAccept
					}
					assert.Equal(t, want, bareVerdict(commit.plug, "one", addressOne, prefix), asSet)
				}
			}
		})
	}
}

// VALIDATES: AC-33 -- while a commit changes a peer's remote AS, a session running
// with either AS number is judged by the configuration that states it and any
// other number is rejected; after it, the new AS number alone is served.
// PREVENTS: the set PeeringDB binds to one AS number judging the other's session.
// MUTATION: compare no AS number in configPolicies.policies.
func TestCommitWindowFollowsARemoteASChange(t *testing.T) {
	const second uint32 = 65002
	root := func(number string) map[string]any {
		return map[string]any{"peer": map[string]any{"one": testPeer(addressOne, number, "", pluginName)}}
	}
	state := twoSets(t)
	state.bind(t, "AS-ONE")
	bindTo(t, state, second, "AS-TWO")
	commit := startedOn(t, state, root("65001"))
	verdict := func(number uint32, prefix string) sdk.FilterAction {
		return verdictFor(commit.plug, session{name: "one"}, addressOne, number, filterDefault, prefix)
	}

	commit.apply(root("65002"))
	assert.Equal(t, sdk.FilterAccept, verdict(boundASN, prefixOne))
	assert.Equal(t, sdk.FilterReject, verdict(boundASN, prefixTwo))
	assert.Equal(t, sdk.FilterAccept, verdict(second, prefixTwo))
	assert.Equal(t, sdk.FilterReject, verdict(second, prefixOne))
	assert.Equal(t, sdk.FilterReject, verdict(65003, prefixOne))
	assert.Equal(t, sdk.FilterReject, verdict(65003, prefixTwo))

	commit.tx.committed("t1")
	commit.complete("t1", true)
	assert.Equal(t, sdk.FilterAccept, verdict(second, prefixTwo))
	assert.Equal(t, sdk.FilterReject, verdict(boundASN, prefixOne))
}

// bindTo stores the binding of an AS number to asSet, as bind does for boundASN.
func bindTo(t *testing.T, state *fakeConsumerState, number uint32, asSet string) {
	t.Helper()
	encoded, err := store.EncodeBinding(store.Binding{
		ASSet: asSet, PeeringDBURL: "https://www.peeringdb.com", DiscoveredAt: time.Unix(1_700_000_000, 0),
	})
	require.NoError(t, err)
	state.mu.Lock()
	defer state.mu.Unlock()
	state.values[store.BindingKey(number)] = encoded
}

// VALIDATES: AC-38 -- a commit that moves a session to a named set keeps what it
// held, does not wake the re-admission worker before it completes, and then the
// prefix the new reference admits is due; a refused one leaves what was held.
// PREVENTS: a wake at apply, which the engine refuses, so the prefix waits for the
// worker's next minute.
// MUTATION: call readmitAfterPublish in handleConfigure inside a transaction too.
func TestHeldPrefixesWaitForTheCompletion(t *testing.T) {
	root := func(entry string) map[string]any {
		return map[string]any{"peer": map[string]any{
			"one": testPeer(addressOne, "65001", "AS-ONE", entry),
			"two": testPeer(addressTwo, "65002", "AS-TWO", pluginName),
		}}
	}
	signaled := func(signal chan struct{}) bool {
		select {
		case <-signal:
			return true
		default:
			return false
		}
	}
	for _, accepted := range []bool{true, false} {
		commit := startedOn(t, twoSets(t), root(pluginName))
		worker := commit.plug.readmit
		require.Equal(t, sdk.FilterReject, bareVerdict(commit.plug, "one", addressOne, prefixTwo))
		signaled(worker.wake)

		commit.apply(root(pluginName + ":AS-TWO"))
		assert.False(t, signaled(worker.wake), "the engine refuses the worker before the commit completes")
		assert.Empty(t, worker.due(), "AS-ONE still judges the old reference")
		if accepted {
			commit.tx.committed("t1")
		} else {
			require.NoError(t, commit.tx.rollback("t1"))
		}
		assert.False(t, signaled(worker.completed))
		commit.complete("t1", accepted)
		assert.True(t, signaled(worker.completed))
		assert.Equal(t, 1, worker.heldCount())
		keys := worker.due()[peerFamily{peer: netip.MustParseAddr(addressOne), family: "ipv4/unicast"}]
		if !accepted {
			assert.Empty(t, keys)
			continue
		}
		require.Len(t, keys, 1)
		assert.Equal(t, prefixTwo, keys[0].prefix.String())
	}
}

// VALIDATES: AC-19 -- a refused apply puts back policies, lists and interest once
// the transaction completes, and an apply the SDK refuses leaves no entry behind.
func TestRefusedCommitLeavesOneConfiguration(t *testing.T) {
	commit := startedOn(t, twoSets(t), twoSetsOneASN())
	running := commit.plug.config
	require.ErrorIs(t, commit.tx.apply(), sdk.ErrConfigApplyUnverified)
	assert.Equal(t, []*irrConfig{running}, commit.plug.judgingLocked())
	for range keptConfigMax {
		require.ErrorIs(t, commit.tx.apply(), sdk.ErrConfigApplyUnverified)
	}
	require.NoError(t, commit.plug.refuseFullWindow(), "refused applies leave room for the next commit")

	commit.apply(map[string]any{"peer": map[string]any{"one": testPeer(addressOne, "65001", "AS-TWO", pluginName)}})
	assert.NotSame(t, running, commit.plug.config, "show, check and doctor read the newest applied configuration")
	require.NoError(t, commit.tx.rollback("t1"))
	assert.Same(t, running, commit.plug.config)
	commit.complete("t1", false)
	assert.Equal(t, []*irrConfig{running}, commit.plug.judgingLocked())
	assert.Equal(t, []string{"AS-ONE", "AS-TWO"}, commit.sets())
	assert.Equal(t, sdk.FilterAccept, bareVerdict(commit.plug, "two", addressTwo, prefixTwo))
}

// VALIDATES: the window is bounded: when the engine never completed the last
// commits, the next one is refused at verify with the command that ends it, and
// nothing that judges a route is dropped to make room.
// PREVENTS: one kept configuration per commit, for ever, in a plugin whose
// completions do not arrive.
// MUTATION: answer nil from refuseFullWindow.
func TestAFullWindowRefusesTheCommit(t *testing.T) {
	commit := startedOn(t, twoSets(t), twoSetsOneASN())
	for range keptConfigMax - 1 {
		commit.apply(twoSetsOneASN())
		commit.tx.committed("never completed")
	}
	err := commit.tx.verify(bgpSections(t, twoSetsOneASN()))
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, "ze request plugin restart "+pluginName, refusal.Fix())
	assert.Len(t, commit.plug.window.configs, keptConfigMax)
}

// VALIDATES: a live restore judges alone from its commit, and refusing it brings
// back the configurations under it, less what another transaction decided
// meanwhile.
// PREVENTS: the window of a commit in flight lost with a restore, or left open for
// ever because its completion came during one.
// MUTATION: in leaveRestore, put back the window as enterRestore found it.
func TestRestoreKeepsTheWindowUnderIt(t *testing.T) {
	root := func(asSet string) map[string]any {
		return map[string]any{"peer": map[string]any{"one": testPeer(addressOne, "65001", asSet, pluginName)}}
	}
	commit := startedOn(t, twoSets(t), root("AS-ONE"))
	plug := commit.plug
	commit.apply(root("AS-TWO"))
	commit.tx.committed("t1")

	staged := newFakeConsumerState()
	staged.storeList(t, "AS-SAVED", prefixBound)
	ctx := t.Context()
	require.NoError(t, plug.prepareRestore(ctx, "restore", parseIRRConfig(root("AS-SAVED")), staged))
	require.NoError(t, plug.applyRestore(ctx, "restore"))
	require.NoError(t, plug.commitRestore(ctx, "restore"))
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "one", addressOne, prefixBound))

	plug.completeTransaction("t1", true)
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "one", addressOne, prefixBound))
	require.NoError(t, plug.completeRestore(ctx, "restore", false))
	commit.read()
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "one", addressOne, prefixTwo))
	assert.Equal(t, sdk.FilterReject, bareVerdict(plug, "one", addressOne, prefixOne))
	assert.Equal(t, []string{"AS-TWO"}, commit.sets())
}
