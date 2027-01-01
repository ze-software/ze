// Tests for the running daemon's revert of an unconfirmed commit.
//
// VALIDATES: StagedReloadRevert stages the rollback as the candidate before
// the reload runs, so the reload accepts the rollback; a reload that fails
// clears that candidate and hands unwind the reload's refusal and the
// clearing's error, and the revert answers what unwind answers; a managed
// device, whose freeze refuses an operator's change, still reverts.
// PREVENTS: a revert that reloads the unconfirmed commit again, a failed
// revert that leaves its rollback staged for the next commit to carry, and a
// caller's unwind (the hub's unwind steps) that never sees the refusal.
package confirm

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	stagedRevertBooted   = "booted"
	stagedRevertRollback = "rollback"
)

var (
	errInjectedReload = errors.New("injected reload failure")
	errUnwound        = errors.New("unwound")
)

// newBootedStoreForTest is newStoreForTest with an active configuration, the
// one the unconfirmed commit replaced.
func newBootedStoreForTest(t *testing.T) (storage.Storage, string) {
	t.Helper()
	store, configPath := newStoreForTest(t)
	_, _, err := storage.EnsureActiveVersion(store, configPath, []byte(stagedRevertBooted), time.Now().Add(-time.Hour))
	require.NoError(t, err)
	return store, configPath
}

// requireNoCandidate fails when configPath still has a staged candidate.
func requireNoCandidate(t *testing.T, store storage.Storage, configPath string) {
	t.Helper()
	_, _, staged, err := storage.ReadCandidateConfig(store, configPath)
	require.NoError(t, err)
	assert.False(t, staged, "a candidate is still staged")
}

// failUnwind is the unwind of a revert whose reload succeeds: it must not run.
func failUnwind(t *testing.T) func(refusal, cleanup error) error {
	t.Helper()
	return func(refusal, cleanup error) error {
		t.Errorf("unwind ran after a reload that succeeded: refusal %v, cleanup %v", refusal, cleanup)
		return refusal
	}
}

// promoteReload is a reload that accepts the staged candidate, after checking
// the candidate it accepts is the rollback.
func promoteReload(t *testing.T, store storage.Storage, configPath string, calls *int) func() error {
	t.Helper()
	return func() error {
		*calls++
		candidate, _, staged, err := storage.ReadCandidateConfig(store, configPath)
		require.NoError(t, err)
		require.True(t, staged, "the reload ran with no candidate staged")
		assert.Equal(t, stagedRevertRollback, string(candidate), "the reload did not see the rollback staged")
		return storage.PromoteCandidate(store, configPath)
	}
}

// TestStagedReloadRevertAcceptsTheRollback proves the rollback is staged
// before the reload and is the active configuration after it.
func TestStagedReloadRevertAcceptsTheRollback(t *testing.T) {
	store, configPath := newBootedStoreForTest(t)
	calls := 0
	revert := StagedReloadRevert(store, configPath, promoteReload(t, store, configPath, &calls), failUnwind(t))

	require.NoError(t, revert([]byte(stagedRevertRollback)))

	assert.Equal(t, 1, calls, "the revert reloads once")
	active, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, stagedRevertRollback, string(active))
	requireNoCandidate(t, store, configPath)
}

// TestStagedReloadRevertOnAManagedDevice proves the revert stages through the
// machine entry: the store is frozen for an operator, and the revert still
// completes.
func TestStagedReloadRevertOnAManagedDevice(t *testing.T) {
	store, configPath := newBootedStoreForTest(t)
	require.NoError(t, store.WriteKey(zefs.KeyInstanceManaged.Pattern, []byte("true\n")))
	_, err := storage.WriteCandidateVersion(store, configPath, []byte("operator"), time.Now())
	require.ErrorIs(t, err, storage.ErrConfigFrozen, "the store of this test is not frozen for an operator")
	calls := 0
	revert := StagedReloadRevert(store, configPath, promoteReload(t, store, configPath, &calls), failUnwind(t))

	require.NoError(t, revert([]byte(stagedRevertRollback)))

	assert.Equal(t, 1, calls, "the revert reloads once")
	active, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, stagedRevertRollback, string(active))
}

// TestStagedReloadRevertCanFollowADefect proves that a revert whose reload a Ze defect
// stopped leaves no candidate, so the next try stages the rollback and works.
// MUTATION: without the deferred ClearCandidate in StagedReloadRevert, the second try
// answers storage.ErrCandidateExists.
func TestStagedReloadRevertCanFollowADefect(t *testing.T) {
	store, configPath := newBootedStoreForTest(t)
	calls := 0
	promote := promoteReload(t, store, configPath, &calls)
	defect := true
	revert := StagedReloadRevert(store, configPath, func() error {
		if defect {
			panic("boom: reload defect")
		}
		return promote()
	}, failUnwind(t))

	require.Panics(t, func() { _ = revert([]byte(stagedRevertRollback)) })
	requireNoCandidate(t, store, configPath)

	defect = false
	require.NoError(t, revert([]byte(stagedRevertRollback)))
	active, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, stagedRevertRollback, string(active))
}

// TestStagedReloadRevertReloadFailureClearsTheCandidate proves a refused
// reload leaves no candidate and the active configuration as it was, and that
// unwind receives the wrapped refusal and the clearing's nil error and decides
// the revert's answer.
func TestStagedReloadRevertReloadFailureClearsTheCandidate(t *testing.T) {
	store, configPath := newBootedStoreForTest(t)
	var refusal, cleanup error
	unwindCalls := 0
	unwind := func(r, c error) error {
		unwindCalls++
		refusal, cleanup = r, c
		return errUnwound
	}
	reloadCalls := 0
	reload := func() error {
		reloadCalls++
		return errInjectedReload
	}
	revert := StagedReloadRevert(store, configPath, reload, unwind)

	err := revert([]byte(stagedRevertRollback))

	require.ErrorIs(t, err, errUnwound, "the revert does not answer what unwind answered")
	assert.Equal(t, 1, reloadCalls, "the revert reloads once")
	require.Equal(t, 1, unwindCalls, "unwind runs once after a refused reload")
	require.ErrorIs(t, refusal, errInjectedReload)
	assert.Equal(t, "revert unconfirmed commit: injected reload failure", refusal.Error())
	assert.NoError(t, cleanup, "the candidate was cleared, so the clearing reports no error")
	requireNoCandidate(t, store, configPath)
	active, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, stagedRevertBooted, string(active), "a refused revert changed the active configuration")
}
