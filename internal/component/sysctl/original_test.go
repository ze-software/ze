// Design: docs/architecture/core-design.md -- the sysctl section, the original value of a key
// Related: sysctl.go -- settle, sameValue, rollbackConfig
// Related: config_apply_test.go -- the kernel of these tests

package sysctl

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: once the last layer let go of a key and its original is back, a clean stop leaves
// a value set by hand, and the next layer that takes the key saves the value of that moment.
// PREVENTS: a stop, or a later removal, that writes the value of a time long past.
// MUTATION: removing the last forgetOriginal in settle turns all three red.
func TestReturnedOriginalIsForgotten(t *testing.T) {
	const key = "net.ipv4.conf.eth0.rp_filter"
	for _, tt := range []struct {
		name    string
		take    func(t *testing.T, s *store)
		release func(t *testing.T, s *store)
	}{
		{
			name: "config",
			take: func(t *testing.T, s *store) {
				_, errs := s.applyConfig(map[string]string{key: "1"})
				require.Empty(t, errs)
			},
			release: func(t *testing.T, s *store) {
				_, errs := s.applyConfig(nil)
				require.Empty(t, errs)
			},
		},
		{
			name: "plugin default",
			take: func(t *testing.T, s *store) {
				_, err := s.setDefault(key, "1", "test")
				require.NoError(t, err)
			},
			release: func(_ *testing.T, s *store) { s.clearSourceDefaults("test") },
		},
		{
			name: "profile default",
			take: func(t *testing.T, s *store) {
				_, err := s.setDefault(key, "1", "profile:edge")
				require.NoError(t, err)
			},
			release: func(_ *testing.T, s *store) { s.clearProfileDefaults("eth0") },
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel := newApplyBackend()
			s := newStore(kernel, slogutil.DiscardLogger())
			tt.take(t, s)
			require.Equal(t, "1", kernel.values[key])
			tt.release(t, s)
			require.Equal(t, "0", kernel.values[key], "the value from before Ze")

			kernel.values[key] = "2"
			s.restoreAll()
			require.Equal(t, "2", kernel.values[key], "a clean stop")

			tt.take(t, s)
			require.Equal(t, "1", kernel.values[key])
			tt.release(t, s)
			require.Equal(t, "2", kernel.values[key], "the value when the key was taken again")
		})
	}
}

// VALIDATES: a removal that is rolled back keeps the value from before Ze, for the next removal.
// PREVENTS: a refused commit after which Ze cannot give the key back any more.
// MUTATION: removing the restore from snap.originals in rollbackConfig leaves 1024 in the kernel.
func TestRolledBackRemovalKeepsTheOriginal(t *testing.T) {
	applier, kernel := newTestApplier(t, settingsTree(bootSettings(), ""))
	without := map[string]string{applyKeyCookies: "1"}
	require.NoError(t, reloadTo(t, applier, without))
	require.NoError(t, applier.rollbackSections("t1"))
	require.Equal(t, "1024", kernel.values[applyKeyBacklog])

	require.NoError(t, reloadTo(t, applier, without))
	require.Equal(t, "128", kernel.values[applyKeyBacklog])
}

// tabBackend prints the numbers of a key as Linux does, with a tab between them.
type tabBackend struct{ *applyBackend }

func (b tabBackend) read(key string) (string, error) {
	value, err := b.applyBackend.read(key)
	return strings.ReplaceAll(value, " ", "\t"), err
}

// VALIDATES: a key with several numbers that already has its value is not written again: at a
// commit, when a setting falls back to an equal default, and after a write that propagates.
// PREVENTS: a write at every commit, because the kernel prints tabs and the config has spaces.
// MUTATION: comparing the text in place of sameValue: in applyConfig turns "commit" red, in
// settle "fallback", and in reapplyManaged "propagation".
func TestSeveralNumbersAreComparedOneByOne(t *testing.T) {
	const key, value = "net.test.eth0.range", "4096 87380 6291456"
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, s *store)
	}{
		{name: "commit", run: func(t *testing.T, s *store) {
			_, errs := s.applyConfig(map[string]string{key: value})
			require.Empty(t, errs)
		}},
		{name: "fallback", run: func(t *testing.T, s *store) {
			_, err := s.setDefault(key, value, "test")
			require.NoError(t, err)
			_, errs := s.applyConfig(nil)
			require.Empty(t, errs)
		}},
		{name: "propagation", run: func(_ *testing.T, s *store) {
			s.reapplyManaged("net.test.all.range", "net.test.<iface>.range")
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel := newApplyBackend()
			s := newStore(tabBackend{kernel}, slogutil.DiscardLogger())
			_, errs := s.applyConfig(map[string]string{key: value})
			require.Empty(t, errs)
			require.Equal(t, []string{key + "=" + value}, kernel.writes)
			kernel.writes = nil
			tt.run(t, s)
			require.Empty(t, kernel.writes)
		})
	}
}
