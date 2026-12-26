// Design: docs/architecture/api/architecture.md -- compiled bus RIB exchange filters, dissemination opt-out, reload refusal, peer-creation grants, and runtime exit disposition.
// Related: ../busgraph/bus_filter_rib.go -- RIB compilation, ordinary-dissemination filtering, and extra send targets.
// Related: dissemination.go -- owner resolution with rib from disable and source-only templates.
// Related: ../busgraph/dissemination_validate.go -- validator opt-out for rib to disable.
// Related: reload_declarations.go -- RefuseChangedEndpointRIBTo.
// Related: dispatch_exit_disposition.go -- opSetExitDisposition.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func ribOrdinaryEndpointInput(name string, block plugin.BusBlock) busgraph.BusParticipantInput {
	in := disseminationEndpointInput(name, block)
	in.Dissemination = []rpc.DisseminationDecl{disseminationTestDeclaration()}
	in.DisseminationExplicit = true
	return in
}

func ribExplicitEndpointInput(name string, block plugin.BusBlock) busgraph.BusParticipantInput {
	in := disseminationEndpointInput(name, block)
	in.Dissemination = []rpc.DisseminationDecl{disseminationTestDeclaration()}
	in.Claims = []string{disseminationTestRole}
	in.DisseminationExplicit = true
	return in
}

