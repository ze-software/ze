// Design: docs/architecture/bgp/filter-irr.md -- each session enforces its own AS-SET
package filter_irr

import (
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	addressOne = "192.0.2.1"
	addressTwo = "192.0.2.2"
	prefixOne  = "10.0.0.0/24"
	prefixTwo  = "172.16.0.0/16"
)

// importChain is the filter block of a level importing through entries.
func importChain(entries ...string) map[string]any {
	members := make([]any, len(entries))
	for i, entry := range entries {
		members[i] = entry
	}
	return map[string]any{"import": map[string]any{"filters": members, "final": "accept"}}
}

// testPeer is one configured peer: its address, remote AS number, as-set
// ("" states none) and import entries of its own (nil states no chain).
func testPeer(address, number, asSet string, entries ...string) map[string]any {
	session := map[string]any{"asn": map[string]any{"remote": number}}
	if asSet != "" {
		session["irr"] = map[string]any{"as-set": asSet}
	}
	peer := map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": address}},
		"session":    session,
	}
	if entries != nil {
		peer["filter"] = importChain(entries...)
	}
	return peer
}

// twoSetsOneASN is the bgp root of two peers of AS 65001, each naming its own
// AS-SET and both importing through the plugin named alone.
func twoSetsOneASN() map[string]any {
	return map[string]any{"peer": map[string]any{
		"one": testPeer(addressOne, "65001", "AS-ONE", pluginName),
		"two": testPeer(addressTwo, "65001", "AS-TWO", pluginName),
	}}
}

// twoSets is a store holding AS-ONE with prefixOne and AS-TWO with prefixTwo.
func twoSets(t *testing.T) *fakeConsumerState {
	t.Helper()
	state := newFakeConsumerState()
	state.storeList(t, "AS-ONE", prefixOne)
	state.storeList(t, "AS-TWO", prefixTwo)
	return state
}

// configured builds a plugin over state, with a readmitter whose worker is not
// running, configures it with cfg and reads the stored lists.
func configured(state *fakeConsumerState, cfg map[string]any) *irrPlugin {
	plug := &irrPlugin{}
	plug.reader = newStoreReader(plug, state)
	plug.readmit = newReadmitter(newFakeReadmitEngine(), plug, time.Hour)
	plug.configureOf(cfg)
	readStored(plug)
	return plug
}

// bareVerdict is the verdict on prefix for a configured peer of AS 65001 under
// the plugin named alone.
func bareVerdict(plug *irrPlugin, name, address, prefix string) sdk.FilterAction {
	return verdictFor(plug, session{name: name}, address, boundASN, filterDefault, prefix)
}

// VALIDATES: two sessions of one remote AS that name different AS-SETs each
// accept their own set's prefix and reject the other's.
// PREVENTS: filter state keyed by remote AS, where one session's AS-SET
// decides the other's routes and map order decides which.
func TestSessionsOfOneASNEnforceTheirOwnSets(t *testing.T) {
	sessions := []struct{ name, address, own string }{
		{"one", addressOne, prefixOne}, {"two", addressTwo, prefixTwo},
	}
	// The winner followed map iteration order, so one pass could agree by luck.
	for pass := range 8 {
		plug := configured(twoSets(t), twoSetsOneASN())
		for _, s := range sessions {
			for _, prefix := range []string{prefixOne, prefixTwo} {
				want := sdk.FilterReject
				if prefix == s.own {
					want = sdk.FilterAccept
				}
				if got := bareVerdict(plug, s.name, s.address, prefix); got != want {
					t.Errorf("pass %d: session %s announcing %s = %v, want %v", pass, s.name, prefix, got, want)
				}
			}
		}
	}
}

