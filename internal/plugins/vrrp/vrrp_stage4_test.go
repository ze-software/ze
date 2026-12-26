// Design: docs/architecture/cli/output-and-pipes.md -- Stage 4 structured envelopes, metadata, and pipes for show vrrp
// Related: cmd_show.go -- commandDecls, pipeDecls, and handleCommand
// Related: register.go -- registry and SDK declaration parity

package vrrp

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/command/grammar"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func registerVRRPPipesForTest(t *testing.T) {
	t.Helper()
	const owner = "test-vrrp-stage4"
	var filters []command.PluginPipeFilter
	for _, decl := range pipeDecls() {
		kind, ok := command.PipeArgKindNamed(decl.Argument)
		if !ok {
			t.Fatalf("unknown pipe arg kind %q on %q %q", decl.Argument, decl.Command, decl.Name)
		}
		var keyKinds map[string]string
		for _, kv := range decl.KeyValues {
			if keyKinds == nil {
				keyKinds = make(map[string]string, len(decl.KeyValues))
			}
			keyKinds[kv.Key] = kv.Kind
		}
		filters = append(filters, command.PluginPipeFilter{
			Command: decl.Command,
			Filter: command.PipeFilter{
				Name:           decl.Name,
				Description:    decl.Description,
				Argument:       kind,
				Keys:           decl.Keys,
				KeyKinds:       keyKinds,
				ReplacesAnswer: decl.ReplacesAnswer,
			},
		})
	}
	decls := commandDecls()
	cmds := make([]string, 0, len(decls))
	for i := range decls {
		cmds = append(cmds, decls[i].Name)
	}
	shapes, err := command.PluginShapesFromDecls(decls)
	if err != nil {
		t.Fatalf("PluginShapesFromDecls: %v", err)
	}
	if err := command.RegisterPluginShapes(owner, shapes); err != nil {
		t.Fatalf("RegisterPluginShapes: %v", err)
	}
	if err := command.RegisterPluginPipeFilters(owner, cmds, filters); err != nil {
		command.UnregisterPluginShapes(owner)
		t.Fatalf("RegisterPluginPipeFilters: %v", err)
	}
	// The default selector and retired spellings, as Stage 1 feeds them
	// (registerPluginCommandDeclarations in plugin/server/startup.go).
	if err := command.RegisterPluginCommandDeclarations(owner, command.PluginCommandDeclarationsFromDecls(decls)); err != nil {
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginShapes(owner)
		t.Fatalf("RegisterPluginCommandDeclarations: %v", err)
	}
	t.Cleanup(func() {
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginShapes(owner)
	})
}

// TestVRRPStage4DeclarationsAndGates proves registry/SDK parity, retired RPC
// and YANG deletion, ChildBoundary isolation, and Gate 1/3 compliance.
//
// VALIDATES: spec-cli-command-rationalization-families AC-4 and AC-6 for VRRP.
// PREVENTS: retired `show vrrp interface` / `show vrrp statistics` surviving or
// registry/SDK command and pipe declarations drifting apart.
func TestVRRPStage4DeclarationsAndGates(t *testing.T) {
	registerVRRPPipesForTest(t)

	reg := registry.Lookup(pluginName)
	require.NotNil(t, reg)
	require.True(t, reflect.DeepEqual(commandDecls(), reg.Commands), "registry.Commands must match commandDecls()")
	require.True(t, reflect.DeepEqual(pipeDecls(), reg.Pipes), "registry.Pipes must match pipeDecls()")

	shapes, err := command.PluginShapesFromDecls(commandDecls())
	require.NoError(t, err)
	require.Len(t, shapes, 1)
	require.Equal(t, cmdShowVRRP, shapes[0].Command)
	require.Equal(t, command.ShapeTab, shapes[0].Shape)

	decl := command.DeclaredForCommand(cmdShowVRRP)
	require.True(t, decl.ShapeDeclared)
	require.Equal(t, command.ShapeTab, decl.Shape)
	require.NotEmpty(t, decl.Columns)
	require.Equal(t, []string{"virtual-addresses"}, decl.AddressFields)

	metaFindings := grammar.CheckDisplayMetadata([]grammar.DisplayMetadataEntry{{
		Command:          cmdShowVRRP,
		PipeLayerReached: true,
		ShapeDeclared:    decl.ShapeDeclared,
		Shape:            decl.Shape,
		ColumnOrders:     len(decl.Columns),
	}})
	require.Empty(t, metaFindings)

	pipeFindings := grammar.CheckPipeNaming([]grammar.PipeNamingEntry{{
		Command:    cmdShowVRRP,
		Operations: decl.Operations,
	}})
	require.Empty(t, pipeFindings)

	unknownChild := command.DeclaredForCommand("show vrrp nonexistent")
	require.False(t, unknownChild.ShapeDeclared)
	require.Empty(t, unknownChild.Operations)

	byMethod := make(map[string]plugindispatch.RPCRegistration)
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		byMethod[r.WireMethod] = r
	}
	require.Contains(t, byMethod, wireShowVRRP)
	require.Contains(t, byMethod, wireClearVRRPStats)
	require.NotContains(t, byMethod, "ze-vrrp:show-interface")
	require.NotContains(t, byMethod, "ze-vrrp:show-statistics")

	yangBytes, err := os.ReadFile("yang/ze-vrrp-cmd.yang")
	require.NoError(t, err)
	yangText := string(yangBytes)
	require.Contains(t, yangText, `ze:command "ze-vrrp:show-vrrp"`)
	require.NotContains(t, yangText, `ze:command "ze-vrrp:show-interface"`)
	require.NotContains(t, yangText, `ze:command "ze-vrrp:show-statistics"`)
}