// TestRIBBlockCompilesIntoParticipantFilter verifies that endpoint and central
// participant `rib` blocks compile into CompiledParticipantFilter, enforce peer
// `rib to disable` against only the ordinary dissemination role holder, and
// enforce endpoint `rib from disable` against messages sent by that role holder.
//
// VALIDATES: AC-17, AC-18, AC-19 (filter compilation), design items 2 & 3.
// PREVENTS: peer `rib to disable` cutting scripts or explicit claimants, or
// endpoint `rib from disable` cutting peer updates instead of RIB output.
func TestRIBBlockCompilesIntoParticipantFilter(t *testing.T) {
	p1Addr := netip.MustParseAddr("192.0.2.10")
	p2Addr := netip.MustParseAddr("192.0.2.11")
	p1Path := "/" + disseminationTestNamespace + "/entry/p1"
	p2Path := "/" + disseminationTestNamespace + "/entry/p2"
	p1Sec := "/" + disseminationTestNamespace + "/ip/" + p1Addr.String()
	p2Sec := "/" + disseminationTestNamespace + "/ip/" + p2Addr.String()

	busCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"script-direct": {
				RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable},
			},
			"script-no-rib-from": {
				RIB: plugin.BusRIBConfig{From: plugin.BusRIBDisable},
			},
		},
		Participants: map[string]plugin.BusParticipantOverride{
			p1Path: {
				Path:   p1Path,
				Source: "bus > participant " + p1Path,
				Block: plugin.BusBlock{
					RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable},
				},
			},
		},
	}

	ordinary := ribOrdinaryEndpointInput("ordinary-rib", plugin.BusBlock{})
	explicit := ribExplicitEndpointInput("explicit-rs", plugin.BusBlock{})
	scriptDirect := busgraph.BusParticipantInput{
		Path:                  plugin.EndpointPath("script-direct"),
		EndpointName:          "script-direct",
		Sends:                 disseminationTestSends(),
		Receives:              disseminationTestReceives(),
		DisseminationExplicit: true,
	}
	scriptNoFrom := busgraph.BusParticipantInput{
		Path:                  plugin.EndpointPath("script-no-rib-from"),
		EndpointName:          "script-no-rib-from",
		Sends:                 disseminationTestSends(),
		Receives:              disseminationTestReceives(),
		DisseminationExplicit: true,
	}

	graph, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
		{Addr: p1Addr.String(), Name: "p1", Path: p1Path, SecondaryPaths: []string{p1Sec}},
		{Addr: p2Addr.String(), Name: "p2", Path: p2Path, SecondaryPaths: []string{p2Sec}},
	}, busCfg, []busgraph.BusParticipantInput{ordinary, explicit, scriptDirect, scriptNoFrom})
	require.NoError(t, err)
	compiled := graph.Compiled()
	require.NotNil(t, compiled)

	// Compiled RIB helpers agree on CompiledBus and DeliveryGraph.
	assert.True(t, graph.SenderRIBToDisabled("script-direct"))
	assert.True(t, compiled.SenderRIBToDisabled("script-direct"))
	assert.False(t, graph.SenderRIBToDisabled("script-no-rib-from"))
	assert.True(t, compiled.EndpointFilter("script-no-rib-from").RIBFromDisabled())
	assert.False(t, compiled.EndpointFilter("ordinary-rib").RIBToDisabled())
	assert.False(t, compiled.EndpointFilter("ordinary-rib").RIBFromDisabled())

	assert.True(t, graph.PeerRIBToDisabled(p1Addr))
	assert.True(t, compiled.PeerRIBToDisabled(p1Addr))
	assert.False(t, graph.PeerRIBFromDisabled(p1Addr))
	assert.False(t, graph.PeerRIBToDisabled(p2Addr))
	assert.False(t, compiled.PeerRIBToDisabled(p2Addr))

	nsID := events.LookupNamespaceID(disseminationTestNamespace)
	updateET := events.LookupEventTypeID("update")
	stateET := events.LookupEventTypeID("state")

	// Peer p1 has `rib to disable`: ordinary-rib loses update-received from p1,
	// keeps state and update-sent from p1, while explicit-rs and scripts keep update-received.
	p1RecvUpdate := graph.Receivers(nsID, updateET, events.DirReceived, p1Addr.String())
	assert.NotContains(t, p1RecvUpdate, "ordinary-rib", "rib to disable must cut ordinary role holder's update-received")
	assert.Contains(t, p1RecvUpdate, "explicit-rs", "rib to disable must not cut explicit role claimant")
	assert.Contains(t, p1RecvUpdate, "script-direct", "rib to disable must not cut subscribed scripts")
	assert.Contains(t, p1RecvUpdate, "script-no-rib-from", "rib from disable on script must still receive peer updates")

	p1SentUpdate := graph.Receivers(nsID, updateET, events.DirSent, p1Addr.String())
	assert.Contains(t, p1SentUpdate, "ordinary-rib", "rib to disable must preserve ordinary role holder's update-sent")

	p1State := graph.Receivers(nsID, stateET, events.DirReceived, p1Addr.String())
	assert.Contains(t, p1State, "ordinary-rib", "rib to disable must preserve ordinary role holder's state reception")

	// Peer p2 has no rib block: ordinary-rib still receives update-received from p2.
	p2RecvUpdate := graph.Receivers(nsID, updateET, events.DirReceived, p2Addr.String())
	assert.Contains(t, p2RecvUpdate, "ordinary-rib")

	// AC-18: script-no-rib-from has `rib from disable`: receives nothing from
	// ordinary-rib, while still receiving from peers and explicit-rs.
	ribToNoFrom, _ := compiled.MaySend(plugin.EndpointPath("ordinary-rib"), disseminationMsg("update"), plugin.EndpointPath("script-no-rib-from"))
	assert.False(t, ribToNoFrom, "rib from disable must block messages whose sender is the ordinary role holder")
	ribToDirect, _ := compiled.MaySend(plugin.EndpointPath("ordinary-rib"), disseminationMsg("update"), plugin.EndpointPath("script-direct"))
	assert.True(t, ribToDirect, "endpoint with rib from enable still receives from ordinary role holder")
	rsToNoFrom, _ := compiled.MaySend(plugin.EndpointPath("explicit-rs"), disseminationMsg("update"), plugin.EndpointPath("script-no-rib-from"))
	assert.True(t, rsToNoFrom, "rib from disable must not block explicit role claimants")

	// Same-rank RIB conflict is refused with *opererr.Error (Refusal 6).
	_, conflictErr := busgraph.CompileBus(busgraph.NewTagInterner(), []busgraph.BusParticipantInput{
		{
			Path:         plugin.EndpointPath("conflict-ep"),
			EndpointName: "conflict-ep",
			OwnBlock:     plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}},
			OwnSource:    "bus > endpoint conflict-ep",
			BusSideBlock: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBEnable}},
		},
	})
	require.Error(t, conflictErr)
	_, isOper := errors.AsType[*opererr.Error](conflictErr)
	assert.True(t, isOper, "same-rank RIB conflict must return *opererr.Error")
}

