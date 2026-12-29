// Design: docs/architecture/rib/unified-locrib.md -- refusing one source's changes
// Related: refused_source.go -- TableSet.RefuseSource

package locrib

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: once a source is refused, its inserts, removals and sweeps change
// nothing and dispatch nothing, in every table, one created later included, and
// the other sources go on.
// PREVENTS: the closing sessions of a planned restart withdrawing from the
// kernel the routes the next run is to find there.
func TestLocRIBRefusesClosedSource(t *testing.T) {
	set := NewTableSet()
	red := tableOf(t, set, instanceTable)
	retained := netip.MustParsePrefix("10.0.1.0/24")
	unknown := netip.MustParsePrefix("10.0.2.0/24")
	ribs := []*RIB{set.Main(), red}
	for _, r := range ribs {
		r.Insert(famV4, pfx, pathBGP(0, 50))
		r.InsertStale(famV4, retained, pathBGP(0, 50))
	}
	log := &changeLog{}
	t.Cleanup(set.OnChange(log.record))

	set.RefuseSource(idBGP)
	set.RefuseSource(idBGP)

	for _, r := range ribs {
		revision := r.Revision()
		best, changed := r.Insert(famV4, pfx, pathBGP(0, 10))
		assert.False(t, changed)
		assert.Equal(t, uint32(50), best.Metric, "the insert answers a path the table does not hold")
		_, changed = r.InsertForward(famV4, unknown, pathBGP(0, 10), nil)
		assert.False(t, changed)
		_, changed = r.InsertStale(famV4, unknown, pathBGP(0, 10))
		assert.False(t, changed)
		best, changed = r.Remove(famV4, pfx, idBGP, 0)
		assert.False(t, changed)
		assert.Equal(t, idBGP, best.Source)
		assert.Zero(t, r.RemoveBatch([]RemoveKey{{Family: famV4, Prefix: pfx, Source: idBGP}}))
		assert.Zero(t, r.RemoveStaleFamily(famV4, idBGP, 0))
		assert.Equal(t, revision, r.Revision(), "table %d moved", r.TableID())

		best, found := r.Best(famV4, pfx)
		require.True(t, found)
		assert.Equal(t, uint32(50), best.Metric)
		best, found = r.Best(famV4, retained)
		require.True(t, found)
		assert.True(t, best.Stale)
		_, found = r.Lookup(famV4, unknown)
		assert.False(t, found)
	}
	assert.Zero(t, set.RemoveStale(idBGP))
	assert.Zero(t, log.count(), "a refused change was dispatched")

	// Another source goes on, in a batch it shares with the refused one too.
	for _, r := range ribs {
		_, changed := r.Insert(famV4, unknown, pathOSPF(10))
		assert.True(t, changed)
		assert.Equal(t, 1, r.RemoveBatch([]RemoveKey{
			{Family: famV4, Prefix: pfx, Source: idBGP},
			{Family: famV4, Prefix: unknown, Source: idOSPF},
		}))
	}
	assert.Equal(t, 4, log.count())

	late := tableOf(t, set, instanceTable+1)
	_, changed := late.Insert(famV4, pfx, pathBGP(0, 10))
	assert.False(t, changed, "a table created after the refusal takes the source")
	_, changed = late.Insert(famV4, pfx, pathOSPF(10))
	assert.True(t, changed)
}

// VALIDATES: RefuseSource returns only after a change already being applied has
// been dispatched, so no change of the source follows its return.
// PREVENTS: a session closed right after the refusal racing a change that
// passed the check before it.
func TestRefuseSourceWaitsForChangeInFlight(t *testing.T) {
	set := NewTableSet()
	entered := make(chan struct{})
	returned := make(chan struct{})
	early := make(chan bool, 1)
	t.Cleanup(set.OnChange(func(Change) { //nolint:gocritic // hugeParam: the ChangeHandler signature passes Change by value
		close(entered)
		// The handler holds the shard, so a correct RefuseSource cannot return
		// here. The timer only bounds how long a wrong one is given to show it.
		select {
		case <-returned:
			early <- true
		case <-time.After(50 * time.Millisecond):
			early <- false
		}
	}))
	inserted := make(chan struct{})
	go func() {
		defer close(inserted)
		set.Main().Insert(famV4, pfx, pathBGP(0, 50))
	}()
	<-entered
	set.RefuseSource(idBGP)
	close(returned)
	<-inserted
	assert.False(t, <-early, "RefuseSource returned while a change was being dispatched")
}
