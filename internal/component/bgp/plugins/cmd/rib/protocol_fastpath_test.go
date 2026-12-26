// VALIDATES: `request bgp rib fastpath` declares its argument in the model, so
// the generated usage line states it and the dispatcher refuses a value the
// model does not admit, while the former `show bgp rib protocol` is removed
// from the model and `show bgp rib rpf` is deleted with its wire method (its
// arguments are show rib rpf's, judged in internal/component/sysrib).
// PREVENTS: a grammar spelled in the summary sentence, where `<address>` is
// inline HTML under CommonMark and vanishes from the published reference
// (plan/journal/command-takes-an-untyped-positional-value.md, 2026-09-15).

package rib

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib/yang"
	ribyang "github.com/ze-software/ze/internal/component/bgp/plugins/rib/yang"
	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// ribLoader loads the embedded modules and the rib command module, so the
// assertions below read the module a reviewer can open rather than whatever
// the rest of the binary happened to register.
func ribLoader(t *testing.T) *configyang.Resolved {
	t.Helper()
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions, ribyang.ZeRibAPI), "load the embedded modules")
	require.NoError(t, loader.AddModuleFromText("ze-rib-cmd", yang.ZeRibCmd.SourceText()), "load the rib module")
	schema, err := loader.Resolve()
	require.NoError(t, err, "resolve the rib module")
	return schema
}

// TestProtocolAndFastpathStateTheirArguments pins the generated usage line
// for `request bgp rib fastpath` (`ze-bgp:rib-fastpath`), proves its wire
// method reaches a registered handler, and confirms the retired
// `ze-bgp:rib-protocol` and the deleted `ze-bgp:rib-rpf` are absent.
func TestProtocolAndFastpathStateTheirArguments(t *testing.T) {
	registered := map[string]bool{}
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		registered[reg.WireMethod] = true
	}
	for _, method := range []string{"ze-bgp:rib-fastpath"} {
		assert.True(t, registered[method], "%s is not registered, so a command the model declares reaches no handler", method)
	}
	assert.False(t, registered["ze-bgp:rib-protocol"], "retired ze-bgp:rib-protocol must not remain registered")
	assert.False(t, registered["ze-bgp:rib-rpf"], "show bgp rib rpf is deleted")

	root := configyang.BuildCommandTree(ribLoader(t))
	assert.Nil(t, command.FindNode(root, []string{"show", "bgp", "rib", "protocol"}),
		"retired show bgp rib protocol must not remain in ze-rib-cmd.yang")

	cases := []struct {
		path string
		want string
	}{
		{cmdRibFastpath, "request bgp rib fastpath <enable|disable|status>"},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			node := command.FindNode(root, strings.Fields(c.path))
			require.NotNil(t, node, "the module declares no %q command", c.path)
			assert.Equal(t, c.want, command.UsageLine(command.Usage(strings.Fields(c.path), node)))
		})
	}
}

// TestProtocolAndFastpathDispatchTheDeclaredValues dispatches `request bgp
// rib fastpath` with a value the model admits and one it does not, through
// the argument definitions the model produces.
//
// The fastpath action is a closed set, so a word outside it is refused by name
// before any handler runs. The dispatch cases of show rib rpf's keyword-only
// leaves are TestShowRIBRPFLeavesAreKeywordOnly (internal/component/sysrib).
func TestProtocolAndFastpathDispatchTheDeclaredValues(t *testing.T) {
	argDefs := configyang.PathToArgDefs(ribLoader(t))

	cases := []struct {
		path       string
		input      string
		args       []string
		wantValues map[string]string
		wantErr    string
	}{
		{
			path:  cmdRibFastpath,
			input: cmdRibFastpath + " enable",
			args:  []string{"enable"},
		},
		{
			path:    cmdRibFastpath,
			input:   cmdRibFastpath + " on",
			wantErr: `"on"`,
		},
	}

	for _, c := range cases {
		t.Run(c.input, func(t *testing.T) {
			defs := argDefs[c.path]
			require.NotEmpty(t, defs, "the model declares no argument for %q", c.path)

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
			if err := d.RegisterWithOptions(c.path, handler, "under test", plugindispatch.RegisterOptions{ArgDefs: defs}); err != nil {
				t.Fatal(err)
			}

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
				gotVal, ok := gotValidated.Value(key)
				require.True(t, ok, "expected bound leaf %q", key)
				assert.Equal(t, wantVal, gotVal)
			}
		})
	}
}