// TestOwnerResolutionAnswersNoneForRIBFromDisabledPeer verifies that a peer
// with `rib from disable` resolves no ordinary owner while keeping an explicit
// owner, and that SourceOnly dynamic-group template nodes supply sources to
// owner resolution without becoming delivery targets.
//
// VALIDATES: design items 2, 6, 8; AC-25.
// PREVENTS: ordinary owner resolving on a `rib from disable` peer, or live
// owner resolution disagreeing with load resolution over dynamic group templates.
func TestOwnerResolutionAnswersNoneForRIBFromDisabledPeer(t *testing.T) {
	p1Path := "/" + disseminationTestNamespace + "/entry/p1"
	p2Path := "/" + disseminationTestNamespace + "/entry/p2"
	tmplPath := "/" + disseminationTestNamespace + "/group/dyn"

	busCfg := plugin.BusConfig{
		Participants: map[string]plugin.BusParticipantOverride{
			p2Path: {
				Path:   p2Path,
				Source: "bus > participant " + p2Path,
				Block: plugin.BusBlock{
					RIB: plugin.BusRIBConfig{From: plugin.BusRIBDisable},
				},
			},
		},
	}

	ordinary := ribOrdinaryEndpointInput("ordinary", plugin.BusBlock{})
	explicit := ribExplicitEndpointInput("explicit-rs", plugin.BusBlock{
		Send: plugin.BusDirectionBlock{TargetsPresent: true, Targets: []string{p2Path}},
	})
	peers := []busgraph.DeliveryPeer{
		{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
		{Addr: "192.0.2.2", Name: "p2", Path: p2Path},
	}

	graph, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, peers, busCfg, []busgraph.BusParticipantInput{ordinary, explicit})
	require.NoError(t, err)

	// Ordinary only: p1 gets ordinary, p2 (rib from disable) gets none.
	onlyOrdinary := []busgraph.DisseminationProcess{disseminationTestProcess("ordinary", false)}
	ownerP1, err := graph.ResolveDisseminationOwner("192.0.2.1", disseminationTestRole, onlyOrdinary)
	require.NoError(t, err)
	assert.Equal(t, "ordinary", ownerP1.Name())
	assert.False(t, ownerP1.Explicit())

	ownerP2, err := graph.ResolveDisseminationOwner("192.0.2.2", disseminationTestRole, onlyOrdinary)
	require.NoError(t, err)
	assert.False(t, ownerP2.IsSet(), "peer with rib from disable must resolve no ordinary owner")
	assert.Equal(t, busgraph.PeerRIBState{FromDisabled: true, ToDisabled: false}, graph.PeerRIBState("192.0.2.2"))

	// With explicit claimant covering p2: explicit owner is preserved despite rib from disable.
	both := []busgraph.DisseminationProcess{
		disseminationTestProcess("ordinary", false),
		disseminationTestProcess("explicit-rs", true),
	}
	ownerP2Explicit, err := graph.ResolveDisseminationOwner("192.0.2.2", disseminationTestRole, both)
	require.NoError(t, err)
	assert.True(t, ownerP2Explicit.IsSet())
	assert.Equal(t, "explicit-rs", ownerP2Explicit.Name())
	assert.True(t, ownerP2Explicit.Explicit())

	// Design item 8: SourceOnly template node acts as a source for owner
	// resolution (both ResolveDisseminationOwner and Server.ResolveDisseminationOwnerWithRIB)
	// without becoming a live delivery target.
	migratedWithTemplateBus := plugin.BusConfig{
		Participants: map[string]plugin.BusParticipantOverride{
			p1Path: {
				Path:   p1Path,
				Source: "bus > participant " + p1Path,
				Block:  plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}},
			},
		},
	}
	peersWithTemplate := []busgraph.DeliveryPeer{
		{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
		{Addr: "dynamic-group:dyn", Name: "dyn", Path: tmplPath, SourceOnly: true},
	}
	tmplGraph, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, peersWithTemplate, migratedWithTemplateBus, []busgraph.BusParticipantInput{ordinary})
	require.NoError(t, err)

	assert.Equal(t, 1, tmplGraph.Len(), "SourceOnly template must not count as a live peer")
	assert.Len(t, tmplGraph.Inspect(), 1, "SourceOnly template must not appear in live Inspect")
	maySendTmpl, _ := tmplGraph.Compiled().MaySend(plugin.EndpointPath("ordinary"), disseminationMsg("update"), tmplPath)
	assert.False(t, maySendTmpl, "SourceOnly template must never be a delivery target")
	require.NoError(t, tmplGraph.ValidateDisseminationBindings(onlyOrdinary))

	ownerViaTemplate, err := tmplGraph.ResolveDisseminationOwner("192.0.2.1", disseminationTestRole, onlyOrdinary)
	require.NoError(t, err)
	assert.Equal(t, "ordinary", ownerViaTemplate.Name(), "SourceOnly template without rib to disable must supply a source")

	// Verify Server.ResolveDisseminationOwnerWithRIB preserves SourceOnly template nodes.
	srv := &Server{config: &ServerConfig{}}
	pm := process.NewProcessManager(nil)
	ordProc := process.NewProcess(plugin.PluginConfig{Name: "ordinary"})
	ordProc.SetRegistration(&plugin.PluginRegistration{
		Done:          true,
		Dissemination: []rpc.DisseminationDecl{disseminationTestDeclaration()},
		Sends:         disseminationTestSends(),
		Receives:      disseminationTestReceives(),
	})
	require.NoError(t, pm.Add("ordinary", ordProc))
	srv.procManager.Store(pm)
	srv.SetBusConfig(migratedWithTemplateBus)
	require.NoError(t, srv.SetDeliveryGraph(disseminationTestNamespace, peersWithTemplate))

	liveOwner, ribState, err := srv.ResolveDisseminationOwnerWithRIB(
		busgraph.DeliveryPeer{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
		disseminationTestRole,
	)
	require.NoError(t, err)
	assert.Equal(t, "ordinary", liveOwner.Name(), "live ResolveDisseminationOwnerWithRIB must walk SourceOnly templates")
	assert.Equal(t, busgraph.PeerRIBState{FromDisabled: false, ToDisabled: true}, ribState)
}

