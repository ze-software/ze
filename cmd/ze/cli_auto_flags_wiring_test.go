// Design: docs/architecture/config/environment.md -- CLI > env > config precedence and automatic CLI flags

//go:build ze_core

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/paths"
)

// VALIDATES: AC-1, AC-2, AC-6, AC-8 -- zeParseGlobalFlags automatically derives
// GNU --<kebab> options for registered EnvEntry keys (including ze.config.file,
// ze.log.destination, and ze.log.source-address) and applies CLI > env precedence.
// PREVENTS: Hand-wired flag drift or OS environment variables overriding CLI options.
func TestCLIAutoDerivedFlagsOverrideEnvAndConfig(t *testing.T) {
	savedFlags := zeFlags
	t.Cleanup(func() {
		zeFlags = savedFlags
		env.ClearCLI()
		env.ResetCache()
	})

	t.Setenv("ZE_CONFIG_FILE", "env.conf")
	t.Setenv("ZE_LOG_DESTINATION", "192.0.2.10:514")
	t.Setenv("ZE_LOG_SOURCE_ADDRESS", "192.0.2.1")
	env.ClearCLI()
	env.ResetCache()

	args, code := zeParseGlobalFlags([]string{
		"--config-file", "cli.conf",
		"--log-destination", "192.0.2.100:514",
		"--log-source-address", "192.0.2.2",
		"start",
	})
	require.Equal(t, 0, code)
	require.Equal(t, []string{"start"}, args)

	assert.Equal(t, "cli.conf", env.Get(paths.ConfigFileKey))
	assert.Equal(t, "192.0.2.100:514", env.Get("ze.log.destination"))
	assert.Equal(t, "192.0.2.2", env.Get("ze.log.source-address"))
}
