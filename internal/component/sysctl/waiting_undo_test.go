// Design: docs/architecture/core-design.md -- the sysctl section, a setting that waits
// Related: sysctl.go -- rollbackConfig, waits
// Related: waiting.go -- startWaiting, allStarted, comesWithDevice
// Related: config_apply_test.go -- the applier and the kernel of these tests

package sysctl

import (
	"errors"
	"log/slog"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// newRefusingApplier boots a config whose applyKeyBuffer waits: the kernel refuses 5 for it, or
// has no such key when gone is true.
func newRefusingApplier(t *testing.T, gone bool) (applier *configApplier, kernel *applyBackend, boot map[string]string) {
	t.Helper()
	kernel = newApplyBackend()
	kernel.refused[applyKeyBuffer+"=5"] = true
	kernel.gone[applyKeyBuffer] = gone
	boot = bootSettings()
	boot[applyKeyBuffer] = "5"
	applier = newConfigApplier(newStore(kernel, slog.New(slog.DiscardHandler)), func() {}, func([]string) {})
	require.NoError(t, applier.configure(sectionsOf(t, settingsTree(boot, ""))))
	applier.store.allStarted()
	return applier, kernel, boot
}

// VALIDATES: the rollback of a commit that removes, or changes, a setting that the boot let wait
// takes the new value out of the kernel and lets the old one wait again. It is written when the
// kernel takes it.
// PREVENTS: a commit that is refused elsewhere and whose rollback fails, because it writes the
// value that the kernel refused at boot.
// MUTATION: removing the snap.waiting assignment in snapshotConfig turns both red.
func TestRollbackLetsTheSettingWaitAgain(t *testing.T) {
	for _, tt := range []struct{ name, next, wrote string }{
		{name: "removed", wrote: "0"},
		{name: "changed", next: "4096", wrote: "4096"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			applier, kernel, boot := newRefusingApplier(t, false)
			next := maps.Clone(boot)
			delete(next, applyKeyBuffer)
			if tt.next != "" {
				next[applyKeyBuffer] = tt.next
			}
			require.NoError(t, reloadTo(t, applier, next))
			kernelNow, err := kernel.read(applyKeyBuffer)
			require.NoError(t, err)
			require.Equal(t, tt.wrote, kernelNow)

			require.NoError(t, applier.rollbackSections("t1"))
			require.Equal(t, boot, applier.store.snapshotConfig().values)
			kernelNow, err = kernel.read(applyKeyBuffer)
			require.NoError(t, err)
			require.Equal(t, "0", kernelNow)

			clear(kernel.refused)
			applier.store.allStarted()
			require.Equal(t, "5", kernel.values[applyKeyBuffer])
		})
	}
}

// VALIDATES: when a commit without a setting that the boot let wait is rejected after it ended,
// the transaction that brings the old config back is accepted. Another value is refused still.
// PREVENTS: a router that stays on a rejected config, because its old one is judged as a new one.
// MUTATION: removing the assignment of s.started in applyConfigLayer turns both red.
// Answering true for every value of a name in s.started accepts the last commit.
func TestRejectionAfterTheCommitBringsTheWaitingSettingBack(t *testing.T) {
	for name, gone := range map[string]bool{"refused value": false, "absent key": true} {
		t.Run(name, func(t *testing.T) {
			applier, kernel, boot := newRefusingApplier(t, gone)
			require.NoError(t, reloadTo(t, applier, bootSettings()))
			require.NoError(t, reloadTo(t, applier, boot))
			require.Equal(t, boot, applier.store.snapshotConfig().values)

			kernel.refused[applyKeyBuffer+"=6"] = true
			other := maps.Clone(boot)
			other[applyKeyBuffer] = "6"
			require.Error(t, reloadTo(t, applier, other))
			require.Equal(t, boot, applier.store.snapshotConfig().values)
		})
	}
}

// VALIDATES: a commit with a setting for an interface that is not there warns at its end, and not
// when the interface came before that. The end also writes the value.
// PREVENTS: a warning that is raised and taken back a moment later, because the operation runs
// before the interfaces of the same commit.
// MUTATION: removing `s.ready = false` in applyConfigLayer warns in both cases. Removing
// allStarted from complete turns "it stays away" red, and leaves the value of "it comes" unwritten.
func TestCommitWarnsAtItsEnd(t *testing.T) {
	for name, warnings := range map[string]int{"it comes": 0, "it stays away": 1} {
		t.Run(name, func(t *testing.T) {
			kernel, logs := newApplyBackend(), &syncBuffer{}
			log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
			applier := newConfigApplier(newStore(kernel, log), func() {}, func([]string) {})
			require.NoError(t, applier.configure(sectionsOf(t, settingsTree(bootSettings(), ""))))
			applier.store.allStarted()

			kernel.gone[waitKey] = true
			_, err := applier.applyOperation(applyInput(t, settingsTree(waitSettings(), "")))
			require.NoError(t, err)
			require.Zero(t, warningCount(logs))
			if warnings == 0 {
				delete(kernel.gone, waitKey)
			}
			require.NoError(t, applier.complete(t.Context(), sdk.ConfigCompleteInput{TransactionID: "t1", Accepted: true}))
			require.Equal(t, warnings, warningCount(logs))
			if warnings == 0 {
				require.Equal(t, "1", kernel.values[waitKey])
			}
		})
	}
}

// unreadableBackend is a kernel that refuses to read one key which it has.
type unreadableBackend struct {
	*applyBackend
	key string
}

var errTestSysctlRead = errors.New("the kernel refused the read")

func (b unreadableBackend) read(key string) (string, error) {
	if key == b.key {
		return "", errTestSysctlRead
	}
	return b.applyBackend.read(key)
}

// VALIDATES: a setting for an absent interface is accepted when the key of `default` is there and
// cannot be read.
// PREVENTS: a commit refused with "the name is wrong", when nothing says so.
// MUTATION: `return err == nil` in comesWithDevice.
func TestUnreadableDefaultIsNoTypingError(t *testing.T) {
	kernel := newApplyBackend()
	kernel.gone[waitKey] = true
	s := newStore(unreadableBackend{applyBackend: kernel, key: "net.ipv4.conf.default.rp_filter"}, slog.New(slog.DiscardHandler))
	_, errs := s.applyConfig(map[string]string{waitKey: "1"})
	require.Empty(t, errs)
}
