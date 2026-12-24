// Design: docs/features/ai-first.md -- plugin doctor check bridge tests
// Related: checks_plugin_registry.go -- runPluginRegistryChecks passes DaemonConfig on.

package doctor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a plugin check learns whether the daemon checks its own
// configuration, so it can leave out what the plugin's runtime check reports.
// PREVENTS: the bridge dropping DaemonConfig, which reports one fault twice.
func TestRunPluginRegistryChecksCarriesDaemonConfig(t *testing.T) {
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })
	registry.Reset()

	var seen []bool
	require.NoError(t, registry.Register(registry.Registration{
		Name:        "test-bridge-daemon",
		Description: "bridge daemon configuration test",
		RunEngine:   stubEngine,
		CLIHandler:  stubCLI,
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "bridge-daemon-check",
			Phase:        rpc.DoctorPhasePostConfig,
			Dependencies: []string{"config-loaded"},
			Platforms:    []string{"any"},
			Codes:        []string{"doctor-bridge-daemon"},
			Check: func(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
				seen = append(seen, ctx.DaemonConfig)
				return nil
			},
		}},
	}))

	for _, daemon := range []bool{false, true} {
		assert.Empty(t, runPluginRegistryChecks(doctorCheckPhasePostConfig, doctorCheckContext{DaemonConfig: daemon}))
	}
	assert.Equal(t, []bool{false, true}, seen)
}
