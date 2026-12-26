// Design: docs/architecture/fleet-config.md -- seam tests proving Server, Dispatcher, and CommandContext satisfy managed/hub interfaces.
// Related: fleet_seams.go -- CommandContext.FleetScopeAuth, Server/Dispatcher SampleSourceBackend.

package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	_ managedhub.FleetScopeContext   = (*dispatch.CommandContext)(nil)
	_ managedhub.SampleSourceBackend = (*Server)(nil)
	_ managedhub.SampleSourceBackend = (*dispatch.Dispatcher)(nil)
)

type seamFleetSnapshotResponse struct {
	plugin.DataMarker
	fleet.SourceSnapshot
}

func startSeamMockSourcePlugin(
	t *testing.T,
	d *dispatch.Dispatcher,
	procName string,
	cmdName string,
	answer func(ctx context.Context, input *rpc.ExecuteCommandInput) []byte,
) *atomic.Int32 {
	t.Helper()
	engineEnd, pluginEnd := net.Pipe()
	var calls atomic.Int32
	done := make(chan struct{})

	proc := process.NewProcess(plugin.PluginConfig{Name: procName})
	proc.SetConn(muxPluginConn(t, engineEnd))
	markProcessRunning(t, proc)

	results := d.Registry().Register(proc, []dispatch.CommandDef{{Name: cmdName}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, results[0].Error)

	go func() {
		defer close(done)
		conn := rpc.NewConn(pluginEnd, pluginEnd)
		for {
			req, err := conn.ReadRequest(t.Context())
			if err != nil {
				return
			}
			calls.Add(1)
			var input rpc.ExecuteCommandInput
			_ = json.Unmarshal(req.Params, &input)
			payload := answer(t.Context(), &input)
			if payload == nil {
				return
			}
			_ = rpc.WriteDocumentAnswer(conn.AnswerWriter(t.Context()), req.ID, rpc.AnswerTail{}, payload)
		}
	}()

	t.Cleanup(func() {
		_ = engineEnd.Close()
		_ = pluginEnd.Close()
		<-done
	})

	return &calls
}

// TestServerAndDispatcherSampleSourceSeam proves that *Server and *Dispatcher
// satisfy managed/hub.SampleSourceBackend over real hidden builtin commands,
// builtin proxies forwarding to running plugins over PluginConn, and direct
// plugin commands while skipping stopped plugin processes.
//
// VALIDATES: AC-1 sample-source seam between plugin/server and managed/hub.
// PREVENTS: hidden source commands going unseen, builtin proxies losing
// CommandContext.Server, or stopped plugin commands being dispatched.
func TestServerAndDispatcherSampleSourceSeam(t *testing.T) {
	t.Parallel()

	d := dispatch.NewDispatcher()
	s := &Server{dispatcher: d}

	var observedUser string
	require.NoError(t, d.RegisterWithOptions("show fleet source host", func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		observedUser = ctx.Username
		return plugin.NewResponse(plugin.StatusDone, seamFleetSnapshotResponse{
			Owner: fleet.SampleOwnerHost,
			Readings: []fleet.SourceReading{
				{Figure: fleet.FigureUptime, Unit: fleet.SampleUnitSeconds, Value: 3600},
				{Figure: fleet.FigureCPUUsed, Unit: fleet.SampleUnitPercent, Value: 42.5},
			},
		}), nil
	}, "Host source", dispatch.RegisterOptions{Hidden: true, ReadOnly: true}))

	require.NoError(t, d.RegisterWithOptions("show fleet source iface", func(ctx *dispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		disp := ctx.Dispatcher()
		if disp == nil {
			return nil, errors.New("missing dispatcher on CommandContext.Server")
		}
		return disp.ForwardToPlugin(ctx, "show fleet source iface", nil, ctx.PeerSelector())
	}, "Iface proxy", dispatch.RegisterOptions{Hidden: true, ReadOnly: true, PluginProxy: true}))

	bindCommandNodes(d.Registry(),
		commandNodeFixture{path: "show fleet source", hidden: true},
		commandNodeFixture{path: "show fleet source iface"},
		commandNodeFixture{path: "show fleet source bgp-rib"},
		commandNodeFixture{path: "show fleet source bgp-peer"},
	)

	ifaceCalls := startSeamMockSourcePlugin(t, d, "iface", "show fleet source iface", func(context.Context, *rpc.ExecuteCommandInput) []byte {
		return []byte(`{"owner":"iface","readings":[{"figure":"interfaces-up","unit":"count","value":4},{"figure":"traffic-in","unit":"bps","value":125000}]}`)
	})
	ribCalls := startSeamMockSourcePlugin(t, d, "bgp-rib", "show fleet source bgp-rib", func(context.Context, *rpc.ExecuteCommandInput) []byte {
		return []byte(`{"owner":"bgp-rib","readings":[{"figure":"routes-held","unit":"count","value":9123}]}`)
	})

	stoppedProc := process.NewProcess(plugin.PluginConfig{Name: "stopped-source"})
	res := d.Registry().Register(stoppedProc, []dispatch.CommandDef{{Name: "show fleet source bgp-peer"}})
	require.True(t, res[0].OK, res[0].Error)

	pluginSources := d.Registry().All()
	require.Len(t, pluginSources, 3)
	for _, source := range pluginSources {
		assert.True(t, source.Hidden, "hidden plugin source %q must stay out of visible discovery", source.Name)
	}
	assert.Empty(t, d.Registry().Complete("show fleet source"), "hidden plugin sources must stay out of completion")
	assert.NotContains(t, s.SampleSourceCommandNames(), "show fleet source bgp-peer", "stopped plugin must be excluded")

	now := time.Date(2026, 11, 26, 12, 30, 0, 0, time.UTC)
	report, err := managedhub.CollectFleetSampleReport(t.Context(), s, now)
	require.NoError(t, err)

	assert.Equal(t, aaa.ReservedInternalRPCIdentity, observedUser)
	assert.Equal(t, int32(1), ifaceCalls.Load(), "deduplicated proxy+plugin must be called once per tick")
	assert.Equal(t, int32(1), ribCalls.Load())
	assert.Equal(t, []fleet.SampleReading{
		{Figure: fleet.FigureCPUUsed, Value: 42.5},
		{Figure: fleet.FigureUptime, Value: 3600},
		{Figure: fleet.FigureInterfacesUp, Value: 4},
		{Figure: fleet.FigureTrafficIn, Value: 125000},
		{Figure: fleet.FigureRoutesHeld, Value: 9123},
	}, report.Samples)

	// Standalone *Dispatcher also satisfies SampleSourceBackend for non-proxy builtins.
	standalone := dispatch.NewDispatcher()
	require.NoError(t, standalone.RegisterWithOptions("show fleet source host", func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"host","readings":[{"figure":"load-1m","unit":"number","value":0.5}]}`)), nil
	}, "Host source", dispatch.RegisterOptions{Hidden: true, ReadOnly: true}))
	standaloneReport, err := managedhub.CollectFleetSampleReport(t.Context(), standalone, now)
	require.NoError(t, err)
	assert.Equal(t, []fleet.SampleReading{{Figure: fleet.FigureLoad1m, Value: 0.5}}, standaloneReport.Samples)

	// A hanging real PluginConn source times out under per-source budget without disrupting healthy builtins.
	timeoutDisp := dispatch.NewDispatcher()
	require.NoError(t, timeoutDisp.RegisterWithOptions("show fleet source host", func(*dispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"owner":"host","readings":[{"figure":"memory-used","unit":"bytes","value":1024}]}`)), nil
	}, "Host source", dispatch.RegisterOptions{Hidden: true, ReadOnly: true}))
	startSeamMockSourcePlugin(t, timeoutDisp, "bgp-rib", "show fleet source bgp-rib", func(ctx context.Context, _ *rpc.ExecuteCommandInput) []byte {
		<-ctx.Done()
		return nil
	})
	timeoutCollector := managedhub.NewFleetSampleCollector(timeoutDisp)
	timeoutCollector.SetPerSourceTimeout(40 * time.Millisecond)
	timeoutReport, err := timeoutCollector.Collect(t.Context(), now)
	require.NoError(t, err)
	assert.Equal(t, []fleet.SampleReading{{Figure: fleet.FigureMemoryUsed, Value: 1024}}, timeoutReport.Samples)
}

