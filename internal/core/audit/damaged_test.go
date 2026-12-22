// Design: docs/guide/audit.md -- a file of refused logins that cannot be read whole
// Related: damaged.go -- the rename under test

package audit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
)

// tornLine is a record cut short, as a write that stopped half way leaves it.
const tornLine = `{"timestamp":"2026-12-01T00:00:0`

// writeTornFile writes a file of two whole refused logins with a torn line after
// each at path, and answers its content.
func writeTornFile(t *testing.T, path string) []byte {
	t.Helper()
	var data bytes.Buffer
	for i := range 2 {
		entry := refusedEntry
		entry.Timestamp = refusedTestBase.Add(time.Duration(i) * time.Second)
		require.NoError(t, json.NewEncoder(&data).Encode(&entry))
		data.WriteString(tornLine + "\n")
	}
	require.NoError(t, os.WriteFile(path, data.Bytes(), 0o600))
	return data.Bytes()
}

// setAsideFiles answers the files the refused logins file at path was renamed to.
func setAsideFiles(t *testing.T, path string) []string {
	t.Helper()
	files, err := filepath.Glob(path + ".damaged-*")
	require.NoError(t, err)
	return files
}

// TestTornRefusedFileIsSetAside opens a log whose refused logins file does not
// parse, then records one more.
//
// VALIDATES: Ze opens the log, keeps each line that parses, keeps the damaged
// file whole under another name, and says so on the report bus.
// PREVENTS: a start refused for a torn line, and that line overwritten.
func TestTornRefusedFileIsSetAside(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	torn := writeTornFile(t, refusedLoginsPath(path))

	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	requireNoFailure(t, log)
	assert.Len(t, log.Query(Filter{Action: ActionAuthFail}), 2)
	aside := setAsideFiles(t, refusedLoginsPath(path))
	require.Len(t, aside, 1)
	kept, err := os.ReadFile(aside[0])
	require.NoError(t, err)
	assert.Equal(t, string(torn), string(kept))

	events := report.Errors(0)
	require.Len(t, events, 1)
	assert.Equal(t, codeAuditRecordFailed, events[0].Code)
	assert.Contains(t, events[0].Message, aside[0])

	recordRefused(t, log, refusedTestBase.Add(time.Minute))
	reopened, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	assert.Len(t, reopened.Query(Filter{Action: ActionAuthFail}), 3)
	assert.Len(t, setAsideFiles(t, refusedLoginsPath(path)), 1, "the new file parses")
}

// TestTornRefusedFileStaysUntilItsReplacement opens the same log while the
// staged file cannot be created, then lets the write land. The steps after the
// staged file have tests of their own: TestStopBeforeTheReplacementKeepsTheDamage
// and TestDamageStandsUntilTheRenameLands.
//
// VALIDATES: the damaged file is not touched before the one that replaces it is
// staged, the failure stands until then, and a later change replaces it.
// PREVENTS: a damaged file moved away when nothing can take its place.
func TestTornRefusedFileStaysUntilItsReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	torn := writeTornFile(t, refusedLoginsPath(path))
	unblock := block(t, refusedLoginsPath(path))

	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	failure, failed := log.WriteFailure()
	require.True(t, failed)
	assert.Equal(t, refusedLoginsPath(path), failure.Path)
	assert.Zero(t, failure.Unmoved)
	held, err := os.ReadFile(refusedLoginsPath(path))
	require.NoError(t, err)
	assert.Equal(t, string(torn), string(held))

	unblock()
	require.NoError(t, log.Record(changeEntry))
	requireNoFailure(t, log)
	assert.Len(t, setAsideFiles(t, refusedLoginsPath(path)), 1)
	assert.Equal(t, 2, countOnDisk(t, refusedLoginsPath(path), ActionAuthFail))
}

// TestTornFileOfChangesStopsOpen opens a log whose file of changes does not
// parse.
//
// VALIDATES: the record of who changed what is never read in part.
// PREVENTS: the tolerance for refused logins reaching the other file.
func TestTornFileOfChangesStopsOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	torn := writeTornFile(t, path)
	_, err := Open(path, MinMaxEntries)
	require.ErrorContains(t, err, path)
	held, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(torn), string(held))
}