// VALIDATES: each row of the resolution table (AC-3 to AC-7, AC-10, AC-11,
// AC-14): which set a reference enforces on a session, and how it was chosen.
// METHOD: parse one config per row and read the peer's policies.
func TestPolicySelectionOrder(t *testing.T) {
	const named = pluginName + ":AS-NAMED"
	disabled := func(peer map[string]any) map[string]any {
		session, ok := peer["session"].(map[string]any)
		require.True(t, ok)
		settings, ok := session["irr"].(map[string]any)
		if !ok {
			settings = map[string]any{}
		}
		settings["enable"] = "disable"
		session["irr"] = settings
		return peer
	}
	grouped := func(groupSet string, peer map[string]any) map[string]any {
		group := map[string]any{"filter": importChain(pluginName), "peer": map[string]any{"one": peer}}
		if groupSet != "" {
			group["session"] = map[string]any{"irr": map[string]any{"as-set": groupSet}}
		}
		return map[string]any{"group": map[string]any{"transit": group}}
	}
	alone := func(peer map[string]any) map[string]any {
		return map[string]any{"peer": map[string]any{"one": peer}}
	}
	global := func(peer map[string]any) map[string]any {
		root := alone(peer)
		root["filter"] = importChain(pluginName)
		return root
	}
	bare := func(selected selection, asSet string) irrPolicy {
		return irrPolicy{reference: filterDefault, selected: selected, asSet: asSet}
	}
	namedPolicy := irrPolicy{reference: "AS-NAMED", selected: selectionFilter, asSet: "AS-NAMED"}
	for _, tc := range []struct {
		name string
		cfg  map[string]any
		want []irrPolicy
	}{
		{"the peer's set", alone(testPeer(addressOne, "65001", "AS-ONE", pluginName)), []irrPolicy{bare(selectionPeer, "AS-ONE")}},
		{"default spelled in full", alone(testPeer(addressOne, "65001", "AS-ONE", pluginName+":default")), []irrPolicy{bare(selectionPeer, "AS-ONE")}},
		{"the group's set", grouped("AS-GROUP", testPeer(addressOne, "65001", "")), []irrPolicy{bare(selectionGroup, "AS-GROUP")}},
		{"the peer's set before the group's", grouped("AS-GROUP", testPeer(addressOne, "65001", "AS-ONE")), []irrPolicy{bare(selectionPeer, "AS-ONE")}},
		{"a global chain", global(testPeer(addressOne, "65001", "AS-ONE")), []irrPolicy{bare(selectionPeer, "AS-ONE")}},
		{"no set stated", alone(testPeer(addressOne, "65001", "", pluginName)), []irrPolicy{bare(selectionDiscovered, "")}},
		{"a named set needs no setting", alone(testPeer(addressOne, "65001", "", named)), []irrPolicy{namedPolicy}},
		{"a named set ignores the session's", alone(testPeer(addressOne, "65001", "AS-ONE", named)), []irrPolicy{namedPolicy}},
		{"a named set ignores the opt-out", alone(disabled(testPeer(addressOne, "65001", "", named))), []irrPolicy{namedPolicy}},
		{"the opt-out", alone(disabled(testPeer(addressOne, "65001", "AS-ONE", pluginName))), []irrPolicy{bare(selectionOptedOut, "")}},
		{
			"levels add up, the outer first",
			global(testPeer(addressOne, "65001", "AS-ONE", named, pluginName)),
			[]irrPolicy{bare(selectionPeer, "AS-ONE"), namedPolicy},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := parseIRRConfigOf(tc.cfg)
			require.Len(t, cfg.Peers, 1)
			assert.Equal(t, tc.want, cfg.Peers[0].Policies)
		})
	}
}

// VALIDATES: AC-14, AC-11 -- an opted-out session has every route accepted under
// the plugin named alone, with nothing held, while a named set still judges it.
// PREVENTS: the opt-out rejecting every route, or reaching a set named in the
// chain.
func TestOptedOutSessionPassesUnjudged(t *testing.T) {
	peer := testPeer(addressOne, "65001", "", pluginName, pluginName+":AS-TWO")
	peer["session"] = map[string]any{
		"asn": map[string]any{"remote": "65001"}, "irr": map[string]any{"enable": "disable"},
	}
	plug := configured(twoSets(t), map[string]any{"peer": map[string]any{"one": peer}})
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "one", addressOne, "203.0.113.0/24"))
	assert.Zero(t, plug.readmit.heldCount())
	one := session{name: "one"}
	assert.Equal(t, sdk.FilterReject, verdictFor(plug, one, addressOne, boundASN, "AS-TWO", "203.0.113.0/24"))
	assert.Equal(t, sdk.FilterAccept, verdictFor(plug, one, addressOne, boundASN, "AS-TWO", prefixTwo))
}

