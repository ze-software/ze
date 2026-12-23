//go:build ze_bgp && ze_bmp

// Design: docs/architecture/doctor-and-health-checks.md -- Stage 1 runtime doctor check wiring across BGP plugins.
// Related: bgp_doctor_codes_test.go -- verifies every BGP plugin doctor code is registered.

package all

import (
	"context"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type expectedRuntimeDoctorCheck struct {
	name  string
	codes []string
}

type expectedPluginDoctorWiring struct {
	plugin string
	deps   []string
	checks []expectedRuntimeDoctorCheck
}

type doctorWiringSpawner struct {
	admissionMu sync.Mutex
	sealed      bool
	ctx         context.Context
	manager     *process.ProcessManager
}

func (s *doctorWiringSpawner) SpawnMore(configs []plugin.PluginConfig) error {
	s.admissionMu.Lock()
	if s.sealed {
		s.admissionMu.Unlock()
		return process.ErrDaemonStopping
	}
	first := s.manager == nil
	if first {
		s.manager = process.NewProcessManager(configs)
	}
	pm := s.manager
	s.admissionMu.Unlock()
	if first {
		return pm.StartWithContext(s.ctx)
	}
	return pm.StartMore(configs)
}

func (s *doctorWiringSpawner) GetProcessManager() any {
	s.admissionMu.Lock()
	defer s.admissionMu.Unlock()
	return s.manager
}

func (s *doctorWiringSpawner) SealProcessAdmission() func() {
	s.admissionMu.Lock()
	defer s.admissionMu.Unlock()
	s.sealed = true
	return func() {}
}

// TestBGPPluginRuntimeChecksAnswerBothTransports starts every BGP plugin that
// owns a runtime doctor check through the real 5-stage plugin server handshake
// on both DirectBridge (native) and framed-JSON transports, then invokes each
// declared runtime check through RunDoctorChecks.
//
// VALIDATES: A-1, AC-71, and Phase P1 wiring -- Stage 1 accepts every BGP
// plugin's DoctorChecks (validateDoctorCheckDecls and
// refuseDoctorCheckDeclaredTwice), no runtime check name collides with a
// registry or diagnostic-level check, every declared runtime check answers
// cleanly on both transports, unknown check names are refused, and the
// in-daemon bgp-commit-open runtime check is registered and runnable.
// PREVENTS: duplicate check declarations refusing Stage 1 startup, unwired
// OnDoctorCheck callbacks failing on forked plugins, or missing runtime codes.
func TestBGPPluginRuntimeChecksAnswerBothTransports(t *testing.T) {
	// Verify the in-daemon cmd/commit runtime check is registered and runnable.
	t.Run("bgp-commit-open", func(t *testing.T) {
		checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhaseRuntime)
		idx := slices.IndexFunc(checks, func(c diagnostic.DoctorCheck) bool {
			return c.Name == "bgp-commit-open"
		})
		require.GreaterOrEqual(t, idx, 0, "bgp-commit-open must be registered in DoctorPhaseRuntime")
		require.Equal(t, []string{"doctor-bgp-commit-open"}, checks[idx].Codes)
		require.Empty(t, checks[idx].Check(diagnostic.DoctorCheckContext{}))
	})

	diagCheckNames := make(map[string]struct{})
	for _, c := range diagnostic.DoctorChecks() {
		diagCheckNames[c.Name] = struct{}{}
	}

	cases := []expectedPluginDoctorWiring{
		{
			plugin: "bgp-rib",
			checks: []expectedRuntimeDoctorCheck{
				{name: "bgp-rib-selected-output", codes: []string{"doctor-bgp-selected-output"}},
				{name: "bgp-rib-unresolved-next-hop", codes: []string{"doctor-bgp-next-hop-unresolvable"}},
				{name: "bgp-rib-unresolved-srv6-sid", codes: []string{"doctor-bgp-srv6-sid-unresolvable"}},
				{name: "bgp-rib-next-hop-metrics", codes: []string{"doctor-bgp-next-hop-metrics"}},
				{name: "bgp-rib-received-update-dropped", codes: []string{"doctor-bgp-received-update-dropped"}},
				{
					name: "bgp-rib-runtime-health",
					codes: []string{
						"doctor-bgp-family-unstorable",
						"doctor-bgp-nlri-unsplittable",
						"doctor-bgp-rib-gate-unannounced",
						"doctor-bgp-best-change-untracked",
						"doctor-bgp-next-hop-self-excluded",
						"doctor-bgp-session-ready-failed",
					},
				},
				{name: "bgp-rib-aggregate-suppressed", codes: []string{"doctor-bgp-aggregate-suppressed"}},
			},
		},
		{
			plugin: "bgp-adj-rib-in",
			checks: []expectedRuntimeDoctorCheck{{
				name: "bgp-adj-rib-in-runtime",
				codes: []string{
					"doctor-bgp-adj-rib-in-stopped",
					"doctor-bgp-validation-timeout",
					"doctor-bgp-rib-gate-unannounced",
					"doctor-bgp-peer-up-replay-incomplete",
					"doctor-bgp-session-ready-failed",
					"doctor-bgp-adj-rib-in-nlri-key-failed",
				},
			}},
		},
		{
			plugin: "bgp-rs",
			checks: []expectedRuntimeDoctorCheck{
				{name: "bgp-rs-lifecycle", codes: []string{"doctor-bgp-rs-lifecycle"}},
				{
					name: "bgp-rs-runtime",
					codes: []string{
						"doctor-bgp-nlri-unsplittable",
						"doctor-bgp-rib-gate-unannounced",
						"doctor-bgp-replay-unclaimed",
						"doctor-bgp-session-ready-failed",
						"doctor-bgp-rs-source-paused",
					},
				},
			},
		},
		{
			plugin: "bgp-rr",
			deps:   []string{"bgp-adj-rib-in", "bgp-rib"},
			checks: []expectedRuntimeDoctorCheck{
				{name: "bgp-rr-replay", codes: []string{"doctor-bgp-rr-replay"}},
				{
					name: "bgp-rr-runtime",
					codes: []string{
						"doctor-bgp-rib-gate-unannounced",
						"doctor-bgp-replay-unclaimed",
						"doctor-bgp-session-ready-failed",
					},
				},
			},
		},
		{
			plugin: "bgp-bmp",
			checks: []expectedRuntimeDoctorCheck{{
				name: "bgp-bmp-runtime",
				codes: []string{
					"doctor-bmp-receiver-not-listening",
					"doctor-bmp-receiver-full",
					"doctor-bmp-collector-down",
					"doctor-bmp-snapshot-aborted",
					"doctor-bmp-loc-rib-inert",
					"doctor-bmp-peer-not-reported",
				},
			}},
		},
		{
			plugin: "bgp-ls-export",
			checks: []expectedRuntimeDoctorCheck{{
				name:  "bgp-ls-export-state",
				codes: []string{"doctor-bgp-ls-export-stale"},
			}},
		},
		{
			plugin: "bgp-filter-family",
			checks: []expectedRuntimeDoctorCheck{{
				name:  "bgp-filter-family-instances",
				codes: []string{"doctor-bgp-filter-family-no-instance"},
			}},
		},
		{
			plugin: "bgp-filter-irr",
			checks: []expectedRuntimeDoctorCheck{{
				name: "bgp-filter-irr-stored-copies",
				codes: []string{
					"doctor-bgp-irr-stored-copy-unreadable",
					"doctor-bgp-irr-stored-copy-behind",
					"doctor-bgp-irr-interest-unsaved",
					"doctor-bgp-irr-list-missing",
					"doctor-bgp-irr-readmit-full",
					"doctor-bgp-irr-members-full",
				},
			}},
		},
		{
			plugin: "bgp-gr",
			deps:   []string{"bgp-rib", "policy"},
			checks: []expectedRuntimeDoctorCheck{{
				name: "bgp-gr-runtime",
				codes: []string{
					"doctor-bgp-gr-capability",
					"doctor-bgp-llgr-egress-unloaded",
					"doctor-bgp-gr-capability-decode",
				},
			}},
		},
		{
			plugin: "bgp-healthcheck",
			checks: []expectedRuntimeDoctorCheck{{
				name: "bgp-healthcheck-runtime",
				codes: []string{
					"doctor-bgp-healthcheck-down",
					"doctor-bgp-healthcheck-ip-unapplied",
				},
			}},
		},
		{
			plugin: "bgp-watchdog",
			checks: []expectedRuntimeDoctorCheck{{
				name:  "bgp-watchdog-runtime",
				codes: []string{"doctor-bgp-session-ready-failed"},
			}},
		},
		{
			plugin: "bgp-role",
			checks: []expectedRuntimeDoctorCheck{{
				name: "bgp-role-runtime",
				codes: []string{
					"doctor-bgp-role-routes-dropped",
					"doctor-bgp-role-mismatch",
				},
			}},
		},
		{
			plugin: "bgp-rpki",
			checks: []expectedRuntimeDoctorCheck{{
				name: "bgp-rpki-runtime",
				codes: []string{
					"doctor-rpki-table-full",
					"doctor-rpki-cache-down",
				},
			}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.plugin, func(t *testing.T) {
			for _, native := range []bool{true, false} {
				transport := "framed-json"
				if native {
					transport = "native"
				}
				t.Run(transport, func(t *testing.T) {
					verifyPluginDoctorWiring(t, tc, native, diagCheckNames)
				})
			}
		})
	}
}

func verifyPluginDoctorWiring(t *testing.T, tc expectedPluginDoctorWiring, native bool, diagCheckNames map[string]struct{}) {
	t.Helper()

	t.Cleanup(command.EmptyPipeFiltersForTest())
	t.Cleanup(func() {
		command.UnregisterPluginAliases(tc.plugin)
		for _, depName := range tc.deps {
			command.UnregisterPluginAliases(depName)
		}
	})
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })

	orig := registry.Lookup(tc.plugin)
	require.NotNil(t, orig, "plugin %s must be registered in composition root", tc.plugin)

	depRegs := make([]registry.Registration, 0, len(tc.deps))
	for _, depName := range tc.deps {
		dep := registry.Lookup(depName)
		require.NotNil(t, dep, "dependency %s of %s must be registered in composition root", depName, tc.plugin)
		depRegs = append(depRegs, *dep)
	}

	if !native {
		// Copy the real registration so Stage 1 still validates against its
		// compiled-in DoctorChecks (refuseDoctorCheckDeclaredTwice), while
		// hiding DirectBridge so the SDK uses the framed-JSON wire transport.
		cloned := *orig
		origRun := cloned.RunEngine
		cloned.RunEngine = func(conn net.Conn) int {
			return origRun(struct{ net.Conn }{conn})
		}
		registry.Reset()
		for i := range depRegs {
			require.NoError(t, registry.Register(depRegs[i]))
		}
		require.NoError(t, registry.Register(cloned))
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	plugins := make([]plugin.PluginConfig, 0, 1+len(tc.deps))
	for _, depName := range tc.deps {
		plugins = append(plugins, plugin.PluginConfig{
			Name:     depName,
			Internal: true,
			Encoder:  plugin.EncodingJSON,
		})
	}
	plugins = append(plugins, plugin.PluginConfig{
		Name:     tc.plugin,
		Internal: true,
		Encoder:  plugin.EncodingJSON,
	})

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins:         plugins,
		ConfigNeedHolds: config.ConfigNeedHolds(map[string]any{}),
	}, nil)
	require.NoError(t, err)
	registry.SetEventBus(srv)

	spawner := &doctorWiringSpawner{ctx: ctx}
	srv.SetProcessSpawner(spawner)
	t.Cleanup(func() {
		srv.Stop()
		join, joinCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer joinCancel()
		require.NoError(t, srv.Wait(join))
		if pm := srv.ProcessManager(); pm != nil {
			require.NoError(t, pm.Wait(join))
		}
	})

	require.NoError(t, srv.StartWithContext(ctx))
	require.NoError(t, srv.WaitForStartupComplete(ctx))

	declared := srv.DoctorCheckPlugins()[tc.plugin]
	byName := make(map[string]plugin.DoctorCheckRegistration, len(declared))
	for _, decl := range declared {
		byName[decl.Name] = decl
		require.Equal(t, rpc.DoctorPhaseRuntime, decl.Phase,
			"plugin %s check %s must declare runtime phase", tc.plugin, decl.Name)
		_, collidesDiag := diagCheckNames[decl.Name]
		require.False(t, collidesDiag,
			"plugin %s Stage 1 check %s collides with a diagnostic.RegisterDoctorCheck name", tc.plugin, decl.Name)
	}

	checkNames := make([]string, 0, len(tc.checks))
	for _, want := range tc.checks {
		got, ok := byName[want.name]
		require.True(t, ok, "plugin %s missing Stage 1 doctor check %s (declared: %v)", tc.plugin, want.name, declared)
		for _, code := range want.codes {
			require.Contains(t, got.Codes, code,
				"plugin %s check %s missing expected code %s", tc.plugin, want.name, code)
		}
		checkNames = append(checkNames, want.name)
	}

	results := srv.RunDoctorChecks([]pluginserver.DoctorCheckPluginRequest{{
		Plugin: tc.plugin,
		Checks: checkNames,
	}}, 5*time.Second, 5*time.Second)
	require.Len(t, results, 1)
	require.Len(t, results[0].Outcomes, len(checkNames))
	for _, outcome := range results[0].Outcomes {
		require.NoError(t, outcome.Err, "plugin %s check %s failed on %s transport", tc.plugin, outcome.Check, transportName(native))
		require.NotNil(t, outcome.Output, "plugin %s check %s returned nil output", tc.plugin, outcome.Check)
	}

	unknown := srv.RunDoctorChecks([]pluginserver.DoctorCheckPluginRequest{{
		Plugin: tc.plugin,
		Checks: []string{"nonexistent-doctor-check"},
	}}, 5*time.Second, 5*time.Second)
	require.Len(t, unknown, 1)
	require.Len(t, unknown[0].Outcomes, 1)
	require.Error(t, unknown[0].Outcomes[0].Err,
		"plugin %s must refuse an unknown doctor check name", tc.plugin)
}

func transportName(native bool) string {
	if native {
		return "native"
	}
	return "framed-json"
}
