// Related: injected.go -- the record of the LSAs an operator injected

package lsdb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// TestInjectedASLSAStaysWhenAnotherAreaReturnsIt gives an area border router its injected
// AS-scope LSA back from an area other than the one the injection used, in a newer instance.
// The own-sequence record then stands under that area too.
//
// VALIDATES: the sweep finds the injected record of an AS-scope LSA whatever the area.
// PREVENTS: an injected AS-scope LSA flushed as stale once a neighbor in another area returns it.
func TestInjectedASLSAStaysWhenAnotherAreaReturnsIt(t *testing.T) {
	now := time.Unix(1000, 0)
	db := New(func() time.Time { return now })
	self := rid("1.1.1.1")
	db.SetSelfRouterID(self)
	backbone, other := area("0.0.0.0"), area("0.0.0.1")
	key := types.LSAKey{Type: types.LSTypeOpaqueAS, LinkStateID: types.LinkStateID{250, 0, 0, 7}, AdvertisingRouter: self}
	body := []byte{0, 1, 0, 4, 1, 2, 3, 4}
	_, ok := db.InjectSelf(backbone, key, body, opaqueEncoder(key, 0, body))
	require.True(t, ok)

	held, ok := db.LookupLSA(backbone, key)
	require.True(t, ok)
	returned, ok := restampLSA(held, 1, held.Header.Sequence.Next().Next())
	require.True(t, ok)
	require.True(t, db.handleSelfReceived(other, returned))
	require.Contains(t, db.own[other], key, "the case needs the record under the other area")

	manage := map[types.LSType]struct{}{types.LSTypeOpaqueAS: {}}
	assert.Zero(t, db.FlushStaleSelfLSAs(self, manage, nil))
	require.Equal(t, 1, db.WithdrawInjected(key))
	assert.Empty(t, db.injected)
}

// TestInjectedLSAKeepsItsBody takes an injected LSA of link scope and one of AS scope through
// the two events that make Ze send an own LSA again.
//
// VALIDATES: the refresh at LSRefreshTime, and a newer copy of the LSA from a neighbor, give a new
// instance with the injected body, which the sweeps still leave alone.
// PREVENTS: a renewed instance that drops out of the record and is flushed as stale.
func TestInjectedLSAKeepsItsBody(t *testing.T) {
	now := time.Unix(1000, 0)
	db := New(func() time.Time { return now })
	self, backbone := rid("1.1.1.1"), area("0.0.0.0")
	db.SetSelfRouterID(self)
	body := []byte{0, 1, 0, 4, 1, 2, 3, 4}
	lsid := types.LinkStateID{250, 0, 0, 7}
	link := types.LSAKey{Type: types.LSTypeOpaqueLink, LinkStateID: lsid, AdvertisingRouter: self}
	wide := types.LSAKey{Type: types.LSTypeOpaqueAS, LinkStateID: lsid, AdvertisingRouter: self}
	_, ok := db.InjectLinkSelf("eth0", backbone, link, body, opaqueEncoder(link, 0, body))
	require.True(t, ok)
	_, ok = db.InjectSelf(backbone, wide, body, opaqueEncoder(wide, 0, body))
	require.True(t, ok)

	requireInjected := func(step string, seq types.LSSequenceNumber) {
		t.Helper()
		assert.Zero(t, db.FlushStaleLinkSelfLSAs(self, nil), step)
		assert.Zero(t, db.FlushStaleSelfLSAs(self, map[types.LSType]struct{}{types.LSTypeOpaqueAS: {}}, nil), step)
		onLink, ok := db.LookupLinkLSA("eth0", link)
		require.True(t, ok, step)
		inAS, ok := db.LookupLSA(backbone, wide)
		require.True(t, ok, step)
		for _, lsa := range []packet.LSA{onLink, inAS} {
			assert.Zero(t, lsa.Header.Age.Age(), step)
			assert.Equal(t, seq, lsa.Header.Sequence, step)
			assert.Equal(t, body, lsa.RawBytes[types.LSAHeaderLen:], step)
		}
	}
	seq := types.InitialSequenceNumber
	requireInjected("after the injection", seq)

	now = now.Add(time.Duration(types.LSRefreshTime) * time.Second)
	require.Equal(t, 2, db.RefreshSelf(now))
	seq = seq.Next()
	requireInjected("after the refresh", seq)

	seq = seq.Next().Next()
	onLink, _ := db.LookupLinkLSA("eth0", link)
	newer, ok := restampLSA(onLink, 1, seq)
	require.True(t, ok)
	require.True(t, db.handleSelfLinkReceived("eth0", newer))
	inAS, _ := db.LookupLSA(backbone, wide)
	newer, ok = restampLSA(inAS, 1, seq)
	require.True(t, ok)
	require.True(t, db.handleSelfReceived(backbone, newer))
	requireInjected("after a newer copy came back", seq.Next())
}

