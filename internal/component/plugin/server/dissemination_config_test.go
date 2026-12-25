// Design: docs/architecture/api/process-protocol.md -- candidate Stage 1 grants.
package server

import (
	"encoding/json"
	"errors"
	"maps"
	"net"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestStage1HeldSenderTagSchema drives the pre-parse read and the real Stage 1
// sink in both orders. Until the sender registers, its vocabulary validates
// the collector's rule while its endpoint has no delivery authority.
func TestStage1HeldSenderTagSchema(t *testing.T) {
	const event = "held-tag-test"
	const message = disseminationTestNamespace + ":" + event
	require.NoError(t, events.RegisterMessage(disseminationTestNamespace, event))
	candidateDisseminationResolver(t, func(tree map[string]any) ([]DeliveryPeer, error) {
		if tree["check-grants"] == true {
			return []DeliveryPeer{{Addr: "192.0.2.1", Name: "p1", Path: "/" + disseminationTestNamespace + "/entry/p1"}}, nil
		}
		return nil, nil
	})
	for _, tc := range []struct {
		name  string
		tag   string
		value string
		want  string
	}{
		{name: "collector first", tag: "source", value: "bgp"},
		{name: "sender first", tag: "source", value: "bgp"},
		{name: "unknown tag", tag: "nosuch", value: "x", want: `declares tags: source`},
		{name: "unknown value", tag: "source", value: "nosuch", want: `accepts only closed values: bgp, static`},
		{name: "sender failed", tag: "source", value: "bgp", want: "declares no tags"},
		{name: "connection closed", tag: "source", value: "bgp", want: "declares no tags"},
		{name: "connection replaced", tag: "source", value: "bgp", want: "declares no tags"},
		{name: "process replaced", tag: "source", value: "bgp", want: "declares no tags"},
		{name: "live sender omitted tag", tag: "source", value: "bgp", want: "declares no tags"},
		{name: "later configure", tag: "source", value: "bgp", want: "declares no tags"},
		{name: "missing dissemination grants", tag: "source", value: "bgp", want: "incomplete destination grants"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newLifecycleStartupServer(t)
			manager := process.NewProcessManager(nil)
			s.procManager.Store(manager)
			senderCfg := plugin.PluginConfig{Name: "held-sender", Run: "sender-program"}
			sender, side := heldPlugin(t, manager, senderCfg)
			collectorCfg := plugin.PluginConfig{Name: "held-collector", Run: "collector-program"}
			collector := process.NewProcess(collectorCfg)
			require.NoError(t, manager.Add(collector.Key(), collector))
			s.config.Plugins = []plugin.PluginConfig{senderCfg, collectorCfg}
			senderInput := rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Sends: []rpc.MessageSendDecl{{Message: message, Tags: []rpc.MessageTagDecl{
					{Name: "source", Values: []string{"bgp", "static"}},
				}}},
			}
			wire, err := json.Marshal(senderInput)
			require.NoError(t, err)
			_, err = side.Write(append(rpc.AppendRequest(nil, 1, rpc.MethodDeclareRegistration, wire), '\n'))
			require.NoError(t, err)
			early := HoldDeclaredPlugins(t.Context(), &fakeDeclaredSpawner{manager: manager}, []plugin.PluginConfig{senderCfg}, nil)
			require.Len(t, early, 1)
			require.NoError(t, early[0].Err)

			filter := map[string]any{"tag": map[string]any{tc.tag: map[string]any{"value": []any{tc.value}}}}
			receive := map[string]any{"message": map[string]any{message: filter}}
			tree := map[string]any{"bus": map[string]any{"endpoint": map[string]any{
				collector.Name(): map[string]any{"receive": receive},
			}}}
			if tc.name == "missing dissemination grants" {
				tree["check-grants"] = true
				receive["allow"] = []any{message}
			}
			scope := configureConfig{tree: tree, initialBoot: tc.name != "later configure"}
			// Each owner has a separate Configure scope, as in successive
			// startup phases. The sender has already reached the early barrier.
			for _, proc := range []*process.Process{collector, sender} {
				procs := []*process.Process{proc}
				require.NoError(t, s.bindConfigureConfig(procs, scope))
				t.Cleanup(func() { s.clearConfigureConfig(procs) })
			}
			registerSender := func() {
				req, readErr := sender.Conn().ReadRequest(t.Context())
				require.NoError(t, readErr)
				decoded, decodeErr := rpc.DecodeDeclaration(sender.Name(), req.Params)
				require.NoError(t, decodeErr)
				require.NoError(t, (&engineStartupSink{s: s, proc: sender}).onRegistration(&decoded))
			}
			switch tc.name {
			case "sender first":
				registerSender()
			case "sender failed":
				sender.SetStartupError(errors.New("startup refused"))
			case "connection closed":
				conn := sender.Conn()
				_, err = conn.ReadRequest(t.Context()) // consume the held request
				require.NoError(t, err)
				require.NoError(t, side.Close())
				_, err = conn.ReadRequest(t.Context())
				require.ErrorIs(t, err, rpc.ErrMuxConnClosed)
			case "connection replaced":
				left, right := net.Pipe()
				t.Cleanup(func() { _ = right.Close() })
				sender.SetConn(muxPluginConn(t, left))
			case "process replaced":
				require.NoError(t, manager.Add(sender.Key(), process.NewProcess(senderCfg)))
			case "live sender omitted tag":
				sender.SetRegistration(&plugin.PluginRegistration{Done: true, Sends: []rpc.MessageSendDecl{{Message: message}}})
			}
			active := s.DeliveryGraph()
			collectorInput := &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Receives:        []rpc.MessageReceiveDecl{{Message: message}},
			}
			if tc.name == "missing dissemination grants" {
				collectorInput.Sends = disseminationTestSends()
				collectorInput.Receives = append(collectorInput.Receives, disseminationTestReceives()...)
				collectorInput.Dissemination = []rpc.DisseminationDecl{disseminationTestDeclaration()}
			}
			err = (&engineStartupSink{s: s, proc: collector}).onRegistration(collectorInput)
			require.Same(t, active, s.DeliveryGraph(), "Stage 1 never publishes the candidate")
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
				return
			}
			require.NoError(t, err)
			cfg, err := plugin.ExtractBusConfigFromMap(tree)
			require.NoError(t, err)
			if tc.name == "collector first" {
				graph, buildErr := s.disseminationGraphForPeers(disseminationTestNamespace, nil, cfg, true)
				require.NoError(t, buildErr)
				allowed, why := graph.compiled.MaySend(plugin.EndpointPath(sender.Name()), message, "")
				require.False(t, allowed)
				require.Equal(t, SendRefusedUnknownSender, why)
				require.Len(t, graph.compiled.Filter(plugin.EndpointPath(collector.Name())).DormantReceptions, 1)
				registerSender()
			}
			graph, err := s.buildDeliveryGraphForPeers(disseminationTestNamespace, nil, cfg)
			require.NoError(t, err)
			receivers := func(value string) []string {
				tag := graph.compiled.Interner().InternTagValue("source", value)
				return graph.compiled.Receivers(plugin.EndpointPath(sender.Name()), events.LookupNamespaceID(disseminationTestNamespace),
					events.LookupEventTypeID(event), events.DirUnspecified, []BusTagValue{tag}, nil)
			}
			require.Equal(t, []string{collector.Name()}, receivers("bgp"))
			require.Empty(t, receivers("static"))
		})
	}
}

