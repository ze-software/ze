// Design: docs/architecture/api/process-protocol.md -- VRF-pinned external endpoints, bare commands and a pin to default
// Related: vrf_pinned_endpoint_typed_instance_test.go -- the routes a plugin sends a command on
// Related: vrf_pinned_endpoint_network_instance_test.go -- the same readers for a pin to a named instance

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// pinnedExternal is an external endpoint pinned to pin, or to none for "".
func pinnedExternal(name, pin string) *process.Process {
	return process.NewProcess(plugin.PluginConfig{Name: name, NetworkInstance: pin, Run: "/usr/local/bin/script"})
}

// requirePinRefusal checks that err refuses a request because of the pin to pin.
func requirePinRefusal(t *testing.T, err error, pin string) {
	t.Helper()
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Problem(), `pinned to network-instance "`+pin+`"`)
}

// resetReports clears the report bus for one test.
func resetReports(t *testing.T) {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
}

// VALIDATES: a bare command that declares the instance form runs in the pin of the
// endpoint that sent it, on every route, and a pin to `default` keeps its name. An
// endpoint with no pin runs it as a bare command.
// PREVENTS: an endpoint pinned to red that reads the default instance by typing no
// instance at all.
//
// MUTATION: return "" in place of ctx.Process.NetworkInstance() in RunningInstance:
// every pinned row. Remove one caller of RunningInstance and its routes turn red:
// the builtin branch of dispatchLine, commandInstance (command of a plugin,
// dispatch-command-args), and openWithDispatcher (interactive session). Normalize
// the pin there: the `default` rows.
func TestVRFPinnedEndpointBareCommandRunsInPin(t *testing.T) {
	for name, route := range typedRoutes() {
		if route.answersOnly {
			continue // TestVRFPinnedEndpointCompletionRunsInPin
		}
		for _, pin := range []string{testVRFRed, networkinstance.DefaultName, ""} {
			t.Run(name+", pin "+pin, func(t *testing.T) {
				resetReports(t)
				knownInstances(t)
				declareInstance(t, route.bare)
				ran := make(chan string, 8)
				send := route.prepare(t, typedCaller(pin), ran)

				require.NoError(t, send(""))
				require.Len(t, ran, 1)
				assert.Equal(t, pin, <-ran)
			})
		}
	}
}

// VALIDATES: a command that does not declare the instance form still runs for a
// pinned endpoint, as a bare command.
// PREVENTS: a pinned script that loses the router-wide commands it needs, and an
// instance handed to a handler that cannot answer for one.
//
// MUTATION: remove the AnswersInInstance check of RunningInstance.
func TestVRFPinnedEndpointUndeclaredCommandRunsBare(t *testing.T) {
	knownInstances(t)
	s := typedServer(t)
	ran := make(chan string, 8)
	typedBuiltin(t, s.dispatcher, ran)

	require.NoError(t, typedDispatchCommand(t, s, typedCaller(testVRFRed), instanceBareLine))
	require.Len(t, ran, 1)
	assert.Empty(t, <-ran)
}

// VALIDATES: the network-instance field of a request is the instance of its bare
// line, for a builtin as for the command of a plugin.
// PREVENTS: a builtin that ignores the field and answers from the default instance.
//
// MUTATION: remove the ctx.NetworkInstance case of RunningInstance.
func TestRequestInstanceRunsBareBuiltin(t *testing.T) {
	knownInstances(t)
	declareInstance(t, instanceBareLine)
	s := typedServer(t)
	ran := make(chan string, 8)
	typedBuiltin(t, s.dispatcher, ran)

	params, err := json.Marshal(map[string]string{"command": instanceBareLine, wireKeyNetworkInstance: testVRFRed})
	require.NoError(t, err)
	_, err = s.opDispatchCommand(t.Context(), typedCaller(""), params)
	require.NoError(t, err)
	require.Len(t, ran, 1)
	assert.Equal(t, testVRFRed, <-ran)
}

// VALIDATES: an endpoint whose own instance does not exist is refused without the
// names of the instances that do.
// PREVENTS: a refusal that lists the other instances to a pinned endpoint.
//
// MUTATION: remove the pin check of mayListInstances.
func TestVRFPinnedEndpointIsToldNoOtherInstance(t *testing.T) {
	resetReports(t)
	knownInstances(t)
	declareInstance(t, instanceBareLine)
	s := typedServer(t)
	ran := make(chan string, 8)
	typedPluginCommand(t, s.dispatcher, ran)

	var refusal *opererr.Error
	require.ErrorAs(t, typedDispatchCommand(t, s, typedCaller(typedUnknownInstance), instanceBareLine), &refusal)
	assert.NotContains(t, refusal.Problem()+refusal.Why()+refusal.Fix(), testVRFBlue)
	assert.Empty(t, ran)
}

