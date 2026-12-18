// Design: docs/architecture/core-design.md -- 18a. BGP Peer Reload: Swap or Restart, and the export watermark
// Related: reactor_api.go -- peerSettingsEqual, policiesEqual
// Related: peer_settings_apply.go -- peerSettingsSwapPlan, applyHotSwappableSettingsWithGraphDiff
// Related: reactor_filter_events.go -- onFilterDefinitionChanged

package reactor

import (
	"errors"
	"net/netip"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	reloadTestExport = "reactor-policy-reload-test export"
	reloadTestType   = "reactor-policy-reload-test-refuse"
)

// errReloadTestRefused is what the test member answers for every route, so a
// run of the chain moves its refused counter.
var errReloadTestRefused = errors.New("refused by the reload test member")

func init() {
	routepolicy.MustRegisterAttachment("bgp", reloadTestExport, nil, nil)
	routepolicy.MustRegisterFilterType(reloadTestType, nil, nil)
	policychain.MustRegisterEvaluator(reloadTestType, rpc.OnErrorReject,
		func(string, map[string]any, routepolicy.InstanceResolver) (policychain.Evaluator, error) {
			return func(*policyview.View, *policychain.Sets) (policychain.Decision, error) {
				return policychain.DecisionUnspecified, errReloadTestRefused
			}, nil
		})
}

// inProcessExportPolicy compiles afresh, as every reload does, the export policy
// whose members are the in-process instances names, each of reloadTestType with
// config, ahead of final. It answers the policy and its library chain.
func inProcessExportPolicy(t *testing.T, config map[string]any, final routepolicy.Final, names ...string) (filterapi.Policy, *policychain.Chain) {
	t.Helper()
	instances := make([]routepolicy.Instance, len(names))
	members := make([]policychain.Member, len(names))
	refs := make([]routepolicy.Ref, len(names))
	for i, name := range names {
		instances[i] = routepolicy.Instance{Name: name, Type: reloadTestType, Config: config}
		members[i] = policychain.Member{Name: name}
		refs[i] = routepolicy.Ref{Name: name}
	}
	reg, err := routepolicy.NewRegistry(instances...)
	require.NoError(t, err)
	chain, err := policychain.Compile(reloadTestExport, reg, members, final, policychain.Bases{LocalPreference: 100})
	require.NoError(t, err)
	return mustPolicy(t, refs, final).WithLibrary(chain), chain
}

// refuseOneRoute runs one route through chain, which its member refuses, so the
// chain's refused counter is what live traffic leaves behind.
func refuseOneRoute(t *testing.T, chain *policychain.Chain) {
	t.Helper()
	body := makeUpdateBody(nil, []byte{0x40, 0x01, 0x01, 0x00}, []byte{24, 10, 0, 1})
	var view policyview.View
	var sets policychain.RunSets
	view.Reset(wireu.NewWireUpdate(body, 0), policyview.Session{})
	defer view.Clear()
	chain.Run(&view, &sets)
	require.Positive(t, chain.Refused(), "the member must have refused the route")
}

// TestNoOpReloadKeepsExportWatermark proves a reload that rebuilds an unchanged
// in-process chain, after live traffic moved its refused counter, changes
// nothing (AC-9).
//
// VALIDATES: peerSettingsEqual reports equal, peerSettingsSwapPlan names no
// restart reason, and a Reload keeps the peer, its retained chain and its export
// generation and watermark.
// PREVENTS: every reload reading as a policy change because a rebuilt chain
// holds new evaluator funcs, which reflect.DeepEqual never finds equal.
func TestNoOpReloadKeepsExportWatermark(t *testing.T) {
	config := map[string]any{"match": "10.0.0.0/8"}
	initial := swapTestPeerSettings(t)
	var retained *policychain.Chain
	initial.ExportPolicy, retained = inProcessExportPolicy(t, config, routepolicy.FinalAccept, "member")
	initial.ImportPolicy, _ = inProcessExportPolicy(t, config, routepolicy.FinalAccept, "member")
	refuseOneRoute(t, retained)
	next := swapTestPeerSettings(t)
	next.ExportPolicy, _ = inProcessExportPolicy(t, config, routepolicy.FinalAccept, "member")
	next.ImportPolicy, _ = inProcessExportPolicy(t, config, routepolicy.FinalAccept, "member")

	require.False(t, reflect.DeepEqual(initial.ExportPolicy, next.ExportPolicy),
		"the fixture must rebuild the chain, as a reload does")
	assert.True(t, peerSettingsEqual(initial, next), "an unchanged rebuilt policy is not a change")
	assert.False(t, peerSettingsRestartRequired(initial, next, nil))
	assert.Empty(t, peerSettingsRestartReason(initial, next, nil), "no policy field may be named as a restart reason")

	r, peer := newSwapTestReactor(t, initial, next)
	peer.state.Store(int32(PeerStateEstablished))
	peer.refreshForwardFacts()
	generation, from := peer.exportGeneration.Load(), peer.exportPolicyFrom.Load()

	require.NoError(t, (&reactorAPIAdapter{r: r}).Reload())

	r.mu.RLock()
	after := r.peers[initial.PeerKey()]
	r.mu.RUnlock()
	assert.Same(t, peer, after, "a no-op reload must keep the running peer")
	assert.Equal(t, generation, peer.exportGeneration.Load(), "a no-op reload must not move the export generation")
	assert.Equal(t, from, peer.exportPolicyFrom.Load(), "a no-op reload must not move the export watermark")
	assert.Equal(t, filterapi.LibraryChain(retained), peer.ExportPolicy().Library(),
		"routes must keep being judged by the retained chain")
}

