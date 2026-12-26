// Design: docs/architecture/config/environment.md -- show log levels and request log level catalog coverage

package cmd_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in subsystems and plugins.
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/slogutil"
	logcmd "github.com/ze-software/ze/internal/plugins/log/cmd"
)

func lookupLogRPC(t *testing.T, wireMethod string) plugindispatch.RPCRegistration {
	t.Helper()
	for _, r := range logcmd.RPCs() {
		if r.WireMethod == wireMethod {
			return r
		}
	}
	t.Fatalf("logcmd.RPCs() missing %q", wireMethod)
	return plugindispatch.RPCRegistration{}
}

// VALIDATES: AC-12 -- show log levels returns every renamed canonical subsystem
// from slogutil's init()-populated catalog with non-empty descriptions and zero
// bgp.reactor* or hub.* entries; request log level completes and accepts
// catalog-registered subsystems before lazy loggers fire.
// PREVENTS: Stale internal names (bgp.reactor*, hub.*) or empty descriptions in
// show log levels, or request log level rejecting uninstantiated catalog loggers.
func TestShowLogLevelsAndRenamedSubsystems(t *testing.T) {
	levelsRPC := lookupLogRPC(t, "ze-log:bgp-log-levels")
	resp, err := levelsRPC.Handler(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)

	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok, "show log levels Data must be plugin.Map")

	levels, ok := data["levels"].(map[string]string)
	require.True(t, ok, "levels must be map[string]string")
	descriptions, ok := data["descriptions"].(map[string]string)
	require.True(t, ok, "descriptions must be map[string]string")

	wantSubsystems := []string{
		"bgp",
		"bgp.session",
		"bgp.peer",
		"bgp.cache",
		"bgp.forward",
		"daemon",
		"daemon.startup",
		"daemon.reload",
		"daemon.services",
		"daemon.managed",
		"daemon.managed.server",
		"update.check",
		"update.apply",
		"dns",
		"dns.server",
		"dns.resolv",
		"resolve.irr",
		"resolve.irr.store",
	}

	for _, name := range wantSubsystems {
		assert.NotEmpty(t, levels[name], "show log levels missing subsystem %q", name)
		assert.NotEmpty(t, descriptions[name], "show log levels missing description for %q", name)
	}

	for name := range levels {
		assert.False(t, name == "bgp.reactor" || strings.HasPrefix(name, "bgp.reactor."),
			"removed bgp.reactor* subsystem %q must not appear in show log levels", name)
		assert.False(t, name == "hub" || strings.HasPrefix(name, "hub."),
			"removed hub* subsystem %q must not appear in show log levels", name)
	}

	// request log level completes from the catalog and accepts a catalog subsystem
	// even before its lazy logger has fired.
	setRPC := lookupLogRPC(t, "ze-log:bgp-log-set")
	require.NotNil(t, setRPC.Complete, "request log level must register an ArgCompleter")
	candidates := setRPC.Complete(nil, nil)
	completed := make(map[string]string, len(candidates))
	for _, c := range candidates {
		completed[c.Value] = c.ShortHelp
	}
	for _, name := range wantSubsystems {
		assert.Contains(t, completed, name, "request log level completion missing %q", name)
		assert.NotEmpty(t, completed[name], "request log level completion missing description for %q", name)
	}

	t.Cleanup(func() { slogutil.RestoreLevel("daemon.reload") })
	setResp, err := setRPC.Handler(nil, commandtest.Args("daemon.reload", "debug"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, setResp.Status, "set level failed: %s", setResp.Error)

	afterResp, err := levelsRPC.Handler(nil, commandtest.Args())
	require.NoError(t, err)
	afterData, ok := afterResp.Data.(plugin.Map)
	require.True(t, ok, "show log levels must return plugin.Map")
	afterLevels, ok := afterData["levels"].(map[string]string)
	require.True(t, ok, "show log levels must carry string map")
	assert.Equal(t, "debug", afterLevels["daemon.reload"])
}