// TestDisseminationValidatorTakesRIBToDisableAsOptOut verifies every case of
// design item 7's validation table: `rib to disable` is a stated opt-out of the
// source half for the ordinary dissemination role holder only, while narrowed
// bus rules without `rib to disable` and explicit claimants remain refused.
//
// VALIDATES: AC-24, design item 7 (all 7 rows + explicit claimant check).
// PREVENTS: migrated configs failing dissemination validation, or genuine
// narrowed-bus misconfigurations slipping past the validator.
func TestDisseminationValidatorTakesRIBToDisableAsOptOut(t *testing.T) {
	p1Path := "/" + disseminationTestNamespace + "/entry/p1"
	p2Path := "/" + disseminationTestNamespace + "/entry/p2"
	p3Path := "/" + disseminationTestNamespace + "/entry/p3"
	ordinaryProc := []busgraph.DisseminationProcess{disseminationTestProcess("table", false)}

	t.Run("all peers rib to disable and from enable accepted and resolve none", func(t *testing.T) {
		busCfg := plugin.BusConfig{
			Participants: map[string]plugin.BusParticipantOverride{
				p1Path: {Path: p1Path, Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}}},
				p2Path: {Path: p2Path, Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}}},
			},
		}
		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
			{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
			{Addr: "192.0.2.2", Name: "p2", Path: p2Path},
		}, busCfg, []busgraph.BusParticipantInput{ribOrdinaryEndpointInput("table", plugin.BusBlock{})})
		require.NoError(t, err)
		require.NoError(t, g.ValidateDisseminationBindings(ordinaryProc))
		for _, addr := range []string{"192.0.2.1", "192.0.2.2"} {
			owner, err := g.ResolveDisseminationOwner(addr, disseminationTestRole, ordinaryProc)
			require.NoError(t, err)
			assert.False(t, owner.IsSet())
		}
	})

	t.Run("migrated peers plus one default peer gives all peers ordinary owner", func(t *testing.T) {
		busCfg := plugin.BusConfig{
			Participants: map[string]plugin.BusParticipantOverride{
				p1Path: {Path: p1Path, Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}}},
			},
		}
		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
			{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
			{Addr: "192.0.2.2", Name: "p2", Path: p2Path},
		}, busCfg, []busgraph.BusParticipantInput{ribOrdinaryEndpointInput("table", plugin.BusBlock{})})
		require.NoError(t, err)
		require.NoError(t, g.ValidateDisseminationBindings(ordinaryProc))
		owner1, err := g.ResolveDisseminationOwner("192.0.2.1", disseminationTestRole, ordinaryProc)
		require.NoError(t, err)
		assert.Equal(t, "table", owner1.Name())
	})

	t.Run("migrated peers plus one narrowed-bus peer without rib line refused naming that peer", func(t *testing.T) {
		busCfg := plugin.BusConfig{
			Participants: map[string]plugin.BusParticipantOverride{
				p1Path: {Path: p1Path, Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}}},
			},
		}
		narrowedPeer := busgraph.DeliveryPeer{
			Addr: "192.0.2.2",
			Name: "narrowed-p2",
			Path: p2Path,
			Bus: plugin.BusBlock{
				Send: plugin.BusDirectionBlock{
					Messages: map[string]*plugin.BusMessageRule{
						disseminationMsg("update"): {Tags: map[string][]string{events.TagDirection: {events.DirectionSent}}},
					},
				},
			},
		}
		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
			{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
			narrowedPeer,
		}, busCfg, []busgraph.BusParticipantInput{ribOrdinaryEndpointInput("table", plugin.BusBlock{})})
		require.NoError(t, err)
		err = g.ValidateDisseminationBindings(ordinaryProc)
		require.Error(t, err)
		assert.ErrorContains(t, err, "has no complete source on this same instance")
		assert.ErrorContains(t, err, "narrowed-p2")
		assert.ErrorContains(t, err, "bus { endpoint table {")
	})

	t.Run("all peers narrowed without rib line refused", func(t *testing.T) {
		table := ribOrdinaryEndpointInput("table", plugin.BusBlock{
			Receive: plugin.BusDirectionBlock{
				Messages: map[string]*plugin.BusMessageRule{
					disseminationMsg("update"): {Tags: map[string][]string{events.TagDirection: {events.DirectionSent}}},
				},
			},
		})
		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
			{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
		}, plugin.BusConfig{}, []busgraph.BusParticipantInput{table})
		require.NoError(t, err)
		err = g.ValidateDisseminationBindings(ordinaryProc)
		require.Error(t, err)
		assert.ErrorContains(t, err, "has no complete source on this same instance")
	})

	t.Run("migrated peer plus peerOptedOutOfProcess peer accepted", func(t *testing.T) {
		collector := busgraph.BusParticipantInput{
			Path:         plugin.EndpointPath("collector"),
			EndpointName: "collector",
			Receives:     disseminationTestReceives(),
		}
		busCfg := plugin.BusConfig{
			Participants: map[string]plugin.BusParticipantOverride{
				p1Path: {Path: p1Path, Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}}},
			},
		}
		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
			{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
			{
				Addr: "192.0.2.3",
				Name: "opted-out",
				Path: p3Path,
				Bus: plugin.BusBlock{
					Send: plugin.BusDirectionBlock{
						TargetsPresent: true,
						Targets:        []string{plugin.EndpointPath("collector")},
					},
				},
			},
		}, busCfg, []busgraph.BusParticipantInput{ribOrdinaryEndpointInput("table", plugin.BusBlock{}), collector})
		require.NoError(t, err)
		require.NoError(t, g.ValidateDisseminationBindings(ordinaryProc))
	})

	t.Run("peer with rib to disable and rib from disable accepted and resolves none", func(t *testing.T) {
		busCfg := plugin.BusConfig{
			Participants: map[string]plugin.BusParticipantOverride{
				p1Path: {Path: p1Path, Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBDisable}}},
			},
		}
		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
			{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
		}, busCfg, []busgraph.BusParticipantInput{ribOrdinaryEndpointInput("table", plugin.BusBlock{})})
		require.NoError(t, err)
		require.NoError(t, g.ValidateDisseminationBindings(ordinaryProc))
		owner, err := g.ResolveDisseminationOwner("192.0.2.1", disseminationTestRole, ordinaryProc)
		require.NoError(t, err)
		assert.False(t, owner.IsSet())
	})

	t.Run("peer with rib to disable and no destination send passes over refusal 3", func(t *testing.T) {
		table := ribOrdinaryEndpointInput("table", plugin.BusBlock{
			Send: plugin.BusDirectionBlock{TargetsPresent: true, TargetsNone: true},
		})
		busCfg := plugin.BusConfig{
			Participants: map[string]plugin.BusParticipantOverride{
				p1Path: {Path: p1Path, Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}}},
			},
		}
		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
			{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
		}, busCfg, []busgraph.BusParticipantInput{table})
		require.NoError(t, err)
		require.NoError(t, g.ValidateDisseminationBindings(ordinaryProc))
	})

	t.Run("explicit claimant is still refused on rib to disable peer when narrowed bus rule cuts source", func(t *testing.T) {
		explicit := ribExplicitEndpointInput("rs", plugin.BusBlock{
			Receive: plugin.BusDirectionBlock{
				Messages: map[string]*plugin.BusMessageRule{
					disseminationMsg("update"): {Tags: map[string][]string{events.TagDirection: {events.DirectionSent}}},
				},
			},
		})
		busCfg := plugin.BusConfig{
			Participants: map[string]plugin.BusParticipantOverride{
				p1Path: {Path: p1Path, Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}}},
			},
		}
		g, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, []busgraph.DeliveryPeer{
			{Addr: "192.0.2.1", Name: "p1", Path: p1Path},
		}, busCfg, []busgraph.BusParticipantInput{explicit})
		require.NoError(t, err)
		err = g.ValidateDisseminationBindings([]busgraph.DisseminationProcess{disseminationTestProcess("rs", true)})
		require.Error(t, err)
		assert.ErrorContains(t, err, "has no complete source on this same instance")
	})
}

