// Package slogutil provides per-subsystem logging configuration for Ze BGP.
package slogutil

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

// resetEnvCache removes inherited spellings of the requested exact keys and
// resets cached lookups. Call it before t.Setenv so cleanup restores the
// environment before invalidating the cache.
func resetEnvCache(t *testing.T, keys ...string) {
	t.Helper()
	t.Cleanup(env.ResetCache)
	if len(keys) == 0 {
		env.ResetCache()
		return
	}
	environ := os.Environ()
	kept := env.Without(environ, keys...)
	remaining := len(kept)
	// Reverse removal makes LIFO cleanup restore same-kind alias precedence.
	for _, entry := range slices.Backward(environ) {
		if remaining > 0 {
			if entry == kept[remaining-1] {
				remaining--
				continue
			}
		}
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
		require.NoError(t, os.Unsetenv(name))
	}
	env.ResetCache()
}

// TestResetEnvCacheRestoresAliases verifies exact-key isolation, restoration,
// and cache invalidation after a nested fixture has populated the cache.
func TestResetEnvCacheRestoresAliases(t *testing.T) {
	resetEnvCache(t, "ze.log.server")
	t.Setenv("ze.log.server", "err")
	t.Setenv("Ze.LoG_sErVeR", "warn")
	t.Setenv("ZE_LOG_SERVER", "info")
	t.Setenv("Ze.LoG_sErVeR.extra", "untouched")
	require.Equal(t, "warn", env.Get("ze.log.server"))

	t.Run("isolated", func(t *testing.T) {
		resetEnvCache(t, "ze.log.server")
		for _, name := range []string{"ze.log.server", "Ze.LoG_sErVeR", "ZE_LOG_SERVER"} {
			_, present := os.LookupEnv(name)
			assert.False(t, present, "%s must be absent", name)
		}
		value, present := os.LookupEnv("Ze.LoG_sErVeR.extra")
		assert.True(t, present)
		assert.Equal(t, "untouched", value)
		t.Setenv("ze_log_server", "debug")
		assert.Equal(t, "debug", env.Get("ze.log.server"))
	})

	for name, want := range map[string]string{
		"ze.log.server": "err",
		"Ze.LoG_sErVeR": "warn",
		"ZE_LOG_SERVER": "info",
	} {
		value, present := os.LookupEnv(name)
		assert.True(t, present)
		assert.Equal(t, want, value)
	}
	assert.Equal(t, "warn", env.Get("ze.log.server"))
}

// TestLoggerDefaultWarn verifies WARN level when env var not set.
//
// VALIDATES: Subsystems default to WARN level (shows warnings and errors).
// PREVENTS: Missing important warnings/errors in production.
func TestLoggerDefaultWarn(t *testing.T) {
	resetEnvCache(t, "ze.log.test", "ze.log")

	logger := Logger("test")
	require.NotNil(t, logger)

	// Default is WARN - warn and error enabled, info and debug disabled
	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))
	assert.True(t, logger.Enabled(context.Background(), slog.LevelError))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerExplicitDisabled verifies ze.log.server=disabled explicitly disables.