// TestVRRPStage4PayloadContractAndPipes proves bare `show vrrp`, `| limit name`,
// `| statistics`, `| status`, `| summary`, and proxy retired-path refusals.
//
// VALIDATES: spec-cli-command-rationalization-families AC-4 and AC-6 for VRRP.
// PREVENTS: bare array envelopes, undeclared columns, or silent retired-arg handling.
func TestVRRPStage4PayloadContractAndPipes(t *testing.T) {
	registerVRRPPipesForTest(t)
	eng, _ := newTestEngine(t)
	spec := testSpec()
	spec.IsOwner = true
	eng.apply([]GroupSpec{spec})
	waitSettled(t, eng)

	status, payload, err := handleCommand(eng, cmdShowVRRP, nil)
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowVRRP, raw)

	status, statsPayload, err := handleCommand(eng, cmdShowVRRP, []sdk.PipeOperation{{Name: pipeOpStatistics}})
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)
	statsMap, ok := statsPayload.(map[string]any)
	require.True(t, ok)
	statsRows, ok := statsMap["statistics"].([]statisticsView)
	require.True(t, ok)
	require.Len(t, statsRows, 1)

	status, statusPayload, err := handleCommand(eng, cmdShowVRRP, []sdk.PipeOperation{{Name: pipeOpStatus}})
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)
	statusRaw, err := json.Marshal(statusPayload)
	require.NoError(t, err)
	commandtest.AssertCommandPayloadContract(t, cmdShowVRRP, statusRaw)

	status, summaryPayload, err := handleCommand(eng, cmdShowVRRP, []sdk.PipeOperation{{Name: pipeOpSummary}})
	require.NoError(t, err)
	require.Equal(t, rpc.StatusDone, status)
	summaryMap, ok := summaryPayload.(map[string]any)
	require.True(t, ok)
	require.Equal(t, 1, summaryMap["instances-total"])
	require.Equal(t, 1, summaryMap["master"])
	_, hasInstances := summaryMap["instances"]
	require.False(t, hasInstances)

	// AC-9 and AC-11: the dispatcher judges the words after `show vrrp` from
	// the declarations, before the proxy runs. A view word runs its view, one
	// word is the parent interface of the default key, the word `interface`
	// included (no former spelling keeps a meaning of its own: the 2026-12-13
	// row of docs/architecture/api/commands.md), and two words are refused
	// with the `| limit name` form.
	for _, tc := range []struct{ input, want string }{
		{"show vrrp statistics", "show vrrp | statistics"},
		{"show vrrp eth0", "show vrrp | limit name eth0"},
		{"show vrrp interface", "show vrrp | limit name interface"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, tc.input)
		require.Equal(t, tc.want, got, tc.input)
	}
	for _, tc := range []struct{ input, wantFix string }{
		{"show vrrp interface eth0", "show vrrp | limit name "},
	} {
		_, err := command.CanonicalLine(tc.input)
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%s: want an operator refusal, got %v", tc.input, err)
		require.True(t, strings.HasPrefix(refusal.Fix(), tc.wantFix), "%s: fix %q, want the %q form", tc.input, refusal.Fix(), tc.wantFix)
	}
	_, err = command.CanonicalLine("show vrrp eth0 eth1")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "two words: want an operator refusal, got %v", err)
	require.Contains(t, refusal.Fix(), "| limit name")
}