// VALIDATES: AC-13 -- each form a reference takes is accepted and each other is
// refused at verify, naming the level, the value, the accepted forms and the
// command; and the declaration covers exactly the names referenceOf accepts.
// PREVENTS: the declared pattern and the canonical name functions disagreeing,
// so a name loads that the filter then never finds.
func TestReferenceNameForms(t *testing.T) {
	declared, err := registry.CompileFilterDeclarations(pluginName, filterDecls())
	require.NoError(t, err)
	for _, accepted := range []struct{ name, reference string }{
		{"default", filterDefault},
		{"AS-TEST", "AS-TEST"},
		{"as-test", "AS-TEST"},
		{"AS64500:AS-CUSTOMERS", "AS64500:AS-CUSTOMERS"},
		{"as64500:as-customers", "AS64500:AS-CUSTOMERS"},
		{"AS65001", "AS65001"},
		{"AS4294967295", "AS4294967295"},
		{"RIPE::AS-TEST", "RIPE::AS-TEST"},
	} {
		reference, err := referenceOf(pluginName + ":" + accepted.name)
		require.NoError(t, err, accepted.name)
		assert.Equal(t, accepted.reference, reference)
		_, ok := registry.FindDeclaredFilter(declared, accepted.name)
		assert.True(t, ok, "%s is not declared", accepted.name)
	}
	const asPeer = "set bgp group transit peer one filter import filters "
	// The verifier sees only the BGP subtree. The explicit spelling of the
	// default must work even with a statement named after the plugin.
	const sessionFilter = "bgp-filter-irr:default"
	for _, refused := range []struct{ name, fix string }{
		{"65001", sessionFilter},
		{"0", sessionFilter},
		{"1", sessionFilter},
		{"4294967294", sessionFilter},
		{"4294967295", sessionFilter},
		{"4294967296", sessionFilter},
		{"abc", pluginName + ":<as-set>"},
		{"$remote_as", sessionFilter},
		{"AS-$remote_as", sessionFilter},
		{"", sessionFilter},
		{"CUSTOMERS", pluginName + ":<as-set>"},
		{"AS0", pluginName + ":<as-set>"},
		{"AS4294967296", pluginName + ":<as-set>"},
		{"AS64500:CUSTOMERS", pluginName + ":<as-set>"},
		{"AS64500:AS64501", pluginName + ":<as-set>"},
		{"AS64500:RS-ROUTES", pluginName + ":<as-set>"},
	} {
		entry := pluginName + ":" + refused.name
		_, declares := registry.FindDeclaredFilter(declared, refused.name)
		assert.False(t, declares, "%q is declared", refused.name)
		_, err := parseIRRDelivery(map[string]any{"group": map[string]any{"transit": map[string]any{
			"peer": map[string]any{"one": testPeer(addressOne, "65001", "", entry)},
		}}})
		require.Error(t, err, entry)
		for _, want := range []string{"peer one", `"` + entry + `"`, pluginName + ":AS-SET-NAME", "write " + sessionFilter} {
			assert.Contains(t, err.Error(), want)
		}
		assert.True(t, strings.HasSuffix(err.Error(), asPeer+refused.fix), "%q does not end with the fix", err.Error())
	}
	for _, level := range []struct {
		where string
		cfg   map[string]any
	}{
		{"the bgp root", map[string]any{"filter": importChain(pluginName + ":65001")}},
		{"group transit", map[string]any{"group": map[string]any{"transit": map[string]any{"filter": importChain(pluginName + ":65001")}}}},
	} {
		_, err := parseIRRDelivery(level.cfg)
		require.Error(t, err, level.where)
		assert.Contains(t, err.Error(), level.where)
	}
}

// VALIDATES: AC-33 -- a configured session is judged only with the AS number its
// configuration states, before and after a commit changes it; and a name the
// config does not know rejects and holds nothing, even in a listen range's group.
// PREVENTS: a peer missing from the snapshot served by its group's policy.
func TestUnmatchedSessionRejects(t *testing.T) {
	state := twoSets(t)
	root := twoSetsOneASN()
	root["group"] = map[string]any{"range": map[string]any{
		"connection": map[string]any{"remote": map[string]any{"ip": "dynamic"}},
		"session":    map[string]any{"irr": map[string]any{"as-set": "AS-ONE"}},
		"filter":     importChain(pluginName),
	}}
	plug := configured(state, root)
	one := session{name: "one"}
	assert.Equal(t, sdk.FilterAccept, verdictFor(plug, one, addressOne, 65001, filterDefault, prefixOne))
	assert.Equal(t, sdk.FilterReject, verdictFor(plug, one, addressOne, 65002, filterDefault, prefixOne))
	assert.Equal(t, sdk.FilterReject,
		verdictFor(plug, session{name: "forgotten", group: "range"}, "192.0.2.9", 65001, filterDefault, prefixOne))
	assert.Zero(t, plug.readmit.heldCount())
	// The control: a member of the range is served by the same group.
	assert.Equal(t, sdk.FilterAccept,
		verdictFor(plug, session{name: "dyn-192.0.2.9", group: "range"}, "192.0.2.9", 65001, filterDefault, prefixOne))

	plug.configureOf(map[string]any{"peer": map[string]any{"one": testPeer(addressOne, "65002", "AS-ONE", pluginName)}})
	assert.Equal(t, sdk.FilterReject, verdictFor(plug, one, addressOne, 65001, filterDefault, prefixOne))
	assert.Equal(t, sdk.FilterAccept, verdictFor(plug, one, addressOne, 65002, filterDefault, prefixOne))
}