// VALIDATES: the argument values of a command that declares the instance form are
// asked for the pin of the endpoint, where a builtin completer has none to offer.
// PREVENTS: Tab completion that gives a pinned endpoint the names of all instances.
//
// MUTATION: remove the RunningInstance call of handleArgComplete.
func TestVRFPinnedEndpointCompletionRunsInPin(t *testing.T) {
	knownInstances(t)
	declareInstance(t, instanceBareLine)
	s := typedServer(t)
	require.NoError(t, s.dispatcher.RegisterWithOptions(instanceBareLine,
		func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
		}, "the test table", dispatch.RegisterOptions{ReadOnly: true,
			Complete: func(dispatch.Runtime, []string) []dispatch.Completion {
				return []dispatch.Completion{{Value: testVRFBlue}}
			}}))
	offered := func(pin string) string {
		proc := typedCaller(pin)
		response, err := handleArgComplete(&dispatch.CommandContext{Server: s, Process: proc, RequestContext: t.Context(),
			Username: internalPluginIdentity(proc.Name()), Sender: plugin.SenderOf(proc.Name())}, instanceBareLine, nil, "")
		require.NoError(t, err)
		document, err := json.Marshal(response.Data)
		require.NoError(t, err)
		return string(document)
	}

	assert.Contains(t, offered(""), testVRFBlue)
	assert.NotContains(t, offered(testVRFRed), testVRFBlue)
}

// VALIDATES: a pin to `default` holds on the network-instance field: absent and
// `default` are the default instance, and red is refused, on a direct call, on
// framed JSON and on each decision of a batch-validate. No pin accepts red.
// PREVENTS: a pin to `default` read as no pin, which let the endpoint send routes
// and validation verdicts for every instance.
//
// MUTATION: answer pinned=false for `default` in endpointPin: every refusal. Return
// the pin unnormalized: the accepted rows.
func TestVRFPinnedToDefaultRequestField(t *testing.T) {
	resetReports(t)
	pinned := pinnedExternal("script-default", networkinstance.DefaultName)
	free := pinnedExternal("script-free", "")

	for _, wire := range []string{"", networkinstance.DefaultName} {
		got, err := enforceEndpointNetworkInstance(pinned, wire)
		require.NoError(t, err)
		assert.Empty(t, got)
	}
	_, err := enforceEndpointNetworkInstance(pinned, testVRFRed)
	requirePinRefusal(t, err, networkinstance.DefaultName)

	for _, raw := range []string{`{}`, `{"network-instance":"default"}`} {
		got, err := enforceEndpointNetworkInstanceJSON(pinned, json.RawMessage(raw), "")
		require.NoError(t, err)
		assert.Empty(t, got)
	}
	_, err = enforceEndpointNetworkInstanceJSON(pinned, json.RawMessage(`{"network-instance":"red"}`), testVRFRed)
	requirePinRefusal(t, err, networkinstance.DefaultName)

	verdictFor := func(instance string) *rpc.BatchValidateInput {
		return &rpc.BatchValidateInput{Decisions: []rpc.ValidationDecision{{}, {NetworkInstance: instance}}}
	}
	require.NoError(t, enforceBatchValidateNetworkInstance(pinned, nil, verdictFor("")))
	requirePinRefusal(t, enforceBatchValidateNetworkInstance(pinned, nil, verdictFor(testVRFRed)), networkinstance.DefaultName)
	require.NoError(t, enforceBatchValidateNetworkInstance(free, nil, verdictFor(testVRFRed)))
}