// injectionRecord is a database that holds one injected LSA of link scope and one of AS scope,
// and the count its observer keeps of them.
type injectionRecord struct {
	db         *LSDB
	now        time.Time
	link, wide types.LSAKey
	body       []byte
	held       float64
}

func newInjectionRecord(t *testing.T) *injectionRecord {
	t.Helper()
	self, lsid := rid("1.1.1.1"), types.LinkStateID{250, 0, 0, 7}
	r := &injectionRecord{
		now:  time.Unix(1000, 0),
		link: types.LSAKey{Type: types.LSTypeOpaqueLink, LinkStateID: lsid, AdvertisingRouter: self},
		wide: types.LSAKey{Type: types.LSTypeOpaqueAS, LinkStateID: lsid, AdvertisingRouter: self},
		body: []byte{0, 1, 0, 4, 1, 2, 3, 4},
	}
	r.db = New(func() time.Time { return r.now })
	r.db.SetSelfRouterID(self)
	r.db.SetInjectedObserver(func(_ types.LSAKey, delta float64) { r.held += delta })
	require.True(t, r.injectLink())
	require.True(t, r.injectWide())
	require.InDelta(t, 2, r.held, 0)
	return r
}

func (r *injectionRecord) injectLink() bool {
	_, ok := r.db.InjectLinkSelf("eth0", types.BackboneArea, r.link, r.body, opaqueEncoder(r.link, 0, r.body))
	return ok
}

func (r *injectionRecord) injectWide() bool {
	_, ok := r.db.InjectSelf(types.BackboneArea, r.wide, r.body, opaqueEncoder(r.wide, 0, r.body))
	return ok
}

// TestInjectionEndsWithItsLSA takes each LSA out of the database with no withdrawal.
//
// VALIDATES: a link-scope LSA flushed at MaxSequenceNumber and an AS-scope one that reached MaxAge
// leave the record when they leave the database, and Ze originates its own LSA under the key then.
// PREVENTS: a record without an LSA, which keeps Ze's own LSA out until the engine stops.
func TestInjectionEndsWithItsLSA(t *testing.T) {
	r := newInjectionRecord(t)
	held, ok := r.db.LookupLinkLSA("eth0", r.link)
	require.True(t, ok)
	last, ok := restampLSA(held, 1, types.MaxSequenceNumber)
	require.True(t, ok)
	require.True(t, r.db.handleSelfLinkReceived("eth0", last))
	r.db.Tick(r.now)
	_, ok = r.db.LookupLink("eth0", r.link)
	require.False(t, ok, "the flushed LSA stays")
	assert.InDelta(t, 1, r.held, 0)
	_, ok = r.db.OriginateLinkSelf("eth0", types.BackboneArea, r.link, r.body, opaqueEncoder(r.link, 0, r.body))
	assert.True(t, ok, "the record still holds the key of the link-scope LSA")

	r.now = r.now.Add(time.Duration(types.MaxAge) * time.Second)
	r.db.Tick(r.now)
	_, ok = r.db.Lookup(types.BackboneArea, r.wide)
	require.False(t, ok, "the aged LSA stays")
	assert.InDelta(t, 0, r.held, 0)
	_, ok = r.db.OriginateSelf(types.BackboneArea, r.wide, r.body, opaqueEncoder(r.wide, 0, r.body))
	assert.True(t, ok, "the record still holds the key of the AS-scope LSA")
}

// TestInjectionAtTheLastSequenceNumberInstallsNothing injects under a key whose own-sequence
// record is at MaxSequenceNumber, so the origination is a flush.
//
// VALIDATES: the injection answers that it installed nothing, and is not recorded.
// PREVENTS: a command that reports an LSA it has just flushed.
func TestInjectionAtTheLastSequenceNumberInstallsNothing(t *testing.T) {
	r := newInjectionRecord(t)
	r.link.LinkStateID = types.LinkStateID{250, 0, 0, 8}
	r.db.linkOwn["eth0"][r.link] = ownRecord{sequence: types.MaxSequenceNumber}

	assert.False(t, r.injectLink())
	assert.InDelta(t, 2, r.held, 0)
}

// TestStoppedDatabaseTakesNoInjection injects after the engine ended the injections.
//
// VALIDATES: the record stays empty after EndInjections.
// PREVENTS: a command that races the stop of the engine and leaves its gauge above zero.
func TestStoppedDatabaseTakesNoInjection(t *testing.T) {
	r := newInjectionRecord(t)
	r.db.EndInjections()
	require.InDelta(t, 0, r.held, 0)

	r.body = []byte{0, 1, 0, 4, 5, 6, 7, 8}
	assert.False(t, r.injectLink())
	assert.False(t, r.injectWide())
	assert.InDelta(t, 0, r.held, 0)
}