// TestCommandContextFleetScopeAuthSeam proves *CommandContext satisfies
// managed/hub.FleetScopeContext with request-over-dispatcher authorizer
// precedence and fail-closed typed nil behavior.
//
// VALIDATES: AC-1 CommandContext.FleetScopeAuth seam and typed-nil fail-closed guard.
// PREVENTS: typed nil *CommandContext failing open or ctx.Authorizer being ignored.
func TestCommandContextFleetScopeAuthSeam(t *testing.T) {
	t.Parallel()

	var typedNil *dispatch.CommandContext
	assert.False(t, managedhub.AuthorizeFleetDevice(typedNil, "edge-01"), "typed nil *CommandContext must fail closed")

	// Policy-free server (no request or dispatcher authorizer) allows all non-empty device names and denies empty names.
	noRBACSrv, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	noRBACCtx := &dispatch.CommandContext{Server: noRBACSrv, Username: "operator"}
	noRBACScope := managedhub.ResolveFleetDeviceScope(noRBACCtx)
	assert.True(t, noRBACScope.AllowsDevice("edge-01"))
	assert.True(t, noRBACScope.AllowsDevice("core-01"))
	assert.False(t, noRBACScope.AllowsDevice(""))
	assert.Equal(t, []string{"edge-01", "core-01"}, noRBACScope.FilterDeviceNames([]string{"edge-01", "", "core-01"}))

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "fleet-west",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name edge-.*$", Regex: true},
			},
		},
	})
	store.AddProfile(authz.Profile{
		Name: "fleet-core",
		Run: authz.Section{
			Default: authz.Deny,
			Entries: []authz.Entry{
				{Number: 10, Action: authz.Allow, Match: "^show fleet device \\| limit name core-.*$", Regex: true},
			},
		},
	})
	store.AssignProfiles("west-op", []string{"fleet-west"})

	srv, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	srv.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: store})

	// Falls back to dispatcher authorizer.
	ctxFallback := &dispatch.CommandContext{Server: srv, Username: "west-op"}
	assert.True(t, managedhub.AuthorizeFleetDevice(ctxFallback, "edge-01"))
	assert.False(t, managedhub.AuthorizeFleetDevice(ctxFallback, "core-01"))

	// Request-carried authorizer takes precedence over dispatcher authorizer.
	ctxOverride := &dispatch.CommandContext{
		Server:     srv,
		Username:   "west-op",
		Authorizer: authz.StoreAuthorizer{Store: store}.BindProfiles([]string{"fleet-core"}),
	}
	assert.False(t, managedhub.AuthorizeFleetDevice(ctxOverride, "edge-01"))
	assert.True(t, managedhub.AuthorizeFleetDevice(ctxOverride, "core-01"))
}