// TestDefinitionChangeRaisesWatermark proves each change of what an export
// policy decides is detected and moves the generation and watermark (AC-10).
//
// VALIDATES: peerSettingsEqual reports the change, and the reload swap
// (applyHotSwappableSettingsWithGraphDiff) raises the export generation and
// watermark on the same peer.
// PREVENTS: comparing by decisions hiding a real change: an added, removed or
// reordered member, a member whose instance config changed, or a new final.
func TestDefinitionChangeRaisesWatermark(t *testing.T) {
	one := map[string]any{"match": "10.0.0.0/8"}
	two := map[string]any{"match": "192.0.2.0/24"}
	tests := []struct {
		name        string
		beforeFinal routepolicy.Final
		before      []string
		beforeCfg   map[string]any
		afterFinal  routepolicy.Final
		after       []string
		afterCfg    map[string]any
	}{
		{"add a member", routepolicy.FinalAccept, []string{"a"}, one, routepolicy.FinalAccept, []string{"a", "b"}, one},
		{"remove a member", routepolicy.FinalAccept, []string{"a", "b"}, one, routepolicy.FinalAccept, []string{"a"}, one},
		{"reorder members", routepolicy.FinalAccept, []string{"a", "b"}, one, routepolicy.FinalAccept, []string{"b", "a"}, one},
		{"re-parameterize a member", routepolicy.FinalAccept, []string{"a"}, one, routepolicy.FinalAccept, []string{"a"}, two},
		{"change the final", routepolicy.FinalAccept, []string{"a"}, one, routepolicy.FinalReject, []string{"a"}, one},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			initial := swapTestPeerSettings(t)
			initial.ExportPolicy, _ = inProcessExportPolicy(t, tc.beforeCfg, tc.beforeFinal, tc.before...)
			next := swapTestPeerSettings(t)
			next.ExportPolicy, _ = inProcessExportPolicy(t, tc.afterCfg, tc.afterFinal, tc.after...)
			require.False(t, peerSettingsEqual(initial, next), "the policy change must be detected")

			r, peer := newSwapTestReactor(t, initial, next)
			peer.state.Store(int32(PeerStateEstablished))
			peer.refreshForwardFacts()
			generation, from := peer.exportGeneration.Load(), peer.exportPolicyFrom.Load()

			require.NoError(t, (&reactorAPIAdapter{r: r}).Reload())

			assert.Greater(t, peer.exportGeneration.Load(), generation, "the export generation must rise")
			assert.Greater(t, peer.exportPolicyFrom.Load(), from, "the export watermark must rise")
		})
	}
}

