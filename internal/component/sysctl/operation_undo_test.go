// Design: docs/architecture/config/apply-ordering.md -- the undo of the operation that applies the settings
// Related: config_apply.go -- rollbackOperation, complete
// Related: operation_test.go -- the operation itself, and applyInput

package sysctl

import (
	"testing"

	"github.com/stretchr/testify/require"

	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: the undo of an operation that failed is run once more at the end of the refused
// transaction, and its entry goes, also when that run fails.
// PREVENTS: a refused setting that stays in the kernel, and an entry that stays for ever.
// MUTATION: in complete, removing `undo()` leaves 4096 in both cases. Keeping no undo beside an
// error in applyOperation turns "its own undo" red; a delete before undo() in rollbackOperation
// turns "the rollback" red. Removing the delete in complete makes the last complete run the
// undo again.
func TestFailedUndoOfAnOperationIsTriedAtTheEnd(t *testing.T) {
	refused := sdk.ConfigCompleteInput{TransactionID: "t1"}
	for _, tt := range []struct {
		name string
		fail func(t *testing.T, applier *configApplier, kernel *applyBackend)
	}{
		{name: "its own undo", fail: func(t *testing.T, applier *configApplier, kernel *applyBackend) {
			kernel.refused[applyKeyCookies+"=0"] = true
			_, err := applier.applyOperation(applyInput(t, settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "0"}, "")))
			require.ErrorIs(t, err, sdk.ErrRunningConfigLost)
		}},
		{name: "the rollback", fail: func(t *testing.T, applier *configApplier, _ *applyBackend) {
			_, err := applier.applyOperation(applyInput(t, settingsTree(map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "1"}, "")))
			require.NoError(t, err)
			require.ErrorIs(t, applier.rollbackOperation(sdk.ConfigOperationRollbackInput{TransactionID: "t1"}), errTestSysctlWrite)
		}},
	} {
		for _, again := range []bool{false, true} {
			name := tt.name + ", then it works"
			if again {
				name = tt.name + ", then it fails again"
			}
			t.Run(name, func(t *testing.T) {
				applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
				kernel.refused[applyKeyBacklog+"=1024"] = true
				tt.fail(t, applier, kernel)
				require.Equal(t, "4096", kernel.values[applyKeyBacklog])

				if again {
					require.ErrorIs(t, applier.complete(t.Context(), refused), errTestSysctlWrite)
					clear(kernel.refused)
					require.NoError(t, applier.complete(t.Context(), refused), "the entry is gone")
					require.Equal(t, "4096", kernel.values[applyKeyBacklog])
					return
				}
				clear(kernel.refused)
				require.NoError(t, applier.complete(t.Context(), refused))
				require.Equal(t, "1024", kernel.values[applyKeyBacklog])
				require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
			})
		}
	}
}

// VALIDATES: an undo that runs twice leaves the built-in profile that its first run gave back.
// PREVENTS: `sysctl-profile router` naming nothing after a refused commit.
// MUTATION: removing the `Builtin` condition in DeregisterProfile (internal/core/sysctl/profiles.go),
// or `sysctlreg.RegisterProfile(builtin)` in replaceProfiles.
func TestSecondUndoKeepsTheBuiltinProfile(t *testing.T) {
	const name = "router"
	builtin, found := sysctlreg.LookupProfile(name)
	require.True(t, found)
	t.Cleanup(func() { sysctlreg.RegisterProfile(builtin) })

	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	kernel.refused[applyKeyBacklog+"=1024"] = true
	after := map[string]any{configRoot: map[string]any{
		"setting": settingList(map[string]string{applyKeyBacklog: "4096"}),
		"profile": map[string]any{name: map[string]any{"setting": settingList(map[string]string{applyKeyFilter: "2"})}},
	}}
	_, err := applier.applyOperation(applyInput(t, after))
	require.NoError(t, err)
	require.Error(t, applier.rollbackOperation(sdk.ConfigOperationRollbackInput{TransactionID: "t1"}))
	clear(kernel.refused)
	require.NoError(t, applier.complete(t.Context(), sdk.ConfigCompleteInput{TransactionID: "t1"}))
	restored, found := sysctlreg.LookupProfile(name)
	require.True(t, found)
	require.Equal(t, builtin, restored)
}
