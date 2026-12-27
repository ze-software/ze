package sysctl

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/slogutil"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

const floorTestKey = "net.core.rmem_max"

// VALIDATES: floor defaults take the highest numeric floor in either arrival
// order with zero conflict warnings, preserve higher pre-Ze kernel values,
// yield to higher operator config, promote the next floor on release, restore
// the pre-Ze original when the last source clears, and wire SetFloorDefaultNow
// plus ClearSourceDefaultsNow through serveDefaultNow.
// PREVENTS: lower floor claimants overwriting a higher active floor or lowering
// a host's pre-existing higher net.core.rmem_max.
func TestSysctlFloorPrecedenceAndRestore(t *testing.T) {
	t.Run("ascending floor order", func(t *testing.T) {
		kernel := newApplyBackend()
		kernel.values[floorTestKey] = "4194304"
		var logs strings.Builder
		s := newStore(kernel, slogutil.LoggerWithOutput("sysctl", "debug", &logs))

		_, err := s.setFloorDefault(floorTestKey, "67108864", "src-low")
		require.NoError(t, err)
		require.Equal(t, "67108864", kernel.values[floorTestKey])

		_, err = s.setFloorDefault(floorTestKey, "134288000", "src-high")
		require.NoError(t, err)
		require.Equal(t, "134288000", kernel.values[floorTestKey])
		require.NotContains(t, logs.String(), "level=WARN")
		require.NotContains(t, logs.String(), "default overwritten")

		applied, err := s.clearSourceDefaultsResult("src-high")
		require.NoError(t, err)
		require.Equal(t, "67108864", kernel.values[floorTestKey])
		require.Equal(t, []string{appliedJSON(floorTestKey, "67108864", "default")}, applied)

		applied, err = s.clearSourceDefaultsResult("src-low")
		require.NoError(t, err)
		require.Empty(t, applied)
		require.Equal(t, "4194304", kernel.values[floorTestKey])
	})

	t.Run("descending floor order", func(t *testing.T) {
		kernel := newApplyBackend()
		kernel.values[floorTestKey] = "4194304"
		var logs strings.Builder
		s := newStore(kernel, slogutil.LoggerWithOutput("sysctl", "debug", &logs))

		_, err := s.setFloorDefault(floorTestKey, "134288000", "src-high")
		require.NoError(t, err)
		require.Equal(t, "134288000", kernel.values[floorTestKey])

		kernel.writes = nil
		appliedPayload, err := s.setFloorDefault(floorTestKey, "67108864", "src-low")
		require.NoError(t, err)
		require.Empty(t, appliedPayload)
		require.Empty(t, kernel.writes, "lower floor must not write to kernel")
		require.Equal(t, "134288000", kernel.values[floorTestKey])
		require.NotContains(t, logs.String(), "level=WARN")
		require.NotContains(t, logs.String(), "default overwritten")

		_, err = s.clearSourceDefaultsResult("src-high")
		require.NoError(t, err)
		require.Equal(t, "67108864", kernel.values[floorTestKey])

		_, err = s.clearSourceDefaultsResult("src-low")
		require.NoError(t, err)
		require.Equal(t, "4194304", kernel.values[floorTestKey])
	})

	t.Run("tie breaks deterministically by sorted source name", func(t *testing.T) {
		kernel := newApplyBackend()
		kernel.values[floorTestKey] = "4194304"
		s := newStore(kernel, slogutil.DiscardLogger())

		_, err := s.setFloorDefault(floorTestKey, "134288000", "src-top")
		require.NoError(t, err)
		_, err = s.setFloorDefault(floorTestKey, "67108864", "src-b")
		require.NoError(t, err)
		_, err = s.setFloorDefault(floorTestKey, "67108864", "src-a")
		require.NoError(t, err)

		s.clearSourceDefaults("src-top")
		e := s.entries[floorTestKey]
		require.Equal(t, "67108864", e.defaultValue)
		require.Equal(t, "src-a", e.defaultSource)
	})

	t.Run("preserves higher pre-Ze kernel value on acquire and release", func(t *testing.T) {
		kernel := newApplyBackend()
		kernel.values[floorTestKey] = "134288000"
		s := newStore(kernel, slogutil.DiscardLogger())

		appliedPayload, err := s.setFloorDefault(floorTestKey, "67108864", "vpp")
		require.NoError(t, err)
		require.Empty(t, appliedPayload)
		require.Empty(t, kernel.writes, "must not lower pre-existing higher kernel value")
		require.Equal(t, "134288000", kernel.values[floorTestKey])

		s.clearSourceDefaults("vpp")
		require.Empty(t, kernel.writes, "must not rewrite already-matching original")
		require.Equal(t, "134288000", kernel.values[floorTestKey])
	})

	t.Run("operator config >= floor overrides default", func(t *testing.T) {
		kernel := newApplyBackend()
		kernel.values[floorTestKey] = "4194304"
		s := newStore(kernel, slogutil.DiscardLogger())

		_, err := s.setFloorDefault(floorTestKey, "67108864", "vpp")
		require.NoError(t, err)
		require.Equal(t, "67108864", kernel.values[floorTestKey])

		_, errs := s.applyConfig(map[string]string{floorTestKey: "268435456"})
		require.Empty(t, errs)
		require.Equal(t, "268435456", kernel.values[floorTestKey])

		_, errs = s.applyConfig(nil)
		require.Empty(t, errs)
		require.Equal(t, "67108864", kernel.values[floorTestKey])

		s.clearSourceDefaults("vpp")
		require.Equal(t, "4194304", kernel.values[floorTestKey])
	})

	t.Run("SetFloorDefaultNow and ClearSourceDefaultsNow via serveDefaultNow", func(t *testing.T) {
		kernel := newApplyBackend()
		kernel.values[floorTestKey] = "4194304"
		s := newStore(kernel, slogutil.DiscardLogger())

		var emitted []string
		stop := serveDefaultNow(s, func(applied []string) {
			emitted = append(emitted, applied...)
		})
		t.Cleanup(stop)

		require.NoError(t, sysctlreg.SetFloorDefaultNow(floorTestKey, "67108864", "vpp"))
		require.Equal(t, "67108864", kernel.values[floorTestKey])
		require.True(t, slices.Contains(emitted, appliedJSON(floorTestKey, "67108864", "default")))

		require.NoError(t, sysctlreg.SetFloorDefaultNow(floorTestKey, "134288000", "other"))
		require.Equal(t, "134288000", kernel.values[floorTestKey])

		// Requesting a lower floor while a higher floor is active succeeds with readback >= want.
		require.NoError(t, sysctlreg.SetFloorDefaultNow(floorTestKey, "33554432", "third"))
		require.Equal(t, "134288000", kernel.values[floorTestKey])

		emitted = nil
		require.NoError(t, sysctlreg.ClearSourceDefaultsNow("other"))
		require.Equal(t, "67108864", kernel.values[floorTestKey])
		require.Equal(t, []string{appliedJSON(floorTestKey, "67108864", "default")}, emitted)

		require.NoError(t, sysctlreg.ClearSourceDefaultsNow("third"))
		require.Equal(t, "67108864", kernel.values[floorTestKey])

		require.NoError(t, sysctlreg.ClearSourceDefaultsNow("vpp"))
		require.Equal(t, "4194304", kernel.values[floorTestKey])

		// Higher pre-Ze kernel value satisfies SetFloorDefaultNow readback without lowering.
		kernel.values[floorTestKey] = "134288000"
		kernel.writes = nil
		require.NoError(t, sysctlreg.SetFloorDefaultNow(floorTestKey, "67108864", "vpp"))
		require.Empty(t, kernel.writes)
		require.Equal(t, "134288000", kernel.values[floorTestKey])

		require.NoError(t, sysctlreg.ClearSourceDefaultsNow("vpp"))
		require.Equal(t, "134288000", kernel.values[floorTestKey])

		stop()
		require.ErrorIs(t, sysctlreg.SetFloorDefaultNow(floorTestKey, "67108864", "vpp"), sysctlreg.ErrDefaultNowNotRegistered)
		require.ErrorIs(t, sysctlreg.ClearSourceDefaultsNow("vpp"), sysctlreg.ErrDefaultNowNotRegistered)
	})

	t.Run("running plugin serves SetFloorDefaultNow and ClearSourceDefaultsNow", func(t *testing.T) {
		kernel := newApplyBackend()
		kernel.values[floorTestKey] = "4194304"
		startApplyPlugin(t, kernel, map[string]any{})

		require.NoError(t, sysctlreg.SetFloorDefaultNow(floorTestKey, "67108864", "vpp"))
		require.Equal(t, "67108864", kernel.values[floorTestKey])

		require.NoError(t, sysctlreg.ClearSourceDefaultsNow("vpp"))
		require.Equal(t, "4194304", kernel.values[floorTestKey])
	})

	t.Run("EventDefault floor and EventClearSourceDefaults via EventBus", func(t *testing.T) {
		kernel := newApplyBackend()
		kernel.values[floorTestKey] = "4194304"
		s := newStore(kernel, slogutil.DiscardLogger())
		bus := newFailingEmitBus("", nil)
		unsubs := subscribeSysctlEvents(bus, s, nil, slogutil.DiscardLogger())
		t.Cleanup(func() {
			for _, unsub := range unsubs {
				unsub()
			}
		})

		emitDefault := func(val, src string) {
			raw, err := json.Marshal(struct {
				Key    string `json:"key"`
				Value  string `json:"value"`
				Source string `json:"source"`
				Floor  bool   `json:"floor,omitempty"`
			}{Key: floorTestKey, Value: val, Source: src, Floor: true})
			require.NoError(t, err)
			bus.deliver(sysctlevents.Namespace, sysctlevents.EventDefault, string(raw))
		}
		emitClear := func(src string) {
			raw, err := json.Marshal(struct {
				Source string `json:"source"`
			}{Source: src})
			require.NoError(t, err)
			bus.deliver(sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, string(raw))
		}

		emitDefault("134288000", "src-high")
		require.Equal(t, "134288000", kernel.values[floorTestKey])

		emitDefault("67108864", "src-low")
		require.Equal(t, "134288000", kernel.values[floorTestKey])

		emitClear("src-high")
		require.Equal(t, "67108864", kernel.values[floorTestKey])

		emitClear("src-low")
		require.Equal(t, "4194304", kernel.values[floorTestKey])
	})
}
