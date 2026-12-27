// Design: docs/architecture/core-design.md -- the sysctl section, a setting whose key the kernel does not have
// Related: absent_settings.go -- the refusal
// Related: waiting_test.go -- the settings that wait for their interface
// Related: config_apply_test.go -- the applier and the kernel of these tests

package sysctl

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// reloadTo runs the verify and the section apply of one commit.
func reloadTo(t *testing.T, applier *configApplier, settings map[string]string) error {
	t.Helper()
	require.NoError(t, applier.verifySections(sectionsOf(t, settingsTree(settings, ""))))
	return applier.applySections(nil)
}

// VALIDATES: a setting that a commit leaves alone, and whose device is gone, does not stop the
// other settings. It stays in the config layer, and a commit after the device came back
// writes it.
// PREVENTS: one unplugged interface that blocks every later sysctl commit.
// MUTATION: in applyConfigLayer, removing the `s.configured(key, value) == nil` condition, so that
// every missing key that belongs to no interface is refused.
func TestReloadSkipsTheUnchangedSettingOfAGoneDevice(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	kernel.gone[applyKeyCookies] = true
	require.NoError(t, reloadTo(t, applier, map[string]string{applyKeyBacklog: "4096", applyKeyCookies: "1"}))
	require.Equal(t, []string{applyKeyBacklog + "=4096"}, kernel.writes)
	require.Equal(t, "1", applier.store.snapshotConfig().values[applyKeyCookies])

	delete(kernel.gone, applyKeyCookies)
	kernel.values[applyKeyCookies] = "0"
	require.NoError(t, reloadTo(t, applier, map[string]string{applyKeyBacklog: "2048", applyKeyCookies: "1"}))
	require.Equal(t, "1", kernel.values[applyKeyCookies])
}

// VALIDATES: a setting that a commit adds or changes is refused when the kernel does not have
// its key. The error names the key and the command that removes the setting, and nothing is
// written.
// PREVENTS: a commit that says yes to a setting with a typing error in its key.
// MUTATION: `configured` answering an entry whatever its value turns "changed" red; removing
// `errs = append(errs, absent)` in applyConfigLayer turns both red.
func TestReloadRefusesANewSettingTheKernelDoesNotHave(t *testing.T) {
	for _, tt := range []struct {
		name, key, value string
	}{
		{name: "added", key: applyKeyBuffer, value: "4096"},
		{name: "changed", key: applyKeyCookies, value: "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
			kernel.gone[tt.key] = true
			after := bootSettings()
			after[applyKeyBacklog] = "4096"
			after[tt.key] = tt.value
			err := reloadTo(t, applier, after)
			require.ErrorContains(t, err, "the kernel does not have these configured sysctl keys: "+tt.key+"\n")
			require.ErrorContains(t, err, "delete sysctl setting "+tt.key)
			require.Empty(t, kernel.writes)
			require.Equal(t, bootSettings(), applier.store.snapshotConfig().values)
		})
	}
}

// VALIDATES: the operation refuses a new setting whose key no interface has either, with the
// command that removes it, and keeps no undo.
// PREVENTS: an operation that accepts a typing error because it runs before the interfaces.
// MUTATION: applyConfigAtStart in place of applyConfig in applyOperation.
func TestOperationRefusesASettingTheKernelDoesNotHave(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	kernel.gone[applyKeyBuffer] = true
	after := bootSettings()
	after[applyKeyBuffer] = "4096"
	_, err := applier.applyOperation(applyInput(t, settingsTree(after, "")))
	require.ErrorContains(t, err, "delete sysctl setting "+applyKeyBuffer)
	require.Empty(t, kernel.writes)
	require.NoError(t, applier.complete(t.Context(), sdk.ConfigCompleteInput{TransactionID: "t1"}), "no undo is left")
}
