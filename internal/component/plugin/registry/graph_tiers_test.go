package registry

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// TestGraphTiersMatchesNames orders one graph twice: by the names of its
// plugins, and by their keys in the default network instance.
//
// VALIDATES: AC-20 for the start and the stop. The keys of the default instance
// give the tiers that the names give, ties included, and a cycle is refused
// with the same error.
// PREVENTS: a start in another order because the graph holds keys.
//
// MUTATION: drop the sort of a tier in GraphTiers. The nodes of the wide tier
// then come in the order of a Go map, which changes from one run to the next.
func TestGraphTiersMatchesNames(t *testing.T) {
	names := map[string][]string{
		"rib":     nil,
		"zebra":   {"rib"},
		"adj-rib": {"rib", "not-selected"},
	}
	wide := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}
	for _, name := range wide {
		names[name] = []string{"adj-rib", "zebra"}
	}
	want := [][]string{{"rib"}, {"adj-rib", "zebra"}, wide}

	keys := make(map[instancekey.Key][]instancekey.Key, len(names))
	for name, edges := range names {
		keys[keytest.Default(name)] = keytest.Defaults(edges...)
	}
	for range 20 {
		byName, err := TopologicalGraphTiers(names)
		require.NoError(t, err)
		require.Equal(t, want, byName)

		byKey, err := GraphTiers(keys, instancekey.Key.Compare)
		require.NoError(t, err)
		require.Len(t, byKey, len(want))
		for i, tier := range byKey {
			require.Equal(t, keytest.Defaults(want[i]...), tier)
		}
	}

	names["rib"] = []string{"zebra"}
	keys[keytest.Default("rib")] = keytest.Defaults("zebra")
	_, errByName := TopologicalGraphTiers(names)
	require.ErrorIs(t, errByName, ErrCircularDependency)
	_, errByKey := GraphTiers(keys, instancekey.Key.Compare)
	require.ErrorIs(t, errByKey, ErrCircularDependency)
	assert.Equal(t, errByName.Error(), errByKey.Error())
}
