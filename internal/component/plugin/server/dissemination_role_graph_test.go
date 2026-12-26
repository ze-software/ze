// Design: docs/architecture/api/architecture.md -- dissemination role graph shared per input generation.
// Related: dissemination.go -- ResolveDisseminationOwnerWithRIB, roleGraph, disseminationNodeIndex.
package server

import (
	"maps"
	"net"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The tests in this file read the package-wide compileBusCalls counter, so none
// of them calls t.Parallel: a sequential top-level test runs alone.

func roleGraphPath(name string) string {
	return "/" + disseminationTestNamespace + "/entry/" + name
}

func roleGraphRegistration(claims ...string) *plugin.PluginRegistration {
	return &plugin.PluginRegistration{
		Done:          true,
		Claims:        claims,
		Dissemination: []rpc.DisseminationDecl{disseminationTestDeclaration()},
		Sends:         disseminationTestSends(),
		Receives:      disseminationTestReceives(),
	}
}

// roleGraphServer publishes peers through the production SetDeliveryGraph, with
// one running process per registration and busCfg as the central bus section.
func roleGraphServer(t *testing.T, busCfg plugin.BusConfig, peers []busgraph.DeliveryPeer, registrations map[string]*plugin.PluginRegistration) *Server {
	t.Helper()
	srv := &Server{config: &ServerConfig{}}
	manager := process.NewProcessManager(nil)
	for _, name := range slices.Sorted(maps.Keys(registrations)) {
		proc := process.NewProcess(plugin.PluginConfig{Name: name})
		proc.SetRegistration(registrations[name])
		require.NoError(t, manager.Add(name, proc))
	}
	srv.procManager.Store(manager)
	srv.SetBusConfig(busCfg)
	require.NoError(t, srv.SetDeliveryGraph(disseminationTestNamespace, peers))
	return srv
}

func roleGraphStaticPeers(n int) []busgraph.DeliveryPeer {
	peers := make([]busgraph.DeliveryPeer, 0, n)
	var tb textbuf.Buffer
	for i := range n {
		name := tb.Reset().Str("p").Int(int64(i)).String()
		addr := tb.Reset().Str("192.0.2.").Int(int64(i + 1)).String()
		peers = append(peers, busgraph.DeliveryPeer{Addr: addr, Name: name, Path: roleGraphPath(name)})
	}
	return peers
}

// isolatedRoleAnswer is the per-call rebuild the role graph replaces: peer
// compiled as "destination" beside every other published node, from the
// server's current bus configuration and endpoint declarations.
func isolatedRoleAnswer(srv *Server, peer busgraph.DeliveryPeer) (busgraph.DisseminationOwner, busgraph.PeerRIBState, error) { //nolint:gocritic // hugeParam: test helper takes the destination as the API does
	published := srv.DeliveryGraph()
	busCfg := srv.BusConfig()
	peer.SourceOnly = false
	endpoints := srv.collectBusEndpointInputs(published.Namespace(), busCfg)
	return srv.resolveIsolatedDisseminationOwner(published, published.Namespace(), &peer, disseminationTestRole, busCfg, endpoints)
}

// requireIsolatedAnswer requires that peer takes the shared role graph exactly
// when shared says so, then resolves it through the server and through the
// isolated rebuild and requires both answers to be the same, refusal included.
func requireIsolatedAnswer(t *testing.T, srv *Server, peer busgraph.DeliveryPeer, shared bool) (busgraph.DisseminationOwner, busgraph.PeerRIBState, error) { //nolint:gocritic // hugeParam: test helper takes the destination as the API does
	t.Helper()
	require.Equal(t, shared, srv.DeliveryGraph().HoldsNode(&peer), "%s takes the shared role graph", peer.Path)
	owner, rib, err := srv.ResolveDisseminationOwnerWithRIB(peer, disseminationTestRole)
	isoOwner, isoRIB, isoErr := isolatedRoleAnswer(srv, peer)
	require.Equal(t, isoOwner, owner, "owner of %s", peer.Path)
	require.Equal(t, isoRIB, rib, "rib state of %s", peer.Path)
	if isoErr == nil {
		require.NoError(t, err, "refusal of %s", peer.Path)
	} else {
		require.EqualError(t, err, isoErr.Error(), "refusal of %s", peer.Path)
	}
	return owner, rib, err
}

// TestDisseminationRoleGraphCompilesOncePerGeneration proves that every
// published peer's resolution reads one shared role graph.
//
// VALIDATES: N ResolveDisseminationOwnerWithRIB calls for N published static
// peers of one input generation run one compile, and a second round runs none.
// PREVENTS: each session reaching Established compiling the whole bus again.
func TestDisseminationRoleGraphCompilesOncePerGeneration(t *testing.T) {
	peers := roleGraphStaticPeers(16)
	srv := roleGraphServer(t, plugin.BusConfig{}, peers, map[string]*plugin.PluginRegistration{"ordinary": roleGraphRegistration()})

	before := busgraph.CompileBusCalls()
	for round := range 2 {
		for _, peer := range peers {
			owner, _, err := srv.ResolveDisseminationOwnerWithRIB(peer, disseminationTestRole)
			require.NoError(t, err)
			require.Equal(t, "ordinary", owner.Name(), "round %d peer %s", round, peer.Name)
		}
	}
	require.Equal(t, uint64(1), busgraph.CompileBusCalls()-before, "32 resolutions of one generation compile once")
}

// TestDisseminationRoleGraphSharesOneCompileAcrossConcurrentCallers proves that
// sessions coming up together wait on one compile rather than each running one.
//
// VALIDATES: concurrent resolutions of published peers run one compile, and each
// gets the expected owner. Run under -race.
// PREVENTS: N sessions reaching Established together running N full compiles.
func TestDisseminationRoleGraphSharesOneCompileAcrossConcurrentCallers(t *testing.T) {
	peers := roleGraphStaticPeers(32)
	srv := roleGraphServer(t, plugin.BusConfig{}, peers, map[string]*plugin.PluginRegistration{"ordinary": roleGraphRegistration()})

	start := make(chan struct{})
	owners := make([]busgraph.DisseminationOwner, len(peers))
	errs := make([]error, len(peers))
	var wg sync.WaitGroup
	before := busgraph.CompileBusCalls()
	for i := range peers {
		wg.Go(func() {
			<-start
			owners[i], _, errs[i] = srv.ResolveDisseminationOwnerWithRIB(peers[i], disseminationTestRole)
		})
	}
	close(start)
	wg.Wait()
	require.Equal(t, uint64(1), busgraph.CompileBusCalls()-before, "concurrent sessions share one compile")
	for i := range peers {
		require.NoError(t, errs[i])
		require.Equal(t, "ordinary", owners[i].Name(), "peer %s", peers[i].Name)
	}
}

// TestDisseminationRoleGraphBoundsCompilesAcrossARepublish proves that a
// republish during concurrent resolutions costs one compile per generation.
//
// VALIDATES: callers that read the graph before the swap reuse the first
// generation's role graph, callers that read it after share one compile of the
// second, and the compiles stay within the republish's own plus one. Run under
// -race.
// PREVENTS: a republish making callers ping-pong the shared entry, or wait
// behind a compile of a key they do not hold.
func TestDisseminationRoleGraphBoundsCompilesAcrossARepublish(t *testing.T) {
	peers := roleGraphStaticPeers(16)
	srv := roleGraphServer(t, plugin.BusConfig{}, peers, map[string]*plugin.PluginRegistration{"ordinary": roleGraphRegistration()})

	before := busgraph.CompileBusCalls()
	require.NoError(t, srv.SetDeliveryGraph(disseminationTestNamespace, peers))
	republishCost := busgraph.CompileBusCalls() - before
	_, _, err := srv.ResolveDisseminationOwnerWithRIB(peers[0], disseminationTestRole)
	require.NoError(t, err)

	start := make(chan struct{})
	owners := make([][]busgraph.DisseminationOwner, len(peers))
	errs := make([]error, len(peers))
	var wg sync.WaitGroup
	before = busgraph.CompileBusCalls()
	for i := range peers {
		wg.Go(func() {
			<-start
			for range 4 {
				owner, _, resolveErr := srv.ResolveDisseminationOwnerWithRIB(peers[i], disseminationTestRole)
				if resolveErr != nil {
					errs[i] = resolveErr
					return
				}
				owners[i] = append(owners[i], owner)
			}
		})
	}
	close(start)
	require.NoError(t, srv.SetDeliveryGraph(disseminationTestNamespace, peers))
	wg.Wait()
	require.LessOrEqual(t, busgraph.CompileBusCalls()-before, republishCost+1, "the republish, then one compile of its generation")
	for i := range peers {
		require.NoError(t, errs[i])
		for _, owner := range owners[i] {
			require.Equal(t, "ordinary", owner.Name(), "peer %s", peers[i].Name)
		}
	}

	// The resolutions above may all finish before the republish lands, so the
	// live generation's role graph may not be compiled yet: the first pass
	// compiles it at most once, and the second pass shares it.
	before = busgraph.CompileBusCalls()
	for _, peer := range peers {
		_, _, err := srv.ResolveDisseminationOwnerWithRIB(peer, disseminationTestRole)
		require.NoError(t, err)
	}
	require.LessOrEqual(t, busgraph.CompileBusCalls()-before, uint64(1), "the live generation compiles its role graph once")
	before = busgraph.CompileBusCalls()
	for _, peer := range peers {
		_, _, err := srv.ResolveDisseminationOwnerWithRIB(peer, disseminationTestRole)
		require.NoError(t, err)
	}
	require.Equal(t, uint64(0), busgraph.CompileBusCalls()-before, "the live generation's role graph is the shared one")
}

// TestDisseminationRoleGraphMatchesIsolatedBuild proves the shared graph gives
// each destination the answer its isolated rebuild gives.
//
// VALIDATES: each destination takes the shared graph where expected, and its
// owner, RIB state and refusal equal the isolated rebuild for peers sharing an
// address on different ports (both as published and as the reactor builds
// them), a source-only template that alone supplies the source grant,
// `rib { to disable; }`, `rib { from disable; }`, an explicit role claimant,
// group siblings inheriting their group's bus block, a run-time-created peer
// whose creator holds its send grant, a claimant scoped by session facts, and a
// nameless destination with two ordinary owners.
// PREVENTS: a cached graph that merges same-address peers, drops a template,
// loses an inherited or created grant, or changes what any resolution answers.
func TestDisseminationRoleGraphMatchesIsolatedBuild(t *testing.T) {
	ordinary := map[string]*plugin.PluginRegistration{"ordinary": roleGraphRegistration()}

	t.Run("same address on different ports, one claimed", func(t *testing.T) {
		a1 := busgraph.DeliveryPeer{Addr: "192.0.2.9", Name: "a1", Path: roleGraphPath("a1")}
		a2 := busgraph.DeliveryPeer{Addr: "192.0.2.9", Name: "a2", Path: roleGraphPath("a2")}
		busCfg := plugin.BusConfig{Endpoints: map[string]plugin.BusBlock{
			"claimant": {Send: plugin.BusDirectionBlock{TargetsPresent: true, Targets: []string{a2.Path}}},
		}}
		srv := roleGraphServer(t, busCfg, []busgraph.DeliveryPeer{a1, a2}, map[string]*plugin.PluginRegistration{
			"ordinary": roleGraphRegistration(),
			"claimant": roleGraphRegistration(disseminationTestRole),
		})
		owner, _, err := requireIsolatedAnswer(t, srv, a1, true)
		require.NoError(t, err)
		require.Equal(t, "ordinary", owner.Name(), "the claimant cannot send to a1")
		require.False(t, owner.Explicit())
		owner, _, err = requireIsolatedAnswer(t, srv, a2, true)
		require.NoError(t, err)
		require.Equal(t, "claimant", owner.Name(), "a2 keeps its own node beside a1 at the same address")
		require.True(t, owner.Explicit())

		// The reactor builds each session's destination with its address path
		// as a secondary path, while dedupSecondaryPaths strips that path from
		// both published nodes because they share it. Such a destination is not
		// its published node, so it compiles alone, and still answers the same.
		secondary := "/" + disseminationTestNamespace + "/ip/192.0.2.9"
		a1Session := a1
		a1Session.SecondaryPaths = []string{secondary}
		a2Session := a2
		a2Session.SecondaryPaths = []string{secondary}
		owner, _, err = requireIsolatedAnswer(t, srv, a1Session, false)
		require.NoError(t, err)
		require.Equal(t, "ordinary", owner.Name())
		owner, _, err = requireIsolatedAnswer(t, srv, a2Session, false)
		require.NoError(t, err)
		require.Equal(t, "claimant", owner.Name())
	})

	t.Run("source-only template supplies the source, rib to disable", func(t *testing.T) {
		p1 := busgraph.DeliveryPeer{Addr: "192.0.2.1", Name: "p1", Path: roleGraphPath("p1")}
		template := busgraph.DeliveryPeer{Addr: "dynamic-group:dyn", Name: "dyn", Path: roleGraphPath("dyn"), SourceOnly: true}
		busCfg := plugin.BusConfig{Participants: map[string]plugin.BusParticipantOverride{
			p1.Path: {
				Path:   p1.Path,
				Source: "bus > participant " + p1.Path,
				Block:  plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}},
			},
		}}
		srv := roleGraphServer(t, busCfg, []busgraph.DeliveryPeer{p1, template}, ordinary)
		owner, rib, err := requireIsolatedAnswer(t, srv, p1, true)
		require.NoError(t, err)
		require.Equal(t, "ordinary", owner.Name(), "p1 is no ordinary source; the template is")
		require.Equal(t, busgraph.PeerRIBState{ToDisabled: true}, rib)

		alone := roleGraphServer(t, busCfg, []busgraph.DeliveryPeer{p1}, ordinary)
		owner, _, err = requireIsolatedAnswer(t, alone, p1, true)
		require.NoError(t, err)
		require.False(t, owner.IsSet(), "without the template nothing supplies the source grant")
	})

	t.Run("rib from disable", func(t *testing.T) {
		p1 := busgraph.DeliveryPeer{Addr: "192.0.2.1", Name: "p1", Path: roleGraphPath("p1")}
		rf := busgraph.DeliveryPeer{
			Addr: "192.0.2.3", Name: "rf", Path: roleGraphPath("rf"),
			Bus: plugin.BusBlock{RIB: plugin.BusRIBConfig{From: plugin.BusRIBDisable}},
		}
		srv := roleGraphServer(t, plugin.BusConfig{}, []busgraph.DeliveryPeer{p1, rf}, ordinary)
		owner, rib, err := requireIsolatedAnswer(t, srv, rf, true)
		require.NoError(t, err)
		require.False(t, owner.IsSet(), "rib from disable removes the ordinary owner")
		require.Equal(t, busgraph.PeerRIBState{FromDisabled: true}, rib)
		owner, rib, err = requireIsolatedAnswer(t, srv, p1, true)
		require.NoError(t, err)
		require.Equal(t, "ordinary", owner.Name())
		require.Equal(t, busgraph.PeerRIBState{}, rib)
	})

	t.Run("group siblings inherit the group bus block", func(t *testing.T) {
		group := "/" + disseminationTestNamespace + "/group/g"
		groupBus := plugin.BusBlock{RIB: plugin.BusRIBConfig{From: plugin.BusRIBDisable}}
		member := func(name string) busgraph.DeliveryPeer {
			return busgraph.DeliveryPeer{
				Addr: "192.0.2." + name[1:], Name: name, Path: group + "/peer/" + name, ParentPath: group,
				ParentBus: groupBus, ParentBusSource: group + " > bus",
			}
		}
		g1, g2 := member("g1"), member("g2")
		p1 := busgraph.DeliveryPeer{Addr: "192.0.2.10", Name: "p1", Path: roleGraphPath("p1")}
		srv := roleGraphServer(t, plugin.BusConfig{}, []busgraph.DeliveryPeer{g1, g2, p1}, ordinary)
		for _, sibling := range []busgraph.DeliveryPeer{g1, g2} {
			owner, rib, err := requireIsolatedAnswer(t, srv, sibling, true)
			require.NoError(t, err)
			require.True(t, rib.FromDisabled, "%s inherits its group's rib from disable", sibling.Name)
			require.False(t, owner.IsSet(), "%s: rib from disable removes the ordinary owner", sibling.Name)
		}
		owner, _, err := requireIsolatedAnswer(t, srv, p1, true)
		require.NoError(t, err)
		require.Equal(t, "ordinary", owner.Name(), "the group's block stays on its members")
	})

	t.Run("run-time-created peer", func(t *testing.T) {
		created := busgraph.DeliveryPeer{
			Addr: "192.0.2.20", Name: "created", Path: roleGraphPath("created"),
			CreatedBy: "ordinary", GrantedEndpoints: []string{"ordinary"},
		}
		plain := busgraph.DeliveryPeer{Addr: "192.0.2.21", Name: "plain", Path: roleGraphPath("plain")}
		busCfg := plugin.BusConfig{Endpoints: map[string]plugin.BusBlock{
			"ordinary": {Send: plugin.BusDirectionBlock{TargetsPresent: true, TargetsNone: true}},
		}}
		srv := roleGraphServer(t, busCfg, []busgraph.DeliveryPeer{created, plain}, ordinary)
		owner, _, err := requireIsolatedAnswer(t, srv, created, true)
		require.NoError(t, err)
		require.Equal(t, "ordinary", owner.Name(), "the creator's grant lets it send to the peer it created")
		owner, _, err = requireIsolatedAnswer(t, srv, plain, true)
		require.NoError(t, err)
		require.False(t, owner.IsSet(), "send to none leaves the creator no grant on another peer")
	})

	t.Run("claimant scoped by session facts", func(t *testing.T) {
		snapshot := registry.Snapshot()
		t.Cleanup(func() { registry.Restore(snapshot) })
		require.NoError(t, registry.Register(registry.Registration{
			Name: "scoped", RunEngine: func(net.Conn) int { return 0 }, CLIHandler: func([]string) int { return 0 },
			Claims: []string{disseminationTestRole}, Dissemination: []rpc.DisseminationDecl{disseminationTestDeclaration()},
			ClaimSessionScope: []rpc.FilterSessionFact{{Fact: "rs-client", Values: []string{"true"}}},
			Sends:             disseminationTestSends(), Receives: disseminationTestReceives(),
		}))
		rs := busgraph.DeliveryPeer{Addr: "192.0.2.30", Name: "rs", Path: roleGraphPath("rs"), SessionFacts: map[string]string{"rs-client": "true"}}
		plain := busgraph.DeliveryPeer{Addr: "192.0.2.31", Name: "plain", Path: roleGraphPath("plain"), SessionFacts: map[string]string{"rs-client": "false"}}
		srv := roleGraphServer(t, plugin.BusConfig{}, []busgraph.DeliveryPeer{rs, plain}, map[string]*plugin.PluginRegistration{
			"ordinary": roleGraphRegistration(),
			"scoped":   roleGraphRegistration(disseminationTestRole),
		})
		owner, _, err := requireIsolatedAnswer(t, srv, rs, true)
		require.NoError(t, err)
		require.Equal(t, "scoped", owner.Name(), "the claim covers a route-server client")
		require.True(t, owner.Explicit())
		owner, _, err = requireIsolatedAnswer(t, srv, plain, true)
		require.NoError(t, err)
		require.Equal(t, "ordinary", owner.Name(), "the claim's session scope leaves other peers to ordinary output")
	})

	t.Run("refusal for a nameless destination", func(t *testing.T) {
		nameless := busgraph.DeliveryPeer{Addr: "192.0.2.4", Path: roleGraphPath("nameless")}
		srv := roleGraphServer(t, plugin.BusConfig{}, []busgraph.DeliveryPeer{nameless}, map[string]*plugin.PluginRegistration{
			"left":  roleGraphRegistration(),
			"right": roleGraphRegistration(),
		})
		owner, _, err := requireIsolatedAnswer(t, srv, nameless, true)
		require.Error(t, err, "two ordinary owners are refused")
		require.False(t, owner.IsSet())
		require.ErrorContains(t, err, nameless.Path, "a nameless peer is named by its path, never by a graph label")
		require.ErrorContains(t, err, "left")
		require.ErrorContains(t, err, "right")
	})
}

