package fixture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestExpandWorkdir drives runner/expand-workdir from a directory reached
// through a symbolic link, which is how a macOS temporary directory is reached.
//
// VALIDATES: every placeholder becomes the link-free work directory, and the
// rest of the file is untouched.
// PREVENTS: a config that names the link, and a source with no placeholder
// passing for one that was expanded.
func TestExpandWorkdir(t *testing.T) {
	target, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(target, link))
	t.Chdir(link)

	require.NoError(t, os.WriteFile("src", []byte("a \"@WORKDIR@/issuer\";\nb @WORKDIR@;\nc $HOME;\n"), 0o600))
	require.NoError(t, expandWorkdir(t.Context(), []string{"src", "dst"}))
	assert.Equal(t, "a \""+target+"/issuer\";\nb "+target+";\nc $HOME;\n", readRunFile(t, "dst"))

	require.NoError(t, os.WriteFile("plain", []byte("no placeholder\n"), 0o600))
	require.ErrorContains(t, expandWorkdir(t.Context(), []string{"plain", "never"}), "holds no @WORKDIR@")
	assert.NoFileExists(t, "never")
	require.ErrorContains(t, expandWorkdir(t.Context(), []string{"absent", "never"}), "read the source")
	require.ErrorContains(t, expandWorkdir(t.Context(), []string{"src"}), "usage: runner/expand-workdir")
}

// TestFillFile pins the exact size runner/fill-file writes: a test of a size
// limit is worth nothing when the file is one octet short of it.
//
// VALIDATES: the octet count, the fill octet, the replacement of an existing file.
// PREVENTS: a trailing newline, and a count the fixture cannot honor answered
// with a file of another size.
func TestFillFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "answer.txt")
	require.NoError(t, os.WriteFile(path, []byte("before"), 0o600))
	require.NoError(t, fillFile(t.Context(), []string{path, "65537"}))
	assert.Equal(t, strings.Repeat("x", 65537), readRunFile(t, path))

	for _, count := range []string{"-1", "many", "67108865"} {
		refused := filepath.Join(t.TempDir(), "refused")
		require.Error(t, fillFile(t.Context(), []string{refused, count}), count)
		assert.NoFileExists(t, refused, count)
	}
	require.ErrorContains(t, fillFile(t.Context(), []string{path}), "usage: runner/fill-file")
}
