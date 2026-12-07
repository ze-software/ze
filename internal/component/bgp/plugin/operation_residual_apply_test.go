package plugin

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgpconfig "github.com/ze-software/ze/internal/component/bgp/config"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	tx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// mixedApplyRoot is a bgp root the reactor loads: peer edge in group ixp,
// whose import layer is importLayer, and peer upstream in group transit at
// holdTime seconds. The group order sits beside the list under its reserved
// key, the delivered shape (configorder): a multi-entry list without it has no
// order, and the config tree rebuilt from it walks no group.
func mixedApplyRoot(importLayer, holdTime string) string {
	peer := func(remote, asn string) string {
		return `{"connection":{"remote":{"ip":"` + remote + `"},"local":{"ip":"auto"}},"session":{"asn":{"remote":"` + asn + `"}}}`
	}
	return `{"bgp":{"router-id":"10.0.0.1","session":{"asn":{"local":"65000"}},"group":{` +
		`"ixp":{` + importLayer + `"peer":{"edge":` + peer("203.0.113.1", "65001") + `}},` +
		`"transit":{"timer":{"receive-hold-time":"` + holdTime + `"},"peer":{"upstream":` + peer("203.0.113.2", "65002") + `}}},"@group":["ixp","transit"]}}`
}

// mixedPeerState is what the test reads back from the reactor.
type mixedPeerState struct {
	edgeImportConfigured bool
	transitHold          time.Duration
}

func readMixedPeers(t *testing.T, r *reactor.Reactor) mixedPeerState {
	t.Helper()
	var state mixedPeerState
	seen := 0
	var found []string
	for _, peer := range r.Peers() {
		settings := peer.Settings()
		found = append(found, settings.Name+"@"+settings.Address.String())
		switch settings.Address.String() {
		case "203.0.113.1":
			state.edgeImportConfigured = settings.ImportPolicy.AcceptsAtEnd(true)
			seen++
		case "203.0.113.2":
			state.transitHold = settings.ReceiveHoldTime
			seen++
		}
	}
	require.Equal(t, 2, seen, "both peers configured, found %v", found)
	return state
}

// TestBGPOperationMixedDiffAppliesAndRollsBack proves a mixed bgp diff takes
// effect whole on the operation path and rolls back whole. Method: the reactor
// boots from the active root through the section reconcile; the decomposition
// of the commit (a group's import-layer removal plus another group's
// hold-time) is applied through ApplyConfigOperation in graph order, one
// journal per operation, as the executor does; a later failure then rolls the
// journals back in reverse order, as the executor's per-operation rollback does.
// VALIDATES: the import change and the hold-time both apply, and both revert.
// PREVENTS: the hold-time of another group dropped because the diff carried an
// operation for the import change.
func TestBGPOperationMixedDiffAppliesAndRollsBack(t *testing.T) {
	activeData := mixedApplyRoot(`"filter":{"import":{"final":"accept"}},`, "90")
	candidateData := mixedApplyRoot("", "30")
	activeTree, err := parseBGPSection(activeData)
	require.NoError(t, err)
	candidateTree, err := parseBGPSection(candidateData)
	require.NoError(t, err)
	// file is the bgp root the config file holds. The reload function resolves
	// peers from it the way the daemon's does (createReloadFunc, bgp/config):
	// a config tree, ResolveBGPTree for the globals, and PeersFromConfigTree
	// for the peers, so group inheritance and the filter policies are read by
	// the production code rather than by a test copy of it.
	file := activeTree
	r := reactor.New(&reactor.Config{ConfigPath: "mixed.conf"})
	r.SetReloadFunc(func(string) ([]*reactor.PeerSettings, reactor.Globals, []*reactor.DynamicGroupConfig, error) {
		return reloadMixedConfig(file)
	})
	require.NoError(t, r.ReconcilePeersWithJournal(activeTree, sdk.NewJournal()))
	require.Equal(t, mixedPeerState{edgeImportConfigured: true, transitHold: 90 * time.Second}, readMixedPeers(t, r))

	ops := decomposeImportLayer(t, activeData, candidateData,
		`{"bgp/group/ixp/filter/import/final":{"old":"accept","new":""},"bgp/group/transit/timer/receive-hold-time":{"old":"90","new":"30"}}`)
	graph, err := tx.BuildOperationGraph(ops, tx.ConstraintRules())
	require.NoError(t, err)
	sorted, err := tx.TopologicalSort(graph)
	require.NoError(t, err)
	file = candidateTree
	journals := make([]*sdk.Journal, 0, len(sorted))
	for i := range sorted {
		require.NoError(t, r.VerifyConfigOperation("tx-residual", &sorted[i]), "verify %s", sorted[i].ID)
		j := sdk.NewJournal()
		_, err := r.ApplyConfigOperation(&sorted[i], j)
		require.NoError(t, err, "apply %s", sorted[i].ID)
		journals = append(journals, j)
	}
	require.Equal(t, mixedPeerState{edgeImportConfigured: false, transitHold: 30 * time.Second}, readMixedPeers(t, r),
		"the commit did not take effect whole")

	file = activeTree
	for _, j := range slices.Backward(journals) {
		require.Empty(t, j.Rollback())
	}
	require.Equal(t, mixedPeerState{edgeImportConfigured: true, transitHold: 90 * time.Second}, readMixedPeers(t, r),
		"the rollback did not restore the whole active config")
}

