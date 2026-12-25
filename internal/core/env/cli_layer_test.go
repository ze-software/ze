// Design: docs/architecture/config/environment.md -- CLI override precedence, overlap scanning, and ShellSafe propagation

package env

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-4 -- scanEnviron detects overlapping spellings targeting the
// same setting (dot beats underscore in either order; canonical beats alias
// even when alias is dotted), does not flag parent/child log keys as overlaps,
// ignores le.* and unrelated OS variables, and forwards non-concrete ze.* keys
// into Deferred with the winning value.
// PREVENTS: Silent shadowing between dotted/underscore or canonical/alias env
// variables, or false overlap warnings on hierarchical ze.log.* keys.
func TestEnvOverlapWarnsDotBeatsUnderscoreAndCanonicalBeatsAlias(t *testing.T) {
	t.Run("dot beats underscore in either order", func(t *testing.T) {
		for _, environ := range [][]string{
			{"ZE_TEST_ENV_CHECK=under", "ze.test.env.check=dot"},
			{"ze.test.env.check=dot", "ZE_TEST_ENV_CHECK=under"},
		} {
			res := scanEnviron(environ)
			require.Len(t, res.Overlaps, 1)
			assert.Equal(t, "ze.test.env.check", res.Overlaps[0].CanonicalKey)
			assert.Equal(t, "ze.test.env.check", res.Overlaps[0].WinnerName)
			assert.Equal(t, []string{"ZE_TEST_ENV_CHECK"}, res.Overlaps[0].Shadowed)
			assert.Contains(t, res.Overlaps[0].Reason, "dotted")
			assert.Empty(t, res.Deferred, "concrete registered key must not be deferred")
		}
	})

	t.Run("canonical beats alias even when alias is dotted", func(t *testing.T) {
		res := scanEnviron([]string{
			"ze.test.alias.alt=from-alias",
			"ZE_TEST_ALIAS_CANONICAL=from-canonical",
		})
		require.Len(t, res.Overlaps, 1)
		assert.Equal(t, "ze.test.alias.canonical", res.Overlaps[0].CanonicalKey)
		assert.Equal(t, "ZE_TEST_ALIAS_CANONICAL", res.Overlaps[0].WinnerName)
		assert.Equal(t, []string{"ze.test.alias.alt"}, res.Overlaps[0].Shadowed)
		assert.Contains(t, res.Overlaps[0].Reason, "canonical")
		assert.Empty(t, res.Deferred)
	})

	t.Run("config-path overlap records winning deferred entry", func(t *testing.T) {
		res := scanEnviron([]string{
			"ZE_SYSTEM_DNS_TIMEOUT=9",
			"ze.system.dns.timeout=5",
			"LE_TEST_NO_BUILD=true",
			"PATH=/usr/bin",
		})
		require.Len(t, res.Overlaps, 1)
		assert.Equal(t, "ze.system.dns.timeout", res.Overlaps[0].CanonicalKey)
		assert.Equal(t, "ze.system.dns.timeout", res.Overlaps[0].WinnerName)
		assert.Equal(t, []string{"ZE_SYSTEM_DNS_TIMEOUT"}, res.Overlaps[0].Shadowed)

		require.Len(t, res.Deferred, 1)
		assert.Equal(t, RawEntry{Name: "ze.system.dns.timeout", Value: "5"}, res.Deferred[0])
	})

	t.Run("parent and child log keys are not overlaps", func(t *testing.T) {
		res := scanEnviron([]string{
			"ze.log=warn",
			"ze.log.bgp=debug",
			"ze.log.bgp.peer=info",
		})
		assert.Empty(t, res.Overlaps, "parent and child log keys are specificity levels, not overlaps")
		assert.Len(t, res.Deferred, 3)
	})
}

// VALIDATES: AC-1 -- SetCLI overrides OS environment in Get, Lookup, and
// ShellSafe (converting to canonical ZE_* spellings for non-secret keys while
// never propagating Secret keys into child environments), and records
// CrossLayerOverride with values redacted for Secret keys.
// PREVENTS: OS env overriding CLI options, forked plugins missing CLI
// overrides, or Secret values leaking into CrossLayerOverrides or ShellSafe.
func TestCLIOverridesEnvAndPropagatesThroughShellSafe(t *testing.T) {
	const (
		normalKey = "ze.test.env.check"
		secretKey = "ze.test.secret.val"
	)

	t.Cleanup(func() {
		ClearCLI()
		ResetCache()
	})

	t.Setenv("ZE_TEST_ENV_CHECK", "from-env")
	t.Setenv("ZE_TEST_SECRET_VAL", "env-secret-value")
	ClearCLI()
	ResetCache()

	SetCLI(normalKey, "from-cli")
	SetCLI(secretKey, "cli-secret-value")

	val, ok := Lookup(normalKey)
	require.True(t, ok)
	assert.Equal(t, "from-cli", val)
	assert.Equal(t, "from-cli", Get(normalKey))
	assert.True(t, HasCLI(normalKey))

	// Cross-layer overrides must record both CLI-over-env events and redact secrets.
	overrides := CrossLayerOverrides()
	require.Len(t, overrides, 2)
	assert.Equal(t, CrossLayerOverride{
		Key:             normalKey,
		WinningLayer:    "cli",
		OverriddenLayer: "env",
		Value:           "from-cli",
		Secret:          false,
	}, overrides[0])
	assert.Equal(t, CrossLayerOverride{
		Key:             secretKey,
		WinningLayer:    "cli",
		OverriddenLayer: "env",
		Value:           "",
		Secret:          true,
	}, overrides[1])

	// ShellSafe must carry non-secret CLI override as ZE_* and omit secret CLI override.
	child := ShellSafe([]string{"ZE_TEST_ENV_CHECK=from-env", "PATH=/usr/bin"})
	assert.Contains(t, child, "ZE_TEST_ENV_CHECK=from-cli")
	assert.Contains(t, child, "PATH=/usr/bin")
	for _, entry := range child {
		assert.NotContains(t, entry, "cli-secret-value")
		assert.NotContains(t, entry, "ZE_TEST_SECRET_VAL")
	}
}
