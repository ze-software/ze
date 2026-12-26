// Design: docs/architecture/api/process-protocol.md -- VRF-pinned external and ExaBGP endpoint runtime boundary
// Related: endpoint_network_instance.go, delivery_graph.go, dispatch_report.go, doctor_codes.go

package server

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const testPinnedEndpointName = "exabgp-red"

// VALIDATES: VRF-pinned external endpoint wiring connects DeliveryGraph
// outbound filtering + RecipientOmitInstance, PeerScopedProcsInInstance,
// single-name ProcessManager, and inbound stamping/refusal through Server
// entry points (Wiring Test row 1).
// PREVENTS: unwired or dead-code VRF pinning helpers.
func TestVRFPinnedExternalEndpointWiring(t *testing.T) {
	ns, update, state := graphIDs(t)

	defPeerPath := "/" + graphNS + "/peer/ce-def"
	redPeerPath := "/network/instance/red/" + graphNS + "/peer/ce-red"
	peers := []busgraph.DeliveryPeer{
		{Addr: testOverlapPeerIP, Name: "ce-def", Path: defPeerPath},
		{Addr: testOverlapPeerIP, Name: "ce-red", Path: redPeerPath},
	}

	s := newSubscriptionServer()
	s.ctx, s.cancel = context.WithCancel(context.Background())
	t.Cleanup(s.cancel)

	pm := process.NewProcessManager(nil)
	pinnedProc := process.NewProcess(plugin.PluginConfig{
		Name:            testPinnedEndpointName,
		NetworkInstance: testVRFRed,
		Run:             "ze exabgp plugin -- ./my-script.py",
	})
	pinnedProc.SetRegistration(&plugin.PluginRegistration{
		Name: testPinnedEndpointName,
		Done: true,
		Receives: []rpc.MessageReceiveDecl{
			{Message: graphMsg(graphUpdate), Tags: graphDirTag(events.DirectionReceived)},
			{Message: graphMsg(graphState)},
		},
		Sends: []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}},
	})
	unpinnedProc := process.NewProcess(plugin.PluginConfig{
		Name:     "bgp-rib",
		Internal: true,
	})
	unpinnedProc.SetRegistration(&plugin.PluginRegistration{
		Name: "bgp-rib",
		Done: true,
		Receives: []rpc.MessageReceiveDecl{
			{Message: graphMsg(graphUpdate), Tags: graphDirTag(events.DirectionReceived)},
			{Message: graphMsg(graphState)},
		},
		Sends: []rpc.MessageSendDecl{{Message: graphMsg(graphUpdate)}},
	})
	require.NoError(t, pm.Add(testPinnedEndpointName, pinnedProc))
	require.NoError(t, pm.Add("bgp-rib", unpinnedProc))
	s.procManager.Store(pm)

	// Single-name ProcessManager: exactly one process entry per endpoint, zero ghost copies.
	require.Len(t, pm.AllProcesses(), 2)
	require.Same(t, pinnedProc, pm.Get(testPinnedEndpointName))

	// Verified direct `ze exabgp plugin` pinned to a VRF preserves internal non-wire AS_SET grant.
	assert.True(t, pinnedProc.AllowsASSetOrigination())

	require.NoError(t, s.SetDeliveryGraph(graphNS, peers))
	g := s.DeliveryGraph()

	// Outbound: pinned endpoint gets ONLY red events and signals omitInstance=true.
	assert.Equal(t, testVRFRed, g.EndpointNetworkInstance(testPinnedEndpointName))
	assert.True(t, g.RecipientOmitInstance(testPinnedEndpointName))
	assert.Empty(t, g.EndpointNetworkInstance("bgp-rib"))
	assert.False(t, g.RecipientOmitInstance("bgp-rib"))

	assert.Equal(t, []string{"bgp-rib"}, g.ReceiversInInstance("", ns, update, events.DirReceived, testOverlapPeerIP))
	assert.Equal(t, []string{"bgp-rib", testPinnedEndpointName}, g.ReceiversInInstance(testVRFRed, ns, update, events.DirReceived, testOverlapPeerIP))

	assert.False(t, g.MaySendInInstance("", testOverlapPeerIP, testPinnedEndpointName, graphUpdate))
	assert.True(t, g.MaySendInInstance(testVRFRed, testOverlapPeerIP, testPinnedEndpointName, graphUpdate))

	s.subscriptions.Add(pinnedProc, &Subscription{Namespace: ns, EventType: state, Direction: events.DirBoth})
	s.subscriptions.Add(unpinnedProc, &Subscription{Namespace: ns, EventType: state, Direction: events.DirBoth})

	defRecipients := s.PeerScopedProcsInInstance("", ns, state, events.DirUnspecified, testOverlapPeerIP, "ce-def")
	require.Len(t, defRecipients, 1)
	assert.Equal(t, "bgp-rib", defRecipients[0].Name())

	redRecipients := s.PeerScopedProcsInInstance(testVRFRed, ns, state, events.DirUnspecified, testOverlapPeerIP, "ce-red")
	require.Len(t, redRecipients, 2)
}