// TestReloadRefusesChangedEndpointRIBTo verifies C-6: a reload that changes
// `rib to` on any running endpoint (external or internal, via endpoint or
// central participant override) is refused whole with restart ze and
// doctor-config-reload-refused, while changing `rib from` alone or changing a
// non-running endpoint applies.
//
// VALIDATES: AC-15, C-6.
// PREVENTS: a running endpoint switching between direct and intake rails
// mid-incarnation after already originating routes on the prior rail.
func TestReloadRefusesChangedEndpointRIBTo(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	srv := &Server{config: &ServerConfig{}}
	pm := process.NewProcessManager(nil)

	extProc := process.NewProcess(plugin.PluginConfig{Name: "ext-script", Run: "./script.py"})
	extProc.SetRunning(true)
	extProc.SetRegistration(&plugin.PluginRegistration{Done: true, Sends: disseminationTestSends()})
	require.NoError(t, pm.Add("ext-script", extProc))

	intProc := process.NewProcess(plugin.PluginConfig{Name: "int-ep", Internal: true})
	intProc.SetRunning(true)
	intProc.SetRegistration(&plugin.PluginRegistration{Done: true, Sends: disseminationTestSends()})
	require.NoError(t, pm.Add("int-ep", intProc))

	stoppedProc := process.NewProcess(plugin.PluginConfig{Name: "stopped-ep", Run: "./stopped.py"})
	stoppedProc.SetRunning(false)
	require.NoError(t, pm.Add("stopped-ep", stoppedProc))

	srv.procManager.Store(pm)

	activeCfg := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"ext-script": {RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}},
		},
	}
	srv.SetBusConfig(activeCfg)
	require.NoError(t, srv.SetDeliveryGraph(disseminationTestNamespace, nil))

	// 1. Unchanged rib to + changed rib from on running external endpoint -> accepted.
	onlyFromChanged := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"ext-script": {RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBDisable}},
			"stopped-ep": {RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}},
		},
	}
	require.NoError(t, srv.RefuseChangedEndpointRIBTo(onlyFromChanged))
	assert.Empty(t, report.Errors(0))

	// 2. Running external endpoint changes rib to (disable -> enable) -> refused.
	extChanged := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"ext-script": {RIB: plugin.BusRIBConfig{To: plugin.BusRIBEnable, From: plugin.BusRIBEnable}},
		},
	}
	err := srv.RefuseChangedEndpointRIBTo(extChanged)
	require.Error(t, err)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok)
	assert.Contains(t, refusal.Problem(), `"ext-script"`)
	assert.Contains(t, refusal.Problem(), "rib to")
	assert.Equal(t, "restart ze", refusal.Fix())

	var raised int
	for _, issue := range report.Errors(0) {
		if issue.Code == CodeDoctorConfigReloadRefused {
			raised++
		}
	}
	assert.Equal(t, 1, raised)

	// 3. Running internal endpoint changes rib to via central participant override -> refused.
	intChanged := plugin.BusConfig{
		Endpoints: map[string]plugin.BusBlock{
			"ext-script": {RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable}},
		},
		Participants: map[string]plugin.BusParticipantOverride{
			plugin.EndpointPath("int-ep"): {
				Path:  plugin.EndpointPath("int-ep"),
				Block: plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBDisable}},
			},
		},
	}
	err = srv.RefuseChangedEndpointRIBTo(intChanged)
	require.Error(t, err)
	refusal, ok = errors.AsType[*opererr.Error](err)
	require.True(t, ok)
	assert.Contains(t, refusal.Problem(), `"int-ep"`)
	assert.Contains(t, refusal.Problem(), "rib to")
	assert.Equal(t, "restart ze", refusal.Fix())
}

