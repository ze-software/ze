// Design: docs/architecture/api/commands.md -- the RIB proxies hand the plugin the words its handler reads
// Related: rib.go -- positionalCommands, positionalArgs

package rib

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

// TestWithdrawRouterKeepsTheProtocolFirst dispatches request bgp rib withdraw
// router against the model's leaves and reads the words the proxy hands
// bgp-rib, whose handler reads the protocol, then the router prefix. It then
// reads the usage line.
//
// VALIDATES: the typed line, the keyword form and the usage all put the
// protocol before the router prefix.
// PREVENTS: a leaf named after the command's last word taking the protocol,
// which handed bgp-rib the two words swapped and withdrew nothing.
func TestWithdrawRouterKeepsTheProtocolFirst(t *testing.T) {
	loader := ribLoader(t)
	var handed []string
	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(pathWithdrawRouter, func(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		args, fault := positionalArgs(pathWithdrawRouter, validated, positionalOf(t, pathWithdrawRouter).leaves)
		if fault != nil {
			return plugin.OperatorErrorResponse(fault), fault
		}
		handed = args
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "under test", plugindispatch.RegisterOptions{ArgDefs: configyang.PathToArgDefs(loader)[pathWithdrawRouter]}))

	for _, words := range []string{
		" bmp 192.0.2.1",
		" protocol bmp router-prefix 192.0.2.1",
		" router-prefix 192.0.2.1 protocol bmp",
	} {
		handed = nil
		resp, err := d.Dispatch(&plugindispatch.CommandContext{}, pathWithdrawRouter+words)
		require.NoError(t, err, "words %q", words)
		require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
		assert.Equal(t, []string{"bmp", "192.0.2.1"}, handed, "words %q", words)
	}

	path := strings.Fields(pathWithdrawRouter)
	node := configyang.BuildCommandTree(loader)
	for _, word := range path {
		node = node.Children[word]
		require.NotNil(t, node, "the model declares no %q", word)
	}
	var values []string
	for _, token := range command.Usage(path, node)[len(path):] {
		values = append(values, token.Text)
	}
	assert.Equal(t, []string{"protocol", "router-prefix"}, values)
}
