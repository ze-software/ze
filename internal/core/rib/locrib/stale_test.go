// Design: docs/architecture/rib/unified-locrib.md -- stale paths of the previous run
// Related: stale.go -- InsertStale, RemoveStale, RemoveStaleFamily

package locrib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
)

func (l *changeLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.changes)
}

// storedPath returns the path stored at (source, instance) for prefix.
func storedPath(r *RIB, fam family.Family, prefix netip.Prefix, key pathKey) (Path, bool) {
	var stored Path
	var found bool
	r.Inspect(fam, prefix, func(g PathGroup) {
		for i := range g.Paths {
			if g.Paths[i].key() == key {
				stored, found = g.Paths[i], true
			}
		}
	})
	return stored, found
}

// VALIDATES: a stale path competes at its protocol's declared distance: it
// beats a worse source with no change dispatched, loses to a better one, keeps
// its mark when Reselect re-ranks it, and leaves when the source is swept.
// PREVENTS: an IGP route replacing a retained BGP route before BGP selects.
func TestLocRIBStaleCandidateCompetesAndIsSwept(t *testing.T) {
	declare(t, map[string]uint8{"static": 1, "ebgp": 20, "ospf": 110})
	bgp := Path{
		Source:  redistevents.RegisterProtocol("bgp"),
		NextHop: netip.MustParseAddr("198.51.100.1"),
		IsBGP:   true,
		IsEBGP:  true,
	}
	ospf := Path{Source: redistevents.RegisterProtocol("ospf"), NextHop: netip.MustParseAddr("192.0.2.9")}
	static := staticRoute()

	r := NewRIB()
	log := &changeLog{}
	t.Cleanup(r.OnChange(log.record))

	best, changed := r.InsertStale(famV4, pfx, bgp)
	require.True(t, changed)
	assert.True(t, best.Stale)
	assert.Equal(t, uint8(20), best.AdminDistance)
	require.Equal(t, ChangeAdd, log.last(t).Kind)
	assert.True(t, log.last(t).Best.Stale, "the change does not carry the mark")

	log.reset()
	best, changed = r.Insert(famV4, pfx, ospf)
	assert.False(t, changed, "a worse source replaced the stale path")
	assert.Equal(t, bgp.Source, best.Source)
	assert.Zero(t, log.count(), "a losing candidate was dispatched")

	// The declaration moves the stale path behind OSPF and back.
	declare(t, map[string]uint8{"static": 1, "ebgp": 120, "ospf": 110})
	r.Reselect()
	best, _ = r.Best(famV4, pfx)
	assert.Equal(t, ospf.Source, best.Source)
	declare(t, map[string]uint8{"static": 1, "ebgp": 20, "ospf": 110})
	r.Reselect()
	best, _ = r.Best(famV4, pfx)
	assert.Equal(t, bgp.Source, best.Source)
	assert.True(t, best.Stale, "Reselect dropped the mark")

	best, changed = r.Insert(famV4, pfx, static)
	require.True(t, changed)
	assert.Equal(t, static.Source, best.Source)

	// The stale path is a losing candidate now, so its sweep moves nothing.
	log.reset()
	assert.Equal(t, 1, r.RemoveStale(bgp.Source))
	assert.Zero(t, log.count(), "sweeping a losing candidate was dispatched")
	_, found := storedPath(r, famV4, pfx, bgp.key())
	assert.False(t, found, "the stale path survived its sweep")
	best, _ = r.Best(famV4, pfx)
	assert.Equal(t, static.Source, best.Source)
	_, found = storedPath(r, famV4, pfx, ospf.key())
	assert.True(t, found, "the sweep took another source's path")
}

// VALIDATES: a fresh insert takes the place of the stale path of its key and
// dispatches a change even when every other field is equal, and a stale insert
// never takes the place of a fresh path.
// PREVENTS: a re-learned route read as unchanged, so its kernel route is swept
// as a leftover; a late seed hiding what BGP learned in this run.
func TestLocRIBFreshInsertReplacesStale(t *testing.T) {
	r := NewRIB()
	log := &changeLog{}
	t.Cleanup(r.OnChange(log.record))
	path := pathBGP(0, 50)

	_, changed := r.InsertStale(famV4, pfx, path)
	require.True(t, changed)
	log.reset()

	offered := path
	offered.Stale = true
	preview, found := r.PreviewSelected(famV4, pfx, offered)
	require.True(t, found)
	assert.False(t, preview.Stale, "the preview answers a mark an insert would drop")

	best, changed := r.Insert(famV4, pfx, path)
	assert.True(t, changed, "an equal fresh path was read as no change")
	assert.False(t, best.Stale)
	require.Equal(t, 1, log.count())
	assert.Equal(t, ChangeUpdate, log.last(t).Kind)
	assert.False(t, log.last(t).Best.Stale)

	log.reset()
	late := path
	late.Metric = 1
	late.NextHop = netip.MustParseAddr("192.0.2.77")
	best, changed = r.InsertStale(famV4, pfx, late)
	assert.False(t, changed)
	assert.Equal(t, path.NextHop, best.NextHop, "a stale insert replaced a fresh path")
	assert.False(t, best.Stale)
	assert.Zero(t, log.count())
	stored, _ := storedPath(r, famV4, pfx, path.key())
	assert.Equal(t, uint32(50), stored.Metric)
	assert.Zero(t, r.RemoveStale(path.Source), "the sweep counted a fresh path")

	// The mark is the RIB's own: a producer that hands back a path it read does
	// not make its route stale.
	marked := pathBGP(0, 60)
	marked.Stale = true
	best, _ = r.Insert(famV4, pfx, marked)
	assert.False(t, best.Stale)
}