// TestDisseminationRoleGraphRecompilesOnceOnEachInputChange proves the shared
// graph follows every input of the isolated rebuild.
//
// VALIDATES: a central bus configuration change, an endpoint declaration change
// without a republish, and a graph republish each cost exactly one new compile
// for all published peers, and the new answer reflects the change.
// PREVENTS: a stale role graph answering from inputs that have changed.
func TestDisseminationRoleGraphRecompilesOnceOnEachInputChange(t *testing.T) {
	peers := roleGraphStaticPeers(8)
	srv := roleGraphServer(t, plugin.BusConfig{}, peers, map[string]*plugin.PluginRegistration{"ordinary": roleGraphRegistration()})
	resolveAll := func(t *testing.T) []busgraph.DisseminationOwner {
		t.Helper()
		owners := make([]busgraph.DisseminationOwner, 0, len(peers))
		for _, peer := range peers {
			owner, _, err := requireIsolatedAnswer(t, srv, peer, true)
			require.NoError(t, err)
			owners = append(owners, owner)
		}
		return owners
	}
	resolved := func(t *testing.T) uint64 {
		t.Helper()
		before := busgraph.CompileBusCalls()
		for _, peer := range peers {
			_, _, err := srv.ResolveDisseminationOwnerWithRIB(peer, disseminationTestRole)
			require.NoError(t, err)
		}
		return busgraph.CompileBusCalls() - before
	}
	require.Equal(t, uint64(1), resolved(t), "first generation")
	require.Equal(t, uint64(0), resolved(t), "unchanged generation")

	srv.SetBusConfig(plugin.BusConfig{Participants: map[string]plugin.BusParticipantOverride{
		peers[0].Path: {
			Path:   peers[0].Path,
			Source: "bus > participant " + peers[0].Path,
			Block:  plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}},
		},
	}})
	require.Equal(t, uint64(1), resolved(t), "bus configuration change")
	_, rib, err := srv.ResolveDisseminationOwnerWithRIB(peers[0], disseminationTestRole)
	require.NoError(t, err)
	require.Equal(t, busgraph.PeerRIBState{ToDisabled: true}, rib, "the new bus configuration is the one answered from")

	srv.procManager.Load().Get("ordinary").SetRegistration(roleGraphRegistration(disseminationTestRole))
	require.Equal(t, uint64(1), resolved(t), "declaration change without a republish")
	for _, owner := range resolveAll(t) {
		require.True(t, owner.Explicit(), "the new declaration claims the role")
	}

	require.NoError(t, srv.SetDeliveryGraph(disseminationTestNamespace, peers))
	require.Equal(t, uint64(1), resolved(t), "graph republish")
}