// TestCreatedPeerGrantAndInheritedRIB verifies that a runtime-created peer is
// added to the send targets of its creator and granted endpoints (target only,
// never widening send > allow or adding receive grants), honors PermitSenderPeer
// and MaySend, surfaces creation origins in BuildImpliedParticipants, and
// inherits its creator's RIB lines only when no explicit bus rule matches.
//
// VALIDATES: AC-6, AC-14, AC-21.
// PREVENTS: scoped scripts being unable to delete/announce to peers they
// created, grants leaking to non-granted endpoints, or inherited RIB lines
// overriding explicit operator bus rules.
func TestCreatedPeerGrantAndInheritedRIB(t *testing.T) {
	edge1Addr := netip.MustParseAddr("192.0.2.1")
	otherAddr := netip.MustParseAddr("192.0.2.2")
	createdAddr := netip.MustParseAddr("127.0.0.9")

	edge1Path := "/bgp/peer/edge1"
	otherPath := "/bgp/peer/other"
	createdPath := "/bgp/peer/peer-127.0.0.9"
	createdSec := "/bgp/ip/" + createdAddr.String()

	makeScript := func(name string, allowCLI bool) busgraph.BusParticipantInput {
		sends := []rpc.MessageSendDecl{
			{Message: disseminationMsg("update")},
			{Message: "cli:delete bgp peer"},
		}
		allow := []string{disseminationMsg("update")}
		if allowCLI {
			allow = append(allow, "cli:delete bgp peer")
		}
		return busgraph.BusParticipantInput{
			Path:         plugin.EndpointPath(name),
			EndpointName: name,
			Sends:        sends,
			Receives:     disseminationTestReceives(),
			OwnBlock: plugin.BusBlock{
				Send: plugin.BusDirectionBlock{
					AllowPresent:   true,
					Allow:          allow,
					TargetsPresent: true,
					Targets:        []string{edge1Path},
				},
			},
			OwnOrigin:             busgraph.BusOriginWritten,
			OwnSource:             "bus > endpoint " + name,
			DisseminationExplicit: true,
		}
	}

	script1 := makeScript("script1", true)
	script2 := makeScript("script2", false) // Granted endpoint without cli:delete allow.
	script3 := makeScript("script3", true)  // Unrelated non-granted endpoint.
	ordinary := ribOrdinaryEndpointInput("ordinary-rib", plugin.BusBlock{})

	peers := []busgraph.DeliveryPeer{
		{Addr: edge1Addr.String(), Name: "edge1", Path: edge1Path, SecondaryPaths: []string{"/bgp/ip/" + edge1Addr.String()}},
		{Addr: otherAddr.String(), Name: "other", Path: otherPath, SecondaryPaths: []string{"/bgp/ip/" + otherAddr.String()}},
		{
			Addr:             createdAddr.String(),
			Name:             "peer-127.0.0.9",
			Path:             createdPath,
			SecondaryPaths:   []string{createdSec},
			CreatedBy:        "script1",
			GrantedEndpoints: []string{"script2"},
			InheritedRIB:     plugin.BusRIBConfig{To: plugin.BusRIBDisable, From: plugin.BusRIBEnable},
		},
	}

	srv := &Server{}
	require.NoError(t, srv.UpdateDeliveryGraphWithEndpoints(
		disseminationTestNamespace,
		peers,
		[]busgraph.BusParticipantInput{script1, script2, script3, ordinary},
	))
	g := srv.DeliveryGraph()

	// MaySend honors creation grant for creator and granted endpoint, denies non-granted.
	assert.True(t, g.MaySend(createdAddr.String(), "script1", "update"))
	assert.True(t, g.MaySend(createdAddr.String(), "script2", "update"))
	assert.False(t, g.MaySend(createdAddr.String(), "script3", "update"))
	assert.False(t, g.MaySend(otherAddr.String(), "script1", "update"))

	// PermitSenderPeer allows script1 to delete created peer, denies other peer and denies script3.
	cmdCtx := func(procName string) *dispatch.CommandContext {
		return &dispatch.CommandContext{
			Server:        srv,
			Sender:        plugin.SenderOf(procName),
			BusCLIMessage: "cli:delete bgp peer",
		}
	}
	resp, err := dispatch.PermitSenderPeer(cmdCtx("script1"), createdAddr)
	assert.NoError(t, err)
	assert.Nil(t, resp)

	_, err = dispatch.PermitSenderPeer(cmdCtx("script1"), otherAddr)
	assert.Error(t, err, "creator must stay refused for peers it did not create")

	_, err = dispatch.PermitSenderPeer(cmdCtx("script3"), createdAddr)
	assert.Error(t, err, "non-granted endpoint must stay refused for created peer")

	// Grant covers target only: script2 does not allow cli:delete bgp peer -> refused!
	_, err = dispatch.PermitSenderPeer(cmdCtx("script2"), createdAddr)
	assert.Error(t, err, "creation grant must not widen endpoint's send > allow list")

	// No receive grant was added for created peer when endpoint restricted receive > from.
	assert.True(t, g.PeerRIBToDisabled(createdAddr), "created peer must inherit creator's rib to disable")
	assert.False(t, g.PeerRIBFromDisabled(createdAddr))
	createdFilter := g.Compiled().Filter(createdPath)
	require.NotNil(t, createdFilter)
	assert.Equal(t, busgraph.BusOriginInherited, createdFilter.RIBToOrigin.Origin)
	assert.Contains(t, createdFilter.RIBToOrigin.Sources, "peer creation by /bus/endpoint/script1")

	// BuildImpliedParticipants displays granted peer with creation origin on creator and granted endpoint.
	implied := BuildImpliedParticipants(g.Compiled())
	byPath := make(map[string]config.ImpliedParticipant, len(implied))
	for _, ip := range implied {
		byPath[ip.Path] = ip
	}
	for _, epName := range []string{"script1", "script2"} {
		ip, ok := byPath[plugin.EndpointPath(epName)]
		require.True(t, ok, "endpoint %s must appear in BuildImpliedParticipants", epName)
		var foundUpdate bool
		for _, r := range ip.Send {
			if r.Message == disseminationMsg("update") {
				foundUpdate = true
				assert.Contains(t, r.Targets, createdPath)
				assert.Equal(t, config.ImpliedOriginInherited, r.Origin)
				assert.Contains(t, r.Source, "peer creation of "+createdPath)
			}
		}
		assert.True(t, foundUpdate)
	}
	createdImplied, ok := byPath[createdPath]
	require.True(t, ok)
	var foundRIBSource bool
	for _, r := range createdImplied.Send {
		if r.Message == disseminationMsg("update") {
			foundRIBSource = true
			assert.Equal(t, config.ImpliedOriginInherited, r.Origin)
			assert.Contains(t, r.Source, "peer creation by /bus/endpoint/script1")
		}
	}
	assert.True(t, foundRIBSource)

	// Explicit bus rule matching created peer's path beats InheritedRIB.
	overrideCfg := plugin.BusConfig{
		Participants: map[string]plugin.BusParticipantOverride{
			createdPath: {
				Path:   createdPath,
				Source: "bus > participant " + createdPath,
				Block:  plugin.BusBlock{RIB: plugin.BusRIBConfig{To: plugin.BusRIBEnable}},
			},
		},
	}
	overrideGraph, err := busgraph.BuildDeliveryGraph(disseminationTestNamespace, peers, overrideCfg, []busgraph.BusParticipantInput{script1, script2, ordinary})
	require.NoError(t, err)
	assert.False(t, overrideGraph.PeerRIBToDisabled(createdAddr), "explicit bus rule must beat creator's inherited RIB lines")
}

