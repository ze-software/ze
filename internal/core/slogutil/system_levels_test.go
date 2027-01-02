// Design: docs/guide/logging.md -- log levels change at a reload, outputs at a restart

package slogutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

// startLevelTest gives the test a process with no log level set, puts back what
// it found, and registers one logger for each subsystem. It is not safe for a
// parallel test: it changes the process environment.
func startLevelTest(t *testing.T, subsystems ...string) {
	t.Helper()
	ResetSystemLogConfig()
	ResetLevelRegistry()
	t.Cleanup(env.ResetCache)
	keys := []string{envKeyBaseLevel, "ze.log.relay", envKeySyslogFacility}
	for _, sub := range subsystems {
		keys = append(keys, subsystemLevelKey(sub))
	}
	resetEnvCache(t, keys...)
	for _, key := range keys {
		t.Setenv(key, "")
	}
	env.ResetCache()
	t.Cleanup(ResetLevelRegistry)
	t.Cleanup(ResetSystemLogConfig)
	for _, sub := range subsystems {
		Logger(sub)
	}
}

func levelsConfig(level string, subsystems map[string]string) *SystemLogConfig {
	cfg := DefaultSystemLogConfig()
	cfg.Configured = true
	cfg.Level = level
	cfg.Subsystems = subsystems
	return &cfg
}

// VALIDATES: a level a later configuration changes is in force at once, the base
// level and the level of a subsystem alike, and a level it deletes returns to
// the default.
// PREVENTS: the level of the start staying in force until a restart.
func TestReloadedLevelReplacesTheEarlierOne(t *testing.T) {
	startLevelTest(t, "levels.base", "levels.named")

	ApplySystemLogConfig(levelsConfig("err", map[string]string{"levels.named": "err"}))
	assert.Equal(t, levelError, EffectiveLevel("levels.base"))
	assert.Equal(t, levelError, EffectiveLevel("levels.named"))

	ApplySystemLogLevels(levelsConfig("debug", map[string]string{"levels.named": "info"}))
	assert.Equal(t, levelDebug, EffectiveLevel("levels.base"))
	assert.Equal(t, levelInfo, EffectiveLevel("levels.named"))

	// The subsystem entry goes: it follows the base level again.
	ApplySystemLogLevels(levelsConfig("debug", nil))
	assert.Equal(t, levelDebug, EffectiveLevel("levels.named"))

	// The whole block goes: both return to the default.
	ApplySystemLogLevels(&SystemLogConfig{})
	assert.Equal(t, levelWarn, EffectiveLevel("levels.base"))
	assert.Equal(t, levelWarn, EffectiveLevel("levels.named"))
}

// VALIDATES: a level given in the environment or on the command line wins over
// every later configuration, also when the first one held the same value, and
// while a level beside it follows the configuration.
// PREVENTS: a reload taking the operator's level for one the configuration wrote.
func TestReloadedLevelLeavesTheOperatorsLevel(t *testing.T) {
	startLevelTest(t, "levels.environment", "levels.option", "levels.named")
	t.Cleanup(env.ClearCLI)
	t.Setenv("ze.log.levels.environment", "info")
	env.ResetCache()
	env.SetCLI("ze.log.levels.option", "info")

	ApplySystemLogConfig(levelsConfig("warn", map[string]string{
		"levels.environment": "info", "levels.option": "err", "levels.named": "err",
	}))
	ApplySystemLogLevels(levelsConfig("warn", map[string]string{
		"levels.environment": "debug", "levels.option": "debug", "levels.named": "debug",
	}))
	assert.Equal(t, levelInfo, EffectiveLevel("levels.environment"))
	assert.Equal(t, levelInfo, EffectiveLevel("levels.option"))
	assert.Equal(t, levelDebug, EffectiveLevel("levels.named"))

	ApplySystemLogLevels(levelsConfig("warn", nil))
	assert.Equal(t, levelInfo, EffectiveLevel("levels.environment"))
	assert.Equal(t, levelInfo, EffectiveLevel("levels.option"))
	assert.Equal(t, levelWarn, EffectiveLevel("levels.named"))
}

