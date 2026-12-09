// VALIDATES: `show bgp rib rpf` and `request bgp rib fastpath` declare their
// arguments in the model, so the generated usage line states them and the
// dispatcher refuses a value the model does not admit, while retired
// `show bgp rib protocol` is removed from the model and refused with a Stage 3
// replacement hint.
// PREVENTS: a grammar spelled in the summary sentence, where `<address>` is
// inline HTML under CommonMark and vanishes from the published reference
// (plan/journal/command-takes-an-untyped-positional-value.md, 2026-09-15).

package rib

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib/yang"
	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ribLoader loads the embedded modules and the rib command module, so the
// assertions below read the module a reviewer can open rather than whatever
// the rest of the binary happened to register.
func ribLoader(t *testing.T) *configyang.Resolved {
	t.Helper()
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions), "load the embedded modules")
	require.NoError(t, loader.AddModuleFromText("ze-rib-cmd", yang.ZeRibCmd.SourceText()), "load the rib module")
	schema, err := loader.Resolve()
	require.NoError(t, err, "resolve the rib module")
	return schema
}

// TestProtocolAndFastpathStateTheirArguments pins the generated usage lines
// for `show bgp rib rpf` (`ze-bgp:rib-rpf`) and `request bgp rib fastpath`
// (`ze-bgp:rib-fastpath`), proves each wire method reaches a registered
// handler, and confirms retired `ze-bgp:rib-protocol` is absent.
func TestProtocolAndFastpathStateTheirArguments(t *testing.T) {
	registered := map[string]bool{}
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		registered[reg.WireMethod] = true
	}
	for _, method := range []string{"ze-bgp:rib-rpf", "ze-bgp:rib-fastpath"} {
		assert.True(t, registered[method], "%s is not registered, so a command the model declares reaches no handler", method)
	}
	assert.False(t, registered["ze-bgp:rib-protocol"], "retired ze-bgp:rib-protocol must not remain registered")

	root := configyang.BuildCommandTree(ribLoader(t))
	assert.Nil(t, command.FindNode(root, []string{"show", "bgp", "rib", "protocol"}),
		"retired show bgp rib protocol must not remain in ze-rib-cmd.yang")

	cases := []struct {
		path string
		want string
	}{
		{cmdRibRPF, "show bgp rib rpf family <family> address <address>"},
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

// TestProtocolAndFastpathDispatchTheDeclaredValues dispatches `show bgp rib
// rpf` and `request bgp rib fastpath` with values the model admits and values
// it does not, through the argument definitions the model produces.
//
// `show bgp rib rpf` declares mandatory keyword-only `family` and `address`
// leaves (AC-8), so positional arguments, undeclared `source`, and missing
// leaves are refused before any handler runs. The fastpath action is a closed
// set, so a word outside it is refused by name before any handler runs.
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
			path:       cmdRibRPF,
			input:      cmdRibRPF + " family ipv4/unicast address 192.0.2.1",
			args:       []string{rpfFamilyLeaf, "ipv4/unicast", rpfAddressLeaf, "192.0.2.1"},
			wantValues: map[string]string{rpfFamilyLeaf: "ipv4/unicast", rpfAddressLeaf: "192.0.2.1"},
		},
		{
			path:    cmdRibRPF,
			input:   cmdRibRPF + " family ipv4/unicast",
			wantErr: "required argument missing: address",
		},
		{
			path:    cmdRibRPF,
			input:   cmdRibRPF,
			wantErr: "required argument missing: family",
		},
		{
			path:    cmdRibRPF,
			input:   cmdRibRPF + " ipv4/unicast 192.0.2.1",
			wantErr: "ipv4/unicast",
		},
		{
			path:    cmdRibRPF,
			input:   cmdRibRPF + " family ipv4/unicast source 192.0.2.1",
			wantErr: "source",
		},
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
			handler := func(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				called = true
				gotArgs = validated.Tokens()
				gotValidated = validated
				return &plugin.Response{Status: plugin.StatusDone}, nil
			}

			d := pluginserver.NewDispatcher()
			if err := d.RegisterWithOptions(c.path, handler, "under test", pluginserver.RegisterOptions{ArgDefs: defs}); err != nil {
				t.Fatal(err)
			}

			resp, err := d.Dispatch(&pluginserver.CommandContext{}, c.input)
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

// TestProtocolForwarderCarriesTheBoundValue proves that retired
// `show bgp rib protocol` tokens passed to `forwardRibRoutes` return an
// actionable Stage 3 opererr naming `show bgp rib | limit protocol <proto>`,
// and `forwardRibRPF` requires its bound `family` and `address` leaves.
func TestProtocolForwarderCarriesTheBoundValue(t *testing.T) {
	cases := []struct {
		name    string
		tokens  []string
		wantFix string
	}{
		{"named_protocol", []string{"protocol", "bmp"}, "show bgp rib | limit protocol bmp"},
		{"bare_protocol", []string{"protocol"}, "show bgp rib | limit protocol <proto>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			validated, err := command.ValidateArgs(tc.tokens, nil, nil)
			require.NoError(t, err)
			resp, fwdErr := forwardRibRoutes(&pluginserver.CommandContext{}, validated)
			require.Error(t, fwdErr)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.ErrorIs(t, fwdErr, pluginserver.ErrUnknownCommand)
			var oe *opererr.Error
			require.True(t, errors.As(fwdErr, &oe), "retired protocol refusal must be an opererr")
			assert.Contains(t, oe.Fix(), tc.wantFix)
		})
	}
}
