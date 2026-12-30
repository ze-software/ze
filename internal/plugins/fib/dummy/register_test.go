// VALIDATES: fib-dummy plugin registration, single-source command and send
// declarations, config parsing, metrics series registration, and RFC 4724
// Graceful Restart Forwarding State bit behavior (AC-1, AC-9, AC-10, AC-11,
// AC-12, AC-13, AC-14).
// PREVENTS: fib-dummy claiming a data plane, drifting between registry and
// Stage 1 declarations, claiming forwarding state preservation, or misstating
// held routes as programmed in its command help.
package fibdummy

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type recordingMetricsRegistry struct {
	metrics.NopRegistry
	gauges   []string
	counters []string
}

func (r *recordingMetricsRegistry) Gauge(name, help string) metrics.Gauge {
	r.gauges = append(r.gauges, name)
	return r.NopRegistry.Gauge(name, help)
}

func (r *recordingMetricsRegistry) Counter(name, help string) metrics.Counter {
	r.counters = append(r.counters, name)
	return r.NopRegistry.Counter(name, help)
}

func TestFIBDummyDeclaresNoDataPlane(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg, "fib-dummy must be registered by init()")

	assert.True(t, reg.ProgramsFIB, "fib-dummy must declare ProgramsFIB so Ze adds no writer beside it")
	assert.True(t, reg.NoDataPlaneChoice, "fib-dummy must mark NoDataPlaneChoice so the verdict refuses it beside another FIB plugin")
	assert.Empty(t, reg.DataPlane, "fib-dummy reaches no data plane and must leave DataPlane empty")
	assert.Equal(t, []string{configRoot}, reg.ConfigRoots)
	assert.Equal(t, []string{"rib"}, reg.Dependencies)
	assert.Nil(t, reg.PreservesForwardingState, "fib-dummy keeps no forwarding state across restart")

	wantSends := []rpc.MessageSendDecl{
		{Message: sysribevents.Namespace + ":" + sysribevents.EventReplayRequest},
		{Message: mplsfib.Namespace + ":" + mplsfib.EventReplayRequest},
	}
	assert.Equal(t, wantSends, reg.Sends)
	assert.Equal(t, reg.Sends, engineRegistration().Sends, "registry and Stage 1 Sends must share one source")

	wantReceives := []rpc.MessageReceiveDecl{
		{Message: sysribevents.Namespace + ":" + sysribevents.EventBestChange},
	}
	assert.Equal(t, wantReceives, reg.Receives)
	assert.Equal(t, reg.Receives, engineRegistration().Receives, "registry and Stage 1 Receives must share one source")
}

func TestCommandDeclsOneSource(t *testing.T) {
	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg)

	decls := commandDecls()
	assert.Equal(t, decls, reg.Commands, "registry.Registration.Commands must come from commandDecls()")
	assert.Equal(t, decls, engineRegistration().Commands, "sdk.Registration.Commands must come from commandDecls()")
	require.Len(t, decls, 1)

	// The one-line summary is the ze:help of the command's node
	// (ze-fib-dummy-cmd.yang), the only place a command states it.
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(resolved)
	names := make([]string, 0, len(decls))
	for _, d := range decls {
		names = append(names, d.Name)
		node := command.FindNode(tree, strings.Fields(d.Name))
		require.NotNil(t, node, "command %q has no node in the registered command schema", d.Name)
		lower := strings.ToLower(node.ShortHelp)
		assert.Contains(t, lower, "holds", "command %q ze:help must say it holds routes/counters", d.Name)
		assert.Contains(t, lower, "programs nowhere", "command %q ze:help must say it programs nowhere", d.Name)
	}
	assert.True(t, slices.Contains(names, cmdShowRoutes))
	assert.False(t, slices.Contains(names, "show fib dummy counters"))

	pipes := pipeDecls()
	assert.Equal(t, pipes, reg.Pipes, "registry.Registration.Pipes must come from pipeDecls()")
	assert.Equal(t, pipes, engineRegistration().Pipes, "sdk.Registration.Pipes must come from pipeDecls()")
	require.Len(t, pipes, 1)
	assert.Equal(t, cmdShowRoutes, pipes[0].Command)
	assert.Equal(t, pipeOpCounters, pipes[0].Name)
	assert.Equal(t, pipeArgNone, pipes[0].Argument)
}