// reloadMixedConfig resolves the bgp root through the config pipeline the
// daemon's reload function runs: the delivered map rebuilt as a config tree,
// the resolved tree for the globals, PeersFromConfigTree for the peers.
func reloadMixedConfig(root map[string]any) ([]*reactor.PeerSettings, reactor.Globals, []*reactor.DynamicGroupConfig, error) {
	tree, err := config.TreeFromPluginMap(map[string]any{configRootBGP: root})
	if err != nil {
		return nil, reactor.Globals{}, nil, err
	}
	resolved, err := bgpconfig.ResolveBGPTree(tree)
	if err != nil {
		return nil, reactor.Globals{}, nil, err
	}
	globals, err := reactor.GlobalsFromTree(resolved)
	if err != nil {
		return nil, reactor.Globals{}, nil, err
	}
	peers, err := bgpconfig.PeersFromConfigTree(tree)
	return peers, globals, nil, err
}

// Correcting the setting that kept a configured peer out of the running
// reactor must admit that peer and leave the other neighbor in place.
func TestBGPOperationRepairsSkippedPeer(t *testing.T) {
	const activeData = `{"bgp":{"router-id":"10.0.0.1","session":{"asn":{"local":"65000"}},"@peer":["edge","other"],"peer":{"edge":{"connection":{"local":{"ip":"auto"},"remote":{"ip":"192.0.2.1"}}},"other":{"connection":{"local":{"ip":"auto"},"remote":{"ip":"192.0.2.2"}},"session":{"asn":{"remote":"65102"}}}}}}`
	const candidateData = `{"bgp":{"router-id":"10.0.0.1","session":{"asn":{"local":"65000"}},"@peer":["edge","other"],"peer":{"edge":{"connection":{"local":{"ip":"auto"},"remote":{"ip":"192.0.2.1"}},"session":{"asn":{"remote":"65101"}}},"other":{"connection":{"local":{"ip":"auto"},"remote":{"ip":"192.0.2.2"}},"session":{"asn":{"remote":"65102"}}}}}}`
	active, err := parseBGPSection(activeData)
	require.NoError(t, err)
	candidate, err := parseBGPSection(candidateData)
	require.NoError(t, err)
	file := active
	r := reactor.New(&reactor.Config{ConfigPath: "skipped.conf", ConfigTree: map[string]any{configRootBGP: active}})
	r.SetReloadFunc(func(string) ([]*reactor.PeerSettings, reactor.Globals, []*reactor.DynamicGroupConfig, error) {
		return reloadMixedConfig(file)
	})
	require.NoError(t, r.ReconcilePeersWithJournal(active, sdk.NewJournal()))
	require.Len(t, r.Peers(), 1)
	other := r.Peers()[0]
	require.Equal(t, "other", other.Settings().Name)
	ops := decomposeImportLayer(t, activeData, candidateData, `{"bgp/peer/edge/session/asn/remote":{"new":"65101"}}`)
	require.Len(t, ops, 1)
	file = candidate
	j := sdk.NewJournal()
	require.NoError(t, r.VerifyConfigOperation("tx-skipped", &ops[0]))
	_, err = r.ApplyConfigOperation(&ops[0], j)
	require.NoError(t, err)
	require.Len(t, r.Peers(), 2)
	for _, peer := range r.Peers() {
		if peer.Settings().Name == "edge" {
			require.Equal(t, uint32(65101), peer.Settings().PeerAS)
		} else {
			require.Same(t, other, peer)
		}
	}
	require.Empty(t, j.Rollback())
	require.Len(t, r.Peers(), 1)
	require.Same(t, other, r.Peers()[0])
}