//
// VALIDATES: Explicit "disabled" value disables logging.
// PREVENTS: Ambiguity between unset and explicitly disabled.
func TestLoggerExplicitDisabled(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.server", "disabled")

	logger := Logger("server")
	require.NotNil(t, logger)

	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// TestLoggerEnabledDot verifies ze.log.server=debug enables logging.
//
// VALIDATES: Dot notation enables logging at specified level.
// PREVENTS: Dot notation parsing failure.
func TestLoggerEnabledDot(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.server", "debug")

	logger := Logger("server")
	require.NotNil(t, logger)

	assert.True(t, logger.Enabled(context.Background(), slog.LevelDebug))
	assert.True(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// TestLoggerEnabledUnderscore verifies ze_log_server=debug enables logging.
//
// VALIDATES: Underscore notation enables logging at specified level.
// PREVENTS: Underscore notation parsing failure.
func TestLoggerEnabledUnderscore(t *testing.T) {
	resetEnvCache(t, "ze.log.server")
	t.Setenv("ze_log_server", "debug")

	logger := Logger("server")
	require.NotNil(t, logger)

	assert.True(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerPrecedence verifies env var lookup works with either notation.
//
// VALIDATES: ze.log.x and ze_log_x are equivalent (normalized cache key).
// PREVENTS: Wrong env var being used.
func TestLoggerPrecedence(t *testing.T) {
	resetEnvCache(t)
	// Dot and underscore normalize to the same key -- use one notation only.
	t.Setenv("ze.log.server", "info")

	logger := Logger("server")
	require.NotNil(t, logger)

	assert.True(t, logger.Enabled(context.Background(), slog.LevelInfo))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerSubsystemAttr verifies subsystem attribute added to logs.
//
// VALIDATES: Logger adds subsystem=<name> to all log messages.
// PREVENTS: Missing subsystem tag in output.
func TestLoggerSubsystemAttr(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.test", "info")

	var buf bytes.Buffer
	logger := LoggerWithOutput("test", "info", &buf)
	require.NotNil(t, logger)

	logger.Info("test message")

	output := buf.String()
	assert.Contains(t, output, "subsystem=test")
}

// TestParseLevelCaseInsensitive verifies debug, DEBUG, Debug all work.
//
// VALIDATES: Level parsing is case-insensitive.
// PREVENTS: Case sensitivity issues in config.
func TestParseLevelCaseInsensitive(t *testing.T) {
	tests := []string{"debug", "DEBUG", "Debug", "DeBuG"}
	for _, level := range tests {
		t.Run(level, func(t *testing.T) {
			lvl, enabled := parseLevel(level)
			assert.True(t, enabled)
			assert.Equal(t, slog.LevelDebug, lvl)
		})
	}
}

// TestParseLevelAliases verifies err/error, warn/warning both work.
//
// VALIDATES: Both short and long level names work.
// PREVENTS: User confusion about level names.
func TestParseLevelAliases(t *testing.T) {
	tests := []struct {
		input string
		want  slog.Level
	}{
		{"err", slog.LevelError},
		{"error", slog.LevelError},
		{"warn", slog.LevelWarn},
		{"warning", slog.LevelWarn},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			lvl, enabled := parseLevel(tt.input)
			assert.True(t, enabled)
			assert.Equal(t, tt.want, lvl)
		})
	}
}

// TestLoggerLevelFiltering verifies info level filters out debug messages.
//
// VALIDATES: Level filtering works correctly.
// PREVENTS: Debug logs appearing at info level.
func TestLoggerLevelFiltering(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.server", "info")

	logger := Logger("server")
	require.NotNil(t, logger)

	assert.True(t, logger.Enabled(context.Background(), slog.LevelInfo))
	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))
	assert.True(t, logger.Enabled(context.Background(), slog.LevelError))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerUnknownLevel verifies unknown level value = disabled.
//
// VALIDATES: Unknown level values disable logging.
// PREVENTS: Typos silently enabling logging.
func TestLoggerUnknownLevel(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.server", "verbose") // not a valid level

	logger := Logger("server")
	require.NotNil(t, logger)

	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// TestBackendStderr verifies default stderr output works.
//
// VALIDATES: Default output enables stderr.
// PREVENTS: Wrong output destination.
func TestBackendStderr(t *testing.T) {
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)
	t.Setenv("ze.log.server", "info")

	cfg := ActiveSystemLogConfig()
	assert.True(t, cfg.Stderr.Enabled)
	handler := createHandler(slog.LevelInfo, "test.backend")
	require.NotNil(t, handler)
}

// TestBackendStdout verifies stdout output configuration works.
//
// VALIDATES: stdout output sub-block option works.
// PREVENTS: stdout option being ignored.
func TestBackendStdout(t *testing.T) {
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)
	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Stdout.Enabled = true
	ApplySystemLogConfig(&cfg)

	assert.True(t, ActiveSystemLogConfig().Stdout.Enabled)
	handler := createHandler(slog.LevelInfo, "test.backend")
	require.NotNil(t, handler)
}

// VALIDATES: a missing kernel log sends the caller to stderr. When the
// device appears, concurrent logger initializers share one writable file.
func TestOpenKmsgRetriesAndSharesFile(t *testing.T) {
	device := kmsgDevice{path: filepath.Join(t.TempDir(), "kmsg")}
	require.Same(t, os.Stderr, openKmsg(&device))
	require.NoError(t, os.WriteFile(device.path, nil, 0o600))

	start := make(chan struct{})
	var files [16]*os.File
	var workers sync.WaitGroup
	for i := range files {
		workers.Go(func() {
			<-start
			files[i] = openKmsg(&device)
		})
	}
	close(start)
	workers.Wait()

	file := files[0]
	require.NotSame(t, os.Stderr, file)
	t.Cleanup(func() { assert.NoError(t, file.Close()) })
	for _, other := range files[1:] {
		require.Same(t, file, other)
	}
	_, err := file.WriteString("kernel log entry")
	require.NoError(t, err)
	content, err := os.ReadFile(device.path)
	require.NoError(t, err)
	require.Equal(t, "kernel log entry", string(content))
}

// TestBackendSyslog verifies syslog output configuration works.
//
// VALIDATES: Syslog output sub-block option works without blocking startup.
// PREVENTS: Syslog option being ignored.
func TestBackendSyslog(t *testing.T) {
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)
	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Syslog.Enabled = true
	cfg.Syslog.Hosts = []SyslogHostConfig{
		{Address: "localhost", Port: 514, SourceAddress: "auto"},
	}
	ApplySystemLogConfig(&cfg)

	handler := createHandler(slog.LevelInfo, "test.backend")
	require.NotNil(t, handler)
}

// TestLoggerWithOutput verifies LoggerWithOutput() writes to provided writer.
//
// VALIDATES: Custom output destination works.
// PREVENTS: Logs going to wrong destination.
func TestLoggerWithOutput(t *testing.T) {
	resetEnvCache(t)

	var buf bytes.Buffer
	logger := LoggerWithOutput("gr", "info", &buf)
	require.NotNil(t, logger)

	logger.Info("test")
	assert.Contains(t, buf.String(), "test")
}

// TestDiscardHandler verifies discardHandler implements slog.Handler correctly.
//
// VALIDATES: discardHandler interface compliance.
// PREVENTS: Panic when using disabled logger.
func TestDiscardHandler(t *testing.T) {
	h := discardHandler{}

	// Enabled should always return false
	assert.False(t, h.Enabled(context.Background(), slog.LevelDebug))
	assert.False(t, h.Enabled(context.Background(), slog.LevelInfo))
	assert.False(t, h.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, h.Enabled(context.Background(), slog.LevelError))

	// Handle should return nil
	assert.NoError(t, h.Handle(context.Background(), slog.Record{}))

	// WithAttrs and WithGroup should return the same handler
	assert.Equal(t, h, h.WithAttrs(nil))
	assert.Equal(t, h, h.WithGroup("test"))
}

// TestParseLogLineValid verifies parsing valid slog text line.
//
// VALIDATES: ParseLogLine extracts level, msg, attrs from valid slog output.
// PREVENTS: Plugin stderr relay losing information.
func TestParseLogLineValid(t *testing.T) {
	line := `time=2025-01-18T12:00:00Z level=DEBUG msg="test message" key=value peer=192.168.1.1`

	level, msg, attrs := ParseLogLine(line)

	assert.Equal(t, slog.LevelDebug, level)
	assert.Equal(t, "test message", msg)
	assert.Contains(t, attrs, "key")
	assert.Contains(t, attrs, "value")
}

// TestParseLogLineAllLevels verifies all log levels are extracted correctly.
//
// VALIDATES: ParseLogLine handles DEBUG/INFO/WARN/ERROR levels.
// PREVENTS: Level mapping errors in relay.
func TestParseLogLineAllLevels(t *testing.T) {
	tests := []struct {
		input string
		want  slog.Level
	}{
		{`time=... level=DEBUG msg="x"`, slog.LevelDebug},
		{`time=... level=INFO msg="x"`, slog.LevelInfo},
		{`time=... level=WARN msg="x"`, slog.LevelWarn},
		{`time=... level=ERROR msg="x"`, slog.LevelError},
	}
	for _, tt := range tests {
		t.Run(tt.want.String(), func(t *testing.T) {
			level, _, _ := ParseLogLine(tt.input)
			assert.Equal(t, tt.want, level)
		})
	}
}

// TestParseLogLineQuotedMsg verifies quoted message containing spaces.
//
// VALIDATES: ParseLogLine handles quoted messages correctly.
// PREVENTS: Truncated messages in relay.
func TestParseLogLineQuotedMsg(t *testing.T) {
	line := `time=2025-01-18T12:00:00Z level=INFO msg="this is a message with spaces"`

	level, msg, _ := ParseLogLine(line)

	assert.Equal(t, slog.LevelInfo, level)
	assert.Equal(t, "this is a message with spaces", msg)
}

// TestParseLogLineMalformed verifies handling of non-slog text.
//
// VALIDATES: ParseLogLine returns raw line for malformed input.
// PREVENTS: Panic/crash on unexpected plugin stderr (e.g., panic output).
func TestParseLogLineMalformed(t *testing.T) {
	tests := []string{
		"panic: runtime error: index out of range",
		"some random text without slog format",
		"",
		"level=DEBUG", // Missing msg
	}
	for _, line := range tests {
		t.Run(strings.ReplaceAll(line, " ", "_"), func(t *testing.T) {
			level, msg, attrs := ParseLogLine(line)
			// Should return LevelInfo and the raw line
			assert.Equal(t, slog.LevelInfo, level)
			if line != "" {
				assert.Equal(t, line, msg)
			}
			assert.Empty(t, attrs)
		})
	}
}

// TestParseLogLineQuotedAttrWithSpaces verifies attrs with quoted values containing spaces.
//
// VALIDATES: ParseLogLine preserves full quoted attribute values.
// PREVENTS: Relay truncating error messages at first space inside quotes.
func TestParseLogLineQuotedAttrWithSpaces(t *testing.T) {
	line := `time=2025-01-18T12:00:00Z level=ERROR msg="replay failed" peer=127.0.0.2 status="" error="rpc error: unknown command"`

	level, msg, attrs := ParseLogLine(line)

	assert.Equal(t, slog.LevelError, level)
	assert.Equal(t, "replay failed", msg)

	// Find the error attribute value
	for i := 0; i < len(attrs)-1; i += 2 {
		if attrs[i] == "error" {
			assert.Equal(t, "rpc error: unknown command", attrs[i+1],
				"quoted attribute value with spaces should be preserved intact")
			return
		}
	}
	t.Fatal("error attribute not found in parsed attrs")
}

// TestLoggerWithOutputSubsystem verifies LoggerWithOutput includes subsystem.
//
// VALIDATES: LoggerWithOutput adds subsystem attribute.
// PREVENTS: Missing subsystem in test output.
func TestLoggerWithOutputSubsystem(t *testing.T) {
	var buf bytes.Buffer
	logger := LoggerWithOutput("coordinator", "debug", &buf)

	logger.Debug("test message", "key", "value")

	output := buf.String()
	assert.Contains(t, output, "subsystem=coordinator")
	assert.Contains(t, output, "test message")
	assert.Contains(t, output, "key=value")
}

// TestAllLevelsParsing verifies all valid level strings parse correctly.
//
// VALIDATES: All documented level strings work. "disabled" is a level of its
// own, disabledLevel with ok true, and only a word that names no level answers
// ok false.
// PREVENTS: Undocumented level behavior, and "disabled" read as a typo.
func TestAllLevelsParsing(t *testing.T) {
	tests := []struct {
		input string
		want  slog.Level
		ok    bool
	}{
		{"disabled", disabledLevel, true},
		{"debug", slog.LevelDebug, true},
		{"info", slog.LevelInfo, true},
		{"warn", slog.LevelWarn, true},
		{"warning", slog.LevelWarn, true},
		{"err", slog.LevelError, true},
		{"error", slog.LevelError, true},
		{"unknown", disabledLevel, false},
		{"", disabledLevel, false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			level, ok := parseLevel(tt.input)
			assert.Equal(t, tt.want, level)
			assert.Equal(t, tt.ok, ok)
		})
	}
}

