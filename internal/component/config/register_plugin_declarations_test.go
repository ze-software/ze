package config

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// These tests give the reader `show plugin declarations config` asks a config
// that declares an external plugin whose run string is a real program. With no
// daemon the reader runs the program in declare mode for its schema and answers
// that run; inside a daemon it runs nothing and the command makes the run.
// None runs in parallel: each resets the module set the process published.

// writeDeclaringConfig writes, in a directory of its own, a config that
// declares external plugin acme with run, followed by section, and answers its
// path.
func writeDeclaringConfig(t *testing.T, run, section string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ze.conf")
	require.NoError(t, os.WriteFile(path, []byte(configDeclaring("acme", run, section)), 0o600))
	return path
}

// declaredPlugin answers the entry the reader gave for plugin name, and fails
// the test when the reader did not list the plugin.
func declaredPlugin(t *testing.T, plugins []plugin.PluginConfig, name string) plugin.PluginConfig {
	t.Helper()
	for _, configured := range plugins {
		if configured.Name == name {
			return configured
		}
	}
	require.Failf(t, "plugin not listed", "the reader did not list plugin %q: %v", name, plugins)
	return plugin.PluginConfig{}
}

// TestConfiguredPluginReaderNamesACommandWithNoDaemon: in a process that
// published nothing and keeps no module set, the reader queries the external
// plugin in declare mode (S-3), never starts its run loop, and answers the run
// it made.
//
// VALIDATES: S-3 / AC-18 at the seam `show plugin declarations config` reads:
// the plugin is listed with its run string and the config's directory, its run
// holds the declaration, and the run loop was never started.
// PREVENTS: the command with no daemon losing the declaration ze read, or
// starting the program's run loop.
func TestConfiguredPluginReaderNamesACommandWithNoDaemon(t *testing.T) {
	offlineProcess(t)
	run, _, runs := declaringPlugin(t, &rpc.DeclareRegistrationInput{WantsConfig: []string{"acme"}})
	path := writeDeclaringConfig(t, run, "")

	configured, err := readConfiguredPlugins(t.Context(), path)
	require.NoError(t, err)

	acme := declaredPlugin(t, configured.Plugins, "acme")
	assert.Equal(t, run, acme.Run)
	assert.Equal(t, filepath.Dir(path), acme.WorkDir)
	query, made := configured.Queries["acme"]
	require.True(t, made, "the reader ran the program and did not answer the run")
	assert.True(t, query.Declared)
	assert.Equal(t, []string{"acme"}, query.Declaration.WantsConfig)
	assert.Zero(t, runCount(t, runs), "the reader must never start the program's run loop")
}

// TestConfiguredPluginReaderNamesARunningDaemon: in a process whose module set
// is fixed, as a running daemon's is, the reader runs no program and answers no
// run. Method: record a keeper, as the daemon's plugin server does, then read
// the same config.
//
// VALIDATES: no run is answered, the program is not started, and the plugin
// carries the config's directory for the run the command makes itself.
// PREVENTS: a daemon that starts a program twice for one row, or reads its
// relative run string from the daemon's own working directory.
func TestConfiguredPluginReaderNamesARunningDaemon(t *testing.T) {
	offlineProcess(t)
	run, runs := markingPlugin(t)
	yang.KeepsModuleSet("the plugin server of a test")
	require.True(t, yang.ModuleSetFixed())
	path := writeDeclaringConfig(t, run, "")

	configured, err := readConfiguredPlugins(t.Context(), path)
	require.NoError(t, err)

	acme := declaredPlugin(t, configured.Plugins, "acme")
	assert.Equal(t, run, acme.Run)
	assert.Equal(t, filepath.Dir(path), acme.WorkDir)
	assert.Empty(t, configured.Queries)
	assert.Zero(t, runCount(t, runs), "the reader started the declared program")
}

// TestConfiguredPluginReaderAnswersAFailedRun: a program that cannot declare
// does not fail the read of a config that needs no schema of it, and its run is
// answered with how it ended. The run string is relative and the config lies
// outside the working directory, so a program found there also proves the
// directory it is read from.
//
// VALIDATES: a missing program ends as not started; one beside the config that
// writes nothing is run and ends clean with no declaration.
// PREVENTS: a failed run skipped in silence; a relative run string read from
// the operator's working directory.
func TestConfiguredPluginReaderAnswersAFailedRun(t *testing.T) {
	for _, tc := range []struct {
		name, run string
		exit      plugin.QueryExit
	}{
		{name: "missing", run: "./no-such-acme", exit: plugin.QueryExitNotStarted},
		{name: "silent", run: "./silent-acme", exit: plugin.QueryExitClean},
	} {
		t.Run(tc.name, func(t *testing.T) {
			offlineProcess(t)
			path := writeDeclaringConfig(t, tc.run, "")
			silent := filepath.Join(filepath.Dir(path), "silent-acme")
			require.NoError(t, os.WriteFile(silent, []byte("#!/bin/sh\nexit 0\n"), 0o700)) //nolint:gosec // the test runs this program

			configured, err := readConfiguredPlugins(t.Context(), path)
			require.NoError(t, err)

			declaredPlugin(t, configured.Plugins, "acme")
			query, made := configured.Queries["acme"]
			require.True(t, made, "the failed run was not answered")
			assert.False(t, query.Declared)
			assert.Equal(t, tc.exit, query.Exit, "the run ended with cause %q", query.Cause)
		})
	}
}

// TestConfiguredPluginReaderRefusalNamesTheCause: a section only the plugin's
// schema could define is refused, and the refusal says why ze has no schema.
//
// VALIDATES: the refusal names the refused name, says ze runs the program in
// declare mode, and gives the plugin with the cause of its failed run.
// PREVENTS: an operator told that the command starts no plugin, or not told
// that the program is missing.
func TestConfiguredPluginReaderRefusalNamesTheCause(t *testing.T) {
	offlineProcess(t)
	path := writeDeclaringConfig(t, "./no-such-acme", "acme-monitor {\n\tinterval 5\n}\n")

	_, err := readConfiguredPlugins(t.Context(), path)
	require.Error(t, err)

	assert.ErrorContains(t, err, "acme-monitor")
	assert.ErrorContains(t, err, "in declare mode")
	assert.ErrorContains(t, err, `"acme" (command not found (exit status 127))`)
	assert.NotContains(t, err.Error(), "starts no plugin")
}

// TestConfiguredPluginReaderStopsWithItsCaller: the caller's end stops the
// program the reader runs, and is the reader's error.
//
// VALIDATES: a read whose caller ended answers the caller's error, with a
// budget long after it, and publishes nothing.
// PREVENTS: a stopped command that reports a stuck program as a plugin failure,
// or that goes on to read the config.
func TestConfiguredPluginReaderStopsWithItsCaller(t *testing.T) {
	offlineProcess(t)
	require.NoError(t, env.Set("ze.plugin.query.timeout", "20s"))
	t.Cleanup(func() {
		require.NoError(t, os.Unsetenv("ze.plugin.query.timeout"))
		env.ResetCache()
	})
	caller, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()

	_, err := readConfiguredPlugins(caller, writeDeclaringConfig(t, "exec sleep 30", ""))

	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.False(t, yang.ModuleSetFixed(), "a stopped read fixed the module set of the process")
}
