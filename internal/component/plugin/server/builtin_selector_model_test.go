//go:build ze_bgp

// Design: docs/architecture/cli/command-verbs.md -- action verbs and their selector.

package server_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link the BGP-enabled production registrars and their models.
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// TestLinkedPeerGuardPaths proves the actual linked model still serves each
// guarded path. Every historical path receives a line missing only its peer,
// then the same line with a peer at the location the refusal told it to use.
// VALIDATES: all five direct and 23 inherited paths, including a selector from
// another module. New aliases and registrations are discovered through YANG.
// PREVENTS: a missing registrar, flag, argument, or alias silently reducing
// the tested set, or an omission reaching a handler with a wildcard target.
func TestLinkedPeerGuardPaths(t *testing.T) {
	// Each entry names an existing operator spelling and the tail that supplies
	// its other mandatory arguments. The registry, not this table, drives the walk.
	type example struct{ path, anchor, tail string }
	examples := map[string]example{
		"peer-create":          {"create bgp peer", "", "asn 65001 local-address auto"},
		"peer-delete":          {"delete bgp peer", "", ""},
		"rib-clear-advertised": {"clear bgp rib advertised", "", ""},
		"rib-clear-in":         {"clear bgp rib in", "", ""},
		"rib-clear-out":        {"clear bgp rib out", "", ""},
		"update-peer-prefix":   {"update bgp peer prefix", "peer", ""},
		"peer-teardown":        {"request peer teardown", "peer", "cease-subcode 2"},
		"peer-notify":          {"request peer notify", "peer", "code 6 subcode 2"},
		"peer-disable":         {"request peer disable", "peer", ""},
		"peer-enable":          {"request peer enable", "peer", ""},
		"peer-pause":           {"request peer pause", "peer", ""},
		"peer-resume":          {"request peer resume", "peer", ""},
		"peer-flush":           {"request peer flush", "peer", ""},
		"peer-refresh":         {"request peer refresh", "peer", "family ipv4/unicast"},
		"peer-borr":            {"request peer borr", "peer", "family ipv4/unicast"},
		"peer-eorr":            {"request peer eorr", "peer", "family ipv4/unicast"},
		"peer-clear-soft":      {"request peer clear soft", "peer", ""},
		"peer-raw":             {"send bgp raw", "bgp", "hex FF"},
		"peer-update":          {"send bgp update", "bgp", "encoding text"},
		"announce-unicast":     {"send bgp unicast", "bgp", "prefix 192.0.2.0/24"},
		"announce-blackhole":   {"send bgp blackhole", "bgp", "prefix 192.0.2.7/32"},
		"announce-flowspec":    {"send bgp flowspec", "bgp", ""},
		"withdraw-tag":         {"send bgp withdraw tag", "bgp", "key source"},
		"withdraw-id":          {"send bgp withdraw id", "bgp", "1"},
		"withdraw-all":         {"send bgp withdraw all", "bgp", ""},
		"cache-forward":        {"send bgp cached", "bgp", "id 1"},
	}
	model, err := yang.DefaultLoader()
	require.NoError(t, err)
	paths := yang.WireMethodToPaths(model)
	defs := yang.PathToArgDefs(model)
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	d := srv.Dispatcher()
	// Use the constructor's dispatcher and routing tree. Replace only the
	// handlers on this test's private server so even a wrong match is inert.
	var called, peer, id string
	for _, cmd := range d.Commands() {
		cmd.Handler = func(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
			called, peer = cmd.Name, ctx.Peer
			id, _ = args.Value("id")
			return plugin.NewResponse(plugin.StatusDone, nil), nil
		}
	}
	// Bare `show bgp` is a command of its own that answers the whole BGP data,
	// and the peer rows are the `show bgp peer` subject. Neither read takes a
	// selector or an argument, so neither is a guarded path
	// (docs/architecture/api/commands.md, Design decisions, the 2026-12-14 rows).
	overview := d.Lookup("show bgp")
	require.NotNil(t, overview)
	require.Equal(t, "ze-bgp:overview", overview.Owner)
	require.False(t, overview.RequiresSelector)
	require.Empty(t, overview.ArgDefs)
	read := d.Lookup("show bgp peer")
	require.NotNil(t, read)
	require.Equal(t, "ze-bgp:peers", read.Owner)
	require.False(t, read.RequiresSelector)
	require.Empty(t, read.ArgDefs)
	seen := make(map[string]bool)
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		if !reg.RequiresSelector {
			continue
		}
		method, bgp := strings.CutPrefix(reg.WireMethod, "ze-bgp:")
		ex, known := examples[method]
		historical := bgp && known
		for _, path := range paths[reg.WireMethod] {
			t.Run(path, func(t *testing.T) {
				cmd := d.Lookup(path)
				require.NotNil(t, cmd)
				require.Equal(t, reg.WireMethod, cmd.Owner)
				require.True(t, cmd.RequiresSelector)
				require.Equal(t, defs[path], cmd.ArgDefs)
				leaf := linkedSelector(t, cmd.ArgDefs)
				if !historical {
					return
				}
				if path == ex.path {
					seen[method] = true
					require.Equal(t, ex.anchor, leaf.Anchor())
				}
				line := strings.TrimSpace(path + " " + ex.tail)
				called, peer = "", ""
				ctx := &plugindispatch.CommandContext{Server: srv}
				_, err := d.Dispatch(ctx, line)
				require.Error(t, err)
				require.Empty(t, called, "missing peer reached a handler")
				require.Empty(t, ctx.Peer)
				problem, _, _ := strings.Cut(err.Error(), "\n")
				require.Equal(t, path+" requires a selector", problem)
				_, fix, ok := strings.Cut(err.Error(), "\nfix: ")
				require.True(t, ok, "missing fix in %v", err)
				require.Contains(t, fix, "<selector>")
				const target = "192.0.2.17"
				_, err = d.Dispatch(ctx, strings.Replace(fix, "<selector>", target, 1))
				require.NoError(t, err, "applying the printed fix %q should run the command", fix)
				require.Equal(t, path, called)
				require.Equal(t, target, peer)
				if method == "withdraw-id" {
					require.Equal(t, ex.tail, id, "replaying the fix must address the originally requested announcement")
				}
			})
		}
	}
	for method, ex := range examples {
		require.True(t, seen[method], "guard or existing modeled path missing for ze-bgp:%s at %q", method, ex.path)
	}
}

func linkedSelector(t *testing.T, defs []command.ArgDef) *command.ArgDef {
	t.Helper()
	for i := range defs {
		if defs[i].Name() == "selector" {
			return &defs[i]
		}
	}
	t.Fatal("no literal selector in effective command arguments")
	return nil
}
