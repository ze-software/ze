package server

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// registerSessionReadyPlugin registers a throwaway in-tree plugin that declares
// the session-ready report, and restores the registry when the test ends.
func registerSessionReadyPlugin(t *testing.T, name string, declares bool) {
	t.Helper()
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })
	require.NoError(t, registry.Register(registry.Registration{
		Name:                name,
		Description:         "session-ready declaration test fixture",
		SignalsSessionReady: declares,
		RunEngine:           func(net.Conn) int { return 0 },
		CLIHandler:          func([]string) int { return 0 },
	}))
}

// runningProcess puts one process under the name the operator gave it, with the
// run/use spelling the config carried.
func runningProcess(t *testing.T, s *Server, name, run string) *process.Process {
	t.Helper()
	pm := s.procManager.Load()
	proc := process.NewProcess(plugin.PluginConfig{Name: name, Internal: true, Run: run})
	require.NoError(t, pm.Add(keytest.Default(name), proc))
	return proc
}

func sessionReadyTestServer() *Server {
	s := &Server{
		config:        &ServerConfig{},
		registry:      plugin.NewPluginRegistry(),
		loadedPlugins: make(map[instancekey.Key]bool),
	}
	s.procManager.Store(process.NewProcessManager(nil))
	return s
}

// TestDeclaresSessionReadyResolvesTheProcessAlias drives the seam the reactor's
// initial-sync barrier reaches through registry.SignalsSessionReady.
//
// VALIDATES: a process an operator attached under an alias is answered from the
// registration its `use` spelling names, and an alias whose implementation
// declares nothing is still answered false.
// PREVENTS: the barrier silently dropping every aliased binding of a declaring
// plugin. `bus { endpoint rs { internal bgp-rs; } }` runs the process as "rs" while
// the registration is filed under "bgp-rs", and the repository's own scenarios
// bind the alias form (82 `internal rs`, 86 `internal adj-rib-in`, 28
// `internal rib`). Answering false for those names sends the peer's End-of-RIB
// while the plugin is still replaying, so the marker claims an initial routing
// update that has not completed (RFC 4724 Section 4).
func TestDeclaresSessionReadyResolvesTheProcessAlias(t *testing.T) {
	const (
		declaring = "test-session-ready-implementation"
		silent    = "test-session-ready-silent-implementation"
	)
	registerSessionReadyPlugin(t, declaring, true)
	registerSessionReadyPlugin(t, silent, false)

	s := sessionReadyTestServer()
	runningProcess(t, s, "aliased-declarer", declaring)
	runningProcess(t, s, "aliased-silent", silent)
	runningProcess(t, s, declaring, declaring)

	assert.True(t, s.declaresSessionReady("aliased-declarer"),
		"the alias must be answered from the registration its use spelling names")
	assert.True(t, s.declaresSessionReady(declaring),
		"a process attached under the implementation name answers the same way")
	assert.False(t, s.declaresSessionReady("aliased-silent"),
		"resolving the alias must not turn a plugin that declares nothing into a reporter")
	assert.False(t, s.declaresSessionReady("never-started"),
		"a process the server cannot see sends no report")
}

// TestDeclaresSessionReadyReadsTheStageOneDeclaration keeps the external route
// open beside the alias resolution above.
//
// VALIDATES: a running process that declared signals-session-ready at Stage 1 is
// answered true even though no compile-time registration exists for it.
// PREVENTS: the alias resolution replacing the only route an EXTERNAL plugin has
// to the declaration (test/plugin/initial-sync-barrier-raw.ci).
func TestDeclaresSessionReadyReadsTheStageOneDeclaration(t *testing.T) {
	s := sessionReadyTestServer()

	external := runningProcess(t, s, "external-reporter", "le test fixture plugin/initial-sync-barrier-raw")
	assert.False(t, s.declaresSessionReady("external-reporter"),
		"an external process that declared nothing is not waited for")

	external.SetRegistration(&plugin.PluginRegistration{SignalsSessionReady: true})
	assert.True(t, s.declaresSessionReady("external-reporter"),
		"the Stage-1 declaration is the external plugin's route to the barrier")
}