// VALIDATES: AC-30 -- a peer that states an as-set and names no IRR filter has
// its list fetched and answered by the check, judges no route, and says why.
func TestAsSetAloneKeepsTheDryRun(t *testing.T) {
	plug := configured(twoSets(t), map[string]any{"peer": map[string]any{"one": testPeer(addressOne, "65001", "AS-ONE")}})
	assert.Equal(t, store.Interest{ASSets: []string{"AS-ONE"}, ASNs: []uint32{}}, plug.interest())
	assert.Empty(t, plug.snapshot.Load().configs[0].sessions)

	_, answer, err := plug.showIRRCheck([]string{"one", prefixOne})
	require.NoError(t, err)
	assert.Contains(t, string(rawAnswer(t, answer)), `"accepted":true`)
	_, rows, err := plug.showIRR()
	require.NoError(t, err)
	assert.Contains(t, string(rawAnswer(t, rows)), `"filter":"none"`)
	assert.Contains(t, string(rawAnswer(t, rows)), `"reason":`)
}

// VALIDATES: AC-2, AC-12 -- every spelling of one set, named in a chain or in a
// session, by peers of different AS numbers, is one interest, one read and one
// compiled list, and a set a binding names later shares that list too.
// PREVENTS: a second copy of a 500,000-prefix list compiled by a later pass.
func TestNamedSetSpellingsShareOneDataset(t *testing.T) {
	const set = "AS64500:AS-CUSTOMERS"
	state := newFakeConsumerState()
	state.storeList(t, set, prefixOne)
	root := map[string]any{"peer": map[string]any{
		"one":   testPeer(addressOne, "65001", "", pluginName+":"+set),
		"two":   testPeer(addressTwo, "65002", "", pluginName+":as64500:as-customers"),
		"three": testPeer("192.0.2.3", "65003", "as64500:AS-Customers", pluginName),
	}}
	plug := configured(state, root)
	assert.Equal(t, store.Interest{ASSets: []string{set}, ASNs: []uint32{}}, plug.interest())
	require.Len(t, plug.datasets, 1)
	assert.Equal(t, sdk.FilterAccept, verdictFor(plug, session{name: "two"}, addressTwo, 65002, "as64500:as-customers", prefixOne))
	assert.Equal(t, sdk.FilterAccept, verdictFor(plug, session{name: "three"}, "192.0.2.3", 65003, filterDefault, prefixOne))

	// A later pass, for an AS number PeeringDB binds to the same set.
	state.bind(t, set)
	peers, ok := root["peer"].(map[string]any)
	require.True(t, ok)
	peers["one"] = testPeer(addressOne, "65001", "", pluginName)
	plug.configureOf(root)
	readStored(plug)
	discovered, named := plug.datasets[datasetRef{asn: 65001}], plug.datasets[datasetRef{asSet: set}]
	require.NotNil(t, discovered)
	require.NotNil(t, discovered.list)
	assert.Same(t, named.list, discovered.list)
}