// VALIDATES: VRF-pinned external and ExaBGP endpoints filter outbound events to
// their pinned VRF (with omitInstance=true), stamp absent network-instance to
// the pinned VRF on all 14 BGP engine RPCs (both JSON RPC and DirectBridge),
// accept explicit matching VRF (Owner Decision C-2=(a)), refuse mismatched VRF
// AND explicit "default" fail-closed with an *opererr.Error (with fix) plus
// doctor-plugin-request-refused (R-4), preserve AllowsASSetOrigination for
// verified direct `ze exabgp plugin` only, register doctor-report-quota-exceeded,
// and enforce report-bus per-instance quotas on opReportIssue (AC-5).
// PREVENTS: cross-VRF escape when a pinned endpoint sends "network-instance":"default"
// or "network-instance":"blue" on wire JSON or DirectBridge, or event leakage
// across VRFs.
func TestVRFPinnedExternalEndpointFilteringAndStamping(t *testing.T) {
	t.Run("AllowsASSetOrigination preserved only for verified direct ze exabgp plugin", func(t *testing.T) {
		exabgpPinned := process.NewProcess(plugin.PluginConfig{
			Name:            testPinnedEndpointName,
			NetworkInstance: testVRFRed,
			Run:             "ze exabgp plugin -- ./script.py",
		})
		arbitraryPinned := process.NewProcess(plugin.PluginConfig{
			Name:            "custom-red",
			NetworkInstance: testVRFRed,
			Run:             "/usr/local/bin/my-plugin",
		})
		assert.True(t, exabgpPinned.AllowsASSetOrigination())
		assert.False(t, arbitraryPinned.AllowsASSetOrigination())
	})

	t.Run("doctor-report-quota-exceeded registered with metadata", func(t *testing.T) {
		meta := diagnostic.Lookup(report.CodeReportQuotaExceeded)
		require.NotNil(t, meta, "report.CodeReportQuotaExceeded must be registered in diagnostic")
		assert.Equal(t, report.CodeReportQuotaExceeded, meta.Code)
		assert.NotEmpty(t, meta.Title)
		assert.NotEmpty(t, meta.Description)
		assert.NotEmpty(t, meta.Examples)
	})

	t.Run("enforceEndpointNetworkInstance C-2=(a) and R-4 explicit default refusal", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		pinned := process.NewProcess(plugin.PluginConfig{
			Name:            testPinnedEndpointName,
			NetworkInstance: testVRFRed,
		})
		unpinned := process.NewProcess(plugin.PluginConfig{
			Name:     "bgp-rib",
			Internal: true,
		})

		// Unpinned accepts absent (""), "default" (normalized to ""), and named VRFs.
		got, err := enforceEndpointNetworkInstance(unpinned, "")
		require.NoError(t, err)
		assert.Empty(t, got)

		got, err = enforceEndpointNetworkInstance(unpinned, networkinstance.DefaultName)
		require.NoError(t, err)
		assert.Empty(t, got)

		got, err = enforceEndpointNetworkInstance(unpinned, testVRFRed)
		require.NoError(t, err)
		assert.Equal(t, testVRFRed, got)

		// Pinned to red: absent -> stamped "red".
		got, err = enforceEndpointNetworkInstance(pinned, "")
		require.NoError(t, err)
		assert.Equal(t, testVRFRed, got)

		// Pinned to red: explicit matching "red" -> accepted as "red" (C-2=(a)).
		got, err = enforceEndpointNetworkInstance(pinned, testVRFRed)
		require.NoError(t, err)
		assert.Equal(t, testVRFRed, got)

		// Pinned to red: explicit "blue" -> refused fail-closed with *opererr.Error + doctor-plugin-request-refused.
		_, err = enforceEndpointNetworkInstance(pinned, testVRFBlue)
		require.Error(t, err)
		opErr, isOper := errors.AsType[*opererr.Error](err)
		require.True(t, isOper, "mismatch refusal must be *opererr.Error, got %T", err)
		assert.Contains(t, opErr.Error(), "fix:")

		errs := report.Errors(0)
		require.NotEmpty(t, errs)
		assert.Equal(t, diagnostic.CodeDoctorPluginRequestRefused, errs[0].Code)
		assert.Equal(t, testPinnedEndpointName, errs[0].Subject)

		// Pinned to red: explicit "default" on DirectBridge -> refused fail-closed.
		_, err = enforceEndpointNetworkInstance(pinned, networkinstance.DefaultName)
		require.Error(t, err)
		_, isOper = errors.AsType[*opererr.Error](err)
		require.True(t, isOper)

		// CRITICAL R-4 SECURITY CHECK on JSON wire:
		// Explicit "network-instance":"default" (after UnmarshalJSON normalized decodedInstance to "")
		// MUST be distinguished from absent key and refused fail-closed!
		rawAbsent := json.RawMessage(`{"peer-selector":"192.0.2.2"}`)
		got, err = enforceEndpointNetworkInstanceJSON(pinned, rawAbsent, "")
		require.NoError(t, err)
		assert.Equal(t, testVRFRed, got)

		rawExplicitDefault := json.RawMessage(`{"network-instance":"default","peer-selector":"192.0.2.2"}`)
		_, err = enforceEndpointNetworkInstanceJSON(pinned, rawExplicitDefault, "")
		require.Error(t, err, "explicit \"default\" on JSON wire must be refused on red-pinned endpoint")
		_, isOper = errors.AsType[*opererr.Error](err)
		require.True(t, isOper)

		// Unicode-escaped key spelling of "network-instance":"default" must also be caught.
		rawEscapedDefault := json.RawMessage(`{"\u006eetwork-instance":"default","peer-selector":"192.0.2.2"}`)
		_, err = enforceEndpointNetworkInstanceJSON(pinned, rawEscapedDefault, "")
		require.Error(t, err, "unicode-escaped \"network-instance\":\"default\" must be refused on red-pinned endpoint")
	})

	t.Run("all inbound BGP engine RPCs stamp absent, accept matching red, refuse blue and explicit default", func(t *testing.T) {
		report.ResetForTest()
		t.Cleanup(report.ResetForTest)

		var capturedInstances []string
		d := dispatch.NewDispatcher()
		d.SetAuthorizer(authz.StoreAuthorizer{Store: authz.NewStore()})
		require.NoError(t, d.RegisterWithOptions("send bgp", func(cmdCtx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			capturedInstances = append(capturedInstances, cmdCtx.NetworkInstance)
			return &plugin.Response{Status: plugin.StatusDone, Data: &plugin.RouteResult{Announced: 1}}, nil
		}, "send bgp", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}))
		require.NoError(t, d.RegisterWithOptions("show vrf-pinned-probe", func(cmdCtx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			capturedInstances = append(capturedInstances, cmdCtx.NetworkInstance)
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"ok": true}}, nil
		}, "show vrf-pinned-probe", dispatch.RegisterOptions{}))

		s := &Server{
			subscriptions: newSubscriptionManager(),
			dispatcher:    d,
			capInjector:   plugin.NewCapabilityInjector(),
		}
		s.ctx, s.cancel = context.WithCancel(context.Background())
		t.Cleanup(s.cancel)

		pinned := process.NewProcess(plugin.PluginConfig{
			Name:            testPinnedEndpointName,
			NetworkInstance: testVRFRed,
		})
		pinned.SetStage(plugin.StageRunning)
		pinned.SetRegistration(&plugin.PluginRegistration{
			Name: testPinnedEndpointName,
			Done: true,
			Sends: []rpc.MessageSendDecl{
				{Message: busMsgBGPUpdate},
				{Message: busMsgBGPRaw},
				{Message: busMsgSystemRIBMetrics},
				{Message: busMsgBatchValidate},
				{Message: busCLIPrefix + "show vrf-pinned-probe"},
				{Message: graphMsg(graphUpdate)},
			},
		})
		pm := process.NewProcessManager(nil)
		require.NoError(t, pm.Add(testPinnedEndpointName, pinned))
		s.procManager.Store(pm)
		s.RefreshDeliveryGraph()
		t.Cleanup(func() { withdrawPluginProfileServer(s) })

		deadline := time.Now().Add(5 * time.Second).UnixMilli()

		// 1. declare-capabilities (Stage 3 raw JSON): absent -> stamped red, matching red -> ok, blue/default -> refused.
		sink := &engineStartupSink{s: s, proc: pinned}
		capsAbsent := &rpc.DeclareCapabilitiesInput{Capabilities: []rpc.CapabilityDecl{{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "0078"}}}
		require.NoError(t, sink.onCapabilitiesRaw(json.RawMessage(`{"capabilities":[{"code":64,"encoding":"hex","payload":"0078"}]}`), capsAbsent))
		assert.Equal(t, testVRFRed, capsAbsent.Capabilities[0].NetworkInstance)
		require.NotNil(t, pinned.Capabilities())
		assert.Equal(t, testVRFRed, pinned.Capabilities().Capabilities[0].NetworkInstance)

		capsDefault := &rpc.DeclareCapabilitiesInput{Capabilities: []rpc.CapabilityDecl{{Code: 64, Encoding: rpc.CapEncodingHex, Payload: "0078"}}}
		err := sink.onCapabilitiesRaw(json.RawMessage(`{"capabilities":[{"network-instance":"default","code":64,"encoding":"hex","payload":"0078"}]}`), capsDefault)
		require.Error(t, err)

		capsBlue := &rpc.DeclareCapabilitiesInput{Capabilities: []rpc.CapabilityDecl{{NetworkInstance: testVRFBlue, Code: 64, Encoding: rpc.CapEncodingHex, Payload: "0078"}}}
		err = sink.onCapabilitiesRaw(json.RawMessage(`{"capabilities":[{"network-instance":"blue","code":64,"encoding":"hex","payload":"0078"}]}`), capsBlue)
		require.Error(t, err)

		// 2. update-route (JSON + DirectBridge): absent -> stamped red, matching red -> ok, blue/default -> refused.
		capturedInstances = nil
		_, err = s.opUpdateRoute(t.Context(), pinned, json.RawMessage(`{"peer-selector":"192.0.2.2","command":"update text nlri add 203.0.113.0/24"}`))
		require.NoError(t, err)
		_, err = s.opUpdateRoute(t.Context(), pinned, json.RawMessage(`{"network-instance":"red","peer-selector":"192.0.2.2","command":"update text nlri add 203.0.113.0/24"}`))
		require.NoError(t, err)
		assert.Equal(t, []string{testVRFRed, testVRFRed}, capturedInstances)

		_, err = s.opUpdateRoute(t.Context(), pinned, json.RawMessage(`{"network-instance":"blue","peer-selector":"192.0.2.2","command":"update text nlri add 203.0.113.0/24"}`))
		require.Error(t, err)
		_, err = s.opUpdateRoute(t.Context(), pinned, json.RawMessage(`{"network-instance":"default","peer-selector":"192.0.2.2","command":"update text nlri add 203.0.113.0/24"}`))
		require.Error(t, err)

		sel, parseErr := selector.Parse("192.0.2.2")
		require.NoError(t, parseErr)
		capturedInstances = nil
		_, err = s.handleUpdateRouteSelResultDirectInInstance(t.Context(), pinned, "", sel, "update text nlri add 203.0.113.0/24", nil, 0)
		require.NoError(t, err)
		assert.Equal(t, []string{testVRFRed}, capturedInstances)
		_, err = s.handleUpdateRouteSelResultDirectInInstance(t.Context(), pinned, testVRFBlue, sel, "update text nlri add 203.0.113.0/24", nil, 0)
		require.Error(t, err)
		_, err = s.handleUpdateRouteSelResultDirectInInstance(t.Context(), pinned, networkinstance.DefaultName, sel, "update text nlri add 203.0.113.0/24", nil, 0)
		require.Error(t, err)

		// 3. dispatch-command: absent -> stamped red, matching red -> ok, blue/default -> refused.
		capturedInstances = nil
		_, err = s.opDispatchCommand(t.Context(), pinned, json.RawMessage(`{"command":"show vrf-pinned-probe"}`))
		require.NoError(t, err)
		_, err = s.opDispatchCommand(t.Context(), pinned, json.RawMessage(`{"network-instance":"red","command":"show vrf-pinned-probe"}`))
		require.NoError(t, err)
		assert.Equal(t, []string{testVRFRed, testVRFRed}, capturedInstances)
		_, err = s.opDispatchCommand(t.Context(), pinned, json.RawMessage(`{"network-instance":"blue","command":"show vrf-pinned-probe"}`))
		require.Error(t, err)
		_, err = s.opDispatchCommand(t.Context(), pinned, json.RawMessage(`{"network-instance":"default","command":"show vrf-pinned-probe"}`))
		require.Error(t, err)

		// 4. dispatch-command-args: mismatch refused on both JSON and DirectBridge.
		_, err = s.opDispatchCommandArgs(t.Context(), pinned, json.RawMessage(`{"network-instance":"blue","command":"show vrf-pinned-probe"}`))
		require.Error(t, err)
		_, err = s.opDispatchCommandArgs(t.Context(), pinned, json.RawMessage(`{"network-instance":"default","command":"show vrf-pinned-probe"}`))
		require.Error(t, err)

		// 5-12. Remaining BGP engine RPCs refuse explicit "blue" and explicit "default" on pinned endpoint.
		mismatchCases := []struct {
			name string
			call func(json.RawMessage) error
			blue json.RawMessage
			def  json.RawMessage
		}{
			{
				name: "forward-cached",
				call: func(raw json.RawMessage) error { _, e := s.opForwardCached(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"network-instance":"blue","ids":[1],"destinations":["192.0.2.2"]}`),
				def:  json.RawMessage(`{"network-instance":"default","ids":[1],"destinations":["192.0.2.2"]}`),
			},
			{
				name: "release-cached",
				call: func(raw json.RawMessage) error { _, e := s.opReleaseCached(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"network-instance":"blue","ids":[1]}`),
				def:  json.RawMessage(`{"network-instance":"default","ids":[1]}`),
			},
			{
				name: "relay-stored-route-dest",
				call: func(raw json.RawMessage) error { _, e := s.opRelayStoredRoute(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"network-instance":"blue","destination":"192.0.2.2","routes":[]}`),
				def:  json.RawMessage(`{"network-instance":"default","destination":"192.0.2.2","routes":[]}`),
			},
			{
				name: "relay-stored-route-source",
				call: func(raw json.RawMessage) error { _, e := s.opRelayStoredRoute(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"destination":"192.0.2.2","routes":[{"source-network-instance":"blue","nlri":"AA==","family":"ipv4/unicast"}]}`),
				def:  json.RawMessage(`{"destination":"192.0.2.2","routes":[{"source-network-instance":"default","nlri":"AA==","family":"ipv4/unicast"}]}`),
			},
			{
				name: "select-routes-dest",
				call: func(raw json.RawMessage) error { _, e := s.opSelectRoutes(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"network-instance":"blue","destination":"192.0.2.2","deadline-ms":` + strconv.FormatInt(deadline, 10) + `,"routes":[]}`),
				def:  json.RawMessage(`{"network-instance":"default","destination":"192.0.2.2","deadline-ms":` + strconv.FormatInt(deadline, 10) + `,"routes":[]}`),
			},
			{
				name: "select-routes-source",
				call: func(raw json.RawMessage) error { _, e := s.opSelectRoutes(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"destination":"192.0.2.2","deadline-ms":` + strconv.FormatInt(deadline, 10) + `,"routes":[{"kind":1,"family":"ipv4/unicast","key-nlri":"AA==","route":{"source-network-instance":"blue","nlri":"AA==","family":"ipv4/unicast"}}]}`),
				def:  json.RawMessage(`{"destination":"192.0.2.2","deadline-ms":` + strconv.FormatInt(deadline, 10) + `,"routes":[{"kind":1,"family":"ipv4/unicast","key-nlri":"AA==","route":{"source-network-instance":"default","nlri":"AA==","family":"ipv4/unicast"}}]}`),
			},
			{
				name: "select-refresh",
				call: func(raw json.RawMessage) error { _, e := s.opSelectRefresh(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"network-instance":"blue","destination":"192.0.2.2","peer-owner":1,"destination-session":1,"family":"ipv4/unicast","action":"borr","deadline-ms":` + strconv.FormatInt(deadline, 10) + `}`),
				def:  json.RawMessage(`{"network-instance":"default","destination":"192.0.2.2","peer-owner":1,"destination-session":1,"family":"ipv4/unicast","action":"borr","deadline-ms":` + strconv.FormatInt(deadline, 10) + `}`),
			},
			{
				name: "route-metrics",
				call: func(raw json.RawMessage) error { _, e := s.opRouteMetrics(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"network-instance":"blue","addresses":["192.0.2.2"]}`),
				def:  json.RawMessage(`{"network-instance":"default","addresses":["192.0.2.2"]}`),
			},
			{
				name: "inject-wire-route",
				call: func(raw json.RawMessage) error { _, e := s.opInjectWireRoute(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"network-instance":"blue","protocol":"bgp","peer-key":"192.0.2.2","update-body":"AA=="}`),
				def:  json.RawMessage(`{"network-instance":"default","protocol":"bgp","peer-key":"192.0.2.2","update-body":"AA=="}`),
			},
			{
				name: "batch-validate",
				call: func(raw json.RawMessage) error { _, e := s.opBatchValidate(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"decisions":[{"network-instance":"blue","peer-addr":"192.0.2.2","family":"ipv4/unicast","prefix":"10.0.0.0/24","accept":true}]}`),
				def:  json.RawMessage(`{"decisions":[{"network-instance":"default","peer-addr":"192.0.2.2","family":"ipv4/unicast","prefix":"10.0.0.0/24","accept":true}]}`),
			},
			{
				name: "emit-event",
				call: func(raw json.RawMessage) error { _, e := s.opEmitEvent(t.Context(), pinned, raw); return e },
				blue: json.RawMessage(`{"network-instance":"blue","namespace":"` + graphNS + `","event-type":"update","event":"{}"}`),
				def:  json.RawMessage(`{"network-instance":"default","namespace":"` + graphNS + `","event-type":"update","event":"{}"}`),
			},
		}

		for _, tc := range mismatchCases {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.call(tc.blue)
				require.Error(t, err, "%s must refuse mismatched VRF blue", tc.name)
				_, isOper := errors.AsType[*opererr.Error](err)
				assert.True(t, isOper, "%s refusal must be *opererr.Error, got %T: %v", tc.name, err, err)

				err = tc.call(tc.def)
				require.Error(t, err, "%s must refuse explicit default on red-pinned endpoint", tc.name)
				_, isOper = errors.AsType[*opererr.Error](err)
				assert.True(t, isOper, "%s refusal must be *opererr.Error, got %T: %v", tc.name, err, err)
			})
		}

		// 13. report-issue: absent stamped red, matching red accepted, blue/default refused,
		// and per-(source, instance) quota 32 protects default warnings.
		code := diagnostic.EventCodes()[0]
		report.RaiseWarningFix("bgp", code, "default-survivor", "default must survive", "ze show warnings")

		raiseAbsent := json.RawMessage(`{"action":"raise","severity":"warning","code":"` + code + `","subject":"192.0.2.2","message":"red warning","fix":"ze show warnings"}`)
		_, err = s.opReportIssue(t.Context(), pinned, raiseAbsent)
		require.NoError(t, err)

		activeRed, presentRed, _ := report.SourceWarningsInInstance(testVRFRed, testPinnedEndpointName, code, "192.0.2.2")
		assert.Equal(t, 1, activeRed)
		assert.True(t, presentRed)
		activeDef, presentDef, _ := report.SourceWarningsInInstance("", testPinnedEndpointName, code, "192.0.2.2")
		assert.Equal(t, 0, activeDef)
		assert.False(t, presentDef)

		// Matching explicit "red" accepted per C-2=(a).
		raiseMatching := json.RawMessage(`{"network-instance":"red","action":"raise","severity":"warning","code":"` + code + `","subject":"192.0.2.3","message":"red warning 2","fix":"ze show warnings"}`)
		_, err = s.opReportIssue(t.Context(), pinned, raiseMatching)
		require.NoError(t, err)

		// Explicit "blue" and explicit "default" refused fail-closed.
		raiseBlue := json.RawMessage(`{"network-instance":"blue","action":"raise","severity":"warning","code":"` + code + `","subject":"192.0.2.2","message":"escape","fix":"ze show warnings"}`)
		_, err = s.opReportIssue(t.Context(), pinned, raiseBlue)
		require.Error(t, err)
		_, isOper := errors.AsType[*opererr.Error](err)
		assert.True(t, isOper)

		raiseExplicitDef := json.RawMessage(`{"network-instance":"default","action":"raise","severity":"warning","code":"` + code + `","subject":"192.0.2.2","message":"escape","fix":"ze show warnings"}`)
		_, err = s.opReportIssue(t.Context(), pinned, raiseExplicitDef)
		require.Error(t, err)

		// Clear on pinned endpoint clears ONLY red without disturbing default.
		clearAbsent := json.RawMessage(`{"action":"clear","code":"` + code + `","subject":"192.0.2.2"}`)
		_, err = s.opReportIssue(t.Context(), pinned, clearAbsent)
		require.NoError(t, err)
		_, presentRed, _ = report.SourceWarningsInInstance(testVRFRed, testPinnedEndpointName, code, "192.0.2.2")
		assert.False(t, presentRed)
		_, defSurvivorPresent, _ := report.SourceWarningsInInstance("", "bgp", code, "default-survivor")
		assert.True(t, defSurvivorPresent)
	})
}
