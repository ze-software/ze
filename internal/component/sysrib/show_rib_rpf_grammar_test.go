// Detail: cmd_show.go -- show rib rpf, its proxy and its two keyword-only leaves
// Detail: register.go -- commandDecls, the doc shape and columns of show rib rpf

package sysrib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestShowRIBRPFRefusesARowOperator proves show rib rpf answers one document:
// its shape is doc from this package's init(), `| count` typed after it is
// refused, naming count and the one document, show rib's route columns stay
// off its column orders, and none of show rib's pipe filters (its `| limit`
// keys and its views) reaches it.
//
// VALIDATES: spec-show-rib-4-bgp-commands, the `| count` refusal and child
// boundary that `show bgp rib rpf` held, now held by its successor show rib
// rpf (spec-show-rib-3-sysrib).
// PREVENTS: show rib's tab shape, route columns or pipes leaking down onto
// show rib rpf across its child boundary, so a row operator answers a count
// of a document.
func TestShowRIBRPFRefusesARowOperator(t *testing.T) {
	shape, declared := command.ShapeForCommand(cmdShowRIBRPF)
	require.True(t, declared, "%s declares its own shape", cmdShowRIBRPF)
	assert.Equal(t, command.ShapeDoc, shape, "%s answers one document, no rows", cmdShowRIBRPF)

	// The refusal an operator reaches, not the registry reading alone.
	_, _, errMsg := command.ProcessPipesDefaultFormatChecked(cmdShowRIBRPF+" | count", "")
	require.NotEmpty(t, errMsg, "show rib rpf answers one document")
	assert.Contains(t, errMsg, "count")
	assert.Contains(t, errMsg, "one document")

	orders := command.ColumnsForCommand(cmdShowRIBRPF)
	require.NotEmpty(t, orders, "%s declares its own column order", cmdShowRIBRPF)
	for _, order := range orders {
		for _, route := range []string{"selected", "prefix", "protocol", "interface", "hidden"} {
			assert.NotContains(t, order, route, "show rib's route columns stay above the child boundary")
		}
	}

	assert.Empty(t, command.PipeFiltersForCommand(cmdShowRIBRPF),
		"show rib's keys and views stay above its child boundary")
}

// rpfArgDefs answers the argument definitions of show rib rpf as the
// registered command schema produces them, and that schema.
func rpfArgDefs(t *testing.T) ([]command.ArgDef, *configyang.Resolved) {
	t.Helper()
	resolved, err := configyang.DefaultLoader()
	require.NoError(t, err)
	return configyang.PathToArgDefs(resolved)[cmdShowRIBRPF], resolved
}

// TestShowRIBRPFLeavesAreKeywordOnly proves show rib rpf declares exactly its
// two mandatory keyword-only leaves, family and address, and no source leaf;
// that its generated usage line states both; that the leaves bind their
// values when typed after their keywords; and that a positional value, a
// missing leaf and an undeclared source leaf are refused, by the argument
// judgment and by a dispatcher, before any handler runs.
//
// VALIDATES: spec-show-rib-4-bgp-commands, the keyword-only grammar, usage
// line and dispatch cases `show bgp rib rpf` held, now held by show rib rpf
// (spec-show-rib-3-sysrib).
// PREVENTS: show rib rpf taking its family and address by position, accepting
// a source leaf its handler never reads, or a handler running on a line the
// model refuses.
func TestShowRIBRPFLeavesAreKeywordOnly(t *testing.T) {
	defs, resolved := rpfArgDefs(t)
	require.Len(t, defs, 2, "show rib rpf declares exactly two leaves: family and address")

	names := make([]string, 0, len(defs))
	for _, def := range defs {
		names = append(names, def.Name())
		assert.True(t, def.Mandatory(), "leaf %q must be mandatory", def.Name())
		assert.True(t, def.KeywordOnly(), "leaf %q must be keyword-only", def.Name())
	}
	assert.ElementsMatch(t, []string{rpfLeafFamily, rpfLeafAddress}, names)
	assert.NotContains(t, names, "source", "show rib rpf declares no source leaf")

	_, err := command.ValidateArgs([]string{"ipv4/unicast", "192.0.2.1"}, defs, nil)
	require.Error(t, err, "positional arguments must be refused for show rib rpf")
	_, err = command.ValidateArgs([]string{"family", "ipv4/unicast"}, defs, nil)
	require.Error(t, err, "a missing mandatory address leaf must be refused")
	_, err = command.ValidateArgs([]string{"family", "ipv4/unicast", "source", "192.0.2.1"}, defs, nil)
	require.Error(t, err, "an undeclared source leaf must be refused")

	validated, err := command.ValidateArgs([]string{"family", "ipv4/unicast", "address", "192.0.2.1"}, defs, nil)
	require.NoError(t, err)
	bound, ok := validated.Value(rpfLeafFamily)
	require.True(t, ok)
	assert.Equal(t, "ipv4/unicast", bound)
	bound, ok = validated.Value(rpfLeafAddress)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.1", bound)

	node := command.FindNode(configyang.BuildCommandTree(resolved), strings.Fields(cmdShowRIBRPF))
	require.NotNil(t, node, "the registered command schema declares no %q command", cmdShowRIBRPF)
	assert.Equal(t, "show rib rpf family <family> address <address>",
		command.UsageLine(command.Usage(strings.Fields(cmdShowRIBRPF), node)))

	cases := []struct {
		input      string
		args       []string
		wantValues map[string]string
		wantErr    string
	}{
		{
			input:      cmdShowRIBRPF + " family ipv4/unicast address 192.0.2.1",
			args:       []string{rpfLeafFamily, "ipv4/unicast", rpfLeafAddress, "192.0.2.1"},
			wantValues: map[string]string{rpfLeafFamily: "ipv4/unicast", rpfLeafAddress: "192.0.2.1"},
		},
		{input: cmdShowRIBRPF + " family ipv4/unicast", wantErr: "required argument missing: address"},
		{input: cmdShowRIBRPF, wantErr: "required argument missing: family"},
		{input: cmdShowRIBRPF + " ipv4/unicast 192.0.2.1", wantErr: "ipv4/unicast"},
		{input: cmdShowRIBRPF + " family ipv4/unicast source 192.0.2.1", wantErr: "source"},
	}
	for _, c := range cases {
		t.Run(c.input, func(t *testing.T) {
			var gotArgs []string
			var gotValidated command.ValidatedArgs
			called := false
			handler := func(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				called = true
				gotArgs = validated.Tokens()
				gotValidated = validated
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}

			d := plugindispatch.NewDispatcher()
			require.NoError(t, d.RegisterWithOptions(cmdShowRIBRPF, handler, "under test", plugindispatch.RegisterOptions{ArgDefs: defs}))

			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, c.input)
			if c.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), c.wantErr)
				assert.False(t, called, "the handler ran on a value the model refuses")
				return
			}
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusDone, resp.Status)
			assert.Equal(t, c.args, gotArgs)
			for key, wantVal := range c.wantValues {
				gotVal, bound := gotValidated.Value(key)
				require.True(t, bound, "expected bound leaf %q", key)
				assert.Equal(t, wantVal, gotVal)
			}
		})
	}
}