func TestHandleFIBDummyCommandPipeAndRefusals(t *testing.T) {
	f := newDummyFIB(time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC))

	status, data, err := handleFIBDummyCommand(f, cmdShowRoutes, nil)
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	assert.IsType(t, []routeRow{}, data)

	status, data, err = handleFIBDummyCommand(f, cmdShowRoutes, []sdk.PipeOperation{{Name: pipeOpCounters}})
	require.NoError(t, err)
	assert.Equal(t, rpc.StatusDone, status)
	snap, ok := data.(countersSnapshot)
	require.True(t, ok)
	assert.Equal(t, forwardingNone, snap.Forwarding)

	// The retired command name is no command fib-dummy serves.
	status, _, err = handleFIBDummyCommand(f, "show fib dummy counters", nil)
	require.Error(t, err)
	assert.Equal(t, rpc.StatusError, status)
	assert.Contains(t, err.Error(), "Unknown fib-dummy command")
}

// registerFIBDummyDeclarationsForTest records the Stage 1 declarations of
// fib-dummy (its command and its `| counters` operation) as a running daemon
// records them, so command.CanonicalLine judges the words typed after
// `show fib dummy` as the dispatcher does.
func registerFIBDummyDeclarationsForTest(t *testing.T) {
	t.Helper()
	const owner = "test-fib-dummy"
	decls := commandDecls()
	require.NoError(t, rpc.ValidateCommandDeclarations(decls, pipeDecls()))
	cmds := make([]string, 0, len(decls))
	for i := range decls {
		cmds = append(cmds, decls[i].Name)
	}
	filters := make([]command.PluginPipeFilter, 0, len(pipeDecls()))
	for _, decl := range pipeDecls() {
		kind, known := command.PipeArgKindNamed(decl.Argument)
		require.True(t, known, "pipe argument kind %q of %q", decl.Argument, decl.Name)
		filters = append(filters, command.PluginPipeFilter{
			Command: decl.Command,
			Filter: command.PipeFilter{
				Name: decl.Name, Description: decl.Description, Argument: kind,
				ReplacesAnswer: decl.ReplacesAnswer,
			},
		})
	}
	require.NoError(t, command.RegisterPluginPipeFilters(owner, cmds, filters))
	t.Cleanup(func() { command.UnregisterPluginPipeFilters(owner) })
	require.NoError(t, command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(decls)))
	t.Cleanup(func() { command.UnregisterPluginCommandDeclarations(owner) })
}

// VALIDATES: AC-9 and AC-10 for `show fib dummy`, which declares no argument
// (its node in ze-fib-dummy-cmd.yang holds no leaf): the lone word `counters`, its view, runs
// as `| counters`, and any other word is refused by the dispatcher, before
// handleFIBDummyCommand runs, with a problem echoing the line and naming the
// words left over (`counters extra` names both: `counters` is a view only
// when typed alone), a why, and the
// fix `show fib dummy | counters`, which carries no refused word.
// PREVENTS: a stray word after `show fib dummy` reaching the handler, which no
// longer reads or refuses one, or the one-word `counters` refused as retired
// instead of running its view.
func TestShowFIBDummyWordsJudgedByDispatcher(t *testing.T) {
	registerFIBDummyDeclarationsForTest(t)

	line, err := command.CanonicalLine("show fib dummy counters")
	require.NoError(t, err)
	assert.Equal(t, "show fib dummy | counters", line)

	for _, tc := range []struct{ typed, named string }{
		{"bogus", "the word bogus"},
		{"counters extra", "the words counters extra"},
		{"10.0.0.0/8", "the word 10.0.0.0/8"},
	} {
		input := cmdShowRoutes + " " + tc.typed
		_, err := command.CanonicalLine(input)
		refusal, isRefusal := errors.AsType[*opererr.Error](err)
		require.True(t, isRefusal, "%q: want an operator refusal, got %v", input, err)
		assert.Equal(t, `"`+input+`" holds `+tc.named+`, which `+cmdShowRoutes+` does not take`, refusal.Problem(), "problem of %q", input)
		assert.NotEmpty(t, refusal.Why(), "why of %q", input)
		assert.Equal(t, cmdShowRoutes+" | "+pipeOpCounters, refusal.Fix(), "fix of %q", input)
	}
}

