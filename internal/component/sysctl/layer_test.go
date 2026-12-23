// Design: docs/architecture/core-design.md -- the sysctl section, a write that the kernel refuses
// Related: sysctl.go -- setTransient, setDefault, applyConfigLayer
// Related: config_apply_test.go -- the kernel of these tests

package sysctl

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// VALIDATES: a transient value or a default that the kernel refused is in no layer: a setting
// that comes and goes later gives the value from before Ze back.
// PREVENTS: a removal that writes a value the operator was told is refused.
// MUTATION: removing `*e = before` in setTransient turns "transient" red, in setDefault "default".
func TestRefusedValueStaysInNoLayer(t *testing.T) {
	const refused = "5"
	for _, tt := range []struct {
		name string
		set  func(s *store) error
	}{
		{name: "transient", set: func(s *store) error { _, err := s.setTransient(applyKeyBacklog, refused); return err }},
		{name: "default", set: func(s *store) error { _, err := s.setDefault(applyKeyBacklog, refused, "test"); return err }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kernel := newApplyBackend()
			s := newStore(kernel, slogutil.DiscardLogger())
			kernel.refused[applyKeyBacklog+"="+refused] = true
			require.ErrorIs(t, tt.set(s), errTestSysctlWrite)
			clear(kernel.refused)

			_, errs := s.applyConfig(map[string]string{applyKeyBacklog: "1024"})
			require.Empty(t, errs)
			_, errs = s.applyConfig(nil)
			require.Empty(t, errs)
			require.Equal(t, "128", kernel.values[applyKeyBacklog])
		})
	}
}

// VALIDATES: a default that is sent again is written when the kernel lost it, because the device
// was made again, and not when the kernel has it.
// PREVENTS: a profile that a new device of the same name does not get.
// MUTATION: returning without the read in the equal-value branch of setDefault.
func TestDefaultIsWrittenToADeviceMadeAgain(t *testing.T) {
	const key = "net.ipv4.conf.eth0.rp_filter"
	kernel := newApplyBackend()
	s := newStore(kernel, slogutil.DiscardLogger())
	set := func() {
		t.Helper()
		_, err := s.setDefault(key, "1", "profile:edge")
		require.NoError(t, err)
	}
	set()
	set()
	require.Equal(t, []string{key + "=1"}, kernel.writes)
	kernel.values[key] = "0"
	set()
	require.Equal(t, "1", kernel.values[key])
}

// VALIDATES: a commit whose write is refused keeps an original that an earlier layer saved and
// could not give back yet.
// PREVENTS: a clean stop that leaves Ze's value, because a refused commit dropped the original.
// MUTATION: `if !e.held()` in place of `if savedNow[e]` in applyConfigLayer.
func TestRefusedCommitKeepsAnEarlierOriginal(t *testing.T) {
	kernel := newApplyBackend()
	s := newStore(kernel, slogutil.DiscardLogger())
	_, err := s.setDefault(applyKeyBacklog, "1024", "test")
	require.NoError(t, err)
	kernel.refused[applyKeyBacklog+"=128"] = true
	s.clearSourceDefaults("test")
	require.Equal(t, "1024", kernel.values[applyKeyBacklog], "the original was refused")

	kernel.refused[applyKeyBacklog+"=5"] = true
	_, errs := s.applyConfig(map[string]string{applyKeyBacklog: "5"})
	require.NotEmpty(t, errs)
	clear(kernel.refused)
	s.restoreAll()
	require.Equal(t, "128", kernel.values[applyKeyBacklog])
}