// TestDisseminationRoleGraphFallsBackForUnpublishedDestination proves that a
// destination which is not exactly one published node keeps its isolated build.
//
// VALIDATES: a destination absent from the published set, one whose settings
// differ from its published node, a source-only template and a pathless peer
// each compile their own graph and answer from their own settings, while the
// shared graph stays in place for published peers.
// PREVENTS: answering a reload candidate or an unpublished dynamic peer from a
// published node that is not it.
func TestDisseminationRoleGraphFallsBackForUnpublishedDestination(t *testing.T) {
	peers := roleGraphStaticPeers(4)
	template := busgraph.DeliveryPeer{Addr: "dynamic-group:dyn", Name: "dyn", Path: roleGraphPath("dyn"), SourceOnly: true}
	srv := roleGraphServer(t, plugin.BusConfig{}, append(slices.Clone(peers), template), map[string]*plugin.PluginRegistration{"ordinary": roleGraphRegistration()})
	_, _, err := srv.ResolveDisseminationOwnerWithRIB(peers[0], disseminationTestRole)
	require.NoError(t, err)

	changed := peers[1]
	changed.Bus = plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}}
	cases := []struct {
		name string
		peer busgraph.DeliveryPeer
	}{
		{"absent", busgraph.DeliveryPeer{Addr: "192.0.2.200", Name: "new", Path: roleGraphPath("new")}},
		{"settings differ", changed},
		{"source-only template", template},
		{"no path", busgraph.DeliveryPeer{Addr: "192.0.2.201", Name: "pathless"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.False(t, srv.DeliveryGraph().HoldsNode(&tc.peer), "not exactly one published node")
			before := busgraph.CompileBusCalls()
			owner, rib, err := srv.ResolveDisseminationOwnerWithRIB(tc.peer, disseminationTestRole)
			require.Equal(t, uint64(1), busgraph.CompileBusCalls()-before, "an isolated build of its own")
			require.NoError(t, err)
			require.Equal(t, "ordinary", owner.Name())
			isoOwner, isoRIB, isoErr := isolatedRoleAnswer(srv, tc.peer)
			require.NoError(t, isoErr)
			require.Equal(t, isoOwner, owner)
			require.Equal(t, isoRIB, rib)
		})
	}
	_, rib, err := srv.ResolveDisseminationOwnerWithRIB(changed, disseminationTestRole)
	require.NoError(t, err)
	require.Equal(t, busgraph.PeerRIBState{ToDisabled: true}, rib, "the changed settings are answered, not the published node's")

	before := busgraph.CompileBusCalls()
	_, _, err = srv.ResolveDisseminationOwnerWithRIB(peers[2], disseminationTestRole)
	require.NoError(t, err)
	require.Equal(t, uint64(0), busgraph.CompileBusCalls()-before, "the shared graph outlives the isolated builds")
}

// TestDeliveryGraphHoldsNodeNilGuards proves HoldsNode returns false for a nil
// receiver or nil peer argument without panicking, matching sibling
// *DeliveryGraph methods.
//
// VALIDATES: (*DeliveryGraph).HoldsNode guards nil receiver and nil peer.
// PREVENTS: a nil-pointer dereference when a caller queries an unpublished graph
// or a nil peer descriptor.
func TestDeliveryGraphHoldsNodeNilGuards(t *testing.T) {
	peers := roleGraphStaticPeers(1)
	srv := roleGraphServer(t, plugin.BusConfig{}, peers, map[string]*plugin.PluginRegistration{"ordinary": roleGraphRegistration()})

	var nilGraph *busgraph.DeliveryGraph
	require.False(t, nilGraph.HoldsNode(&peers[0]))
	require.False(t, nilGraph.HoldsNode(nil))
	require.False(t, srv.DeliveryGraph().HoldsNode(nil))
	require.True(t, srv.DeliveryGraph().HoldsNode(&peers[0]))
}