// VALIDATES: a retained-source owner pinned to `default` is refused a source of red
// before its callback runs, and serves a source of the default instance, on both
// callback transports. An owner with no pin is told the instance of the source.
// PREVENTS: an owner pinned to `default` that is told to drop or keep the routes of
// a peer in red, with the instance of the source removed from the call.
//
// MUTATION: compare the normalized pin with "" in place of the pinned result of
// endpointPin in SourcePolicyOwner.Call: the refusals.
func TestVRFPinnedToDefaultSourcePolicyOwner(t *testing.T) {
	for _, pin := range []string{networkinstance.DefaultName, ""} {
		for _, wire := range []bool{false, true} {
			t.Run(fmt.Sprintf("pin=%q wire=%t", pin, wire), func(t *testing.T) {
				resetReports(t)
				told := make(chan string, 8)
				_, owner := startSourcePolicyOwner(t, wire, func(string) error { return nil },
					func(_ context.Context, input rpc.SourcePolicyInput) error {
						told <- input.Source.NetworkInstance
						return nil
					}, pin)
				call := func(instance string) error {
					input := sourcePolicyRequest(rpc.SourcePolicyPrepare)
					input.Source.NetworkInstance = instance
					return owner.Call(t.Context(), input)
				}

				err := call(testVRFRed)
				if pin == "" {
					require.NoError(t, err)
					require.Len(t, told, 1)
					assert.Equal(t, testVRFRed, <-told)
				} else {
					requirePinRefusal(t, err, pin)
					require.Empty(t, told, "a refused source must not reach the owner")
				}
				for _, own := range []string{"", networkinstance.DefaultName} {
					require.NoError(t, call(own))
					require.Len(t, told, 1)
					assert.Empty(t, <-told)
				}
			})
		}
	}
}

// VALIDATES: an endpoint pinned to `default` receives the events of the default
// instance and none of red, and can send only to a default peer. An endpoint with
// no pin has both.
// PREVENTS: a script pinned to `default` that is sent the routes of every VRF.
//
// MUTATION: normalize the instance in addEndpoint (delivery_graph.go) or in
// CompileBus (bus_filter.go), or test the normalized pin in
// NewDeliveryGraphFromCompiled: the graph assertions. Answer pinned=false for
// `default` in endpointPin: the state recipients of red.
func TestVRFPinnedToDefaultDelivery(t *testing.T) {
	const pinnedName, freeName = "script-default", "script-free"
	ns, update, state := graphIDs(t)
	s := newSubscriptionServer()
	s.ctx, s.cancel = context.WithCancel(t.Context())
	t.Cleanup(s.cancel)
	pm := process.NewProcessManager(nil)
	for name, pin := range map[string]string{pinnedName: networkinstance.DefaultName, freeName: ""} {
		proc := pinnedExternal(name, pin)
		proc.SetRegistration(&plugin.PluginRegistration{
			Name: name, Done: true,
			Receives: []rpc.MessageReceiveDecl{
				{Message: graphMsg(graphUpdate), Tags: graphDirTag(events.DirectionReceived)},
				{Message: graphMsg(graphState)},
			},
			Sends: []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}},
		})
		require.NoError(t, pm.Add(name, proc))
		s.subscriptions.Add(proc, &Subscription{Namespace: ns, EventType: state, Direction: events.DirBoth})
	}
	s.procManager.Store(pm)
	require.NoError(t, s.SetDeliveryGraph(graphNS, []busgraph.DeliveryPeer{
		{Addr: testOverlapPeerIP, Name: "ce-def", Path: "/" + graphNS + "/peer/ce-def"},
		{Addr: testOverlapPeerIP, Name: "ce-red", Path: "/network/instance/red/" + graphNS + "/peer/ce-red"},
	}))
	g := s.DeliveryGraph()

	assert.ElementsMatch(t, []string{pinnedName, freeName}, g.ReceiversInInstance("", ns, update, events.DirReceived, testOverlapPeerIP))
	assert.Equal(t, []string{freeName}, g.ReceiversInInstance(testVRFRed, ns, update, events.DirReceived, testOverlapPeerIP))
	assert.True(t, g.MaySendInInstance("", testOverlapPeerIP, pinnedName, graphUpdate))
	assert.False(t, g.MaySendInInstance(testVRFRed, testOverlapPeerIP, pinnedName, graphUpdate))
	assert.True(t, g.MaySendInInstance(testVRFRed, testOverlapPeerIP, freeName, graphUpdate))

	assert.Len(t, s.PeerScopedProcsInInstance("", ns, state, events.DirUnspecified, testOverlapPeerIP, "ce-def"), 2)
	red := s.PeerScopedProcsInInstance(testVRFRed, ns, state, events.DirUnspecified, testOverlapPeerIP, "ce-red")
	require.Len(t, red, 1)
	assert.Equal(t, freeName, red[0].Name())

	assert.True(t, procPermittedForInstance(pm.Get(pinnedName), ""))
	assert.False(t, procPermittedForInstance(pm.Get(pinnedName), testVRFRed))
	assert.True(t, procPermittedForInstance(pm.Get(freeName), testVRFRed))
}

