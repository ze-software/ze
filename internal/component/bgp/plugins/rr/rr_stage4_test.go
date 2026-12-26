// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 RR show contract
// Related: rr.go -- commandDecls, pipeDecls, and handleCommand

package rr

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func registerRRDeclarationsForTest(t *testing.T) {
	t.Helper()
	const owner = "test-rr-stage4"
	var filters []command.PluginPipeFilter
	for _, decl := range pipeDecls() {
		kind, ok := command.PipeArgKindNamed(decl.Argument)
		require.True(t, ok, "unknown pipe arg kind %q on %q %q", decl.Argument, decl.Command, decl.Name)
		filters = append(filters, command.PluginPipeFilter{
			Command: decl.Command,
			Filter: command.PipeFilter{
				Name:        decl.Name,
				Description: decl.Description,
				Argument:    kind,
				Keys:        decl.Keys,
			},
		})
	}
	decls := commandDecls()
	cmds := make([]string, 0, len(decls))
	for i := range decls {
		cmds = append(cmds, decls[i].Name)
	}
	shapes, err := command.PluginShapesFromDecls(decls)
	require.NoError(t, err)
	require.NoError(t, command.RegisterPluginShapes(owner, shapes))
	require.NoError(t, command.RegisterPluginPipeFilters(owner, cmds, filters))
	t.Cleanup(func() {
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginShapes(owner)
	})
}

func TestRRStage4RegistryParityAndPipes(t *testing.T) {
	registerRRDeclarationsForTest(t)

	reg := registry.Lookup(rrPluginName)
	require.NotNil(t, reg, "bgp-rr must be registered")
	stage1 := routeReflectorRegistration()
	assert.Equal(t, stage1.Commands, reg.Commands, "registry and Stage 1 commands must match")
	assert.Equal(t, stage1.Pipes, reg.Pipes, "registry and Stage 1 pipes must match")

	for _, cmdPath := range []string{cmdShowRR, cmdShowRRPeers} {
		decl := command.DeclaredForCommand(cmdPath)
		metaFindings := grammar.CheckDisplayMetadata([]grammar.DisplayMetadataEntry{{
			Command:          cmdPath,
			PipeLayerReached: true,
			ShapeDeclared:    decl.ShapeDeclared,
			Shape:            decl.Shape,
			ColumnOrders:     len(decl.Columns),
		}})
		require.Empty(t, metaFindings, "%s Gate 1 findings", cmdPath)

		pipeFindings := grammar.CheckPipeNaming([]grammar.PipeNamingEntry{{
			Command:    cmdPath,
			Operations: decl.Operations,
		}})
		require.Empty(t, pipeFindings, "%s Gate 3 findings", cmdPath)
	}

	peersDecl := command.DeclaredForCommand(cmdShowRRPeers)
	assert.Empty(t, peersDecl.Operations, "show rr peers must not inherit show rr pipes across child boundary")
}

func TestRRStage4PayloadContractsAndRetiredRefusals(t *testing.T) {
	registerRRDeclarationsForTest(t)

	rr := &routeReflector{
		peers: map[peerIdentity]*peerState{
			{address: netip.MustParseAddr("192.0.2.10"), owner: 1, connection: 1}: {
				Address: "192.0.2.10",
				ASN:     65001,
				Up:      true,
			},
		},
	}

	for _, tc := range []struct {
		name  string
		pipes []sdk.PipeOperation
	}{
		{name: "bare"},
		{name: "status", pipes: []sdk.PipeOperation{{Name: "status"}}},
		{name: "summary", pipes: []sdk.PipeOperation{{Name: "summary"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, data, err := rr.handleCommand(cmdShowRR, nil, tc.pipes)
			require.NoError(t, err)
			assert.Equal(t, statusDone, status)
			raw, err := json.Marshal(data)
			require.NoError(t, err)
			commandtest.AssertCommandPayloadContract(t, cmdShowRR, raw)
		})
	}

	_, peersData, err := rr.handleCommand(cmdShowRRPeers, nil, nil)
	require.NoError(t, err)
	rawPeers, err := json.Marshal(peersData)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowRRPeers, rawPeers)

	// A view word (`show rr status`) runs as its pipe form: the dispatcher
	// rewrites it before any handler runs (AC-9, Choice B), and
	// plugin/rr-status-show proves that end to end. What reaches the handler
	// is a word that names no view, and it is refused with the pipe-form fix
	// (refuseShowRRArgs), on the plugin path and on the forwarding path.
	_, _, err = rr.handleCommand(cmdShowRR, []string{"bogus"}, nil)
	require.Error(t, err, "a positional word naming no view must be refused")
	assert.Contains(t, err.Error(), "show rr does not take positional arguments")
	assert.Contains(t, err.Error(), "show rr | status")

	_, _, err = rr.handleCommand("show rr status", nil, nil)
	require.Error(t, err, "the plugin registers no command named show rr status and must refuse it")

	resp, err := forwardShowRR(&plugindispatch.CommandContext{}, commandtest.Args("bogus"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "show rr does not take positional arguments")
	assert.Contains(t, resp.Error, "show rr | status")
}
