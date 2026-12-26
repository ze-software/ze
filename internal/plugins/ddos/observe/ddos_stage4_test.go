// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 structured envelopes, metadata, and pipes for show ddos
// Related: show.go -- show ddos handler, ChildBoundary, pipes, and incidents alias

package observe

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/ddosevent"
)

// TestDdosStage4GatesAndChildBoundary proves Gate 1/3 compliance on `show ddos`,
// retired RPC removal, `| incidents` alias expansion to `| get incidents`, and
// ChildBoundary isolation from `show ddos local` and `show ddos flowspec`.
//
// VALIDATES: spec-cli-command-rationalization-families AC-4 and AC-6 for DDoS.
// PREVENTS: retired `show ddos status`/`incidents` RPCs surviving, Gate 1/3
// drift, or `show ddos` pipes/aliases leaking to `local` or `flowspec`.
func TestDdosStage4GatesAndChildBoundary(t *testing.T) {
	decl := command.DeclaredForCommand(cmdShowDdos)
	require.True(t, decl.ShapeDeclared)
	require.Equal(t, command.ShapeDoc, decl.Shape)
	require.NotEmpty(t, decl.Columns)

	metaFindings := grammar.CheckDisplayMetadata([]grammar.DisplayMetadataEntry{{
		Command:          cmdShowDdos,
		PipeLayerReached: true,
		ShapeDeclared:    decl.ShapeDeclared,
		Shape:            decl.Shape,
		ColumnOrders:     len(decl.Columns),
	}})
	require.Empty(t, metaFindings)

	pipeFindings := grammar.CheckPipeNaming([]grammar.PipeNamingEntry{{
		Command:    cmdShowDdos,
		Operations: decl.Operations,
	}})
	require.Empty(t, pipeFindings)

	aliasFindings := grammar.CheckPipeAliasFields([]grammar.PipeAliasEntry{{
		Command:      cmdShowDdos,
		Aliases:      decl.Aliases,
		ColumnOrders: decl.Columns,
	}})
	require.Empty(t, aliasFindings)

	// ChildBoundary isolates child subjects under `show ddos`.
	unknown := command.DeclaredForCommand("show ddos nonexistent")
	require.False(t, unknown.ShapeDeclared)
	require.Empty(t, unknown.Operations)

	// `| incidents` alias expands to declared `| get incidents`.
	line, err := command.ReadDispatchLine("show ddos | incidents")
	require.NoError(t, err)
	require.NoError(t, line.ResidualRefusal())
	declaredOps := line.DeclaredOperations()
	require.Len(t, declaredOps, 1)
	require.Equal(t, pipeOpGet, declaredOps[0].Name)
	require.Equal(t, []string{fieldIncidents}, declaredOps[0].Args)

	// Retired RPCs are absent; bare `ze-ddos:show-ddos` is present.
	byMethod := make(map[string]plugindispatch.RPCRegistration)
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		byMethod[r.WireMethod] = r
	}
	require.Contains(t, byMethod, wireShowDdos)
	require.NotContains(t, byMethod, "ze-ddos:show-status")
	require.NotContains(t, byMethod, "ze-ddos:show-incidents")
}

// TestDdosStage4PayloadContractAndRetiredWords proves bare `show ddos`,
// `| summary`, and the retired positional spellings `show ddos status` and
// `show ddos incidents` running as their pipe forms through the dispatcher.
//
// VALIDATES: spec-cli-command-rationalization-families AC-4, AC-6 and AC-9 for DDoS.
// PREVENTS: invalid JSON envelopes, or a retired positional spelling answered
// as the bare overview.
func TestDdosStage4PayloadContractAndRetiredWords(t *testing.T) {
	s := newStore(10, time.Minute)
	s.open(&ddosevent.AttackDetected{
		Interface: "eth0",
		Target:    ddosevent.VectorTuple{DstPrefix: netip.MustParsePrefix("192.0.2.0/24"), Proto: 17, DstPort: 53},
		Family:    ddosevent.FamilyReflection,
		PeakRxPps: 1_000_000,
		PeakRxBps: 8_000_000_000,
	})
	activeStore.Store(s)
	t.Cleanup(func() { activeStore.Store(nil) })

	resp, err := handleShowDdos(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	raw, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowDdos, raw)

	sumResp, err := handleShowDdos(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpSummary}}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, sumResp.Status)
	sumMap, ok := sumResp.Data.(plugin.Map)
	require.True(t, ok)
	require.Equal(t, 1, sumMap[fieldActiveAttacks])
	require.Equal(t, 1, sumMap[fieldIncidentsCount])

	// The retired positional spellings are judged by the dispatcher before
	// the handler runs (AC-9): each runs as the pipe form the old refusal
	// named as its fix, so it is never answered as the bare overview. Any
	// other word is refused there (TestShowDdosWordsJudgedByDispatcher).
	for word, pipeForm := range map[string]string{
		pipeOpStatus:   fixShowDdosStatus,
		aliasIncidents: fixShowDdosIncidents,
	} {
		got, err := command.CanonicalLine(cmdShowDdos + " " + word)
		require.NoError(t, err, "%s %s must run as its pipe form", cmdShowDdos, word)
		require.Equal(t, pipeForm, got, "pipe form of %s %s", cmdShowDdos, word)
	}
}