// VALIDATES: AC-17, AC-18 -- one session of an AS moves to another set: the other
// keeps its list, its verdicts and its held prefixes throughout, the moved one
// rejects until its new list is read, and only the set nobody names is dropped.
// METHOD: move "one" from AS-ONE to AS-NEW, not stored yet, then store AS-NEW.
func TestOneSessionChangesSetOthersUntouched(t *testing.T) {
	const prefixNew = "198.51.100.0/24"
	state := twoSets(t)
	root := twoSetsOneASN()
	plug := configured(state, root)
	before := plug.datasets[datasetRef{asSet: "AS-TWO"}].list
	require.Equal(t, sdk.FilterReject, bareVerdict(plug, "two", addressTwo, prefixOne))
	require.Equal(t, 1, plug.readmit.heldCount())

	peers, ok := root["peer"].(map[string]any)
	require.True(t, ok)
	peers["one"] = testPeer(addressOne, "65001", "AS-NEW", pluginName)
	plug.configureOf(root)
	assert.Equal(t, sdk.FilterReject, bareVerdict(plug, "one", addressOne, prefixOne), "the replaced set still judges")
	assert.Equal(t, sdk.FilterReject, bareVerdict(plug, "one", addressOne, prefixNew))
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "two", addressTwo, prefixTwo))
	assert.Same(t, before, plug.datasets[datasetRef{asSet: "AS-TWO"}].list)
	assert.Equal(t, 3, plug.readmit.heldCount(), "two's held prefix, and the two one was refused")
	assert.Equal(t, []string{"AS-NEW", "AS-TWO"}, plug.interest().ASSets)

	deliver(plug, state.storeList(t, "AS-NEW", prefixNew))
	due := plug.readmit.due()
	require.Len(t, due, 1)
	keys := due[peerFamily{peer: netip.MustParseAddr(addressOne), family: "ipv4/unicast"}]
	require.Len(t, keys, 1)
	assert.Equal(t, prefixNew, keys[0].prefix.String())
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "one", addressOne, prefixNew))
}

// VALIDATES: AC-38 -- what a session holds stays held when a commit moves it to
// another reference, each prefix the new reference admits is due at once, one
// that another reference of the chain refuses is not, and a session with no
// reference left drops everything.
// PREVENTS: a hold keyed by the reference or AS number that rejected it, lost
// with a commit that moves the session.
func TestHeldPrefixesFollowTheSession(t *testing.T) {
	const named = pluginName + ":AS-TWO"
	chain := func(asSet string, entries ...string) map[string]any {
		return map[string]any{"peer": map[string]any{
			"one": testPeer(addressOne, "65001", asSet, entries...),
			// "two" keeps AS-TWO read, so the move finds its list here.
			"two": testPeer(addressTwo, "65002", "", named),
		}}
	}
	plug := configured(twoSets(t), chain("AS-ONE", pluginName))
	for _, prefix := range []string{prefixTwo, "203.0.113.0/24"} {
		require.Equal(t, sdk.FilterReject, bareVerdict(plug, "one", addressOne, prefix))
	}
	require.Equal(t, 2, plug.readmit.heldCount())
	require.Empty(t, plug.readmit.due())
	select {
	case <-plug.readmit.wake:
	default:
	}

	plug.configureOf(chain("AS-ONE", pluginName, named))
	assert.Equal(t, 2, plug.readmit.heldCount())
	assert.Empty(t, plug.readmit.due(), "AS-ONE refuses both, so the chain would drop them again")

	plug.configureOf(chain("", named))
	assert.Equal(t, 2, plug.readmit.heldCount())
	select {
	case <-plug.readmit.wake:
	default:
		t.Error("the move did not wake the re-admission worker, and no list will arrive to do it")
	}
	due := plug.readmit.due()
	keys := due[peerFamily{peer: netip.MustParseAddr(addressOne), family: "ipv4/unicast"}]
	require.Len(t, keys, 1)
	assert.Equal(t, prefixTwo, keys[0].prefix.String())

	plug.configureOf(chain("AS-ONE", "bgp-filter-prefix:OTHER"))
	assert.Zero(t, plug.readmit.heldCount(), "no chain of the peer names the filter any more")
}

// VALIDATES: AC-19 -- a rollback puts back each session's policy, list and
// interest, through the filter's own transaction.
func TestRollbackRestoresPolicies(t *testing.T) {
	section := func(chain string) []sdk.ConfigSection {
		peer := func(address, asSet, filters string) string {
			return `{"connection":{"remote":{"ip":"` + address + `"}},"session":{"asn":{"remote":"65001"},"irr":{"as-set":"` +
				asSet + `"}},"filter":{"import":{"filters":["` + filters + `"],"final":"accept"}}}`
		}
		return []sdk.ConfigSection{{Root: configRootBGP, Data: `{"bgp":{"peer":{"one":` + peer(addressOne, "AS-ONE", pluginName) +
			`,"two":` + peer(addressTwo, "AS-TWO", chain) + `}}}`}}
	}
	plug := configured(twoSets(t), map[string]any{})
	tx := newIRRConfigTx(plug)
	require.NoError(t, tx.Configure(section(pluginName)))
	readStored(plug)
	before := plug.interest()
	require.Equal(t, sdk.FilterAccept, bareVerdict(plug, "two", addressTwo, prefixTwo))

	require.NoError(t, tx.Verify(section(pluginName+":AS-OTHER")))
	require.NoError(t, tx.Apply())
	require.Equal(t, sdk.FilterReject, bareVerdict(plug, "two", addressTwo, prefixTwo))
	require.Equal(t, []string{"AS-ONE", "AS-OTHER"}, plug.interest().ASSets)

	require.NoError(t, tx.Rollback())
	readStored(plug)
	assert.Equal(t, before, plug.interest())
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "one", addressOne, prefixOne))
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "two", addressTwo, prefixTwo))
	assert.Equal(t, sdk.FilterReject, bareVerdict(plug, "two", addressTwo, prefixOne))
}

