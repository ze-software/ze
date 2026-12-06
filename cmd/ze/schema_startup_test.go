// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.

//go:build ze_core && ze_bgp && (linux || darwin)

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/env"
)

const startupSchemaTestConfig = "ZE_STARTUP_SCHEMA_TEST_CONFIG"
const startupSchemaWatchdog = time.Minute

// TestStartWithoutExternalPluginsCompilesNothing boots with the compiled-in
// BGP module and waits for the daemon's own readiness signal before stopping.
// The child has a fresh schema cache and checks the compiler counters after
// shutdown so a fallback through the text compiler during boot fails the test.
//
// VALIDATES: AC-7 of spec-config-yang-compiled-at-build-time.
func TestStartWithoutExternalPluginsCompilesNothing(t *testing.T) {
	if configPath := os.Getenv(startupSchemaTestConfig); configPath != "" {
		registry.Seal()
		status := dispatchMain([]string{"start", configPath})
		flushCrashlog()
		require.Zero(t, status)
		require.Zero(t, compiler.LoaderCreations(), "a built-in-only daemon opened a text compiler")
		require.Zero(t, compiler.ExternalCompileCalls(), "a built-in-only daemon compiled external modules")
		return
	}

	base := t.TempDir()
	configPath := filepath.Join(base, "ze.conf")
	readyPath := filepath.Join(base, "daemon.ready")
	const data = "bgp { session { asn { local 65000; } } router-id 192.0.2.1; }\nenvironment { hide-version true; }\n"
	require.NoError(t, os.WriteFile(configPath, []byte(data), 0o600))
	executable, err := os.Executable()
	require.NoError(t, err)

	var output bytes.Buffer
	cmd := exec.CommandContext(t.Context(), executable, "-test.run=^"+t.Name()+"$", "-test.v") //nolint:gosec // reexecute this test binary
	cmd.Dir = base
	// The test binary has its own identity and paths. A dotted spelling
	// inherited from the launcher would otherwise win over the fixture value.
	cmd.Env = append(env.Without(cmd.Environ(), "ze.le.build.name", "ze.ready.file", "ze.config.dir"),
		startupSchemaTestConfig+"="+configPath,
		"ZE_READY_FILE="+readyPath, "ZE_CONFIG_DIR="+base)
	cmd.Stdout = &output
	cmd.Stderr = &output
	cmd.WaitDelay = 2 * time.Second
	require.NoError(t, cmd.Start())

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	waited := false
	t.Cleanup(func() {
		if !waited {
			_ = cmd.Process.Kill()
			<-done //nolint:errcheck // the killed process exits with an error this cleanup expects
		}
	})

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(startupSchemaWatchdog)
	defer deadline.Stop()
	for {
		select {
		case err := <-done:
			waited = true
			t.Fatalf("ze exited before it became ready (%v)\n%s", err, output.String())
		case <-deadline.C:
			_ = cmd.Process.Kill()
			err := <-done
			waited = true
			t.Fatalf("ze did not become ready within %s (%v)\n%s", startupSchemaWatchdog, err, output.String())
		case <-ticker.C:
			if _, err := os.Stat(readyPath); err != nil {
				continue
			}
			signalErr := cmd.Process.Signal(syscall.SIGTERM)
			err := <-done
			waited = true
			require.NoError(t, signalErr, "%s", output.String())
			require.NoError(t, err, "%s", output.String())
			return
		}
	}
}

// TestProfileExternalSchemaStartup lets the startup benchmark profile the
// regular daemon dispatch under Go's CPU profiler, which starts before dispatch.
// The harness sets the ready file, starts the chosen config and stops at ready.
func TestProfileExternalSchemaStartup(t *testing.T) {
	configPath := os.Getenv("ZE_PROFILE_EXTERNAL_SCHEMA_CONFIG")
	if configPath == "" {
		t.Skip("used by the external schema startup benchmark")
	}
	registry.Seal()
	status := dispatchMain([]string{"start", configPath})
	flushCrashlog()
	require.Zero(t, status)
	require.EqualValues(t, 1, compiler.ExternalCompileCalls(), "expected one Stage 1 schema compilation")
	require.EqualValues(t, 1, compiler.LoaderCreations(), "expected one compiler for the external import closure")
}
