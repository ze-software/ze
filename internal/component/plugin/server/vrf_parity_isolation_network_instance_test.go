// Design: docs/architecture/api/process-protocol.md -- internal DirectBridge vs forced JSON RPC VRF parity and end-to-end overlapping-IP isolation
// Related: endpoint_network_instance.go, dispatch_registry.go, delivery_graph.go, startup_claims.go, source_policy.go

package server

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"sync"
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
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/source"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const parityPluginName = "vrf-parity-plugin"

// parityObservation records what the server observed across DirectBridge and
// forced JSON RPC runs so both transports are compared field for field.
type parityObservation struct {
	updateInstances      []string
	commandInstances     []string
	commandArgsInstances []string
	sourcePolicySeen     []rpc.SourcePolicyInput
	warningPresentDef    bool
	warningPresentRed    bool
}

// runParityScenario starts parityPluginName inside a real Server using either
// internal DirectBridge (forceWire=false) or forced JSON RPC through
// registry.WrapRunnerForTest (forceWire=true), then executes BGP engine RPCs
// and callbacks for both default ("") and VRF "red".
func runParityScenario(t *testing.T, forceWire bool) parityObservation {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })

	var obsMu sync.Mutex
	var obs parityObservation

	d := dispatch.NewDispatcher()
	d.SetAuthorizer(authz.StoreAuthorizer{Store: authz.NewStore()})
	require.NoError(t, d.RegisterWithOptions("send bgp", func(cmdCtx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		obsMu.Lock()
		obs.updateInstances = append(obs.updateInstances, cmdCtx.NetworkInstance)
		obsMu.Unlock()
		return &plugin.Response{Status: plugin.StatusDone, Data: &plugin.RouteResult{Announced: 1}}, nil
	}, "send bgp", dispatch.RegisterOptions{ArgDefs: freeTextArgs()}))
	require.NoError(t, d.RegisterWithOptions("show vrf-parity-probe", func(cmdCtx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		obsMu.Lock()
		obs.commandInstances = append(obs.commandInstances, cmdCtx.NetworkInstance)
		obsMu.Unlock()
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"instance": cmdCtx.NetworkInstance}}, nil
	}, "show vrf-parity-probe", dispatch.RegisterOptions{}))

	s, _ := newLifecycleStartupServer(t)
	s.dispatcher = d
	s.capInjector = plugin.NewCapabilityInjector()

	pluginReady := make(chan *sdk.Plugin, 1)
	pluginStop := make(chan struct{})
	pluginExited := make(chan struct{})

	parityCommands := []rpc.CommandDecl{
		{Name: "request vrf parity-args"},
	}
	paritySends := []rpc.MessageSendDecl{
		{Message: busMsgBGPUpdate},
		{Message: busMsgBGPRaw},
		{Message: busCLIPrefix + "show vrf-parity-probe"},
		{Message: busCLIPrefix + "request vrf parity-args"},
		{Message: graphMsg(graphUpdate)},
	}
	parityReceives := []rpc.MessageReceiveDecl{
		{Message: graphMsg(graphUpdate)},
	}

	require.NoError(t, registry.Register(registry.Registration{
		Name:        parityPluginName,
		Description: "VRF DirectBridge and JSON RPC parity test plugin",
		Commands:    parityCommands,
		Sends:       paritySends,
		Receives:    parityReceives,
		CLIHandler:  func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			defer close(pluginExited)
			p := sdk.NewWithConn(parityPluginName, conn)
			p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
			p.OnSourcePolicy(func(_ context.Context, input rpc.SourcePolicyInput) error {
				obsMu.Lock()
				obs.sourcePolicySeen = append(obs.sourcePolicySeen, input)
				obsMu.Unlock()
				return nil
			})
			p.OnExecuteCommand(func(_, _ string, _ []string, peer string, _ []sdk.PipeOperation) (string, any, error) {
				obsMu.Lock()
				obs.commandArgsInstances = append(obs.commandArgsInstances, peer)
				obsMu.Unlock()
				return rpc.StatusDone, map[string]any{"ok": true}, nil
			})
			p.OnStarted(func(_ context.Context) error {
				pluginReady <- p
				return nil
			})
			defer func() { _ = p.Close() }() // Teardown: Run's exit code is what the fixture reports.
			reg := &sdk.Registration{
				Commands: parityCommands,
				Sends:    paritySends,
				Receives: parityReceives,
			}
			ctx, cancel := context.WithCancel(s.Context())
			go func() {
				<-pluginStop
				cancel()
			}()
			if err := p.Run(ctx, reg); err != nil {
				return 1
			}
			return 0
		},
	}))

	if forceWire {
		restore, err := registry.WrapRunnerForTest(parityPluginName, func(conn net.Conn) net.Conn {
			return struct{ net.Conn }{conn}
		})
		require.NoError(t, err)
		t.Cleanup(func() {
			close(pluginStop)
			if pm := s.procManager.Load(); pm != nil {
				pm.Stop()
			}
			<-pluginExited
			require.NoError(t, restore())
		})
	} else {
		t.Cleanup(func() {
			close(pluginStop)
			if pm := s.procManager.Load(); pm != nil {
				pm.Stop()
			}
			<-pluginExited
		})
	}

	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{{
		Name:     parityPluginName,
		Internal: true,
		Encoder:  plugin.EncodingJSON,
	}}))
	s.RefreshDeliveryGraph()
	t.Cleanup(func() { withdrawPluginProfileServer(s) })

	var p *sdk.Plugin
	select {
	case p = <-pluginReady:
	case <-time.After(5 * time.Second):
		t.Fatal("parity plugin did not reach OnStarted")
	}

	// Verify transport mode actually matches forceWire (DirectBridge active vs hidden).
	proc := s.procManager.Load().Get(parityPluginName)
	require.NotNil(t, proc)
	if forceWire {
		assert.False(t, proc.Conn().HasBridge(), "WrapRunnerForTest must force framed JSON RPC")
	} else {
		assert.True(t, proc.Conn().HasBridge(), "internal run must use DirectBridge")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	sel, err := selector.Parse(testOverlapPeerIP)
	require.NoError(t, err)

	// 1. UpdateRouteSelWithMetaResultInInstance for default ("") and red ("red").
	outDef, err := p.UpdateRouteSelWithMetaResultInInstance(ctx, "", sel, "update text nlri add 203.0.113.0/24", nil)
	require.NoError(t, err)
	assert.Equal(t, uint32(1), outDef.Announced)

	outRed, err := p.UpdateRouteSelWithMetaResultInInstance(ctx, testVRFRed, sel, "update text nlri add 203.0.113.0/24", nil)
	require.NoError(t, err)
	assert.Equal(t, uint32(1), outRed.Announced)

	// Invalid network-instance label refused identically on both transports.
	_, err = p.UpdateRouteSelWithMetaResultInInstance(ctx, "invalid..vrf", sel, "update text nlri add 203.0.113.0/24", nil)
	require.Error(t, err)

	// 2. DispatchCommandInInstance for default and red.
	status, _, err := p.DispatchCommandInInstance(ctx, "", "show vrf-parity-probe")
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)

	status, _, err = p.DispatchCommandInInstance(ctx, testVRFRed, "show vrf-parity-probe")
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)

	// 3. DispatchCommandArgsInInstance for default and red.
	status, _, err = p.DispatchCommandArgsInInstance(ctx, "", "request vrf parity-args", nil, "192.0.2.2")
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)

	status, _, err = p.DispatchCommandArgsInInstance(ctx, testVRFRed, "request vrf parity-args", nil, "192.0.2.3")
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)

	// 4. EmitEventInInstance for default and red (zero subscribers -> delivered 0, no error).
	delivered, err := p.EmitEventInInstance(ctx, "", graphNS, graphUpdate, "", "", `{"vrf":"default"}`)
	require.NoError(t, err)
	assert.Equal(t, 0, delivered)

	delivered, err = p.EmitEventInInstance(ctx, testVRFRed, graphNS, graphUpdate, "", "", `{"vrf":"red"}`)
	require.NoError(t, err)
	assert.Equal(t, 0, delivered)

	// 5. ReportIssue (default and red) + ClearIssueInInstance.
	code := diagnostic.EventCodes()[0]
	require.NoError(t, p.RaiseIssue(ctx, sdk.Issue{
		Severity: rpc.ReportWarning,
		Code:     code,
		Subject:  testOverlapPeerIP,
		Message:  "default parity warning",
		Fix:      "ze show warnings",
	}))
	require.NoError(t, p.RaiseIssue(ctx, sdk.Issue{
		NetworkInstance: testVRFRed,
		Severity:        rpc.ReportWarning,
		Code:            code,
		Subject:         testOverlapPeerIP,
		Message:         "red parity warning",
		Fix:             "ze show warnings",
	}))
	_, presentDef, _ := report.SourceWarningsInInstance("", parityPluginName, code, testOverlapPeerIP)
	_, presentRed, _ := report.SourceWarningsInInstance(testVRFRed, parityPluginName, code, testOverlapPeerIP)

	// Clear ONLY red -> default warning remains.
	require.NoError(t, p.ClearIssueInInstance(ctx, testVRFRed, code, testOverlapPeerIP))
	_, stillDef, _ := report.SourceWarningsInInstance("", parityPluginName, code, testOverlapPeerIP)
	_, stillRed, _ := report.SourceWarningsInInstance(testVRFRed, parityPluginName, code, testOverlapPeerIP)
	assert.True(t, stillDef, "clearing red must preserve default warning")
	assert.False(t, stillRed, "clearing red must remove red warning")

	// 6. SourcePolicy callback for default and red over the live connection.
	owners, err := s.CaptureSourcePolicyOwnersOf([]string{parityPluginName})
	require.NoError(t, err)
	require.Len(t, owners, 1)

	for _, inst := range []string{"", testVRFRed} {
		require.NoError(t, owners[0].Call(ctx, rpc.SourcePolicyInput{
			TransactionID: "tx-parity",
			Operation:     rpc.SourcePolicyPrepare,
			Source:        rpc.SourcePolicyIdentity{NetworkInstance: inst, Peer: testOverlapPeerIP, PeerOwner: 1, SessionGeneration: 2, PolicyEpoch: 3},
			DeadlineMS:    time.Now().Add(5 * time.Second).UnixMilli(),
		}))
	}

	obsMu.Lock()
	defer obsMu.Unlock()
	obs.warningPresentDef = presentDef
	obs.warningPresentRed = presentRed
	return obs
}