// VALIDATES: AC-21 -- a backup of a config whose two sessions of one AS enforce
// two sets captures both lists, and a live restore from them gives each session
// its own.
// PREVENTS: the refusal "ASN 65001 has competing configured AS-SETs", and a
// capture that holds one of the two.
func TestRestoreCapturesEverySetOfOneASN(t *testing.T) {
	const configName = "router.conf"
	const configText = `bgp {
		router-id 1.2.3.4;
		peer one { session { asn { local 65000; remote 65001; } irr { as-set AS-ONE; } } }
		peer two { session { asn { local 65000; remote 65001; } irr { as-set AS-TWO; } } }
	}`
	ctx := t.Context()
	source, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, source.Close()) })
	_, err = storage.RestoreConfig(source, configName, []byte(configText))
	require.NoError(t, err)
	state := backedIRRConsumerState{fakeConsumerState: newFakeConsumerState(), source: source}
	saved := map[string]store.Pointer{
		"AS-ONE": state.publish(t, "AS-ONE", prefixOne), "AS-TWO": state.publish(t, "AS-TWO", prefixTwo),
	}
	artifact := t.TempDir() + "/two-sets.zefs"
	_, err = storage.Backup(source, artifact, false, zefs.Spare(0))
	require.NoError(t, err)

	selection, err := storage.ReadRestoreSourceWithInputs(ctx, artifact, configName, configName, func(data []byte, roots []string) ([]rpc.ConfigSection, error) {
		tree, err := config.ParseTreeForValidation(string(data))
		if err != nil {
			return nil, err
		}
		return config.BuildPluginConfigSections(tree.ToPluginMap(), roots)
	})
	require.NoError(t, err)
	target, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, target.Close()) })
	_, err = storage.RestoreConfig(target, configName, []byte(configText))
	require.NoError(t, err)
	staged, err := storage.StageLiveFilterRestore(target, configName, selection, "")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, staged.Settle()) })
	read := stagedReader(func(_ context.Context, key string) ([]byte, bool, error) { return staged.Read(pluginName, key) })
	for _, set := range slices.Sorted(maps.Keys(saved)) {
		captured, err := store.ReadSet(ctx, read, set)
		require.NoError(t, err, set)
		assert.Equal(t, saved[set], captured.Pointer)
	}

	plug := configured(newFakeConsumerState(), map[string]any{})
	require.NoError(t, plug.prepareRestore(ctx, "restore", parseIRRConfig(twoSetsOneASN()), read))
	require.NoError(t, plug.applyRestore(ctx, "restore"))
	require.NoError(t, plug.commitRestore(ctx, "restore"))
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "one", addressOne, prefixOne))
	assert.Equal(t, sdk.FilterReject, bareVerdict(plug, "one", addressOne, prefixTwo))
	assert.Equal(t, sdk.FilterAccept, bareVerdict(plug, "two", addressTwo, prefixTwo))

	err = plug.prepareRestore(ctx, "missing", parseIRRConfig(twoSetsOneASN()), newFakeConsumerState())
	require.True(t, errors.Is(err, store.ErrNotStored), "a restore with no stored copy = %v, want it refused", err)
}

// stagedReader reads the records a staged restore grants the filter.
type stagedReader func(ctx context.Context, key string) ([]byte, bool, error)

func (read stagedReader) StateGet(ctx context.Context, key string) ([]byte, bool, error) {
	return read(ctx, key)
}

// rawAnswer is the JSON document a show command answered.
func rawAnswer(t *testing.T, answer any) []byte {
	t.Helper()
	raw, ok := answer.(interface{ MarshalJSON() ([]byte, error) })
	require.True(t, ok, "the answer is %T, want JSON", answer)
	document, err := raw.MarshalJSON()
	require.NoError(t, err)
	return document
}
