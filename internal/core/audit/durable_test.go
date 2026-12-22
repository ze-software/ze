// Related: store.go -- recordFile.persist, stageFile, syncDirectory, retrySpaced
// Related: damaged.go -- keepDamaged and the event that names the damaged file

package audit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
)

var errDisk = errors.New("the disk refused")

// replaceSync makes sync stand for the disk until the test ends.
func replaceSync(t *testing.T, sync func(*os.File) error) {
	t.Helper()
	old := syncFile
	syncFile = sync
	t.Cleanup(func() { syncFile = old })
}

// replaceLink makes link stand for the filesystem until the test ends, or until
// the answered function runs.
func replaceLink(t *testing.T, link func(from, to string) error) (restore func()) {
	t.Helper()
	old := linkFile
	linkFile = link
	restore = func() { linkFile = old }
	t.Cleanup(restore)
	return restore
}

// TestChangeIsOnTheDiskBeforeItIsPublished records a change, then a refused
// login, and lists what each one syncs.
//
// VALIDATES: a change syncs the staged file, then the directory that names it. A
// refused login syncs nothing.
// PREVENTS: a power cut that leaves the file of changes empty or cut short, and
// a client that makes Ze wait for the disk by failing to log in.
func TestChangeIsOnTheDiskBeforeItIsPublished(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	var synced []string
	replaceSync(t, func(file *os.File) error {
		synced = append(synced, file.Name())
		return file.Sync()
	})

	require.NoError(t, log.Record(changeEntry))
	assert.Equal(t, []string{path + ".tmp", filepath.Dir(path)}, synced)

	synced = nil
	recordRefused(t, log, refusedTestBase)
	assert.Empty(t, synced)
}

// TestDirectorySyncFailureEndsTheMove opens an older file while the directory
// cannot be synced.
//
// VALIDATES: the move ends, because both files are in place, and the operator
// is told once.
// PREVENTS: a move that is tried again for ever, and a failure nobody sees.
func TestDirectorySyncFailureEndsTheMove(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	path, _ := writeOldFile(t)
	replaceSync(t, func(file *os.File) error {
		if file.Name() == filepath.Dir(path) {
			return errDisk
		}
		return file.Sync()
	})

	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	requireNoFailure(t, log)
	assert.False(t, log.refused.file.flush, "the move ended")
	assert.Zero(t, countOnDisk(t, path, ActionAuthFail))
	assert.Equal(t, oldFileRefused, countOnDisk(t, refusedLoginsPath(path), ActionAuthFail))

	events := report.Errors(0)
	require.Len(t, events, 1)
	assert.Equal(t, codeAuditRecordFailed, events[0].Code)
	assert.Contains(t, events[0].Message, errDisk.Error())
}

// TestStagedFileModeIsSet leaves a staged file any user can read, then writes.
//
// VALIDATES: both files end readable by their owner alone.
// PREVENTS: a file left by a stopped write passing its mode on to the log.
func TestStagedFileModeIsSet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	files := []string{path, refusedLoginsPath(path)}
	for _, file := range files {
		require.NoError(t, os.WriteFile(file+".tmp", []byte("partial"), 0o600))
		require.NoError(t, os.Chmod(file+".tmp", 0o644))
	}

	require.NoError(t, log.Record(changeEntry))
	recordRefused(t, log, refusedTestBase)
	for _, file := range files {
		info, err := os.Stat(file)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), file)
	}
}

// TestFailedStagedFileIsRemoved fails the sync of the staged file.
//
// VALIDATES: the write fails and leaves no staged file.
// PREVENTS: a partial copy of the log that stays on a full disk.
func TestFailedStagedFileIsRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	replaceSync(t, func(*os.File) error { return errDisk })

	require.ErrorIs(t, log.Record(changeEntry), errDisk)
	assert.NoFileExists(t, path+".tmp")
	assert.NoFileExists(t, path)
}

// TestRefusedLoginsSpaceTheRetriesOfChanges fails a change, then records refused
// logins while the file of changes still cannot be written.
//
// VALIDATES: the first refused login retries at once, the next ones only after
// the interval, and a retry that lands clears the failure.
// PREVENTS: a client that makes Ze rewrite the whole file of changes with each
// failed login.
func TestRefusedLoginsSpaceTheRetriesOfChanges(t *testing.T) {
	log, path, unblock := newUnwritableLog(t)
	require.Error(t, log.Record(changeEntry))
	unblock(refusedLoginsPath(path))
	require.Equal(t, 1, log.changes.failure.Failures)

	for i := range 5 {
		recordRefused(t, log, refusedTestBase.Add(time.Duration(i)*time.Second))
		assert.Equal(t, 2, log.changes.failure.Failures, "refused login %d", i)
	}

	log.changes.retriedAt = time.Now().Add(-spacedRetryInterval)
	recordRefused(t, log, refusedTestBase.Add(10*time.Second))
	assert.Equal(t, 3, log.changes.failure.Failures)

	unblock(path)
	log.changes.retriedAt = time.Now().Add(-spacedRetryInterval)
	recordRefused(t, log, refusedTestBase.Add(11*time.Second))
	requireNoFailure(t, log)
	assert.Equal(t, 1, countOnDisk(t, path, ActionConfigCommit))
}

