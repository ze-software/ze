// Design: docs/architecture/core-design.md -- audit log persistence
// Related: move.go -- the move under test

package audit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	oldFileRefused = 60
	oldFileChanges = MinMaxEntries - oldFileRefused
)

// writeOldFile writes the one file an older Ze kept, a refused login before each
// change until the refused ones run out, and answers its path and content.
func writeOldFile(t *testing.T) (string, []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	for i := range MinMaxEntries {
		entry := Entry{
			Timestamp: refusedTestBase.Add(time.Duration(i) * time.Second),
			Actor:     "guess", Surface: SSH, Action: ActionAuthFail, Outcome: OutcomeDenied,
		}
		if i%2 == 1 && i/2 < oldFileChanges {
			entry.Actor, entry.Action, entry.Outcome = "alice", ActionConfigCommit, OutcomeSuccess
		}
		require.NoError(t, enc.Encode(&entry))
	}
	require.NoError(t, os.WriteFile(path, data.Bytes(), 0o600))
	return path, data.Bytes()
}

func requireMoved(t *testing.T, path string) *Log {
	t.Helper()
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	require.Len(t, log.Query(Filter{Action: ActionAuthFail}), oldFileRefused)
	require.Len(t, log.Query(Filter{Action: ActionConfigCommit}), oldFileChanges)

	changes, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, oldFileChanges, bytes.Count(changes, []byte("\n")))
	assert.NotContains(t, string(changes), ActionAuthFail)
	refused, err := os.ReadFile(refusedLoginsPath(path))
	require.NoError(t, err)
	assert.Equal(t, oldFileRefused, bytes.Count(refused, []byte(ActionAuthFail)))
	return log
}

// TestOldFileGivesUpItsRefusedLogins opens the file of an older Ze and fills the
// room it frees.
//
// VALIDATES: the refused logins move to their own file, and the file of changes
// keeps as many changes as its bound.
// PREVENTS: old refused logins taking the place of changes after an upgrade.
func TestOldFileGivesUpItsRefusedLogins(t *testing.T) {
	path, _ := writeOldFile(t)
	log := requireMoved(t, path)
	for i := range oldFileRefused {
		require.NoError(t, log.Record(Entry{
			Timestamp: refusedTestBase.Add(time.Hour + time.Duration(i)*time.Second),
			Actor:     "bob", Surface: SSH, Action: ActionConfigCommit, Outcome: OutcomeSuccess,
		}))
	}
	assert.Len(t, log.Query(Filter{Action: ActionConfigCommit}), MinMaxEntries)
	assert.Len(t, log.Query(Filter{Action: ActionConfigCommit, Actor: "alice"}), oldFileChanges)
}

// TestInterruptedMoveIsRepeated puts the old file back after the move wrote the
// refused logins, as a crash before the second write leaves it.
//
// VALIDATES: the next start ends with the same two files.
// PREVENTS: refused logins listed twice after a crash.
func TestInterruptedMoveIsRepeated(t *testing.T) {
	path, old := writeOldFile(t)
	requireMoved(t, path)
	require.NoError(t, os.WriteFile(path, old, 0o600))
	requireMoved(t, path)
}

// block makes every write of the file at path fail, with a directory where its
// staging file goes, and answers the way to let them land again.
func block(t *testing.T, path string) (unblock func()) {
	t.Helper()
	require.NoError(t, os.Mkdir(path+".tmp", 0o700))
	return func() { require.NoError(t, os.Remove(path+".tmp")) }
}

// requireMoveOwed asks log for the failure of the write of file, with the count
// of refused logins that still wait in the old file.
func requireMoveOwed(t *testing.T, log *Log, file, oldFile string) {
	t.Helper()
	failure, failed := log.WriteFailure()
	require.True(t, failed)
	assert.Equal(t, file, failure.Path)
	assert.NotEmpty(t, failure.Err)
	assert.Equal(t, oldFileRefused, failure.Unmoved)
	assert.Equal(t, oldFile, failure.UnmovedIn)
}

// requireNoFailure asks log for no failed write.
func requireNoFailure(t *testing.T, log *Log) {
	t.Helper()
	failure, failed := log.WriteFailure()
	require.False(t, failed, "%+v", failure)
}

// countOnDisk answers how many entries of action the file at path holds.
func countOnDisk(t *testing.T, path, action string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return bytes.Count(data, []byte(`"action":"`+action+`"`))
}

