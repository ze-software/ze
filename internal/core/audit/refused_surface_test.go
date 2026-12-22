// Design: docs/architecture/core-design.md -- audit component
// Related: refused.go -- the budget and the bound of each surface

package audit

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// refusedOn records one refused login on surface.
func refusedOn(t *testing.T, log *Log, surface string, at time.Time) {
	t.Helper()
	entry := refusedEntry
	entry.Surface, entry.Timestamp = surface, at
	require.NoError(t, log.Record(entry))
}

// TestTwoFloodedSurfacesKeepTheirEntries floods SSH and the web interface in the
// same minute, in turn, then refuses one login on a third surface.
//
// VALIDATES: each surface lists its own budget, and the count of the rest is on
// its own newest entry, in memory and after a restart.
// PREVENTS: a flood on one surface hiding the refusals on another, and a count
// that mixes two of them.
func TestTwoFloodedSurfacesKeepTheirEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ze.audit.jsonl")
	log, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	for range refusedLoginsPerWindow + 7 {
		refusedOn(t, log, SSH, refusedTestBase)
		refusedOn(t, log, Web, refusedTestBase)
	}
	for range 4 {
		refusedOn(t, log, Web, refusedTestBase.Add(time.Second))
	}
	refusedOn(t, log, API, refusedTestBase.Add(2*time.Second))

	reopened, err := Open(path, MinMaxEntries)
	require.NoError(t, err)
	for name, held := range map[string]*Log{"live": log, "reopened": reopened} {
		for surface, counted := range map[string]string{SSH: "7 more refused logins", Web: "11 more refused logins"} {
			entries := held.Query(Filter{Surface: surface})
			require.Len(t, entries, refusedLoginsPerWindow, "%s %s", name, surface)
			for i := range entries[:len(entries)-1] {
				assert.Empty(t, entries[i].Detail, "%s %s", name, surface)
			}
			assert.Regexp(t, "^"+counted, entries[len(entries)-1].Detail, "%s %s", name, surface)
		}
		assert.Len(t, held.Query(Filter{Surface: API}), 1, name)
	}
}

// TestLongFloodKeepsTheOtherSurface refuses one login on the web interface and
// then more on SSH than the log holds.
//
// VALIDATES: a full log drops the oldest refused login of the surface that holds
// the most.
// PREVENTS: a slow flood on one surface, inside its budget, pushing out the
// refusals on another.
func TestLongFloodKeepsTheOtherSurface(t *testing.T) {
	log, err := NewMemory(MinMaxEntries)
	require.NoError(t, err)
	refusedOn(t, log, Web, refusedTestBase)
	last := refusedTestBase
	for range refusedLoginsMax + 5 {
		last = last.Add(3 * time.Second)
		refusedOn(t, log, SSH, last)
	}
	assert.Len(t, log.Query(Filter{Surface: Web}), 1)
	flood := log.Query(Filter{Surface: SSH})
	require.Len(t, flood, refusedLoginsMax-1)
	assert.Equal(t, last, flood[len(flood)-1].Timestamp)
	assert.Equal(t, last.Add(-(refusedLoginsMax-2)*3*time.Second), flood[0].Timestamp, "the oldest are gone")
}
