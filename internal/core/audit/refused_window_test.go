// Design: docs/architecture/core-design.md -- audit component
// Related: refused.go -- refusedLogins.admit, refusedLogins.settle

package audit

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// floodedLog answers a log on disk that met 25 refused logins past the budget of
// one minute, and its path.
func floodedLog(t *testing.T) (*Log, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	for range refusedLoginsPerWindow + 25 {
		recordRefused(t, log, refusedTestBase)
	}
	return log, path
}

// TestFloodCountReachesTheDiskAfterItStops stops a flood and records a change
// inside its minute, then one after it.
//
// VALIDATES: the first record of any kind after the minute writes the count,
// which a restart then still shows.
// PREVENTS: the size of a flood lost because no refused login followed it.
func TestFloodCountReachesTheDiskAfterItStops(t *testing.T) {
	log, path := floodedLog(t)
	change := func(at time.Time) {
		require.NoError(t, log.Record(Entry{
			Timestamp: at, Actor: "alice", Surface: SSH, Action: ActionConfigCommit, Outcome: OutcomeSuccess,
		}))
	}
	onDisk := func() string {
		data, err := os.ReadFile(refusedLoginsPath(path))
		require.NoError(t, err)
		return string(data)
	}
	change(refusedTestBase.Add(time.Second))
	assert.NotContains(t, onDisk(), "more refused logins", "the minute is not over, so the count may still grow")
	change(refusedTestBase.Add(refusedLoginsWindow))
	assert.Contains(t, onDisk(), "25 more refused logins")

	reopened, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	refused := reopened.Query(Filter{Action: ActionAuthFail})
	require.Len(t, refused, refusedLoginsPerWindow)
	assert.Contains(t, refused[len(refused)-1].Detail, "25 more refused logins")
}

// TestEarlierStampKeepsTheWindow records a refused login stamped just before the
// one that opened the spent minute, then one stamped long before it.
//
// VALIDATES: only a step back longer than the minute opens a new one.
// PREVENTS: two logins that reach the log out of order giving a flood a second
// budget.
func TestEarlierStampKeepsTheWindow(t *testing.T) {
	log, _ := floodedLog(t)
	recordRefused(t, log, refusedTestBase.Add(-time.Millisecond))
	recordRefused(t, log, refusedTestBase.Add(-refusedLoginsWindow))
	assert.Len(t, log.Query(Filter{Action: ActionAuthFail}), refusedLoginsPerWindow)
	recordRefused(t, log, refusedTestBase.Add(-refusedLoginsWindow-time.Millisecond))
	assert.Len(t, log.Query(Filter{Action: ActionAuthFail}), refusedLoginsPerWindow+1)
}