// TestSetExitDispositionEngineOpAndParticipantExit verifies that
// MethodSetExitDisposition is registered in engineOps, enforces StageRunning,
// validates input, updates Process.EffectiveOnExit / KeepsOnExit, and that
// emitParticipantExit honors runtime keep/withdraw alongside operator on-exit.
//
// VALIDATES: AC-3, AC-10 (server dispatch + participant-exit consistency).
// PREVENTS: runtime exit disposition ignored by emitParticipantExit or accepted
// before Stage 5 ready completes.
func TestSetExitDispositionEngineOpAndParticipantExit(t *testing.T) {
	op := lookupEngineOp(rpc.MethodSetExitDisposition)
	require.NotNil(t, op, "MethodSetExitDisposition must be registered in engineOps")
	assert.NotEmpty(t, op.BusExemptReason)
	assert.Zero(t, op.startup, "set-exit-disposition must not be admitted during Stage 2 configure")

	srv := &Server{
		engineSubscribers: newEngineEventSubscribers(),
	}

	var exitEvents atomic.Int32
	srv.SubscribeEngineEvent(events.NamespaceBus, events.EventParticipantExit, func(_ any) {
		exitEvents.Add(1)
	})

	// 1. Refused before StageRunning.
	proc := process.NewProcess(plugin.PluginConfig{Name: "script-a"})
	proc.SetStage(plugin.StageConfig)
	keepParams, err := json.Marshal(rpc.SetExitDispositionInput{Disposition: rpc.ExitDispositionKeep})
	require.NoError(t, err)
	_, err = srv.serveEngineOpDirect(context.Background(), proc, op, keepParams)
	require.Error(t, err, "set-exit-disposition must be refused before StageRunning")
	assert.False(t, proc.KeepsOnExit())

	// 2. Invalid disposition refused at StageRunning.
	proc.SetStage(plugin.StageRunning)
	badParams, err := json.Marshal(rpc.SetExitDispositionInput{Disposition: "drop"})
	require.NoError(t, err)
	_, err = srv.serveEngineOpDirect(context.Background(), proc, op, badParams)
	require.Error(t, err)

	// 3. Valid "keep" accepted at StageRunning and suppresses emitParticipantExit.
	_, err = srv.serveEngineOpDirect(context.Background(), proc, op, keepParams)
	require.NoError(t, err)
	assert.True(t, proc.KeepsOnExit())
	srv.emitParticipantExit(proc)
	assert.Zero(t, exitEvents.Load(), "emitParticipantExit must suppress bus:participant-exit when runtime disposition is keep")

	// 4. Subsequent "withdraw" switches back and emits bus:participant-exit.
	withdrawParams, err := json.Marshal(rpc.SetExitDispositionInput{Disposition: rpc.ExitDispositionWithdraw})
	require.NoError(t, err)
	_, err = srv.serveEngineOpDirect(context.Background(), proc, op, withdrawParams)
	require.NoError(t, err)
	assert.False(t, proc.KeepsOnExit())
	srv.emitParticipantExit(proc)
	assert.Equal(t, int32(1), exitEvents.Load())

	// 5. Operator on-exit withdraw wins over runtime keep in emitParticipantExit.
	opWithdrawProc := process.NewProcess(plugin.PluginConfig{Name: "script-b", OnExit: plugin.OnExitWithdraw})
	opWithdrawProc.SetStage(plugin.StageRunning)
	_, err = srv.serveEngineOpDirect(context.Background(), opWithdrawProc, op, keepParams)
	require.NoError(t, err)
	assert.False(t, opWithdrawProc.KeepsOnExit(), "operator on-exit withdraw must override runtime keep")
	srv.emitParticipantExit(opWithdrawProc)
	assert.Equal(t, int32(2), exitEvents.Load())
}
