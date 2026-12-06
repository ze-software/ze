// Design: docs/architecture/api/process-protocol.md -- tests for per-incarnation exit disposition precedence
// Related: exit_disposition.go -- Process.SetExitDisposition, RuntimeExitDisposition, EffectiveOnExit, KeepsOnExit

package process

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
)

// TestExitDispositionPrecedence verifies the precedence between an
// operator-written on-exit leaf, a process incarnation's runtime exit
// disposition, and the withdraw default.
//
// VALIDATES:
//   - Operator on-exit withdraw wins over runtime keep.
//   - Operator on-exit keep wins over runtime withdraw.
//   - Omitted on-exit follows the last runtime statement and withdraws when unstated.
//   - Invalid runtime values are refused without clobbering an earlier statement.
//   - A new Process incarnation starts unset.
//
// PREVENTS: Runtime exit statements overriding operator config or leaking
// across process respawns.
func TestExitDispositionPrecedence(t *testing.T) {
	t.Run("operator withdraw wins over runtime keep", func(t *testing.T) {
		p := NewProcess(plugin.PluginConfig{Name: "op-withdraw", OnExit: plugin.OnExitWithdraw})
		require.NoError(t, p.SetExitDisposition(plugin.OnExitKeep))
		assert.Equal(t, plugin.OnExitKeep, p.RuntimeExitDisposition())
		assert.Equal(t, plugin.OnExitWithdraw, p.EffectiveOnExit())
		assert.False(t, p.KeepsOnExit())
	})

	t.Run("operator keep wins over runtime withdraw", func(t *testing.T) {
		p := NewProcess(plugin.PluginConfig{Name: "op-keep", OnExit: plugin.OnExitKeep})
		require.NoError(t, p.SetExitDisposition(plugin.OnExitWithdraw))
		assert.Equal(t, plugin.OnExitWithdraw, p.RuntimeExitDisposition())
		assert.Equal(t, plugin.OnExitKeep, p.EffectiveOnExit())
		assert.True(t, p.KeepsOnExit())
	})

	t.Run("omitted on-exit follows latest runtime statement and defaults to withdraw", func(t *testing.T) {
		p := NewProcess(plugin.PluginConfig{Name: "runtime-only"})
		assert.Equal(t, "", p.RuntimeExitDisposition())
		assert.Equal(t, plugin.OnExitWithdraw, p.EffectiveOnExit())
		assert.False(t, p.KeepsOnExit())

		require.NoError(t, p.SetExitDisposition(plugin.OnExitKeep))
		assert.Equal(t, plugin.OnExitKeep, p.RuntimeExitDisposition())
		assert.Equal(t, plugin.OnExitKeep, p.EffectiveOnExit())
		assert.True(t, p.KeepsOnExit())

		require.Error(t, p.SetExitDisposition("invalid"))
		assert.Equal(t, plugin.OnExitKeep, p.RuntimeExitDisposition(), "invalid call must not clobber prior statement")

		require.NoError(t, p.SetExitDisposition(plugin.OnExitWithdraw))
		assert.Equal(t, plugin.OnExitWithdraw, p.RuntimeExitDisposition())
		assert.Equal(t, plugin.OnExitWithdraw, p.EffectiveOnExit())
		assert.False(t, p.KeepsOnExit())
	})

	t.Run("new incarnation starts unset", func(t *testing.T) {
		cfg := plugin.PluginConfig{Name: "respawnable"}
		first := NewProcess(cfg)
		require.NoError(t, first.SetExitDisposition(plugin.OnExitKeep))
		assert.True(t, first.KeepsOnExit())

		second := NewProcess(cfg)
		assert.Equal(t, "", second.RuntimeExitDisposition())
		assert.Equal(t, plugin.OnExitWithdraw, second.EffectiveOnExit())
		assert.False(t, second.KeepsOnExit())
	})
}
