// Design: docs/architecture/core-design.md -- 18a. BGP Peer Reload: Swap or Restart, and the export watermark
// Related: reactor_api.go -- peerSettingsEqual, policiesEqual
// Related: peer_settings_apply.go -- peerSettingsSwapPlan, applyHotSwappableSettingsWithGraphDiff
// Related: reactor_filter_events.go -- onFilterDefinitionChanged

package reactor

import (
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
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
		"10.0.0.4": compiledPolicy(t, routepolicy.Ref{Name: "bgp-filter-modify:OTHER"}),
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
}