// The stdin daemon has no reload file. A named operation must see the same
// complete candidate as section verify, including inherited TCP settings and
// the global filter policy the new session will enforce.
func TestBGPOperationRepairsInheritedPeerFromStdin(t *testing.T) {
	const before = `bgp {
		router-id 10.0.0.1;
		session { asn { local 65000; } }
		filter { import { final accept; } }
		group edges {
			connection { local { ip auto; } remote { ip 192.0.2.1; port 2179; } }
			peer edge { description incomplete; }
		}
		peer other {
			connection { local { ip 127.0.0.1; } remote { ip 192.0.2.2; } }
			session { asn { remote 65102; } }
		}
	}`
	after := strings.Replace(before, "description incomplete;", "session { asn { remote 65101; } }", 1)
	// This mixed commit takes the named-operation route. The other peer's
	// description can change on its existing session.
	after = strings.Replace(after, "peer other {", "peer other { description monitored;", 1)
	// The mapped form of the same TCP endpoints compares equal on reload.
	after = strings.Replace(after, "ip 127.0.0.1", "ip ::ffff:127.0.0.1", 1)
	after = strings.Replace(after, "ip 192.0.2.2", "ip ::ffff:192.0.2.2", 1)
	startup, err := config.ParseTreeWithYANG(before, nil)
	require.NoError(t, err)
	// This is the same selected-tree reactor factory the daemon uses. The
	// unrelated kernel-backend composition is outside this package.
	r, err := bgpconfig.CreateReactorFromTree(startup, "", "-", nil, nil, true)
	require.NoError(t, err)
	require.Len(t, r.Peers(), 1)
	other := r.Peers()[0]
	require.Equal(t, "other", other.Settings().Name)
	delivery := func(source string) (map[string]any, string) {
		parsed, err := config.ParseTreeWithYANG(source, nil)
		require.NoError(t, err)
		tree := parsed.ToRunningMap()
		data, err := json.Marshal(map[string]any{configRootBGP: tree[configRootBGP]})
		require.NoError(t, err)
		return tree, string(data)
	}
	_, active := delivery(before)
	candidate, next := delivery(after)
	const txID = "tx-stdin"
	api, ok := r.ReactorLifecycleAdapter().(interface {
		VerifyConfig(map[string]any) error
	})
	require.True(t, ok)
	require.NoError(t, api.VerifyConfig(candidate))
	if owner, ok := api.(interface {
		BindConfigTransaction(string, map[string]any) func()
	}); ok {
		release := owner.BindConfigTransaction(txID, candidate)
		require.NotNil(t, release)
		defer release()
	}
	ops := decomposeImportLayer(t, active, next, `{"bgp/peer/other/description":{},"bgp/group/edges/peer/edge/session/asn/remote":{}}`)
	require.Len(t, ops, 2)
	for i := range ops {
		require.NoError(t, r.VerifyConfigOperation(txID, &ops[i]), "verify %s", ops[i].ID)
	}
	var journals []*bgpOperationJournal
	for i := range ops {
		j := newBGPOperationJournal(txID, 0)
		_, err := r.ApplyConfigOperation(&ops[i], j)
		require.NoError(t, err, "apply %s", ops[i].ID)
		journals = append(journals, j)
	}
	require.Len(t, r.Peers(), 2)
	for _, peer := range r.Peers() {
		settings := peer.Settings()
		if settings.Name == "other" {
			require.Same(t, other, peer)
			require.Equal(t, "monitored", peer.Description())
			continue
		}
		require.Equal(t, "edge", settings.Name)
		require.Equal(t, "192.0.2.1", settings.Address.String())
		require.Equal(t, uint16(2179), settings.Port)
		require.Equal(t, uint32(65101), settings.PeerAS)
		require.True(t, settings.ImportPolicy.AcceptsAtEnd(true))
	}
	for _, j := range slices.Backward(journals) {
		require.Empty(t, j.Rollback())
	}
	require.Len(t, r.Peers(), 1)
	require.Same(t, other, r.Peers()[0])
}
