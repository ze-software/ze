// Design: docs/architecture/config/change-file-structural-ops.md -- a failed commit clears its own candidate only
// Related: pointer.go -- ClearCandidateTextWithGuard, refuseHalfFileCommit
// Related: pointer_test.go -- pointerTestStores, writePointer

package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/zefs"
)

const clearTextStamp = "20260524-100000.000"

// clearTextStaged answers a store with the configuration "old" and the
// candidate "staged".
func clearTextStaged(t *testing.T, backend pointerTestStore) (store Storage, configPath string) {
	t.Helper()
	const oldStamp = "20260524-090000.000"
	dir := t.TempDir()
	store, configPath = backend.newStore(t, dir), backend.configPath(dir)
	require.NoError(t, store.WriteVersion(configPath, []byte("old"), mustParseVersionStamp(t, oldStamp)))
	require.NoError(t, writePointer(store, configPath, pointerActive, oldStamp))
	require.NoError(t, store.WriteVersion(configPath, []byte("staged"), mustParseVersionStamp(t, clearTextStamp)))
	require.NoError(t, writePointer(store, configPath, pointerCandidate, clearTextStamp))
	return store, configPath
}

// clearText clears the candidate of configPath when it is text.
func clearText(t *testing.T, store Storage, configPath, text string) error {
	t.Helper()
	guard, err := store.AcquireLock(configPath)
	require.NoError(t, err)
	clearErr := ClearCandidateTextWithGuard(store, guard, configPath, entryDigestPrefix+contentDigest([]byte(text)))
	require.NoError(t, guard.Release())
	return clearErr
}

// clearTextCandidate reads the candidate of configPath.
func clearTextCandidate(t *testing.T, store Storage, configPath string) (text string, staged bool) {
	t.Helper()
	data, _, staged, err := ReadCandidateConfig(store, configPath)
	require.NoError(t, err)
	return string(data), staged
}

// TestClearCandidateTextClearsNamedTextOnly clears a candidate by its text.
//
// VALIDATES: R-9: the candidate goes when it is the named text, and the active
// configuration stays. Another text stays staged, and with nothing staged there
// is nothing to do. A digest that is none is refused, and clears nothing.
// PREVENTS: a commit that failed taking away the candidate of a colleague.
func TestClearCandidateTextClearsNamedTextOnly(t *testing.T) {
	for _, backend := range pointerTestStores() {
		t.Run(backend.name, func(t *testing.T) {
			store, configPath := clearTextStaged(t, backend)

			require.NoError(t, clearText(t, store, configPath, "another text"))
			text, staged := clearTextCandidate(t, store, configPath)
			require.True(t, staged, "the candidate of another commit went")
			assert.Equal(t, "staged", text)

			guard, err := store.AcquireLock(configPath)
			require.NoError(t, err)
			refusal := ClearCandidateTextWithGuard(store, guard, configPath, "staged")
			require.NoError(t, guard.Release())
			require.ErrorIs(t, refusal, ErrHistoryObject)
			_, staged = clearTextCandidate(t, store, configPath)
			require.True(t, staged)

			for range 2 {
				require.NoError(t, clearText(t, store, configPath, "staged"))
				_, staged = clearTextCandidate(t, store, configPath)
				assert.False(t, staged)
			}
			active, err := ReadActiveConfig(store, configPath)
			require.NoError(t, err)
			assert.Equal(t, "old", string(active))
		})
	}
}

// TestClearCandidateTextOverHalfFileCommit clears a candidate while the intent
// of a commit to an explicit configuration file is stored.
//
// VALIDATES: the candidate stays while the active version is another one, and
// the refusal says to restart ze, which finishes the commit. Once the candidate
// is the active version, the commit needs it no more and it goes. The candidate
// of another commit is no reason to refuse.
// PREVENTS: a file with the new configuration, and no candidate left for the
// next start to finish the commit from. Also a candidate that refuses every
// commit until then, although the commit is complete.
func TestClearCandidateTextOverHalfFileCommit(t *testing.T) {
	for _, backend := range pointerTestStores() {
		t.Run(backend.name, func(t *testing.T) {
			store, configPath := clearTextStaged(t, backend)
			intent := zefs.KeyConfigFileCommit.Key("router.conf")
			require.NoError(t, store.WriteKey(intent, []byte("interrupted file commit")))

			require.NoError(t, clearText(t, store, configPath, "another text"))
			err := clearText(t, store, configPath, "staged")
			require.ErrorContains(t, err, "stopped before it was complete")
			assert.ErrorContains(t, err, "restart ze")
			text, staged := clearTextCandidate(t, store, configPath)
			require.True(t, staged)
			assert.Equal(t, "staged", text)

			require.NoError(t, writePointer(store, configPath, pointerActive, clearTextStamp))
			require.NoError(t, clearText(t, store, configPath, "staged"))
			_, staged = clearTextCandidate(t, store, configPath)
			assert.False(t, staged)
			active, err := ReadActiveConfig(store, configPath)
			require.NoError(t, err)
			assert.Equal(t, "staged", string(active), "the version of the active configuration went")
			kept, err := store.ReadKey(intent)
			require.NoError(t, err)
			assert.Equal(t, "interrupted file commit", string(kept), "the intent is for the next start to settle")
		})
	}
}
