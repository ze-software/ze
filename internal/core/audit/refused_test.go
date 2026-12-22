// Design: docs/architecture/core-design.md -- audit component
// Related: refused.go -- the retention under test

package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var refusedTestBase = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func recordRefused(t *testing.T, log *Log, at time.Time) {
	t.Helper()
	require.NoError(t, log.Record(Entry{
		Timestamp: at, Actor: "guess", Surface: SSH, Action: ActionAuthFail, Outcome: OutcomeDenied,
	}))
}

// TestRefusedLoginsNeverDisplaceChanges records one commit and then more
// refused logins than the whole log holds, and asks for the commit back, in
// memory and from the reopened file.
//
// VALIDATES: refused logins have their own bounded retention.
// PREVENTS: a client that has not logged in displacing the record of who
// changed what.
func TestRefusedLoginsNeverDisplaceChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	require.NoError(t, log.Record(Entry{
		Timestamp: refusedTestBase, Actor: "alice", Surface: SSH, Action: ActionConfigCommit, Outcome: OutcomeSuccess,
	}))

	before, err := os.ReadFile(path)
	require.NoError(t, err)

	// Three seconds apart stays inside the budget of one surface, so every one is
	// kept.
	for i := range refusedLoginsMax + 5 {
		recordRefused(t, log, refusedTestBase.Add(time.Duration(3*i+3)*time.Second))
	}

	reopened, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	for name, held := range map[string]*Log{"live": log, "reopened": reopened} {
		commits := held.Query(Filter{Action: ActionConfigCommit})
		require.Len(t, commits, 1, name)
		assert.Equal(t, "alice", commits[0].Actor, name)
		assert.Len(t, held.Query(Filter{Action: ActionAuthFail}), refusedLoginsMax, name)
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(data), ActionAuthFail, "the file of changes holds no refused login")
	assert.Equal(t, string(before), string(data), "refused logins leave the content of the file of changes as it was")
}

// TestRefusedLoginWritesAreBounded records more refused logins in one minute
// than the budget and watches the file: it stops changing at the budget, the
// rest are counted on the newest entry, and the next minute is kept again.
//
// VALIDATES: the write cost of refused logins is bounded, and every one is
// either listed or counted.
// PREVENTS: one file write per refused login, at a rate the client chooses.
func TestRefusedLoginWritesAreBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	for range refusedLoginsPerWindow {
		recordRefused(t, log, refusedTestBase)
	}
	atBudget, err := os.ReadFile(refusedLoginsPath(path))
	require.NoError(t, err)
	assert.Equal(t, refusedLoginsPerWindow, strings.Count(string(atBudget), "\n"))

	for range 25 {
		recordRefused(t, log, refusedTestBase.Add(time.Second))
	}
	past, err := os.ReadFile(refusedLoginsPath(path))
	require.NoError(t, err)
	assert.Equal(t, string(atBudget), string(past), "a refusal past the budget writes nothing")
	entries := log.Query(Filter{Action: ActionAuthFail})
	require.Len(t, entries, refusedLoginsPerWindow)
	assert.Contains(t, entries[len(entries)-1].Detail, "25 more refused logins")

	recordRefused(t, log, refusedTestBase.Add(refusedLoginsWindow))
	reopened, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	persisted := reopened.Query(Filter{Action: ActionAuthFail})
	require.Len(t, persisted, refusedLoginsPerWindow+1)
	assert.Contains(t, persisted[refusedLoginsPerWindow-1].Detail, "25 more refused logins",
		"the count reaches the disk with the next kept entry")
	assert.Empty(t, persisted[refusedLoginsPerWindow].Detail)
}

// TestRefusedLoginActorIsBounded offers a username of many kilobytes.
//
// VALIDATES: the text a client chooses before it logs in is cut and marked.
// PREVENTS: a record whose size the client picks.
func TestRefusedLoginActorIsBounded(t *testing.T) {
	log, err := NewMemory(MinMaxEntries)
	require.NoError(t, err)
	require.NoError(t, log.Record(Entry{
		Actor: "a" + strings.Repeat("é", 50000), Surface: SSH, Action: ActionAuthFail, Outcome: OutcomeDenied,
	}))
	entries := log.Query(Filter{})
	require.Len(t, entries, 1)
	// One octet, then two-octet runes: octet 128 falls inside a rune.
	assert.Equal(t, "a"+strings.Repeat("é", 63)+"...", entries[0].Actor)
}

// TestQueryMergesRefusedLoginsByTime interleaves both kinds of record.
//
// VALIDATES: a query answers one log, oldest first, whichever file holds a
// record.
// PREVENTS: refused logins listed after every change, whenever they happened.
func TestQueryMergesRefusedLoginsByTime(t *testing.T) {
	log, err := NewMemory(MinMaxEntries)
	require.NoError(t, err)
	for i, action := range []string{ActionConfigCommit, ActionAuthFail, ActionDaemonReload, ActionAuthFail} {
		require.NoError(t, log.Record(Entry{
			Timestamp: refusedTestBase.Add(time.Duration(i) * time.Second), Surface: SSH, Action: action, Outcome: OutcomeSuccess,
		}))
	}
	entries := log.Query(Filter{Limit: 3})
	require.Len(t, entries, 3)
	assert.Equal(t, ActionConfigCommit, entries[0].Action)
	assert.Equal(t, ActionAuthFail, entries[1].Action)
	assert.Equal(t, ActionDaemonReload, entries[2].Action)
}
