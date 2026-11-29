// Design: docs/architecture/doctor-and-health-checks.md -- plugin state a runtime check reads
// Related: stopped.go -- RestoreStopped, which a rejected reload calls

package process

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// TestRestoreStoppedHoldsAPluginDownAgain restores the state a refused
// reload's rollback erased, in the three states the manager can hold the name.
//
// VALIDATES: a name the rollback unconfigured is configured again with the
// held config, and its stop record and doctor-plugin-stopped warning return;
// a name still configured with the candidate's config gets the held config
// back in place, once; a name a live process holds is left untouched.
// PREVENTS: a rejected reload leaving a plugin it started and stopped again
// unknown to `ze doctor` and to `ze request plugin restart`, or replacing a
// running plugin's state with a stop record.
func TestRestoreStoppedHoldsAPluginDownAgain(t *testing.T) {
	held := plugin.PluginConfig{Name: "p1", Internal: true, Encoder: plugin.EncodingJSON}
	stop := PluginStop{Cause: StopHandshakeFailed, Detail: "p1 refuses its config"}

	t.Run("unconfigured", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		pm := NewProcessManager(nil)

		pm.RestoreStopped(held, stop)

		assert.Equal(t, []plugin.PluginConfig{held}, pm.ConfiguredConfigs(), "the held config is configured again")
		got, down := pm.Stopped("p1")
		require.True(t, down, "the stop record returns")
		assert.Equal(t, StopHandshakeFailed, got.Cause)
		assert.True(t, activeWarning(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, "p1"),
			"doctor-plugin-stopped is raised again")
	})

	t.Run("candidate config held", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		candidate := plugin.PluginConfig{Name: "p1", CompiledPlugin: "p1", Internal: true, Encoder: plugin.EncodingJSON}
		pm := NewProcessManager([]plugin.PluginConfig{candidate})

		pm.RestoreStopped(held, stop)

		assert.Equal(t, []plugin.PluginConfig{held}, pm.ConfiguredConfigs(), "the held config replaces the candidate's, in place")
		_, down := pm.Stopped("p1")
		assert.True(t, down, "the stop record returns")
	})

	t.Run("live process", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		live := plugin.PluginConfig{Name: "p1", CompiledPlugin: "p1", Internal: true, Encoder: plugin.EncodingJSON}
		pm := NewProcessManager([]plugin.PluginConfig{live})
		require.NoError(t, pm.AddProcess("p1", NewProcess(live)))

		pm.RestoreStopped(held, stop)

		assert.Equal(t, []plugin.PluginConfig{live}, pm.ConfiguredConfigs(), "a running plugin keeps its config")
		_, down := pm.Stopped("p1")
		assert.False(t, down, "a running plugin is never recorded down")
	})
}