// TestStopBeforeTheReplacementKeepsTheDamage stops between the two steps that
// replace a damaged file: the second name exists, the rename has not run.
//
// VALIDATES: the damaged file still has its own name, so the next Open finds the
// damage, keeps the lines that parse, reuses the second name and reports it.
// PREVENTS: a stop that leaves no file under the real name, which the next start
// reads as no refused logins, with no message.
func TestStopBeforeTheReplacementKeepsTheDamage(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	refused := refusedLoginsPath(path)
	torn := writeTornFile(t, refused)

	stopped := recordFile{path: refused, maxEntries: refusedLoginsMax}
	stopped.damage = stopped.load()
	require.Error(t, stopped.damage)
	aside, err := stopped.keepDamaged()
	require.NoError(t, err)
	held, err := os.ReadFile(refused)
	require.NoError(t, err)
	require.Equal(t, string(torn), string(held))
	require.Empty(t, report.Errors(0), "nothing was replaced yet")

	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	requireNoFailure(t, log)
	assert.Len(t, log.Query(Filter{Action: ActionAuthFail}), 2)
	assert.Equal(t, []string{aside}, setAsideFiles(t, refused))
	assert.Len(t, report.Errors(0), 1)
}

// TestDamagedFileIsCopiedWithoutHardLinks opens a torn file on a filesystem that
// refuses hard links.
//
// VALIDATES: the damaged file is kept whole as a copy, and is replaced.
// PREVENTS: a log that never recovers on such a filesystem, or loses the lines.
func TestDamagedFileIsCopiedWithoutHardLinks(t *testing.T) {
	replaceLink(t, func(string, string) error { return errors.ErrUnsupported })
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	refused := refusedLoginsPath(path)
	torn := writeTornFile(t, refused)

	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	requireNoFailure(t, log)
	aside := setAsideFiles(t, refused)
	require.Len(t, aside, 1)
	kept, err := os.ReadFile(aside[0])
	require.NoError(t, err)
	assert.Equal(t, string(torn), string(kept))
	assert.Equal(t, 2, countOnDisk(t, refused, ActionAuthFail))
}

// TestDamageStandsUntilTheRenameLands makes the rename fail after the damaged
// file got its second name, then lets a later record replace the file.
//
// VALIDATES: the damaged file keeps its name, the failure stands and no event is
// raised until the rename lands. The next try reuses the second name.
// PREVENTS: a message about a replacement that did not happen, and one more
// copy of the damaged file for each try.
func TestDamageStandsUntilTheRenameLands(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	refused := refusedLoginsPath(path)
	torn := writeTornFile(t, refused)
	restore := replaceLink(t, func(from, to string) error {
		return errors.Join(os.Link(from, to), os.Remove(refused+".tmp"))
	})

	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	_, failed := log.WriteFailure()
	require.True(t, failed)
	held, err := os.ReadFile(refused)
	require.NoError(t, err)
	assert.Equal(t, string(torn), string(held))
	assert.Empty(t, report.Errors(0))

	restore()
	require.NoError(t, log.Record(changeEntry))
	requireNoFailure(t, log)
	assert.Len(t, setAsideFiles(t, refused), 1)
	assert.Len(t, report.Errors(0), 1)
	assert.Equal(t, 2, countOnDisk(t, refused, ActionAuthFail))
}

// TestDamageUnderALongPathIsReported opens a torn file whose path is longer than
// the fix and the subject of an event may be.
//
// VALIDATES: the event is raised all the same.
// PREVENTS: the report bus dropping the only message that names the damage.
func TestDamageUnderALongPathIsReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	dir := filepath.Join(t.TempDir(), strings.Repeat("a", 200), strings.Repeat("b", 200))
	require.NoError(t, os.MkdirAll(dir, 0o700))
	path := filepath.Join(dir, "ze.audit.jsonl")
	require.Greater(t, len(path), report.FixMax)
	writeTornFile(t, refusedLoginsPath(path))

	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	requireNoFailure(t, log)
	assert.Len(t, report.Errors(0), 1)
}

// TestBoundActorKeepsNoCallerMemory cuts a short name out of a large string, as
// a surface cuts the username out of a credential.
//
// VALIDATES: the kept name has memory of its own.
// PREVENTS: each refused login holding the whole credential, secret included.
func TestBoundActorKeepsNoCallerMemory(t *testing.T) {
	credential := "alice:" + strings.Repeat("s", 1<<20)
	name := credential[:len("alice")]
	bounded := boundActor(name)
	assert.Equal(t, "alice", bounded)
	assert.NotSame(t, unsafe.StringData(name), unsafe.StringData(bounded))
}

// TestBoundActorKeepsTextThatIsNotUTF8 bounds a long name with no rune start.
//
// VALIDATES: the cut goes back three octets at most, else it is at the limit.
// PREVENTS: a name of continuation octets reduced to the cut mark alone.
func TestBoundActorKeepsTextThatIsNotUTF8(t *testing.T) {
	offered := strings.Repeat("\x80", 2*refusedActorMaxOctets)
	assert.Equal(t, offered[:refusedActorMaxOctets]+"...", boundActor(offered))
}

// TestQueryIsInTimeOrderAfterAClockStepBack records two changes around a clock
// set back by an hour, and a refused login between their times.
//
// VALIDATES: Query answers by the time each record carries.
// PREVENTS: a merge that relies on each file being in time order.
func TestQueryIsInTimeOrderAfterAClockStepBack(t *testing.T) {
	log, err := NewMemory(MinMaxEntries)
	require.NoError(t, err)
	for _, at := range []time.Duration{time.Hour, 0} {
		change := changeEntry
		change.Timestamp = refusedTestBase.Add(at)
		require.NoError(t, log.Record(change))
	}
	recordRefused(t, log, refusedTestBase.Add(30*time.Minute))

	var times []time.Duration
	for _, entry := range log.Query(Filter{}) {
		times = append(times, entry.Timestamp.Sub(refusedTestBase))
	}
	assert.Equal(t, []time.Duration{0, 30 * time.Minute, time.Hour}, times)
}
