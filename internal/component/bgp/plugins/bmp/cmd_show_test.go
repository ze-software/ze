package bmp

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// VALIDATES: `show bmp` is the one BMP proxy RPC, and the four retired
// subcommand RPCs (`show bmp sessions|peers|collectors|rib`) are gone.
// PREVENTS: a retired wire method surviving beside the bare subject.
func TestShowBMPRPCRegistration(t *testing.T) {
	var found []string
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		if strings.HasPrefix(reg.WireMethod, "ze-bgp:show-bmp") {
			found = append(found, reg.WireMethod)
		}
	}
	assert.Equal(t, []string{wireShowBMP}, found, "show bmp is the only BMP proxy RPC")
}

// VALIDATES: the `show bmp` RPC forwards to the plugin command of the same path.
func TestShowBMPPluginCommands(t *testing.T) {
	var matched bool
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		if reg.WireMethod != wireShowBMP {
			continue
		}
		matched = true
		assert.Equal(t, "show bmp", reg.PluginCommand, "wrong PluginCommand for %s", reg.WireMethod)
	}
	assert.True(t, matched, "missing RPC: %s", wireShowBMP)
}

// VALIDATES: the `show bmp` proxy handler is registered with a handler.
func TestShowBMPHandlersNonNil(t *testing.T) {
	for _, reg := range pluginserver.AllBuiltinRPCs() {
		if reg.WireMethod == wireShowBMP {
			assert.NotNil(t, reg.Handler, "handler %s must not be nil", reg.WireMethod)
		}
	}
	assert.NotNil(t, forwardShowBMP, "handler show bmp must not be nil")
}

// VALIDATES: a retired subcommand typed after `show bmp` is refused by the
// proxy with the pipe that replaced it, before anything is forwarded.
// PREVENTS: the proxy forwarding a stray word the plugin silently drops.
func TestForwardShowBMPRefusesRetiredSubcommands(t *testing.T) {
	for _, word := range []string{"sessions", "peers", "collectors", "rib", "status"} {
		t.Run(word, func(t *testing.T) {
			resp, err := forwardShowBMP(&pluginserver.CommandContext{}, commandtest.Args(word))
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, `"show bmp `+word+`" is retired`)
			assert.Contains(t, resp.Error, "show bmp | "+word)
		})
	}
}

// VALIDATES: an unknown word after `show bmp` is refused without being echoed.
func TestForwardShowBMPRefusesUnknownWord(t *testing.T) {
	resp, err := forwardShowBMP(&pluginserver.CommandContext{}, commandtest.Args("bogus-word"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "show bmp takes no positional arguments")
	assert.NotContains(t, resp.Error, "bogus-word")
}
