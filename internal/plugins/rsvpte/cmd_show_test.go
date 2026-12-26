package rsvpte

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// VALIDATES: every `show rsvp-te ...` ze:command declared in the grammar has a
// registered RPC handler, so the command is reachable rather than 404ing at
// dispatch time (the project's recurring "unwired" defect).
func TestRSVPTEShowRPCsRegistered(t *testing.T) {
	want := []string{
		"ze-rsvpte:show-rsvp-te-lsp",
		"ze-rsvpte:show-rsvp-te-interface",
		"ze-rsvpte:show-rsvp-te-tunnel",
	}
	byMethod := make(map[string]plugindispatch.RPCRegistration)
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		byMethod[r.WireMethod] = r
	}
	for _, w := range want {
		r, ok := byMethod[w]
		require.Truef(t, ok, "RPC %s is registered", w)
		assert.NotNilf(t, r.Handler, "RPC %s has a handler", w)
	}
}

// VALIDATES: the proxy handler rejects extra arguments (the proxied plugin
// commands take none) before it ever touches the dispatcher.
func TestProxyShowRejectsArgs(t *testing.T) {
	resp, err := forwardShowLSP(&plugindispatch.CommandContext{}, commandtest.Args("extra"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "unexpected argument")
}

// VALIDATES: the proxy handler degrades gracefully when no dispatcher is wired
// (server unavailable) instead of panicking on a nil dereference.
func TestProxyShowNilDispatcher(t *testing.T) {
	resp, err := forwardShowInterface(&plugindispatch.CommandContext{}, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Contains(t, resp.Error, "dispatcher unavailable")
}

// VALIDATES: `show rsvp-te lsp` is the one path of the LSP table: the builtin
// RPC fronts the plugin command of that name, the plugin's Stage 1 decl carries
// its shape and columns under it, and no decl names a second spelling such as
// `show rsvp-te session`.
// PREVENTS: the typed command forwarding to a differently named plugin command,
// so the plugin answers under one path while the in-process shape and columns
// sit under the other, and two typable names reach one table.
func TestShowRSVPTELSPIsOnePath(t *testing.T) {
	var lspRPC plugindispatch.RPCRegistration
	fronted := make(map[string]bool)
	for _, r := range plugindispatch.AllBuiltinRPCs() {
		if r.WireMethod == "ze-rsvpte:show-rsvp-te-lsp" {
			lspRPC = r
		}
		if r.PluginCommand != "" {
			fronted[r.PluginCommand] = true
		}
	}
	require.NotNil(t, lspRPC.Handler, "ze-rsvpte:show-rsvp-te-lsp is registered")
	assert.Equal(t, "show rsvp-te lsp", lspRPC.PluginCommand, "the lsp RPC must front the plugin command of its own path")

	var lspDecl bool
	for _, decl := range commandDecls() {
		assert.NotEqual(t, "show rsvp-te session", decl.Name, "the plugin declares a second path to the LSP table")
		assert.Truef(t, fronted[decl.Name], "plugin command %q has no YANG-declared builtin fronting it, so it is typable under a path the model never declares", decl.Name)
		if decl.Name == "show rsvp-te lsp" {
			lspDecl = true
			assert.Contains(t, decl.Columns, "tunnel-endpoint")
		}
	}
	assert.True(t, lspDecl, "the plugin declares no `show rsvp-te lsp` command")
}