// VALIDATES: the pin read from the configuration tree keeps the name `default`.
// PREVENTS: an endpoint of a candidate configuration compiled without its pin.
//
// MUTATION: normalize the leaf in busEndpointNetworkInstanceInTree.
func TestVRFPinReadFromTreeKeepsDefault(t *testing.T) {
	tree := map[string]any{configSectionBus: map[string]any{"endpoint": map[string]any{
		"pinned": map[string]any{wireKeyNetworkInstance: networkinstance.DefaultName},
		"free":   map[string]any{},
	}}}
	assert.Equal(t, networkinstance.DefaultName, busEndpointNetworkInstanceInTree(tree, "pinned"))
	assert.Empty(t, busEndpointNetworkInstanceInTree(tree, "free"))
}

// VALIDATES: a pinned endpoint installs and withdraws routes only in the table of
// its own instance, 254 for `default`, and a next hop in another table is refused.
// The refused batch stores nothing. An endpoint with no pin names any table.
// PREVENTS: a program pinned to red that installs a route in the main table.
//
// MUTATION: remove the checkPinnedRouteTables call of opRouteInstall, or its
// next-hop half: the install refusals. Remove the call of opRouteRemove: the remove
// refusal. Drop the `default` case of resolvePinnedInstanceTable: the accepted row
// of that pin when no instance is registered.
func TestVRFPinnedEndpointRouteTables(t *testing.T) {
	const prefix = "198.18.90.0/24"
	for _, tc := range []struct {
		pin        string
		own, other uint32
	}{
		{testVRFRed, tableInstance, networkinstance.DefaultTableID},
		{networkinstance.DefaultName, networkinstance.DefaultTableID, tableInstance},
	} {
		t.Run(tc.pin, func(t *testing.T) {
			resetReports(t)
			knownInstances(t)
			s := &Server{}
			name := "table-pin-" + tc.pin
			proc := pinnedExternal(name, tc.pin)
			t.Cleanup(func() { s.withdrawPluginRoutes(name) })
			install := func(proc *process.Process, entry rpc.RouteInstallEntry) error {
				params, err := json.Marshal(rpc.RouteInstallInput{Routes: []rpc.RouteInstallEntry{entry}})
				require.NoError(t, err)
				_, err = s.opRouteInstall(t.Context(), proc, params)
				return err
			}
			remove := func(table uint32) error {
				params, err := json.Marshal(rpc.RouteRemoveInput{Routes: []rpc.RouteRemoveEntry{tableRemoval(table, prefix)}})
				require.NoError(t, err)
				_, err = s.opRouteRemove(t.Context(), proc, params)
				return err
			}
			tables := locrib.DefaultTables()

			requirePinRefusal(t, install(proc, tableEntry(tc.other, prefix)), tc.pin)
			assert.Empty(t, storedPaths(t, tables, tc.other, prefix))
			crossing := tableEntry(tc.own, prefix)
			crossing.NextHopTableID = tc.other
			requirePinRefusal(t, install(proc, crossing), tc.pin)
			assert.Empty(t, storedPaths(t, tables, tc.own, prefix))

			require.NoError(t, install(proc, tableEntry(tc.own, prefix)))
			assert.Len(t, storedPaths(t, tables, tc.own, prefix), 1)
			requirePinRefusal(t, remove(tc.other), tc.pin)
			require.NoError(t, remove(tc.own))
			assert.Empty(t, storedPaths(t, tables, tc.own, prefix))

			free := name + "-free"
			t.Cleanup(func() { s.withdrawPluginRoutes(free) })
			require.NoError(t, install(pinnedExternal(free, ""), tableEntry(tc.other, prefix)))
		})
	}
	_, known := resolvePinnedInstanceTable(nil, networkinstance.DefaultName)
	assert.True(t, known, "the table of default needs no registered instance")
}

// VALIDATES: the filter insertions of an external process carry its pin, `default`
// by name, and none for a process with no pin.
// PREVENTS: a filter of a program pinned to red inserted in the chains of every
// instance.
//
// MUTATION: remove NetworkInstance from the answer of thirdPartyFilterInsertions.
func TestVRFPinnedEndpointFilterInsertionsCarryPin(t *testing.T) {
	s := sessionReadyTestServer()
	want := map[string]string{"filter-default": networkinstance.DefaultName, "filter-free": "", "filter-red": testVRFRed}
	for name, pin := range want {
		proc := pinnedExternal(name, pin)
		proc.SetRegistration(&plugin.PluginRegistration{FilterInsertions: []rpc.FilterInsertion{thirdPartyInsertion}})
		require.NoError(t, s.procManager.Load().Add(name, proc))
	}
	got := make(map[string]string)
	for _, insertions := range s.thirdPartyFilterInsertions() {
		got[insertions.Process] = insertions.NetworkInstance
	}
	assert.Equal(t, want, got)
}