func candidateDisseminationResolver(t *testing.T, resolve DisseminationConfigResolver) {
	t.Helper()
	disseminationConfigResolvers.Lock()
	before := maps.Clone(disseminationConfigResolvers.byNamespace)
	disseminationConfigResolvers.byNamespace = make(map[string]DisseminationConfigResolver)
	disseminationConfigResolvers.Unlock()
	t.Cleanup(func() {
		disseminationConfigResolvers.Lock()
		disseminationConfigResolvers.byNamespace = before
		disseminationConfigResolvers.Unlock()
	})
	if resolve != nil {
		require.NoError(t, RegisterDisseminationConfigResolver(disseminationTestNamespace, resolve))
	}
}

// TestDisseminationStage1UsesCandidateScope drives the real registration sink
// for a program absent from the compiled registry. Opposite active/candidate
// filter sets prove neither transport decoding nor an old graph decides startup.
//
// VALIDATES: Stage 1 dissemination validation compiles against candidate scope.
// PREVENTS: Stage 1 judging a new external program against an active old graph.
func TestDisseminationStage1UsesCandidateScope(t *testing.T) {
	for _, complete := range []bool{true, false} {
		t.Run(map[bool]string{true: "new complete grants", false: "new incomplete grants"}[complete], func(t *testing.T) {
			const name = "external-candidate-table"
			require.Nil(t, registry.Lookup(name))
			peers := []DeliveryPeer{
				{Addr: "192.0.2.1", Name: "p1", Path: "/" + disseminationTestNamespace + "/entry/p1"},
				{Addr: "192.0.2.2", Name: "p2", Path: "/" + disseminationTestNamespace + "/entry/p2"},
			}
			treeFor := func(valid bool) map[string]any {
				m := map[string]any{"complete": valid}
				if !valid {
					m["bus"] = map[string]any{
						"endpoint": map[string]any{
							name: map[string]any{
								"receive": map[string]any{
									"allow": []any{"none"},
								},
							},
						},
					}
				}
				return m
			}
			candidateDisseminationResolver(t, func(tree map[string]any) ([]DeliveryPeer, error) {
				_, known := tree["complete"].(bool)
				require.True(t, known, "resolver must read the selected candidate")
				return peers, nil
			})
			s, _ := newLifecycleStartupServer(t)
			configuration := plugin.PluginConfig{Name: name, Run: "external-program"}
			s.config.Plugins = []plugin.PluginConfig{configuration}
			proc := process.NewProcess(configuration)
			manager := process.NewProcessManager(nil)
			require.NoError(t, manager.Add(keytest.Default(name), proc))
			s.procManager.Store(manager)
			active, err := BuildDeliveryGraph(disseminationTestNamespace, peers, plugin.BusConfig{}, []BusParticipantInput{
				disseminationEndpointInput(name, plugin.BusBlock{}),
			})
			require.NoError(t, err)
			s.deliveryGraph.Store(active)

			tree := treeFor(complete)
			require.NoError(t, s.bindConfigureConfig([]*process.Process{proc}, configureConfig{tree: tree}))
			defer s.clearConfigureConfig([]*process.Process{proc})
			// The scope owns its cloned candidate, not a mutable map reference.
			tree["complete"] = !complete

			input := &rpc.DeclareRegistrationInput{
				ProtocolVersion: rpc.ProtocolVersion,
				Dissemination:   []rpc.DisseminationDecl{disseminationTestDeclaration()},
				Sends:           disseminationTestSends(),
				Receives:        disseminationTestReceives(),
			}
			wire, err := json.Marshal(input)
			require.NoError(t, err)
			var decoded rpc.DeclareRegistrationInput
			require.NoError(t, json.Unmarshal(wire, &decoded))
			err = (&engineStartupSink{s: s, proc: proc}).onRegistration(&decoded)
			if complete {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "incomplete destination grants")
			}
			require.Same(t, active, s.DeliveryGraph(), "startup validation never publishes the candidate")
		})
	}
}