// TestFilterDefinitionEventRaisesWatermark proves a bgp:filter-definition-changed
// notice moves the export generation and watermark of exactly the peers whose
// installed export policy runs a named member, once per peer (AC-8).
//
// VALIDATES: an active external text ref and a library chain's external member
// both match; a peer running two named members advances once; two peers holding
// different resolved instances of one filter move independently.
// PREVENTS: an inactive ref, an unrelated filter, an unknown ref or a ref with
// no plugin re-judging a peer whose decisions did not change.
func TestFilterDefinitionEventRaisesWatermark(t *testing.T) {
	bus := newFakeEventBus()
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	r.SetEventBus(bus)
	r.subscribeFilterDefinitions()
	t.Cleanup(r.releaseEventSubscriptions)

	policies := map[string]filterapi.Policy{
		"10.0.0.1": mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:EXPORT"}}, routepolicy.FinalAccept),
		"10.0.0.2": compiledPolicy(t, routepolicy.Ref{Name: "bgp-filter-family:EXTERNAL"}, routepolicy.Ref{Name: "bgp-filter-community:EXPORT"}),
		"10.0.0.3": mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:EXPORT", Inactive: true}}, routepolicy.FinalAccept),
		"10.0.0.4": compiledPolicy(t, routepolicy.Ref{Name: "bgp-filter-remove-private-as:OTHER"}),
		"10.0.0.5": compiledPolicy(t, routepolicy.Ref{Name: "bgp-filter-community:AS65005"}),
		"10.0.0.6": compiledPolicy(t, routepolicy.Ref{Name: "bgp-filter-community:AS65006"}),
	}
	peers := make(map[string]*Peer, len(policies))
	for addr, policy := range policies {
		settings := NewPeerSettings(mustParseAddr(addr), 65000, 65001, 0x01020304)
		settings.Connection = ConnectionPassive
		settings.ExportPolicy = policy
		require.NoError(t, r.AddPeer(settings))
		r.mu.RLock()
		peers[addr] = r.peers[settings.PeerKey()]
		r.mu.RUnlock()
		require.NotNil(t, peers[addr])
	}
	type mark struct{ generation, from uint64 }
	before := make(map[string]mark, len(peers))
	for addr, peer := range peers {
		before[addr] = mark{peer.exportGeneration.Load(), peer.exportPolicyFrom.Load()}
	}

	_, err := filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{Refs: []string{
		"bgp-filter-community:EXPORT",
		"bgp-filter-family:EXTERNAL",
		"bgp-filter-community:AS65005",
		"bgp-filter-unknown:NOPE",
		"no-plugin",
	}})
	require.NoError(t, err)

	moved := map[string]bool{"10.0.0.1": true, "10.0.0.2": true, "10.0.0.5": true}
	for addr, peer := range peers {
		if moved[addr] {
			assert.Equal(t, before[addr].generation+1, peer.exportGeneration.Load(),
				"%s runs a named member: its generation must rise exactly once", addr)
			assert.Greater(t, peer.exportPolicyFrom.Load(), before[addr].from,
				"%s runs a named member: its watermark must rise", addr)
			continue
		}
		assert.Equal(t, before[addr].generation, peer.exportGeneration.Load(),
			"%s runs no named member: its generation must not move", addr)
		assert.Equal(t, before[addr].from, peer.exportPolicyFrom.Load(),
			"%s runs no named member: its watermark must not move", addr)
	}

	t.Run("zero-unsolicited-updates-before-reoffer", func(t *testing.T) {
		liveBus := newFakeEventBus()
		f := newStaleChangeFixture(t, true, "med")
		f.a.r.SetEventBus(liveBus)
		f.a.r.subscribeFilterDefinitions()
		t.Cleanup(f.a.r.releaseEventSubscriptions)
		f.a.r.mu.Lock()
		f.a.r.peers = make(map[netip.AddrPort]*Peer)
		f.a.r.putPeerLocked(f.peer.settings.PeerKey(), f.peer)
		f.a.r.mu.Unlock()

		f.peer.settings.ExportPolicy = answerPolicyAt(t, "bgp export", routepolicy.FinalAccept, "stale", "passes")
		owner := f.seedOwner(t)
		f.batch.SentOwnerMessage = owner
		f.batch.Replay = bgptypes.ReplayRefresh
		require.False(t, staleChainFor(f.peer, owner).judgeAll, "seeded route must start current")

		genBefore := f.peer.exportGeneration.Load()
		writtenBefore := len(f.conn.written())
		_, emitErr := filterDefinitionChanged.Emit(liveBus, bgpevents.FilterDefinitionChanged{
			Refs: []string{answerPlugin + ":passes"},
		})
		require.NoError(t, emitErr)
		assert.Equal(t, writtenBefore, len(f.conn.written()),
			"filter-definition-changed must emit zero unsolicited UPDATEs before an explicit reoffer")
		assert.Equal(t, genBefore+1, f.peer.exportGeneration.Load())
		assert.True(t, staleChainFor(f.peer, owner).judgeAll, "held route must now require whole-chain re-evaluation")

		// Simulate the edited external filter denying the route on the later reoffer.
		f.respond = func(in rpc.FilterUpdateInput) (rpc.FilterUpdateOutput, bool) {
			if in.Filter == "passes" {
				return rpc.FilterUpdateOutput{Action: rpc.FilterReject}, true
			}
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, true
		}
		sent, sendErr := f.a.sendStaleReadvertise(t.Context(), announceTarget{peer: f.peer, session: f.peer.session},
			&f.batch, netip.MustParseAddr("10.0.0.1"), false, f.peer.negotiated.Load())
		require.NoError(t, sendErr)
		require.Equal(t, 1, sent)
		assert.Equal(t, []string{"passes"}, f.calls, "later reoffer must evaluate the edited member")
		bodies := updateBodies(t, f.conn.written()[writtenBefore:])
		require.Len(t, bodies, 1)
		assert.False(t, bodyIsReachable(bodies[0]), "later reoffer must withdraw the route under the edited filter")
	})

	t.Run("dynamic-peers-resolve-template-independently", func(t *testing.T) {
		dynBus := newFakeEventBus()
		dynR := newTestReactor(t)
		dynR.SetEventBus(dynBus)
		dynR.subscribeFilterDefinitions()
		t.Cleanup(dynR.releaseEventSubscriptions)

		dg := dynamicReloadGroup(t)
		dg.Settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:AS$remote_as"}}, routepolicy.FinalAccept).
			WithTemplated(externalCompileTemplated{})
		dynR.dynamicGroups = []*DynamicGroupConfig{dg}

		dynR.mu.Lock()
		peerA, errA := dynR.createDynamicPeer(dg, netip.MustParseAddr("185.1.69.41"))
		peerB, errB := dynR.createDynamicPeer(dg, netip.MustParseAddr("185.1.69.42"))
		dynR.mu.Unlock()
		require.NoError(t, errA)
		require.NoError(t, errB)

		resolveWithAS := func(peer *Peer, asn uint16) {
			sess := NewSession(peer.settings)
			sess.mu.Lock()
			sess.peerOpen = &message.Open{MyAS: asn, BGPIdentifier: 0x0a0b0c0d}
			sess.mu.Unlock()
			peer.mu.Lock()
			peer.session = sess
			peer.mu.Unlock()
			peer.resolveDynamicPeerSettings(sess)
		}
		resolveWithAS(peerA, 65010)
		resolveWithAS(peerB, 65020)

		require.True(t, peerA.ExportPolicy().NamesExternalFilter("bgp-filter-community", "AS65010"))
		require.False(t, peerA.ExportPolicy().NamesExternalFilter("bgp-filter-community", "AS65020"))
		require.True(t, peerB.ExportPolicy().NamesExternalFilter("bgp-filter-community", "AS65020"))
		require.False(t, peerB.ExportPolicy().NamesExternalFilter("bgp-filter-community", "AS65010"))

		genA, fromA := peerA.exportGeneration.Load(), peerA.exportPolicyFrom.Load()
		genB, fromB := peerB.exportGeneration.Load(), peerB.exportPolicyFrom.Load()

		_, emitErr := filterDefinitionChanged.Emit(dynBus, bgpevents.FilterDefinitionChanged{
			Refs: []string{"bgp-filter-community:AS65010"},
		})
		require.NoError(t, emitErr)

		assert.Equal(t, genA+1, peerA.exportGeneration.Load(), "matching dynamic peer must advance generation once")
		assert.Greater(t, peerA.exportPolicyFrom.Load(), fromA, "matching dynamic peer must advance watermark")
		assert.Equal(t, genB, peerB.exportGeneration.Load(), "sibling dynamic peer with another resolved AS must not move")
		assert.Equal(t, fromB, peerB.exportPolicyFrom.Load(), "sibling dynamic peer watermark must not move")
	})
}

