// Design: docs/architecture/config/yang-config-design.md -- original-tree validation.

package config

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: a check that sees the whole tree refuses two entries of one list at
// their own paths. A start leaves out these two and keeps the third, and
// LoadConfig refuses the config with the first failure.
// PREVENTS: one bad entry taking the good entries of its list down at start.
// MUTATION: hand registerTreeCheck the first failure alone, or an empty block
// path, or keep the leading "/".
func TestLocatedTreeValidatorLeavesOutEachFailingEntry(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	const list = "next-hop-range"
	require.NoError(t, RegisterLocatedTreeValidator("test-located", func(tree *Tree) []TreeFailure {
		lg := tree.GetContainerPath(testBlockLG)
		if lg == nil {
			return nil
		}
		var failures []TreeFailure
		for _, entry := range lg.GetListOrdered(list) {
			if name, _ := entry.Value.Get("name"); name != "good" {
				failures = append(failures, TreeFailure{
					BlockPath: "/" + testBlockLG + "/" + list + "[" + entry.Key + "]",
					Err:       errors.New("refused " + entry.Key),
				})
			}
		}
		return failures
	}))

	const cfg = `environment {
	looking-glass {
		enabled true;
		auth-mode open;
		next-hop-range 192.0.2.0/24 {
			name bad-one;
		}
		next-hop-range 198.51.100.0/24 {
			name good;
		}
		next-hop-range 203.0.113.0/24 {
			name bad-two;
		}
	}
}
`
	path := filepath.Join(t.TempDir(), "located.conf")
	result, err := LoadConfigForStart(cfg, path, nil)
	require.NoError(t, err)

	lg := result.Tree.GetContainerPath(testBlockLG)
	require.NotNil(t, lg)
	kept := lg.GetListOrdered(list)
	require.Len(t, kept, 1)
	assert.Equal(t, "198.51.100.0/24", kept[0].Key)

	excluded := make([]string, 0, len(result.ExcludedBlocks))
	for i := range result.ExcludedBlocks {
		excluded = append(excluded, result.ExcludedBlocks[i].Path)
	}
	assert.ElementsMatch(t, []string{
		testBlockLG + "/" + list + "[192.0.2.0/24]",
		testBlockLG + "/" + list + "[203.0.113.0/24]",
	}, excluded)

	_, err = LoadConfig(cfg, path, nil)
	require.ErrorContains(t, err, "refused 192.0.2.0/24")
}

// VALIDATES: a failure with no block path refuses the start as a whole, and a
// registration with no function, or with a name already in use, is refused.
// PREVENTS: a failure that belongs to no block being dropped at start.
// MUTATION: skip a failure whose BlockPath is empty.
func TestLocatedTreeValidatorWithoutBlockRefusesStart(t *testing.T) {
	t.Cleanup(snapshotTreeValidators())
	require.Error(t, RegisterLocatedTreeValidator("test-located-nil", nil))

	refuse := func(*Tree) []TreeFailure { return []TreeFailure{{Err: errors.New("refused as a whole")}} }
	require.NoError(t, RegisterLocatedTreeValidator("test-located-whole", refuse))
	require.Error(t, RegisterLocatedTreeValidator("test-located-whole", refuse))

	_, err := LoadConfigForStart("environment {\n}\n", filepath.Join(t.TempDir(), "whole.conf"), nil)
	require.ErrorContains(t, err, "refused as a whole")
}