// VALIDATES: the family sweep removes the stale paths of one source in one
// family of one table, under the instance it names alone, and promotes a waiting
// candidate;
// the sweep of the set removes the rest from every table.
// PREVENTS: the release of one family, or of one network instance, removing
// the routes another one still retains.
func TestLocRIBSweepStaleByFamilyAndSource(t *testing.T) {
	set := NewTableSet()
	red := tableOf(t, set, instanceTable)
	r := set.Main()
	famV6 := family.IPv6Unicast
	prefixV6 := netip.MustParsePrefix("2001:db8::/32")
	contested := pfx
	alone := netip.MustParsePrefix("10.0.1.0/24")
	relearned := netip.MustParsePrefix("10.0.2.0/24")
	other := netip.MustParsePrefix("10.0.3.0/24")

	r.InsertStale(famV4, contested, pathBGP(0, 50))
	r.InsertStale(famV4, contested, pathBGP(2, 60))
	r.Insert(famV4, contested, pathOSPF(10))
	r.InsertStale(famV4, alone, pathBGP(0, 50))
	r.InsertStale(famV4, relearned, pathBGP(0, 50))
	r.Insert(famV4, relearned, pathBGP(0, 50))
	r.InsertStale(famV4, other, pathOSPF(10))
	r.InsertStale(famV6, prefixV6, pathBGP(0, 50))
	red.InsertStale(famV4, contested, pathBGP(0, 50))

	log := &changeLog{}
	t.Cleanup(set.OnChange(log.record))

	assert.Equal(t, 2, r.RemoveStaleFamily(famV4, idBGP, 0))
	best, found := r.Best(famV4, contested)
	require.True(t, found)
	assert.Equal(t, pathBGP(2, 60).key(), best.key(), "the sweep of one instance took the path of another")
	assert.True(t, best.Stale)

	assert.Equal(t, 1, r.RemoveStaleFamily(famV4, idBGP, 2))
	best, found = r.Best(famV4, contested)
	require.True(t, found)
	assert.Equal(t, idOSPF, best.Source, "the waiting candidate was not promoted")
	promoted := false
	removed := false
	log.mu.Lock()
	for i := range log.changes {
		c := &log.changes[i]
		assert.Equal(t, r.TableID(), c.TableID)
		if c.Prefix == contested && c.Kind == ChangeUpdate && c.Best.Source == idOSPF {
			promoted = true
		}
		if c.Prefix == alone && c.Kind == ChangeRemove {
			removed = true
		}
	}
	log.mu.Unlock()
	assert.True(t, promoted, "no change named the promoted candidate")
	assert.True(t, removed, "no change removed the prefix with no other path")
	_, found = r.Lookup(famV4, alone)
	assert.False(t, found, "an empty prefix stayed in the store")

	best, found = r.Best(famV4, relearned)
	require.True(t, found, "the sweep removed a fresh path")
	assert.False(t, best.Stale)
	best, found = r.Best(famV4, other)
	require.True(t, found, "the sweep removed another source's stale path")
	assert.True(t, best.Stale)
	best, found = r.Best(famV6, prefixV6)
	require.True(t, found, "the sweep reached another family")
	assert.True(t, best.Stale)
	best, found = red.Best(famV4, contested)
	require.True(t, found, "the sweep reached another table")
	assert.True(t, best.Stale)

	assert.Zero(t, r.RemoveStaleFamily(famV4, idBGP, 0), "a second sweep found a path")
	assert.Equal(t, 2, set.RemoveStale(idBGP))
	_, found = r.Best(famV6, prefixV6)
	assert.False(t, found)
	_, found = red.Best(famV4, contested)
	assert.False(t, found)
	_, found = r.Best(famV4, relearned)
	assert.True(t, found)
	_, found = r.Best(famV4, other)
	assert.True(t, found)
}