// externalCompileTemplated compiles each resolved `<plugin>:<filter>` ref of a
// dynamic peer template into a real *policychain.Chain so dynamic-peer
// watermark matching exercises resolveDynamicPolicy and CompileResolved end to end.
type externalCompileTemplated struct{}

func (externalCompileTemplated) CompileResolved(resolved filterapi.Policy, _ filterapi.PeerFilterInfo) (filterapi.Policy, error) {
	reg, err := routepolicy.NewRegistry()
	if err != nil {
		return resolved, err
	}
	refs := resolved.Filters()
	members := make([]policychain.Member, 0, len(refs))
	for _, ref := range refs {
		if ref.Inactive {
			continue
		}
		plug, filt, ok := strings.Cut(ref.Name, ":")
		if !ok {
			continue
		}
		members = append(members, policychain.Member{Name: filt, Plugin: plug})
	}
	chain, err := policychain.Compile("bgp export", reg, members, resolved.Final(), policychain.Bases{LocalPreference: 100})
	if err != nil {
		return resolved, err
	}
	return resolved.WithLibrary(chain), nil
}

// filterNoticeBound is how long the deadlock test lets the notice take. It is
// well under rpc.FilterUpdateTimeout (5 s), the wait after which a forked
// member's on-error rejects a route in the cycle the test recreates.
const filterNoticeBound = time.Second