// VALIDATES: the pipe chain of `show fib dummy` is judged by the daemon's
// partition before fib-dummy is asked: `| counters` is handed to the plugin
// as its one declared operation with no argument, a generic operation stays
// in the chain the daemon runs over the answer, and `| counters` with an
// argument or an operation the command does not declare is refused, with no
// operation handed to the plugin.
// PREVENTS: handleFIBDummyCommand meeting `| counters <word>` or an
// undeclared operation, which it no longer refuses itself (the refusals moved
// here when they were proved unreachable).
func TestShowFIBDummyPipeChainJudgedByDispatcher(t *testing.T) {
	registerFIBDummyDeclarationsForTest(t)

	line, err := command.ReadDispatchLine(cmdShowRoutes + " | " + pipeOpCounters)
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	assert.Equal(t, []command.PipeOperation{{Name: pipeOpCounters}}, line.DeclaredOperations())

	line, err = command.ReadDispatchLine(cmdShowRoutes + " | json")
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	assert.Empty(t, line.DeclaredOperations(), "a generic operation is the daemon's, never the plugin's")

	for _, typed := range []string{pipeOpCounters + " extra", "bogus"} {
		input := cmdShowRoutes + " | " + typed
		line, err := command.ReadDispatchLine(input)
		require.NoError(t, err, "%q: a fault of the chain is carried to ResidualRefusal", input)
		assert.Error(t, line.ResidualRefusal(), "%q must be refused before fib-dummy is asked", input)
		assert.Empty(t, line.DeclaredOperations(), "%q must hand fib-dummy no operation", input)
	}
}

// VALIDATES: `show fib dummy` has its node in the registered YANG command
// tree (ze-fib-dummy-cmd.yang), under the wire method its proxy serves, with
// no leaf, so every route judges the words typed after it against the model.
// PREVENTS: the command living only in the plugin's Stage 1 declaration, an
// RPC with no YANG node.
func TestShowFIBDummyCommandIsInRegisteredYANG(t *testing.T) {
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	node := command.FindNode(configyang.BuildCommandTree(resolved), strings.Fields(cmdShowRoutes))
	require.NotNil(t, node, "the registered command schema has no show fib dummy node")
	assert.Equal(t, wireShowRoutes, node.WireMethod)
	assert.Equal(t, wireShowRoutes, showRoutesRPC().WireMethod, "the proxy serves the node's wire method")
	assert.Equal(t, cmdShowRoutes, showRoutesRPC().PluginCommand, "the proxy forwards to the plugin's command")
	assert.Empty(t, node.ArgDefs, "show fib dummy takes no argument")
}

func TestForwardingStateNotPreservedWithDummy(t *testing.T) {
	tree := map[string]any{
		"fib": map[string]any{
			"dummy": map[string]any{},
		},
	}
	assert.False(t, registry.ForwardingStatePreserved(tree, []string{"fib-dummy"}))
}

func TestParseFIBDummyConfig(t *testing.T) {
	tests := []struct {
		name     string
		sections []sdk.ConfigSection
		wantErr  bool
	}{
		{
			name:     "empty container present",
			sections: []sdk.ConfigSection{{Root: configRoot, Data: `{"fib":{"dummy":{}}}`}},
		},
		{
			name:     "empty object removal",
			sections: []sdk.ConfigSection{{Root: configRoot, Data: `{}`}},
		},
		{
			name:     "unrelated root ignored",
			sections: []sdk.ConfigSection{{Root: "bgp", Data: `not-json`}},
		},
		{
			name:     "malformed JSON refused",
			sections: []sdk.ConfigSection{{Root: configRoot, Data: `{bad`}},
			wantErr:  true,
		},
		{
			name:     "missing fib/dummy object refused",
			sections: []sdk.ConfigSection{{Root: configRoot, Data: `{"other":{}}`}},
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := parseFIBDummyConfig(tt.sections)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestSetMetricsRegistryRegistersAllSeries(t *testing.T) {
	prev := metricsPtr.Load()
	t.Cleanup(func() { metricsPtr.Store(prev) })

	rec := &recordingMetricsRegistry{}
	SetMetricsRegistry(rec)

	m := metricsPtr.Load()
	require.NotNil(t, m)
	assert.NotNil(t, m.routesHeld)
	assert.NotNil(t, m.routeInstalls)
	assert.NotNil(t, m.routeReplaces)
	assert.NotNil(t, m.routeRemovals)
	assert.NotNil(t, m.labelEntriesRefused)

	assert.Equal(t, []string{"ze_fibdummy_routes_held"}, rec.gauges)
	assert.Equal(t, []string{
		"ze_fibdummy_route_installs_total",
		"ze_fibdummy_route_replaces_total",
		"ze_fibdummy_route_removals_total",
		"ze_fibdummy_label_entries_refused_total",
	}, rec.counters)
}