// VALIDATES: a base or a parent level that the operator gave wins over the level
// that the configuration names for a subsystem below it, and the command line
// wins over the environment.
// PREVENTS: a commit silencing a subsystem of a Ze started with `ze -d`.
func TestReloadedLevelLeavesTheOperatorsParentLevel(t *testing.T) {
	startLevelTest(t, "levels.child", "other.child")
	t.Cleanup(env.ClearCLI)
	t.Setenv("ze.log.levels", "info")
	env.ResetCache()

	ApplySystemLogConfig(levelsConfig("warn", nil))
	ApplySystemLogLevels(levelsConfig("warn", map[string]string{"levels.child": "err", "other.child": "err"}))
	assert.Equal(t, levelInfo, EffectiveLevel("levels.child"))
	assert.Equal(t, levelError, EffectiveLevel("other.child"))

	env.SetCLI(envKeyBaseLevel, "debug")
	ApplySystemLogLevels(levelsConfig("warn", map[string]string{"levels.child": "err", "other.child": "err"}))
	assert.Equal(t, levelDebug, EffectiveLevel("levels.child"))
	assert.Equal(t, levelDebug, EffectiveLevel("other.child"))
}

// VALIDATES: a level set by `request log level` stays in force over a reload that
// changes that subsystem's configured level.
// PREVENTS: a commit undoing the operator's runtime level.
func TestReloadedLevelLeavesTheRuntimeLevel(t *testing.T) {
	startLevelTest(t, "levels.runtime", "levels.named")
	ApplySystemLogConfig(levelsConfig("warn", nil))
	require.NoError(t, SetLevel("levels.runtime", "disabled"))

	ApplySystemLogLevels(levelsConfig("warn", map[string]string{
		"levels.runtime": "debug", "levels.named": "debug",
	}))
	assert.Equal(t, levelDisabled, EffectiveLevel("levels.runtime"))
	assert.Equal(t, levelDebug, EffectiveLevel("levels.named"))
}

// VALIDATES: a reload that changes a level and every output puts the level alone
// in force.
// PREVENTS: a reload opening a syslog target or a stream, or changing the buffer
// or a facility, which the operator is told waits for a restart.
func TestReloadedLevelLeavesTheOutputs(t *testing.T) {
	startLevelTest(t, "levels.base")
	boot := levelsConfig("warn", nil)
	boot.Syslog.Facility = "local3"
	ApplySystemLogConfig(boot)
	want := ActiveSystemLogConfig()

	next := levelsConfig("debug", nil)
	next.Stderr.Enabled = false
	next.Stdout.Enabled = true
	next.Buffer.MaxEntries = 2048
	next.Syslog.Enabled = true
	next.Syslog.Facility = "local5"
	next.Syslog.Hosts = []SyslogHostConfig{{Address: "192.0.2.100", Port: 514, SourceAddress: "auto"}}
	ApplySystemLogLevels(next)

	want.Level = levelDebug
	assert.Equal(t, want, ActiveSystemLogConfig())
	assert.Equal(t, levelDebug, EffectiveLevel("levels.base"))
	assert.Empty(t, globalLogRing.SyslogTargets())
	assert.Equal(t, "local3", env.Get(envKeySyslogFacility))
	assert.True(t, env.IsFromConfig(envKeySyslogFacility), "a Ze that replaces this one must not take it for the operator's")
}

// VALIDATES: repeated ApplySystemLogConfig and ApplySystemLogLevels calls when
// CLI or env log settings override config keep at most one CrossLayerOverride
// entry per overridden key, and clear stale config-overridden entries when a
// reload reverts to the same value or removes a subsystem override.
// PREVENTS: duplicate CrossLayerOverride entries accumulating on every accepted
// configuration reload.
func TestReloadedLevelDeduplicatesCrossLayerOverrides(t *testing.T) {
	startLevelTest(t, "levels.sub")
	t.Cleanup(env.ClearCLI)
	env.ClearCLI()

	t.Setenv(envKeyBaseLevel, "info")
	env.ResetCache()
	env.SetCLI("ze.log.levels.sub", "info")

	ApplySystemLogConfig(levelsConfig("err", map[string]string{"levels.sub": "err"}))
	ApplySystemLogLevels(levelsConfig("debug", map[string]string{"levels.sub": "debug"}))
	ApplySystemLogLevels(levelsConfig("debug", map[string]string{"levels.sub": "debug"}))

	want := []env.CrossLayerOverride{
		{
			Key:             envKeyBaseLevel,
			WinningLayer:    layerEnv,
			OverriddenLayer: layerConfig,
			Value:           "info",
		},
		{
			Key:             "ze.log.levels.sub",
			WinningLayer:    layerCLI,
			OverriddenLayer: layerConfig,
			Value:           "info",
		},
	}
	assert.Equal(t, want, env.CrossLayerOverrides())

	// Reverting config to match env and removing the subsystem override clears
	// both config-overridden records.
	ApplySystemLogLevels(levelsConfig("info", nil))
	assert.Empty(t, env.CrossLayerOverrides())

	// A later conflicting reload records each key once again.
	ApplySystemLogLevels(levelsConfig("debug", map[string]string{"levels.sub": "err"}))
	assert.Equal(t, want, env.CrossLayerOverrides())
}
