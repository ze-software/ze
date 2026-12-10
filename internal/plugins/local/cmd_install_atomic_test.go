//go:build unix

// Design: docs/architecture/cli/plugin-modes.md -- atomic hiding of removed version directories

package local

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/installlayout"
)

// VALIDATES: removeVersionDir removes only the named version directory, refuses
// symlinks and invalid names, and leaves sibling releases and no leftover
// .removing-* staging directories behind.
// PREVENTS: half-removed version directories staying visible to the launcher or
// accidental deletion of a symlinked or non-release entry.
func TestRemoveVersionDirAtomicAndSafe(t *testing.T) {
	_, zeHome := stageVersionedPrefix(t, "26.48.61", "26.49.41")

	require.NoError(t, removeVersionDir(zeHome, "26.49.41"))

	_, err := os.Stat(filepath.Join(zeHome, "26.49.41"))
	assert.True(t, errors.Is(err, os.ErrNotExist), "removed release directory must not exist")

	_, err = os.Stat(filepath.Join(zeHome, "26.48.61", installlayout.BinaryName))
	require.NoError(t, err, "sibling release must remain untouched")

	leftovers, err := filepath.Glob(filepath.Join(zeHome, ".removing-*"))
	require.NoError(t, err)
	assert.Empty(t, leftovers, "hidden .removing-* directory must be cleaned up")

	// Symlink named like a release must be refused without deleting its target.
	linkPath := filepath.Join(zeHome, "26.49.51")
	require.NoError(t, os.Symlink(filepath.Join(zeHome, "26.48.61"), linkPath))
	require.Error(t, removeVersionDir(zeHome, "26.49.51"))
	_, err = os.Stat(filepath.Join(zeHome, "26.48.61", installlayout.BinaryName))
	require.NoError(t, err, "symlink target must remain intact after refusal")
}