// VALIDATES: Internal DirectBridge and forced JSON RPC (WrapRunnerForTest)
// wiring reaches all VRF-aware RPC and callback handlers (Wiring Test row 3).
// PREVENTS: broken transport wiring or dead DirectBridge VRF slots.
func TestBGPVRFWireAndBridgeParityWiring(t *testing.T) {
	directObs := runParityScenario(t, false)
	assert.Equal(t, []string{"", testVRFRed}, directObs.updateInstances)
	assert.Equal(t, []string{"", testVRFRed}, directObs.commandInstances)
	assert.Equal(t, []string{"192.0.2.2", "192.0.2.3"}, directObs.commandArgsInstances)
	assert.True(t, directObs.warningPresentDef)
	assert.True(t, directObs.warningPresentRed)
	require.Len(t, directObs.sourcePolicySeen, 2)
	assert.Empty(t, directObs.sourcePolicySeen[0].Source.NetworkInstance)
	assert.Equal(t, testVRFRed, directObs.sourcePolicySeen[1].Source.NetworkInstance)
}

// VALIDATES: Internal DirectBridge and forced JSON RPC (via
// registry.WrapRunnerForTest) produce identical NetworkInstance propagation,
// warning isolation, source-policy receipts, and invalid-label refusals for
// both default and VRF "red" (AC-3).
// PREVENTS: divergence between in-process DirectBridge plugins and forked
// external plugins on VRF-aware RPCs and callbacks (R-2).
func TestBGPVRFWireAndBridgeParity(t *testing.T) {
	directObs := runParityScenario(t, false)
	wireObs := runParityScenario(t, true)

	assert.Equal(t, directObs.updateInstances, wireObs.updateInstances)
	assert.Equal(t, directObs.commandInstances, wireObs.commandInstances)
	assert.Equal(t, directObs.commandArgsInstances, wireObs.commandArgsInstances)
	assert.Equal(t, directObs.warningPresentDef, wireObs.warningPresentDef)
	assert.Equal(t, directObs.warningPresentRed, wireObs.warningPresentRed)

	require.Len(t, directObs.sourcePolicySeen, 2)
	require.Len(t, wireObs.sourcePolicySeen, 2)
	for i := range directObs.sourcePolicySeen {
		assert.Equal(t, directObs.sourcePolicySeen[i].Source, wireObs.sourcePolicySeen[i].Source)
		assert.Equal(t, directObs.sourcePolicySeen[i].Operation, wireObs.sourcePolicySeen[i].Operation)
	}
}

