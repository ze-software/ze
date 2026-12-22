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

// VALIDATES: removing a release deletes the copies an interrupted installation
// left of it, whatever process number they carry, and no copy of another release.
// PREVENTS: the launcher putting a removed release back at a later start.
func TestRemoveVersionDirRemovesItsReplacedCopies(t *testing.T) {
	_, zeHome := stageVersionedPrefix(t, "26.48.61", "26.49.41", ".replaced-26.49.41.1", ".replaced-26.49.41.4242", ".replaced-26.47.11.1")

	require.NoError(t, removeVersionDir(zeHome, "26.49.41"))

	entries, err := os.ReadDir(zeHome)
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	assert.Equal(t, []string{".replaced-26.47.11.1", "26.48.61"}, names)
}

// VALIDATES: a copy that cannot be deleted refuses the removal and keeps the
// release, with the cause and the command that deletes both.
// PREVENTS: a removal that reports success and is undone by a later start.
func TestRemoveVersionDirRefusesWhileAReplacedCopyStays(t *testing.T) {
	prefix, zeHome := stageVersionedPrefix(t, "26.49.41", ".replaced-26.49.41.1")
	older := filepath.Join(zeHome, ".replaced-26.49.41.1")

	err := removeVersionDirWith(zeHome, "26.49.41", func(path string) error {
		if path == older {
			return errors.New("the disk failed")
		}
		return os.RemoveAll(path)
	})

	assertOperErrFix(t, err,
		"sudo rm -rf "+shellArgument(older)+" && sudo "+shellArgument(installlayout.LauncherPath(prefix))+" uninstall version 26.49.41",
		"was not removed")
	assert.Contains(t, err.Error(), "the disk failed")
	_, err = os.Stat(filepath.Join(zeHome, "26.49.41", installlayout.BinaryName))
	require.NoError(t, err, "the release must stay when its older copy does")
}

// VALIDATES: a request for help anywhere on `ze install release` prints the usage
// and succeeds. The launcher passes such a line on.
// PREVENTS: "must be invoked through the launcher" answered to a line that was.
func TestInstallReleaseHelpAnywhereOnTheLine(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"-h"}, {"ze.tar.gz", "--help"}} {
		out, err := os.CreateTemp(t.TempDir(), "stdout")
		require.NoError(t, err)
		stdout := os.Stdout
		os.Stdout = out
		code := RunInstallReleaseHint(args)
		os.Stdout = stdout
		require.NoError(t, out.Close())
		printed, err := os.ReadFile(out.Name())
		require.NoError(t, err)
		assert.Equal(t, exitOK, code, "%v", args)
		assert.Contains(t, string(printed), "usage: ze install release <tarball>\n", "%v", args)
	}
	stderr := captureStderr(t, func() {
		assert.Equal(t, exitError, RunInstallReleaseHint([]string{"ze.tar.gz"}))
	})
	assert.Contains(t, stderr, "must be invoked through the Ze launcher")
}