// TestDisseminationCandidateNeedsNamespaceResolver proves a missing producer
// refuses instead of using a plausible active graph for a different candidate.
//
// VALIDATES: missing namespace resolver fails closed during Stage 1 validation.
// PREVENTS: silently accepting an unverified external dissemination declaration.
func TestDisseminationCandidateNeedsNamespaceResolver(t *testing.T) {
	candidateDisseminationResolver(t, nil)
	const name = "external-no-resolver"
	s, _ := newLifecycleStartupServer(t)
	configuration := plugin.PluginConfig{Name: name, Run: "external-program"}
	s.config.Plugins = []plugin.PluginConfig{configuration}
	proc := process.NewProcess(configuration)
	proc.SetRegistration(&plugin.PluginRegistration{
		Dissemination: []rpc.DisseminationDecl{disseminationTestDeclaration()},
		Sends:         disseminationTestSends(),
		Receives:      disseminationTestReceives(),
	})
	manager := process.NewProcessManager(nil)
	require.NoError(t, manager.Add(keytest.Default(name), proc))
	s.procManager.Store(manager)
	require.NoError(t, s.bindConfigureConfig([]*process.Process{proc}, configureConfig{tree: map[string]any{}}))
	defer s.clearConfigureConfig([]*process.Process{proc})
	require.ErrorContains(t, s.validateDisseminationForProcess(proc), "configuration resolver")
}