// =============================================================================
// Hierarchical Logging Tests (ze.log.<path> convention)
// =============================================================================

// TestLoggerHierarchicalSpecificOverridesParent verifies ze.log.bgp.fsm overrides ze.log.bgp.
//
// VALIDATES: Specific subsystem env var overrides parent.
// PREVENTS: Parent level incorrectly overriding specific setting.
func TestLoggerHierarchicalSpecificOverridesParent(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.bgp", "debug")
	t.Setenv("ze.log.bgp.fsm", "warn")

	logger := Logger("bgp.fsm")
	require.NotNil(t, logger)

	// Should be warn level (specific), not debug (parent)
	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerHierarchicalParentLevel verifies ze.log.bgp=debug enables all bgp.* subsystems.
//
// VALIDATES: Parent level applies to all child subsystems.
// PREVENTS: Missing inheritance from parent level.
func TestLoggerHierarchicalParentLevel(t *testing.T) {
	resetEnvCache(t, "ze.log.bgp", "ze.log.bgp.fsm")
	t.Setenv("ze.log.bgp", "debug")

	logger := Logger("bgp.fsm")
	require.NotNil(t, logger)

	// Should inherit debug from parent
	assert.True(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerHierarchicalRootLevel verifies ze.log=debug enables all subsystems.
//
// VALIDATES: Root ze.log level applies to all subsystems.
// PREVENTS: Root level being ignored.
func TestLoggerHierarchicalRootLevel(t *testing.T) {
	resetEnvCache(t, "ze.log", "ze.log.server")
	t.Setenv("ze.log", "info")

	logger := Logger("server")
	require.NotNil(t, logger)

	// Should inherit from root
	assert.True(t, logger.Enabled(context.Background(), slog.LevelInfo))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerHierarchicalDotAndUnderscoreEquivalent verifies dot and underscore map
// to the same env cache key (both are normalized to lowercase underscores).
//
// VALIDATES: ze.log.bgp.fsm and ze_log_bgp_fsm resolve to the same key.
// PREVENTS: Confusion about which notation takes effect.
func TestLoggerHierarchicalDotAndUnderscoreEquivalent(t *testing.T) {
	resetEnvCache(t)
	// Only set one notation -- both map to the same normalized cache key.
	t.Setenv("ze.log.bgp.fsm", "warn")

	logger := Logger("bgp.fsm")
	require.NotNil(t, logger)

	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerHierarchicalUnderscoreFallback verifies underscore works when dot not set.
//
// VALIDATES: ze_log_bgp_fsm works when ze.log.bgp.fsm is not set.
// PREVENTS: Underscore notation being completely ignored.
func TestLoggerHierarchicalUnderscoreFallback(t *testing.T) {
	resetEnvCache(t, "ze.log.bgp.fsm")
	t.Setenv("ze_log_bgp_fsm", "debug")

	logger := Logger("bgp.fsm")
	require.NotNil(t, logger)

	assert.True(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLoggerHierarchicalInvalidLevel verifies invalid level = disabled.
//
// VALIDATES: Unknown level strings disable logging.
// PREVENTS: Typos silently enabling logging.
func TestLoggerHierarchicalInvalidLevel(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.bgp.fsm", "verbose") // invalid

	logger := Logger("bgp.fsm")
	require.NotNil(t, logger)

	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// TestLoggerHierarchicalEmptyEnvDefaultsWarn verifies empty env = WARN level.
//
// VALIDATES: No env vars set = WARN level (default).
// PREVENTS: Missing warnings/errors when not configured.
func TestLoggerHierarchicalEmptyEnvDefaultsWarn(t *testing.T) {
	resetEnvCache(t)
	// Clear all possible env vars
	t.Setenv("ze.log", "")
	t.Setenv("ze_log", "")
	t.Setenv("ze.log.test", "")
	t.Setenv("ze_log_test", "")

	logger := Logger("test")
	require.NotNil(t, logger)

	// Default is WARN - warn enabled, info disabled
	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// =============================================================================
// PluginLogger Tests (CLI + Env Var)
// =============================================================================

// TestPluginLoggerCLIOverridesEnv verifies CLI flag takes precedence over env var.
//
// VALIDATES: --log-level=warn overrides ze.log.gr=debug.
// PREVENTS: Env var incorrectly overriding explicit CLI flag.
func TestPluginLoggerCLIOverridesEnv(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.gr", "debug")

	logger := PluginLogger("gr", "warn")
	require.NotNil(t, logger)

	// CLI should win
	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// TestPluginLoggerDisabledCLIFallsBackToEnv verifies CLI "disabled" uses env var.
//
// VALIDATES: --log-level=disabled falls back to env var.
// PREVENTS: Plugins unable to use env var when CLI is "disabled".
func TestPluginLoggerDisabledCLIFallsBackToEnv(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.gr", "debug")

	logger := PluginLogger("gr", "disabled")
	require.NotNil(t, logger)

	// Should use env var since CLI is "disabled"
	assert.True(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestPluginLoggerEmptyCLIFallsBackToEnv verifies empty CLI uses env var.
//
// VALIDATES: --log-level="" falls back to env var.
// PREVENTS: Empty CLI string breaking env var lookup.
func TestPluginLoggerEmptyCLIFallsBackToEnv(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.gr", "info")

	logger := PluginLogger("gr", "")
	require.NotNil(t, logger)

	assert.True(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// TestPluginLoggerBothEmptyDefaultsWarn verifies both empty = WARN level.
//
// VALIDATES: No CLI flag and no env var = WARN level (default).
// PREVENTS: Missing warnings/errors when not configured.
func TestPluginLoggerBothEmptyDefaultsWarn(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.gr", "")
	t.Setenv("ze_log_gr", "")
	t.Setenv("ze.log", "")
	t.Setenv("ze_log", "")

	logger := PluginLogger("gr", "")
	require.NotNil(t, logger)

	// Default is WARN - warn enabled, info disabled
	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// TestPluginLoggerHierarchicalEnv verifies plugin inherits from parent env.
//
// VALIDATES: PluginLogger("gr", "") uses ze.log hierarchy.
// PREVENTS: Plugin ignoring hierarchical env vars.
func TestPluginLoggerHierarchicalEnv(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log", "warn")
	t.Setenv("ze.log.gr", "")

	logger := PluginLogger("gr", "")
	require.NotNil(t, logger)

	// Should inherit from root
	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))
	assert.False(t, logger.Enabled(context.Background(), slog.LevelInfo))
}

// =============================================================================
// Relay Level Tests
// =============================================================================

// TestRelayLevel verifies ze.log.relay controls relay output level.
//
// VALIDATES: RelayLevel() returns configured level.
// PREVENTS: Plugin stderr relay not respecting configured level.
func TestRelayLevel(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.relay", "debug")

	level, enabled := RelayLevel()
	assert.True(t, enabled)
	assert.Equal(t, slog.LevelDebug, level)
}

// TestRelayLevelDisabled verifies disabled relay.
//
// VALIDATES: ze.log.relay=disabled returns enabled=false.
// PREVENTS: Disabled relay still outputting.
func TestRelayLevelDisabled(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.relay", "disabled")

	_, enabled := RelayLevel()
	assert.False(t, enabled)
}

// TestRelayLevelDefault verifies unset relay = WARN level.
//
// VALIDATES: No ze.log.relay = WARN level (default).
// PREVENTS: Missing plugin warnings/errors.
func TestRelayLevelDefault(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.relay", "")
	t.Setenv("ze_log_relay", "")

	level, enabled := RelayLevel()
	assert.True(t, enabled)
	assert.Equal(t, slog.LevelWarn, level)
}

// =============================================================================
// ApplySystemLogConfig Tests (Config File Support)
// =============================================================================

// TestApplyLogConfigBaseLevel verifies system/log/level maps to ze.log.
//
// VALIDATES: Config "level" key sets ze.log env var.
// PREVENTS: Config file base level being ignored.
func TestApplyLogConfigBaseLevel(t *testing.T) {
	t.Setenv("ze.log", "")
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = "debug"
	ApplySystemLogConfig(&cfg)

	assert.Equal(t, "debug", getLogEnv("anything"))
}

// TestApplyLogConfigSubsystem verifies system/log/subsystem maps to ze.log.<subsys>.
//
// VALIDATES: Config subsystem key sets correct env var.
// PREVENTS: Subsystem config not applied.
func TestApplyLogConfigSubsystem(t *testing.T) {
	t.Setenv("ze.log.bgp.routes", "")
	t.Setenv("ze.log.bgp", "")
	t.Setenv("ze.log", "")
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Subsystems = map[string]string{"bgp.routes": "debug"}
	ApplySystemLogConfig(&cfg)

	assert.Equal(t, "debug", getLogEnv("bgp.routes"))
}

// TestApplyLogConfigBackend verifies output sub-blocks activate independently.
//
// VALIDATES: Output sub-blocks (stderr, stdout, kmsg, syslog) apply cleanly.
// PREVENTS: Output sub-block settings being ignored.
func TestApplyLogConfigBackend(t *testing.T) {
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Stderr.Enabled = false
	cfg.Stdout.Enabled = true
	cfg.Kmsg.Enabled = true
	cfg.Syslog.Enabled = true
	ApplySystemLogConfig(&cfg)

	active := ActiveSystemLogConfig()
	assert.False(t, active.Stderr.Enabled)
	assert.True(t, active.Stdout.Enabled)
	assert.True(t, active.Kmsg.Enabled)
	assert.True(t, active.Syslog.Enabled)
}

// TestApplyLogConfigDestination verifies syslog host registration.
//
// VALIDATES: Configured syslog host registers with the shared LogRing.
// PREVENTS: Syslog host destination not applied.
func TestApplyLogConfigDestination(t *testing.T) {
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Syslog.Enabled = true
	cfg.Syslog.Hosts = []SyslogHostConfig{
		{Address: "192.0.2.100", Port: 514, SourceAddress: "auto"},
	}
	ApplySystemLogConfig(&cfg)

	assert.Equal(t, []string{"192.0.2.100:514"}, globalLogRing.SyslogTargets())
}

// TestApplyLogConfigRelay verifies system/log/relay maps to ze.log.relay.
//
// VALIDATES: Config relay key sets correct env var.
// PREVENTS: Relay level config not applied.
func TestApplyLogConfigRelay(t *testing.T) {
	t.Setenv("ze.log.relay", "")
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Relay = "info"
	ApplySystemLogConfig(&cfg)

	assert.Equal(t, "info", getSpecialEnv("relay"))
}

// TestApplyLogConfigOSEnvOverrides verifies OS env vars take precedence over config.
//
// VALIDATES: OS env var > config file.
// PREVENTS: Config file overriding explicit OS env var.
func TestApplyLogConfigOSEnvOverrides(t *testing.T) {
	t.Setenv("ze.log.bgp.routes", "warn")
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Subsystems = map[string]string{"bgp.routes": "debug"}
	ApplySystemLogConfig(&cfg)

	assert.Equal(t, "warn", getLogEnv("bgp.routes"))
}

// TestApplyLogConfigEmptyLog verifies no crash on nil or unconfigured SystemLogConfig.
//
// VALIDATES: Empty log section is handled gracefully.
// PREVENTS: Nil pointer panic.
func TestApplyLogConfigEmptyLog(t *testing.T) {
	t.Cleanup(ResetSystemLogConfig)
	ApplySystemLogConfig(nil)
	ApplySystemLogConfig(&SystemLogConfig{})
}

// TestApplyLogConfigInvalidLevelWarns verifies invalid level produces warning.
//
// VALIDATES: Invalid log level outputs warning to writer.
// PREVENTS: Silent acceptance of typos in config file.
func TestApplyLogConfigInvalidLevelWarns(t *testing.T) {
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)
	t.Setenv("ze.log.badlevel", "")

	var buf bytes.Buffer
	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Subsystems = map[string]string{"badlevel": "verbose"}

	applySystemLogConfigTo(&cfg, &buf)

	output := buf.String()
	assert.Contains(t, output, "warning")
	assert.Contains(t, output, "invalid log level")
	assert.Contains(t, output, "verbose")
}

// TestApplyLogConfigInvalidBackendWarns verifies invalid host source-address warns.
//
// VALIDATES: Unusable syslog host source-address outputs warning and skips socket.
// PREVENTS: Silent acceptance of invalid syslog source-address.
func TestApplyLogConfigInvalidBackendWarns(t *testing.T) {
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)

	var buf bytes.Buffer
	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Syslog.Enabled = true
	cfg.Syslog.Hosts = []SyslogHostConfig{
		{Address: "192.0.2.100", Port: 514, SourceAddress: "0.0.0.0"},
	}

	applySystemLogConfigTo(&cfg, &buf)

	output := buf.String()
	assert.Contains(t, output, "warning")
	assert.Contains(t, output, "source-address")
	assert.Empty(t, globalLogRing.SyslogTargets())
}

// TestApplyLogConfigMultipleSettings verifies multiple settings work together.
//
// VALIDATES: Multiple log config settings are applied together.
// PREVENTS: Only first/last setting being applied.
func TestApplyLogConfigMultipleSettings(t *testing.T) {
	t.Setenv("ze.log", "")
	t.Setenv("ze.log.bgp.routes", "")
	t.Setenv("ze.log.config", "")
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = "warn"
	cfg.Subsystems = map[string]string{
		"bgp.routes": "debug",
		"config":     "info",
	}
	cfg.Stdout.Enabled = true

	ApplySystemLogConfig(&cfg)

	assert.Equal(t, "warn", getLogEnv("unknown"))
	assert.Equal(t, "debug", getLogEnv("bgp.routes"))
	assert.Equal(t, "info", getLogEnv("config"))
	assert.True(t, ActiveSystemLogConfig().Stdout.Enabled)
}

// =============================================================================
// LazyLogger Tests
// =============================================================================

// TestLazyLoggerDeferredCreation verifies logger is created on first use.
//
// VALIDATES: LazyLogger defers logger creation until first call.
// PREVENTS: Package-level loggers ignoring config file settings.
func TestLazyLoggerDeferredCreation(t *testing.T) {
	resetEnvCache(t)
	// Set env var AFTER LazyLogger declaration but BEFORE first use
	t.Setenv("ze.log.lazytest", "debug")

	// Create lazy logger (doesn't read env var yet)
	lazy := LazyLogger("lazytest")

	// First call creates the logger and reads env var
	logger := lazy()
	require.NotNil(t, logger)

	// Should be debug level (from env var set after declaration)
	assert.True(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLazyLoggerCachesResult verifies same logger instance returned.
//
// VALIDATES: LazyLogger returns same instance on subsequent calls.
// PREVENTS: Creating new logger instances on every call.
func TestLazyLoggerCachesResult(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.cachetest", "info")

	lazy := LazyLogger("cachetest")

	// Multiple calls should return same instance
	logger1 := lazy()
	logger2 := lazy()
	logger3 := lazy()

	assert.Same(t, logger1, logger2)
	assert.Same(t, logger2, logger3)
}

// TestLazyLoggerConfigFileIntegration verifies config file settings work.
//
// VALIDATES: LazyLogger picks up settings from ApplySystemLogConfig.
// PREVENTS: Config file log settings being ignored by engine loggers.
func TestLazyLoggerConfigFileIntegration(t *testing.T) {
	resetEnvCache(t)
	t.Cleanup(ResetSystemLogConfig)
	// Clear env vars: a base level that another test left in the environment
	// reads as the operator's, which wins over the configuration.
	t.Setenv("ze.log", "")
	t.Setenv("ze.log.integrated", "")

	// Simulate config loading: first declare lazy logger, then apply config
	lazy := LazyLogger("integrated")

	// Apply config (simulates config file parsing)
	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Subsystems = map[string]string{"integrated": "debug"}
	ApplySystemLogConfig(&cfg)

	// Now first use of lazy logger - should pick up config setting
	logger := lazy()
	require.NotNil(t, logger)

	// Should be debug level from config
	assert.True(t, logger.Enabled(context.Background(), slog.LevelDebug))
}

// TestLazyLoggerConcurrentAccess verifies thread safety under contention.
//
// VALIDATES: Multiple goroutines calling lazy() simultaneously get same instance.
// PREVENTS: Race conditions in lazy initialization, duplicate logger creation.
func TestLazyLoggerConcurrentAccess(t *testing.T) {
	resetEnvCache(t)
	t.Setenv("ze.log.concurrent", "info")

	lazy := LazyLogger("concurrent")

	const numGoroutines = 100
	results := make(chan *slog.Logger, numGoroutines)
	start := make(chan struct{})

	// Launch goroutines that all wait for start signal
	for range numGoroutines {
		go func() {
			<-start // Wait for signal
			results <- lazy()
		}()
	}

	// Release all goroutines simultaneously
	close(start)

	// Collect all results
	var loggers []*slog.Logger
	for range numGoroutines {
		loggers = append(loggers, <-results)
	}

	// All goroutines must get the exact same logger instance
	first := loggers[0]
	require.NotNil(t, first)
	for i, l := range loggers {
		assert.Same(t, first, l, "goroutine %d got different logger instance", i)
	}
}

// =============================================================================
// LevelRegistry Tests
// =============================================================================

// TestLevelRegistryTracksLoggers verifies Logger() registers subsystem in LevelRegistry.
//
// VALIDATES: Logger() registers enabled loggers in level registry.
// PREVENTS: ListLevels() returning empty when loggers exist.
func TestLevelRegistryTracksLoggers(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	resetEnvCache(t)

	t.Setenv("ze.log.regtest", "info")
	_ = Logger("regtest")

	levels := ListLevels()
	assert.Contains(t, levels, "regtest")
	assert.Equal(t, "info", levels["regtest"])
}

// TestLevelRegistryListLevels verifies ListLevels() returns all tracked subsystems.
//
// VALIDATES: ListLevels() returns subsystem names with current levels.
// PREVENTS: Missing subsystems in list output.
func TestLevelRegistryListLevels(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	resetEnvCache(t)

	t.Setenv("ze.log.list1", "debug")
	t.Setenv("ze.log.list2", "warn")
	_ = Logger("list1")
	_ = Logger("list2")

	levels := ListLevels()
	assert.Equal(t, "debug", levels["list1"])
	assert.Equal(t, "warn", levels["list2"])
}

// TestLevelRegistrySetLevel verifies SetLevel() changes level and logger reflects it.
//
// VALIDATES: SetLevel() changes level atomically and logger output reflects new level.
// PREVENTS: SetLevel() having no effect on actual logging.
func TestLevelRegistrySetLevel(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	resetEnvCache(t)

	t.Setenv("ze.log.settest", "warn")
	logger := Logger("settest")

	// Initially warn level — debug should be disabled
	assert.False(t, logger.Enabled(context.Background(), slog.LevelDebug))
	assert.True(t, logger.Enabled(context.Background(), slog.LevelWarn))

	// Change to debug
	err := SetLevel("settest", "debug")
	require.NoError(t, err)

	// Now debug should be enabled
	assert.True(t, logger.Enabled(context.Background(), slog.LevelDebug))

	// ListLevels should reflect new level
	levels := ListLevels()
	assert.Equal(t, "debug", levels["settest"])
}

// TestLevelRegistrySetLevelUnknown verifies SetLevel() for unknown subsystem returns error.
//
// VALIDATES: SetLevel() for unknown subsystem returns error.
// PREVENTS: Silent no-op when subsystem name is wrong.
func TestLevelRegistrySetLevelUnknown(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()

	err := SetLevel("nonexistent", "info")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown subsystem")
}

// TestLazyLoggerRegistered verifies LazyLogger() registers on first call.
//
// VALIDATES: LazyLogger() registers in level registry on first call, not at creation.
// PREVENTS: Uninitialized subsystems appearing in list.
func TestLazyLoggerRegistered(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	resetEnvCache(t)

	t.Setenv("ze.log.lazyregtest", "info")

	lazy := LazyLogger("lazyregtest")

	// Before first call — not registered
	levels := ListLevels()
	assert.NotContains(t, levels, "lazyregtest")

	// First call triggers registration
	_ = lazy()

	levels = ListLevels()
	assert.Contains(t, levels, "lazyregtest")
	assert.Equal(t, "info", levels["lazyregtest"])
}

// TestSetLevelInvalidLevel verifies SetLevel() rejects invalid level strings.
//
// VALIDATES: SetLevel() with invalid level string returns error.
// PREVENTS: Accepting typos silently.
func TestSetLevelInvalidLevel(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	resetEnvCache(t)

	t.Setenv("ze.log.invalidtest", "info")
	_ = Logger("invalidtest")

	err := SetLevel("invalidtest", "badlevel")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid level")
}

// TestDisabledLoggerRegisteredAndEnabledLater verifies that a logger created
// from `ze.log.<subsystem>=disabled` is registered at the disabled level.
//
// VALIDATES: ListLevels reports the subsystem as "disabled", the logger writes
// nothing, and SetLevel enables it later.
// PREVENTS: A startup-disabled subsystem that no runtime command can reach, and
// a second silencing mechanism beside the level variable.
func TestDisabledLoggerRegisteredAndEnabledLater(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	resetEnvCache(t)

	t.Setenv("ze.log.disabledregtest", "disabled")
	logger := Logger("disabledregtest")

	levels := ListLevels()
	if levels["disabledregtest"] != levelDisabled {
		t.Fatalf("ListLevels()[disabledregtest] = %q, want %q", levels["disabledregtest"], levelDisabled)
	}
	if logger.Enabled(context.Background(), slog.LevelError) {
		t.Fatal("a disabled logger enabled an ERROR record")
	}

	if err := SetLevel("disabledregtest", "info"); err != nil {
		t.Fatalf("SetLevel(info) on a startup-disabled logger: %v", err)
	}
	if !logger.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("SetLevel(info) left the logger silent")
	}
}

// TestSetLevelDisabledSilences verifies `request log level <subsystem> disabled`
// at the producer: SetLevel accepts "disabled", the logger then enables no
// record, ListLevels reports "disabled", and a later level enables it again.
//
// VALIDATES: SetLevel("disabled") silences a subsystem through the level
// variable, the same mechanism the env var path uses.
// PREVENTS: The runtime command refusing a value its enumeration offers.
func TestSetLevelDisabledSilences(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	resetEnvCache(t)

	t.Setenv("ze.log.silencetest", "info")
	logger := Logger("silencetest")
	if !logger.Enabled(context.Background(), slog.LevelInfo) {
		t.Fatal("precondition: the logger starts at info")
	}

	if err := SetLevel("silencetest", "disabled"); err != nil {
		t.Fatalf("SetLevel(disabled): %v", err)
	}
	if logger.Enabled(context.Background(), slog.LevelError) {
		t.Fatal("SetLevel(disabled) left an ERROR record enabled")
	}
	if got := ListLevels()["silencetest"]; got != levelDisabled {
		t.Fatalf("ListLevels()[silencetest] = %q after SetLevel(disabled), want %q", got, levelDisabled)
	}

	if err := SetLevel("silencetest", "warn"); err != nil {
		t.Fatalf("SetLevel(warn) after disabled: %v", err)
	}
	if !logger.Enabled(context.Background(), slog.LevelWarn) {
		t.Fatal("SetLevel(warn) after disabled left the logger silent")
	}
}

// TestApplySystemLogConfigPreservesRuntimeOverrides verifies that levels set
// via SetLevel survive ApplySystemLogConfig calls, while subsystems without a
// runtime override still follow the applied configuration and RestoreLevel
// returns a debugged subsystem to its configured level.
//
// VALIDATES: runtime levels (including "disabled") survive ApplySystemLogConfig
// even when the config sets that subsystem's level, non-overridden subsystems
// follow config updates, and RestoreLevel restores the configured level after a
// config apply during a debug session.
// PREVENTS: Commits or config loads wiping out `request log level` changes in
// refreshRegisteredLevels.
func TestApplySystemLogConfigPreservesRuntimeOverrides(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	t.Cleanup(ResetSystemLogConfig)
	resetEnvCache(
		t,
		"ze.log",
		"ze.log.runtime.info",
		"ze.log.runtime.disabled",
		"ze.log.runtime.explicit",
		"ze.log.runtime.follow",
		"ze.log.runtime.debugged",
	)

	infoLog := Logger("runtime.info")
	disabledLog := Logger("runtime.disabled")
	explicitLog := Logger("runtime.explicit")
	followLog := Logger("runtime.follow")
	debugLog := Logger("runtime.debugged")

	require.NoError(t, SetLevel("runtime.info", "info"))
	require.NoError(t, SetLevel("runtime.disabled", "disabled"))
	require.NoError(t, SetLevel("runtime.explicit", "info"))
	require.NoError(t, SetLevel("runtime.debugged", "debug"))

	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = "warn"
	cfg.Subsystems = map[string]string{
		"runtime.explicit": "err",
		"runtime.follow":   "info",
		"runtime.debugged": "info",
	}
	ApplySystemLogConfig(&cfg)

	levels := ListLevels()
	assert.Equal(t, "info", levels["runtime.info"])
	assert.Equal(t, "info", EffectiveLevel("runtime.info"))
	assert.True(t, infoLog.Enabled(context.Background(), slog.LevelInfo))
	assert.False(t, infoLog.Enabled(context.Background(), slog.LevelDebug))

	assert.Equal(t, levelDisabled, levels["runtime.disabled"])
	assert.Equal(t, levelDisabled, EffectiveLevel("runtime.disabled"))
	assert.False(t, disabledLog.Enabled(context.Background(), slog.LevelError))

	// Explicit config change for a subsystem with a runtime override must not
	// displace the runtime level until restart or another SetLevel.
	assert.Equal(t, "info", levels["runtime.explicit"])
	assert.True(t, explicitLog.Enabled(context.Background(), slog.LevelInfo))

	// A subsystem with no runtime override follows the applied configuration.
	assert.Equal(t, "info", levels["runtime.follow"])
	assert.True(t, followLog.Enabled(context.Background(), slog.LevelInfo))
	assert.False(t, followLog.Enabled(context.Background(), slog.LevelDebug))

	// Debug session keeps debug across the commit, then RestoreLevel returns to
	// the level configured by that commit.
	assert.Equal(t, "debug", levels["runtime.debugged"])
	assert.True(t, debugLog.Enabled(context.Background(), slog.LevelDebug))

	RestoreLevel("runtime.debugged")
	levels = ListLevels()
	assert.Equal(t, "info", levels["runtime.debugged"])
	assert.True(t, debugLog.Enabled(context.Background(), slog.LevelInfo))
	assert.False(t, debugLog.Enabled(context.Background(), slog.LevelDebug))
}

// TestDefaultLoggerRegistered verifies Logger() with no env var registers at WARN.
//
// VALIDATES: Default (no env var) loggers are registered at WARN level.
// PREVENTS: Default loggers missing from ListLevels().
func TestDefaultLoggerRegistered(t *testing.T) {
	ResetLevelRegistry()
	defer ResetLevelRegistry()
	resetEnvCache(t)

	t.Setenv("ze.log.defaultregtest", "")
	t.Setenv("ze_log_defaultregtest", "")
	t.Setenv("ze.log", "")
	t.Setenv("ze_log", "")
	_ = Logger("defaultregtest")

	levels := ListLevels()
	assert.Contains(t, levels, "defaultregtest")
	assert.Equal(t, "warn", levels["defaultregtest"])
}

// TestParseLogLineRoundTripsSlogEscapes verifies that a value slog itself wrote
// comes back out of ParseLogLine byte-identical to what went in.
//
// VALIDATES: ParseLogLine decodes the escapes slog's TextHandler emits, for the
// msg field and for attribute values alike.
// PREVENTS: A relayed diagnostic losing the quoted token that names its cause.
// GitHub Actions run 31225029268 relayed an observer failure whose reason was
// `... before prefix: got "destination-ipv4"` with msg closed at the inner
// quote and the tail spilled into a bogus attribute key, so the reader of that
// CI log never saw the cause.
//
// The fixture goes through a REAL slog.TextHandler rather than a hand-written
// line: the contract under test is "parse what slog writes", and hand-writing
// the expected encoding would test this file's belief about slog instead.
func TestParseLogLineRoundTripsSlogEscapes(t *testing.T) {
	values := map[string]string{
		"quoted token": `RPC error from ze-plugin-engine:update-route: ` +
			`expected 'add' or 'del' before prefix: got "destination-ipv4"`,
		"backslash":            `windows path C:\temp\ze and a "quote"`,
		"trailing backslash":   `ends with a backslash \`,
		"escaped quote pair":   `he said \"hi\" with literal backslashes`,
		"newline":              "first line\nsecond line",
		"tab and equals":       "a=b\tc=d",
		"plain":                "no escaping needed here",
		"empty":                "",
		"unicode":              "préfixe reçu",
		"only a double quote":  `"`,
		"only a backslash":     `\`,
		"quote then backslash": `a"b\c"d`,
	}

	for name, want := range values {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			h := slog.NewTextHandler(&buf, &slog.HandlerOptions{
				ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
					if a.Key == slog.TimeKey {
						return slog.Attr{}
					}
					return a
				},
			})
			slog.New(h).Error(want, "detail", want, "subsystem", "test.observer")
			line := strings.TrimRight(buf.String(), "\n")

			level, msg, attrs := ParseLogLine(line)

			assert.Equal(t, slog.LevelError, level, "line: %s", line)
			assert.Equal(t, want, msg,
				"msg must survive the slog encode/parse round trip intact; line: %s", line)

			var got string
			var found bool
			for i := 0; i+1 < len(attrs); i += 2 {
				if attrs[i] == "detail" {
					got, _ = attrs[i+1].(string)
					found = true
				}
			}
			require.True(t, found, "detail attribute lost; line: %s", line)
			assert.Equal(t, want, got,
				"attribute value must survive the round trip intact; line: %s", line)
		})
	}
}

// TestParseLogLineUnescapedValuesAreUnchanged verifies that a quoted value
// carrying no backslash parses byte-identically to before escape decoding
// existed.
//
// VALIDATES: The escape-decoding path is the identity on every escape-free
// value, so no well-formed line that parsed correctly before parses
// differently now.
// PREVENTS: A parser change silently altering the ~346 observer scripts'
// sentinel text, none of which needs an escape.
func TestParseLogLineUnescapedValuesAreUnchanged(t *testing.T) {
	tests := []struct {
		name     string
		line     string
		wantMsg  string
		wantAttr []any
	}{
		{
			name:     "sentinel as the observers write it",
			line:     `time=runtime level=ERROR msg="ZE-OBSERVER-FAIL: route 10.0.0.0/24 never arrived" subsystem=test.observer`,
			wantMsg:  "ZE-OBSERVER-FAIL: route 10.0.0.0/24 never arrived",
			wantAttr: []any{"subsystem", "test.observer"},
		},
		{
			name:     "quoted attr with spaces",
			line:     `time=... level=ERROR msg="replay failed" error="rpc error: unknown command"`,
			wantMsg:  "replay failed",
			wantAttr: []any{"error", "rpc error: unknown command"},
		},
		{
			name:     "empty quoted attr",
			line:     `time=... level=WARN msg="x" status=""`,
			wantMsg:  "x",
			wantAttr: []any{"status", ""},
		},
		{
			// needsQuoting (log/slog/text_handler.go) leaves a lone backslash
			// unquoted, so an unquoted value must never be escape-decoded.
			name:     "unquoted value holding a backslash",
			line:     `time=... level=INFO msg=started path=C:\temp\ze`,
			wantMsg:  "started",
			wantAttr: []any{"path", `C:\temp\ze`},
		},
		{
			// An unterminated quote keeps the pre-existing take-the-rest
			// behavior rather than becoming a decode failure.
			name:     "unterminated quoted attr",
			line:     `time=... level=INFO msg="x" error="never closed`,
			wantMsg:  "x",
			wantAttr: []any{"error", "never closed"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, msg, attrs := ParseLogLine(tt.line)
			assert.Equal(t, tt.wantMsg, msg)
			assert.Equal(t, tt.wantAttr, attrs)
		})
	}
}

// TestEscapeDecodingChangesNothingWithoutABackslash proves the compatibility
// claim that the escape decoding rests on.
//
// VALIDATES: on any quoted value holding no backslash, both changed helpers
// behave exactly as they did before decoding existed -- unquoteValue is the
// identity, and findClosingQuote agrees with its previous one-line rule.
// PREVENTS: a parser change quietly altering what the ~346 observer scripts
// relay. A backslash is the only byte that opens an escape, so a value without
// one cannot be affected; this asserts that over every byte value rather than
// leaving it as an argument about the code.
//
// The two helpers are the whole delta. Everything else in ParseLogLine is
// untouched, so agreement here is agreement for the function.
func TestEscapeDecodingChangesNothingWithoutABackslash(t *testing.T) {
	// The pre-decode terminator rule, kept as an oracle rather than a second
	// implementation: it is the code this file's fix replaced.
	oldFindClosingQuote := func(s string, start int) int {
		for i := start; i < len(s); i++ {
			if s[i] == '"' && (i == start || s[i-1] != '\\') {
				return i
			}
		}
		return -1
	}

	corpus := []string{
		"",
		"ZE-OBSERVER-FAIL: route 10.0.0.0/24 never arrived",
		"rpc error: unknown command",
		"peer 10.0.0.1 never reached ESTABLISHED",
		"a=b c=d",
		"préfixe reçu",
	}
	for b := range 256 {
		if byte(b) == '\\' {
			continue // the one byte that opens an escape
		}
		corpus = append(corpus,
			string([]byte{byte(b)}),
			"prefix"+string([]byte{byte(b)})+"suffix",
		)
	}

	for _, value := range corpus {
		require.NotContains(t, value, `\`, "corpus entry must be escape-free")

		assert.Equal(t, value, unquoteValue(value),
			"decoding must be the identity on an escape-free value: %q", value)

		// The same value as it appears on a line: opening quote, value, then
		// whatever the writer put after it.
		line := `"` + value + `" subsystem=test.observer`
		assert.Equal(t, oldFindClosingQuote(line, 1), findClosingQuote(line, 1),
			"terminator search must agree with the pre-fix rule: %q", line)
	}
}

// TestFindClosingQuoteBackslashParity verifies the terminator scan counts
// consecutive backslashes rather than looking only at the byte before the
// quote.
//
// VALIDATES: findClosingQuote treats a quote preceded by an EVEN number of
// backslashes as the terminator.
// PREVENTS: A value ending in a backslash (encoded `"foo\\"`) swallowing every
// attribute that follows it on the line.
func TestFindClosingQuoteBackslashParity(t *testing.T) {
	tests := []struct {
		name string
		in   string // starts at the opening quote
		want int
	}{
		{name: "no escapes", in: `"abc" rest`, want: 4},
		{name: "empty", in: `"" rest`, want: 1},
		{name: "escaped quote inside", in: `"a\"b" rest`, want: 5},
		{name: "value ends with a backslash", in: `"foo\\" rest`, want: 6},
		{name: "escaped backslash then escaped quote", in: `"a\\\"b" rest`, want: 7},
		{name: "unterminated", in: `"abc`, want: -1},
		{name: "unterminated by a trailing escape", in: `"abc\"`, want: -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, findClosingQuote(tt.in, 1))
		})
	}
}
