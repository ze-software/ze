// VALIDATES: `show bgp rib protocol` and `request bgp rib fastpath` declare
// their arguments in the model, so the generated usage line states them and
// the dispatcher refuses a value the model does not admit.
// PREVENTS: a grammar spelled in the summary sentence, where `<protocol>` is
// inline HTML under CommonMark and vanishes from the published reference
// (plan/journal/command-takes-an-untyped-positional-value.md, 2026-09-15).

package rib

import (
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

// TestProtocolAndFastpathStateTheirArguments pins the two generated usage
// lines and proves each wire method reaches a registered handler.
func TestProtocolAndFastpathStateTheirArguments(t *testing.T) {
	registered := map[string]bool{}
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		registered[reg.WireMethod] = true
	}
	for _, method := range []string{"ze-bgp:rib-protocol", "ze-bgp:rib-fastpath"} {
		assert.True(t, registered[method], "%s is not registered, so a command the model declares reaches no handler", method)
	}

	root := configyang.BuildCommandTree(ribLoader(t))
	cases := []struct {
		path string
		want string
	}{
		{"show bgp rib protocol", "show bgp rib protocol <protocol>"},
		{"request bgp rib fastpath", "request bgp rib fastpath <enable|disable|status>"},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			node := command.FindNode(root, strings.Fields(c.path))
			require.NotNil(t, node, "the module declares no %q command", c.path)
			assert.Equal(t, c.want, command.UsageLine(command.Usage(strings.Fields(c.path), node)))
		})
	}
}

// TestProtocolAndFastpathDispatchTheDeclaredValues dispatches each command
// with a value the model admits and one it does not, through the argument
// definitions the model produces.
//
// The protocol value is bound to the leaf that repeats the keyword it follows,
// so the handler receives it as a selector. The reader's own words are pipe
// operations, which reach the handler in the declared list and leave no
// argument (TestProtocolRibHandsItsOperationsToTheHandler pins the list); typed
// as arguments they are refused before any handler runs (AC-8). The fastpath
// action is a closed set, so a word outside it is refused by name before any
// handler runs.
func TestProtocolAndFastpathDispatchTheDeclaredValues(t *testing.T) {
	argDefs := configyang.PathToArgDefs(ribLoader(t))

	cases := []struct {
		path      string
		input     string
		args      []string
		selectors map[string]string
		wantErr   string
	}{
		{
			path:      "show bgp rib protocol",
			input:     "show bgp rib protocol bmp | limit peer 192.0.2.1",
			args:      []string{},
			selectors: map[string]string{"protocol": "bmp"},
		},
		{
			path:    "show bgp rib protocol",
			input:   "show bgp rib protocol bmp limit peer 192.0.2.1 count",
			wantErr: "limit is a pipe operation of show bgp rib protocol, not an argument",
		},
		{
			path:    "show bgp rib protocol",
			input:   "show bgp rib protocol",
			wantErr: "required argument missing: protocol",
		},
		{
			path:  "request bgp rib fastpath",
			input: "request bgp rib fastpath enable",
			args:  []string{"enable"},
		},
		{
			path:    "request bgp rib fastpath",
			input:   "request bgp rib fastpath on",
			wantErr: `"on"`,
		},
	}

	for _, c := range cases {
		t.Run(c.input, func(t *testing.T) {
			defs := argDefs[c.path]
			require.NotEmpty(t, defs, "the model declares no argument for %q", c.path)

			var gotArgs []string
			var gotSelectors map[string]string
			called := false
			handler := func(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
				args := validated.Tokens()
				called = true
				gotArgs = args
				gotSelectors = ctx.Selectors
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
				if c.input == "show bgp rib protocol" {
					assert.Contains(t, err.Error(), "This command needs protocol: The name of a registered protocol.")
					assert.Contains(t, err.Error(), "\nfix: show bgp rib protocol protocol <")
				}
				assert.False(t, called, "the handler ran on a value the model refuses")
				return
			}
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, "done", resp.Status)
			assert.Equal(t, c.args, gotArgs)
			assert.Equal(t, c.selectors, gotSelectors)
		})
	}
}

// TestProtocolForwarderCarriesTheBoundValue proves the value the dispatcher
// lifted out of the tail is put back in front of it, which is where the
// bgp-rib plugin's handler reads the protocol.
func TestProtocolForwarderCarriesTheBoundValue(t *testing.T) {
	ctx := &pluginserver.CommandContext{Selectors: map[string]string{protocolLeaf: "bmp"}}
	assert.Equal(t, []string{"bmp", "peer", "192.0.2.1"}, protocolArgs(ctx, []string{"peer", "192.0.2.1"}))
}