// signalBound is how long a test waits for what the code under test always does,
// and for what never comes when it is wrong. Only a failing test spends it, so
// it is long enough for a runner that gives the test little CPU time.
const signalBound = 10 * time.Second

// TestFilterDefinitionEventTakesNoReactorLock proves the bgp:filter-definition-changed
// subscriber completes while a reader holds the reactor lock and a writer waits
// behind that reader (AC-8, core-design.md Design decisions, 2026-11-30).
//
// VALIDATES: the cycle's four steps. A reader holds r.mu while it waits on a
// filter plugin, as the route refresh commands once did across a session write
// (chooseRefreshTargets); a reload queues on r.mu as writer; the filter plugin's
// config-apply emits the notice. The emit returns within filterNoticeBound,
// with the named peer's generation raised once and its watermark raised.
// PREVENTS: a subscriber that waits on r.mu (Reactor.Peers takes it as reader)
// and so stays behind the queued writer until rpc.FilterUpdateTimeout expires
// and the member's on-error rejects an unrelated route.
//
// MUTATION: in onFilterDefinitionChanged, range over r.Peers() instead of
// r.publishedPeers(): the emit waits on the queued writer and this test fails
// after filterNoticeBound. It does not hang: the failure path releases the
// reader, which lets the writer and then the emit finish.
func TestFilterDefinitionEventTakesNoReactorLock(t *testing.T) {
	bus := newFakeEventBus()
	r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
	r.SetEventBus(bus)
	r.subscribeFilterDefinitions()
	t.Cleanup(r.releaseEventSubscriptions)

	settings := NewPeerSettings(mustParseAddr("10.0.0.1"), 65000, 65001, 0x01020304)
	settings.Connection = ConnectionPassive
	settings.ExportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: "bgp-filter-community:EXPORT"}}, routepolicy.FinalAccept)
	require.NoError(t, r.AddPeer(settings))
	r.mu.RLock()
	peer := r.peers[settings.PeerKey()]
	r.mu.RUnlock()
	require.NotNil(t, peer)
	generation, from := peer.exportGeneration.Load(), peer.exportPolicyFrom.Load()

	// Step 1: a reader holds r.mu while it waits.
	r.mu.RLock()
	readerHeld := true
	releaseReader := func() {
		if readerHeld {
			readerHeld = false
			r.mu.RUnlock()
		}
	}
	t.Cleanup(releaseReader)

	// Step 2: the reload queues on r.mu as writer.
	writerRan := make(chan struct{})
	go func() {
		r.mu.Lock()
		close(writerRan)
		r.mu.Unlock()
	}()
	requireWriterQueued(t, r)

	// Steps 3 and 4: the filter plugin's config-apply emits the notice.
	emitted := make(chan error, 1)
	go func() {
		_, err := filterDefinitionChanged.Emit(bus, bgpevents.FilterDefinitionChanged{Refs: []string{"bgp-filter-community:EXPORT"}})
		emitted <- err
	}()

	select {
	case err := <-emitted:
		require.NoError(t, err)
	case <-time.After(filterNoticeBound):
		releaseReader()
		awaitSignal(t, writerRan, "the queued writer never took r.mu after the reader left")
		select {
		case err := <-emitted:
			t.Logf("emitted delivered: %v", err)
		case <-time.After(filterNoticeBound):
		}
		t.Fatalf("the filter-definition notice did not return within %s while a writer waited on r.mu: the subscriber waits on the reactor lock", filterNoticeBound)
	}

	releaseReader()
	awaitSignal(t, writerRan, "the queued writer never took r.mu after the reader left")
	assert.Equal(t, generation+1, peer.exportGeneration.Load(), "the named peer's generation must rise exactly once")
	assert.Greater(t, peer.exportPolicyFrom.Load(), from, "the named peer's watermark must rise")
}

// requireWriterQueued returns once a goroutine waits on r.mu as writer. A
// sync.RWMutex refuses TryRLock from the moment a writer calls Lock, so the
// refusal is the state waited on. The caller holds r.mu as reader, so the
// writer cannot have taken the lock and left. It yields rather than sleeps,
// and fails after signalBound.
func requireWriterQueued(t *testing.T, r *Reactor) {
	t.Helper()
	deadline := time.Now().Add(signalBound)
	for r.mu.TryRLock() {
		r.mu.RUnlock()
		if time.Now().After(deadline) {
			t.Fatalf("no writer queued on r.mu within %s", signalBound)
		}
		runtime.Gosched()
	}
}

// awaitSignal fails unless done closes within signalBound.
func awaitSignal(t *testing.T, done <-chan struct{}, failure string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(signalBound):
		t.Fatal(failure)
	}
}
