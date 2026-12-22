package audit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newUnwritableLog answers a log neither of whose files can be written, because
// a directory stands where each staging file goes, and a way to clear each.
func newUnwritableLog(t *testing.T) (log *Log, path string, unblock func(file string)) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "ze.audit.jsonl")
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	for _, file := range []string{path, refusedLoginsPath(path)} {
		require.NoError(t, os.Mkdir(file+".tmp", 0o700))
	}
	return log, path, func(file string) { require.NoError(t, os.Remove(file+".tmp")) }
}

var (
	changeEntry  = Entry{Surface: Web, Action: ActionConfigCommit, Outcome: OutcomeSuccess}
	refusedEntry = Entry{Surface: SSH, Action: ActionAuthFail, Outcome: OutcomeDenied}
)

// TestLandedChangeClearsTheFailure fails two changes and lands a third.
//
// VALIDATES: a change that lands clears the failure of the file of changes and
// persists every change held.
// PREVENTS: a failure doctor reports after the log is whole again.
func TestLandedChangeClearsTheFailure(t *testing.T) {
	log, path, unblock := newUnwritableLog(t)
	require.Error(t, log.Record(changeEntry))
	require.Error(t, log.Record(changeEntry))
	failure, failed := log.WriteFailure()
	require.True(t, failed)
	assert.Equal(t, 2, failure.Failures)

	unblock(path)
	require.NoError(t, log.Record(changeEntry))
	failure, failed = log.WriteFailure()
	assert.False(t, failed, "%+v", failure)
	reopened, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	assert.Len(t, reopened.Query(Filter{}), 3)
}

// TestLandedWriteLeavesTheOtherFailure lands each kind of record while the other
// kind's file still cannot be written.
//
// VALIDATES: a write clears the failure of its own file alone, and a retry of
// the other file that fails again leaves that failure standing.
// PREVENTS: a landed write hiding that the other file still misses records.
func TestLandedWriteLeavesTheOtherFailure(t *testing.T) {
	t.Run("a change", func(t *testing.T) {
		log, path, unblock := newUnwritableLog(t)
		require.Error(t, log.Record(refusedEntry))
		unblock(path)
		require.NoError(t, log.Record(changeEntry))
		failure, failed := log.WriteFailure()
		require.True(t, failed)
		assert.Equal(t, refusedLoginsPath(path), failure.Path)
		assert.Equal(t, ActionAuthFail, failure.Action)

		unblock(refusedLoginsPath(path))
		require.NoError(t, log.Record(changeEntry))
		_, failed = log.WriteFailure()
		assert.False(t, failed, "the retry of the refused logins landed")
	})
	t.Run("a refused login", func(t *testing.T) {
		log, path, unblock := newUnwritableLog(t)
		require.Error(t, log.Record(changeEntry))
		unblock(refusedLoginsPath(path))
		require.NoError(t, log.Record(refusedEntry))
		failure, failed := log.WriteFailure()
		require.True(t, failed)
		assert.Equal(t, path, failure.Path)
		assert.Equal(t, ActionConfigCommit, failure.Action)
	})
}

// TestFailedChangeAnswersFirst fails both files, the refused logins last.
//
// VALIDATES: the failure of the file that holds who changed what is the one
// answered.
// PREVENTS: a refused login hiding that a change has no record on disk.
func TestFailedChangeAnswersFirst(t *testing.T) {
	log, path, _ := newUnwritableLog(t)
	require.Error(t, log.Record(changeEntry))
	require.Error(t, log.Record(refusedEntry))
	failure, failed := log.WriteFailure()
	require.True(t, failed)
	assert.Equal(t, path, failure.Path)
	assert.Equal(t, ActionConfigCommit, failure.Action)
}
