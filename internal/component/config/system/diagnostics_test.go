// Design: docs/architecture/diagnostics/production-diagnostics.md -- the configured interval of background drift checks

package system_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/system"
	_ "github.com/ze-software/ze/internal/component/config/system/yang" // registers ze-system-conf.yang, which declares drift-interval
	"github.com/ze-software/ze/internal/core/env"
)

// driftIntervalKey is the override an operator writes for the leaf.
const driftIntervalKey = "ze.system.diagnostics.drift-interval"

// clearDriftOverride leaves the test with no override of the leaf, now and when
// it ends.
func clearDriftOverride(t *testing.T) {
	t.Helper()
	env.ClearCLI()
	env.ResetCache()
	// Registered before any t.Setenv, so it runs after the variable is restored.
	t.Cleanup(func() {
		env.ClearCLI()
		env.ResetCache()
	})
}

// TestSystemDiagnosticsDriftIntervalSchemaAndOverride drives the leaf through the
// boot load and the reload load, and reads what the hub will read.
//
// VALIDATES: AC-6, A-1. An absent leaf is the YANG default of 300 and a written 0
// is 0. Both ends of the range load, and a value outside it is refused. The order
// is command line, environment, config, default.
// PREVENTS: an absent leaf that turns the checks off, a Go default that differs
// from the YANG default, and an override that only one of the two loads applies.
func TestSystemDiagnosticsDriftIntervalSchemaAndOverride(t *testing.T) {
	loads := []struct {
		name string
		load func(text string) (*config.LoadConfigResult, error)
	}{
		{"boot", func(text string) (*config.LoadConfigResult, error) {
			return config.LoadConfig(text, "test.conf", nil)
		}},
		{"reload", func(text string) (*config.LoadConfigResult, error) {
			return config.LoadReloadConfig(text, "test.conf", nil, nil)
		}},
	}
	written := func(value string) string {
		return "system { diagnostics { drift-interval " + value + "; } }"
	}

	schema, err := config.YANGSchema()
	require.NoError(t, err)
	yangDefault, err := config.SchemaDefaultInt(schema, "system/diagnostics/drift-interval")
	require.NoError(t, err)
	require.Equal(t, 300, yangDefault)

	flag, answer := config.LookupCLIConfigFlag("--system-diagnostics-drift-interval")
	require.Equal(t, config.CLIOptionSettable, answer)
	require.Equal(t, driftIntervalKey, flag.EnvKey)

	accepted := []struct {
		name string
		text string
		env  string
		cli  string
		want uint32
	}{
		{name: "no system block", text: "", want: 300},
		{name: "no diagnostics block", text: "system { host r1; }", want: 300},
		{name: "no leaf", text: "system { diagnostics { } }", want: 300},
		{name: "written zero", text: written("0"), want: 0},
		{name: "highest", text: written("86400"), want: 86400},
		{name: "config over default", text: written("60"), want: 60},
		{name: "environment over config", text: written("60"), env: "120", want: 120},
		{name: "environment over default", text: "", env: "120", want: 120},
		{name: "environment zero", text: written("60"), env: "0", want: 0},
		{name: "environment above the range is ignored", text: written("60"), env: "86401", want: 60},
		{name: "command line over environment", text: written("60"), env: "120", cli: "30", want: 30},
	}
	refused := []struct {
		name  string
		value string
	}{
		{"above the range", "86401"},
		{"negative", "-1"},
		{"a word", "soon"},
	}

	for _, l := range loads {
		for _, tc := range accepted {
			t.Run(l.name+"/"+tc.name, func(t *testing.T) {
				clearDriftOverride(t)
				if tc.env != "" {
					t.Setenv(driftIntervalKey, tc.env)
					env.ResetCache()
				}
				if tc.cli != "" {
					env.SetCLI(driftIntervalKey, tc.cli)
				}
				result, err := l.load(tc.text)
				require.NoError(t, err)
				assert.Equal(t, tc.want, system.ExtractSystemConfig(result.Tree).DiagnosticsDriftInterval)
			})
		}
		for _, tc := range refused {
			t.Run(l.name+"/refuses "+tc.name, func(t *testing.T) {
				clearDriftOverride(t)
				_, err := l.load(written(tc.value))
				require.Error(t, err)
				assert.Contains(t, err.Error(), "drift-interval")
			})
		}
	}
}
