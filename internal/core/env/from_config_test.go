// Design: docs/architecture/config/environment.md -- the origin of a value the configuration wrote

package env

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: SetFromConfig publishes a value as Set does and records that it
// came from the configuration; Set, Unset and ResetCache each end the record.
// PREVENTS: a value the operator gave being replaced because an earlier value
// of the same key came from the configuration.
func TestSetFromConfigRecordsTheOrigin(t *testing.T) {
	const key = "ze.test.set.val"
	unsetAll(t, key)
	defer unsetAll(t, key)

	assert.False(t, IsFromConfig(key), "a key nobody set has no configured value")

	require.NoError(t, SetFromConfig(key, "file"))
	assert.Equal(t, "file", Get(key))
	assert.True(t, IsFromConfig(key))
	assert.True(t, IsFromConfig("ZE_TEST_SET_VAL"), "every spelling of the key answers alike")

	require.NoError(t, Set(key, "operator"))
	assert.False(t, IsFromConfig(key), "Set must end the record")

	require.NoError(t, SetFromConfig(key, "file"))
	require.NoError(t, Unset(key))
	assert.False(t, IsFromConfig(key), "Unset must end the record")

	require.NoError(t, SetFromConfig(key, "file"))
	ResetCache()
	assert.False(t, IsFromConfig(key), "ResetCache must end the record")
}

// VALIDATES: EnvironWithoutConfig leaves out a value the configuration wrote and
// keeps one the operator gave.
// PREVENTS: a Ze that replaces this one taking a configured log level for the
// operator's, so that no commit changes it any more.
func TestEnvironWithoutConfigKeepsTheOperatorsValues(t *testing.T) {
	const key = "ze.test.set.val"
	unsetAll(t, key)
	defer unsetAll(t, key)

	require.NoError(t, SetFromConfig(key, "file"))
	assert.NotContains(t, EnvironWithoutConfig(), key+"=file")

	require.NoError(t, Set(key, "operator"))
	assert.Contains(t, EnvironWithoutConfig(), key+"=operator")
}