// VALIDATES: End-to-end User Story 1 isolation for overlapping peer 192.0.2.2
// configured simultaneously in default and VRF "red" across DeliveryGraph,
// Dissemination, CapabilityInjector, ExclusiveClaims, source.DefaultRegistry,
// and report (via opReportIssue), while ProcessManager remains strictly
// single-name (AC-4).
// PREVENTS: cross-VRF aliasing, overwrite, capability collision, or warning
// eviction between overlapping peers in default and red (R-3, R-5).
func TestOverlappingPeerIsolationAcrossVRFs(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	// 1. Single-name ProcessManager with one multi-VRF built-in plugin and one red-pinned external endpoint.
	pm := process.NewProcessManager(nil)
	ribProc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib", Internal: true})
	ribProc.SetStage(plugin.StageRunning)
	ribProc.SetRegistration(&plugin.PluginRegistration{
		Name: "bgp-rib",
		Done: true,
		Sends: []rpc.MessageSendDecl{
			{Message: graphMsg(graphUpdate)},
		},
		Receives: []rpc.MessageReceiveDecl{
			{Message: graphMsg(graphUpdate), Tags: graphDirTag(events.DirectionReceived)},
			{Message: graphMsg(graphState)},
		},
	})
	pinnedRed := process.NewProcess(plugin.PluginConfig{
		Name:            testPinnedEndpointName,
		NetworkInstance: testVRFRed,
		Run:             "ze exabgp plugin -- ./red.py",
	})
	pinnedRed.SetStage(plugin.StageRunning)
	pinnedRed.SetRegistration(&plugin.PluginRegistration{
		Name: testPinnedEndpointName,
		Done: true,
		Sends: []rpc.MessageSendDecl{
			{Message: graphMsg(graphUpdate)},
		},
		Receives: []rpc.MessageReceiveDecl{
			{Message: graphMsg(graphUpdate), Tags: graphDirTag(events.DirectionReceived)},
			{Message: graphMsg(graphState)},
		},
	})
	require.NoError(t, pm.Add("bgp-rib", ribProc))
	require.NoError(t, pm.Add(testPinnedEndpointName, pinnedRed))
	require.Len(t, pm.AllProcesses(), 2, "ProcessManager must stay single-name with zero ghost copies")

	// 2. DeliveryGraph isolates overlapping 192.0.2.2 in default and red.
	ns, update, _ := graphIDs(t)
	s := newSubscriptionServer()
	s.ctx, s.cancel = context.WithCancel(context.Background())
	t.Cleanup(s.cancel)
	s.procManager.Store(pm)
	s.capInjector = plugin.NewCapabilityInjector()

	peers := []busgraph.DeliveryPeer{
		{Addr: testOverlapPeerIP, Name: "ce-def", Path: "/" + graphNS + "/peer/ce-def"},
		{Addr: testOverlapPeerIP, Name: "ce-red", Path: "/network/instance/red/" + graphNS + "/peer/ce-red"},
	}
	require.NoError(t, s.SetDeliveryGraph(graphNS, peers))
	g := s.DeliveryGraph()

	assert.Equal(t, []string{"bgp-rib"}, g.ReceiversInInstance("", ns, update, events.DirReceived, testOverlapPeerIP))
	assert.Equal(t, []string{"bgp-rib", testPinnedEndpointName}, g.ReceiversInInstance(testVRFRed, ns, update, events.DirReceived, testOverlapPeerIP))
	assert.True(t, g.RecipientOmitInstance(testPinnedEndpointName))
	assert.False(t, g.RecipientOmitInstance("bgp-rib"))

	// 3. CapabilityInjector isolates per-peer capabilities for 192.0.2.2 in default vs red.
	sink := &engineStartupSink{s: s, proc: ribProc}
	require.NoError(t, sink.onCapabilities(&rpc.DeclareCapabilitiesInput{
		Capabilities: []rpc.CapabilityDecl{
			{Code: 9, Encoding: rpc.CapEncodingHex, Payload: "00", Peers: []string{testOverlapPeerIP}},
			{NetworkInstance: testVRFRed, Code: 9, Encoding: rpc.CapEncodingHex, Payload: "01", Peers: []string{testOverlapPeerIP}},
		},
	}))
	defCaps := s.capInjector.CapabilitiesForPeerInInstance("", testOverlapPeerIP)
	redCaps := s.capInjector.CapabilitiesForPeerInInstance(testVRFRed, testOverlapPeerIP)
	require.Len(t, defCaps, 1)
	require.Len(t, redCaps, 1)
	assert.Equal(t, []byte{0x00}, defCaps[0].Value)
	assert.Equal(t, []byte{0x01}, redCaps[0].Value)

	// 4. ExclusiveClaims isolates default vs red scopes.
	defScope := networkinstance.DefaultScope()
	redScope, err := networkinstance.NamedScope(testVRFRed)
	require.NoError(t, err)
	require.NoError(t, s.RecordClaim(defScope, "bgp-peer-up-replay", "bgp-rs"))
	require.NoError(t, s.RecordClaim(redScope, "bgp-peer-up-replay", testPinnedEndpointName))
	assert.Equal(t, []string{"bgp-peer-up-replay"}, s.UnheldRolesInInstance(defScope, []*process.Process{pinnedRed}, nil))
	assert.Empty(t, s.UnheldRolesInInstance(redScope, []*process.Process{pinnedRed}, nil))

	// 5. source.Registry isolates SourceID for overlapping 192.0.2.2 in default vs red.
	srcReg := source.NewRegistry()
	ip := netip.MustParseAddr(testOverlapPeerIP)
	defID := srcReg.RegisterPeerInInstance("", ip, 65001)
	redID := srcReg.RegisterPeerInInstance(testVRFRed, ip, 65100)
	assert.NotEqual(t, defID, redID)
	gotDefID, okDef := srcReg.LookupPeerInInstance("", ip)
	gotRedID, okRed := srcReg.LookupPeerInInstance(testVRFRed, ip)
	require.True(t, okDef)
	require.True(t, okRed)
	assert.Equal(t, defID, gotDefID)
	assert.Equal(t, redID, gotRedID)

	// 6. Report bus via opReportIssue isolates warnings for 192.0.2.2 in default vs red.
	code := diagnostic.EventCodes()[0]
	_, err = s.opReportIssue(t.Context(), ribProc, json.RawMessage(
		`{"action":"raise","severity":"warning","code":"`+code+`","subject":"`+testOverlapPeerIP+`","message":"default peer warning","fix":"ze show warnings"}`))
	require.NoError(t, err)
	_, err = s.opReportIssue(t.Context(), ribProc, json.RawMessage(
		`{"network-instance":"red","action":"raise","severity":"warning","code":"`+code+`","subject":"`+testOverlapPeerIP+`","message":"red peer warning","fix":"ze show warnings"}`))
	require.NoError(t, err)

	_, hasDef, _ := report.SourceWarningsInInstance("", "bgp-rib", code, testOverlapPeerIP)
	_, hasRed, _ := report.SourceWarningsInInstance(testVRFRed, "bgp-rib", code, testOverlapPeerIP)
	assert.True(t, hasDef)
	assert.True(t, hasRed)
}