// TestMoveWritesTheRefusedLoginsFirst makes each of the two writes fail in turn.
//
// VALIDATES: Ze opens the log all the same and keeps the failure for ze doctor,
// and the old file is rewritten only once the refused logins are in their own.
// PREVENTS: a start refused for the move, and a crash between the writes that
// loses the refused logins.
func TestMoveWritesTheRefusedLoginsFirst(t *testing.T) {
	path, old := writeOldFile(t)
	unblockRefused := block(t, refusedLoginsPath(path))
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	requireMoveOwed(t, log, refusedLoginsPath(path), path)
	assert.Len(t, log.Query(Filter{}), MinMaxEntries, "show audit lists them all")
	held, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(old), string(held), "the refused logins are in no other file yet")

	unblockRefused()
	unblockChanges := block(t, path)
	log, err = Open(path, MinMaxEntries)
	require.NoError(t, err)
	requireMoveOwed(t, log, path, path)
	assert.Equal(t, oldFileRefused, countOnDisk(t, refusedLoginsPath(path), ActionAuthFail))
	held, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(old), string(held))

	// The process ends here, between the two writes, and Ze starts again.
	unblockChanges()
	requireMoved(t, path)
}

// TestLaterRecordFinishesTheMove opens an old file whose refused logins cannot
// be written, records a change, then lets the write land.
//
// VALIDATES: a change that rewrites the old file keeps the refused logins in it
// until their own file holds them, and the next record of each kind finishes the
// move.
// PREVENTS: refused logins lost by the first change after an upgrade, and a move
// that waits for the next start.
func TestLaterRecordFinishesTheMove(t *testing.T) {
	at := refusedTestBase.Add(time.Hour)
	for name, last := range map[string]Entry{"a change": changeEntry, "a refused login": refusedEntry} {
		t.Run(name, func(t *testing.T) {
			path, _ := writeOldFile(t)
			unblock := block(t, refusedLoginsPath(path))
			log, err := Open(path, MinMaxEntries)
			require.NoError(t, err)

			first := changeEntry
			first.Timestamp = at
			require.NoError(t, log.Record(first), "the change itself is on the disk")
			requireMoveOwed(t, log, refusedLoginsPath(path), path)
			assert.Equal(t, oldFileRefused, countOnDisk(t, path, ActionAuthFail))
			assert.Equal(t, oldFileChanges+1, countOnDisk(t, path, ActionConfigCommit))

			unblock()
			last.Timestamp = at.Add(time.Second)
			require.NoError(t, log.Record(last))
			requireNoFailure(t, log)
			assert.Zero(t, countOnDisk(t, path, ActionAuthFail))

			want := map[string]int{ActionAuthFail: oldFileRefused, ActionConfigCommit: oldFileChanges + 1}
			want[last.Action]++
			reopened, err := Open(path, MinMaxEntries)
			require.NoError(t, err)
			for action, count := range want {
				assert.Len(t, log.Query(Filter{Action: action}), count, action)
				assert.Len(t, reopened.Query(Filter{Action: action}), count, action)
			}
		})
	}
}

// TestMovedUsernameIsBounded moves a refused login whose username is many
// kilobytes, with a restart between the two writes.
//
// VALIDATES: a moved entry is bounded as a new one is, and the old file keeps
// the text it had until it gives the entry up.
// PREVENTS: the size of an old record carried into the new file, and a bounded
// copy taken for another entry after a restart, which lists it twice.
func TestMovedUsernameIsBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	long := refusedEntry
	long.Timestamp = refusedTestBase
	// One octet, then two-octet runes: octet 128 falls inside a rune.
	long.Actor = "a" + strings.Repeat("é", 50000)
	line, err := json.Marshal(&long)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(line, '\n'), 0o600))

	unblock := block(t, refusedLoginsPath(path))
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	require.NoError(t, log.Record(changeEntry))
	held, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(held), long.Actor)
	unblock()

	unblock = block(t, path)
	_, err = Open(path, MinMaxEntries)
	require.NoError(t, err)
	unblock()
	log, err = Open(path, MinMaxEntries)
	require.NoError(t, err)
	refused := log.Query(Filter{Action: ActionAuthFail})
	require.Len(t, refused, 1)
	assert.Equal(t, "a"+strings.Repeat("é", 63)+"...", refused[0].Actor)
}