// TestDeclaresSessionReadyResolvesEveryInternalSpelling holds the barrier's
// answer steady across compiled-in spellings and transports.
//
// VALIDATES: `Internal: true, Run: ze.<plugin>` and `CompiledPlugin: <plugin>`
// with `SeparateProcess: true` resolve to the compiled registration, while a
// foreign external program sharing the registration name does not.
// PREVENTS: an aliased or separate-process compiled plugin answering "declares
// nothing", or a foreign external program borrowing compiled readiness defaults.
func TestDeclaresSessionReadyResolvesEveryInternalSpelling(t *testing.T) {
	const declaring = "test-session-ready-spelling-implementation"
	registerSessionReadyPlugin(t, declaring, true)

	s := sessionReadyTestServer()
	runningProcess(t, s, "dotted", "ze."+declaring)
	pm := s.procManager.Load()
	separate := process.NewProcess(plugin.PluginConfig{
		Name:            "separate-alias",
		CompiledPlugin:  declaring,
		SeparateProcess: true,
	})
	require.NoError(t, pm.Add(keytest.Default("separate-alias"), separate))
	foreign := process.NewProcess(plugin.PluginConfig{
		Name: declaring,
		Run:  "/usr/local/bin/foreign-reporter",
	})
	require.NoError(t, pm.Add(keytest.Default(declaring), foreign))

	assert.True(t, s.declaresSessionReady("dotted"),
		"the ze. prefix names an in-tree implementation and must resolve to its registration")
	assert.True(t, s.declaresSessionReady("separate-alias"),
		"a separate-process compiled plugin must keep its compiled registration readiness")
	assert.False(t, s.declaresSessionReady(declaring),
		"a foreign external program sharing a compiled name must not inherit compiled readiness")
}

// TestFencesLiveForwardsResolvesTheProcessAlias proves the replay fence asks
// the same alias question the session-ready barrier asks.
//
// VALIDATES: a plugin whose registration declares FencesLiveForwards fences a
// peer's live forwards when the operator attached it under an alias
// (`internal rs { use bgp-rs }`), once this server has installed its seam.
// PREVENTS: the route server attached as "rs" raising no replay fence, so the
// fence fell with the first other reporter and a live FlowSpec relay reached a
// peer ahead of the unicast route the route server's peer-up replay still owed
// it (handover 03, "FlowSpec ordering race", fsdbgx-07 and fsdbgx-33).
func TestFencesLiveForwardsResolvesTheProcessAlias(t *testing.T) {
	const fencing, silent = "test-fence-implementation", "test-fence-silent-implementation"
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })
	for _, reg := range []registry.Registration{
		{Name: fencing, FencesLiveForwards: true, SignalsSessionReady: true},
		{Name: silent, SignalsSessionReady: true},
	} {
		reg.Description = "replay fence declaration test fixture"
		reg.RunEngine = func(net.Conn) int { return 0 }
		reg.CLIHandler = func([]string) int { return 0 }
		require.NoError(t, registry.Register(reg))
	}

	s := sessionReadyTestServer()
	runningProcess(t, s, "aliased-fence", fencing)
	runningProcess(t, s, "aliased-silent", silent)
	registry.SetRuntimeRegistryNames(s.processRegistryNames)
	t.Cleanup(func() { registry.SetRuntimeRegistryNames(nil) })

	assert.True(t, registry.FencesLiveForwards("aliased-fence"),
		"the alias must be answered from the registration its use spelling names")
	assert.True(t, registry.FencesLiveForwards(fencing),
		"a process attached under the implementation name answers the same way")
	assert.False(t, registry.FencesLiveForwards("aliased-silent"),
		"resolving the alias must not turn a plugin that declares no fence into a fence owner")
	assert.False(t, registry.FencesLiveForwards("never-started"),
		"a process the server cannot see fences nothing")
}
