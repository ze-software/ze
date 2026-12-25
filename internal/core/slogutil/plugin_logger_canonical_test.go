// Design: docs/architecture/config/environment.md -- unified dot-separated plugin logger canonicalization

package slogutil

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

func captureStderrDuring(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stderr = w
	defer func() {
		os.Stderr = orig
	}()

	fn()
	require.NoError(t, w.Close())
	var buf bytes.Buffer
	_, err = io.Copy(&buf, r)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	return buf.String()
}

// VALIDATES: AC-13 -- hyphenated plugin names (bgp-gr, bgp-filter-community,
// rsvp-te) normalize to dot-separated canonical names in both
// CanonicalSubsystemName and PluginLogger, respond to ze.log.<dot> and
// ZE_LOG_<UNDERSCORE> env vars, and appear once in the subsystem catalog.
// PREVENTS: In-process and external/forked plugins logging under divergent
// hyphen vs dot subsystem names or duplicating entries in show log levels.
func TestPluginLoggerMatchesInternalCanonicalSubsystemName(t *testing.T) {
	cases := []struct {
		raw       string
		canonical string
		dotKey    string
		envKey    string
	}{
		{raw: "bgp-gr", canonical: "bgp.gr", dotKey: "ze.log.bgp.gr", envKey: "ZE_LOG_BGP_GR"},
		{raw: "bgp-filter-community", canonical: "bgp.filter.community", dotKey: "ze.log.bgp.filter.community", envKey: "ZE_LOG_BGP_FILTER_COMMUNITY"},
		{raw: "rsvp-te", canonical: "rsvp.te", dotKey: "ze.log.rsvp.te", envKey: "ZE_LOG_RSVP_TE"},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			assert.Equal(t, tc.canonical, CanonicalSubsystemName(tc.raw))
			assert.Equal(t, tc.canonical, CanonicalSubsystemName(tc.canonical))

			RegisterSubsystem(tc.raw, "Test plugin "+tc.raw)

			// Dotted env var enables debug on PluginLogger with raw hyphenated name.
			t.Cleanup(func() { env.ResetCache() })
			t.Setenv(tc.dotKey, "debug")
			env.ResetCache()

			outDot := captureStderrDuring(t, func() {
				l := PluginLogger(tc.raw, "disabled")
				assert.True(t, l.Enabled(context.Background(), slog.LevelDebug),
					"PluginLogger(%q) must respond to %s=debug", tc.raw, tc.dotKey)
				l.Debug("dot-probe")
			})
			assert.Contains(t, outDot, "subsystem="+tc.canonical)
			assert.NotContains(t, outDot, "subsystem="+tc.raw)

			// Uppercase underscore env var enables debug on PluginLogger too.
			t.Setenv(tc.dotKey, "")
			require.NoError(t, os.Unsetenv(tc.dotKey))
			t.Setenv(tc.envKey, "debug")
			env.ResetCache()

			outUnder := captureStderrDuring(t, func() {
				l := PluginLogger(tc.raw, "disabled")
				assert.True(t, l.Enabled(context.Background(), slog.LevelDebug),
					"PluginLogger(%q) must respond to %s=debug", tc.raw, tc.envKey)
				l.Debug("under-probe")
			})
			assert.Contains(t, outUnder, "subsystem="+tc.canonical)
			assert.NotContains(t, outUnder, "subsystem="+tc.raw)

			// Appears exactly once in both RegisteredSubsystems and Subsystems.
			regCount := 0
			for _, info := range RegisteredSubsystems() {
				assert.NotEqual(t, tc.raw, info.Name, "raw hyphenated name must not appear in RegisteredSubsystems")
				if info.Name == tc.canonical {
					regCount++
				}
			}
			assert.Equal(t, 1, regCount, "canonical name %q must appear once in RegisteredSubsystems", tc.canonical)

			subCount := 0
			for _, info := range Subsystems() {
				assert.NotEqual(t, tc.raw, info.Name, "raw hyphenated name must not appear in Subsystems")
				if info.Name == tc.canonical {
					subCount++
				}
			}
			assert.Equal(t, 1, subCount, "canonical name %q must appear once in Subsystems", tc.canonical)
		})
	}
}
