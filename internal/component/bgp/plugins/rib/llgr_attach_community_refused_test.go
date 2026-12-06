// Design: docs/architecture/plugin/rib-storage-design.md -- Community attach/delete operations
// Related: rib_commands_community.go -- the refusal both attach-community commands answer for a missed copy
// Related: rib_sent_lifecycle.go -- attachSentSourceCommunityLocked, which counts the sent copies it could not decorate
// Related: rib_source_commands.go -- attachPhysicalSourceCommunityCommand, the bgp-gr form of the command

package rib

import (
	"bytes"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

// unwalkableSentAttrs is an attribute block whose one attribute header is cut
// short, so blockWithCommunity cannot walk it and attachSentCommunity answers
// false for the copy that holds it.
func unwalkableSentAttrs() []byte {
	return []byte{0x40, 1}
}

// breakSentCopy makes the sent view of one stored copy unwalkable and answers
// the entry as stored after the swap.
func breakSentCopy(t *testing.T, s *ribOutStore, owner uint64, fam family.Family, key ribOutKey) ribOutEntry {
	t.Helper()
	broken, err := pool.RibOut.Intern(unwalkableSentAttrs())
	require.NoError(t, err)
	entry, present := s.Get(owner, fam, key)
	require.True(t, present, "the sent copy to break is stored")
	entry.replaceSentHandle(broken)
	s.Set(owner, fam, key, entry)
	return entry
}

// TestAttachCommunityReportsUndecoratedSentCopy checks the answer of
// `request bgp rib attach-community` when one sent copy cannot take the
// community. Method: send one received route to two neighbors, mark it stale,
// make the stored sent view of one copy unwalkable, and run the registered
// command.
//
// VALIDATES: the command answers an operator error that names the peer, the
// family and the count of copies left without the community, with the purge
// that withdraws them as its fix, while the other copy is still decorated and
// raised to the depreference level, and the missed copy is left as it was.
// PREVENTS: the command answering done while a neighbor still receives the
// route without LLGR_STALE (RFC 9494 Section 4.3).
func TestAttachCommunityReportsUndecoratedSentCopy(t *testing.T) {
	r := newTestRIBManager(t)
	source := netip.MustParseAddr("192.0.2.10")
	peer := storage.NewPeerRIB(source.String())
	r.bgpPeers[101] = peer
	r.peerMeta[101] = &peerMetadata{Address: source}
	t.Cleanup(func() {
		peer.Release()
		r.ribOut.ReleaseAll()
	})
	fam := family.IPv4Unicast
	raw := []byte{24, 192, 0, 2}
	peer.Insert(fam, nativeSentAttrs(), raw)
	peer.ModifyFamilyEntry(fam, raw, func(entry *storage.RouteEntry) { entry.MsgID = 91 })
	for i, destination := range []uint64{201, 203} {
		address := netip.AddrFrom4([4]byte{192, 0, 2, byte(20 + i)})
		event := nativeSentEvent(t, address, destination, 101, fam, raw, nativeSentAttrs(), false, false)
		event.MsgID = uint64(101 + i)
		event.RouteMeta["source-message-id"] = float64(91)
		r.handleSent(event)
	}
	_, _, err := r.markStaleCommand([]string{source.String(), "0"})
	require.NoError(t, err)
	key, ok := ribOutRouteKey(fam, raw, false)
	require.True(t, ok)
	missed := breakSentCopy(t, &r.ribOut, 203, fam, key)

	status, data, err := r.handleCommand("request bgp rib attach-community", "*",
		[]string{source.String(), fam.String(), "ffff0006"})

	require.Equal(t, statusError, status, "a missed copy is never answered as done")
	require.Nil(t, data)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal is an operator error: %v", err)
	require.Equal(t, "Community ffff0006 could not be attached to stale routes of peer 192.0.2.10, "+
		"family ipv4/unicast: 0 received, 1 sent to neighbors", refusal.Problem())
	require.Contains(t, refusal.Why(), "RFC 9494 Section 4.3")
	require.Equal(t, "ze request bgp rib purge-stale 192.0.2.10 ipv4/unicast", refusal.Fix())

	decorated := testRibOutGet(&r.ribOut, 201, fam, key)
	sent, err := pool.RibOut.Get(decorated.AttrHandle)
	require.NoError(t, err)
	require.Equal(t, appendAttr(nativeSentAttrs(), byte(attribute.AttrCommunity), 0xc0, []byte{0xff, 0xff, 0, 6}), sent,
		"the copy that could take the community is decorated")
	require.Equal(t, storage.DepreferenceThreshold, decorated.StaleLevel)
	require.Equal(t, missed, testRibOutGet(&r.ribOut, 203, fam, key), "the missed copy is left as it was")
	unchanged, err := pool.RibOut.Get(missed.AttrHandle)
	require.NoError(t, err)
	require.True(t, bytes.Equal(unwalkableSentAttrs(), unchanged))
}

// TestSourceAttachCommunityReportsUndecoratedSentCopy checks the same answer
// from the original-connection form bgp-gr sends at LLGR entry, whose error
// bgp-gr reports under its RIB-command-failed doctor code. Method: two sent
// copies of one retained connection, one made unwalkable, through the
// registered `request bgp rib source attach-community`.
//
// VALIDATES: the refusal counts the missed copy, names the connection and the
// family, and fixes with the purge of that one connection and family; the
// other copy is still decorated.
// PREVENTS: a refusal that names no count or family and offers a reload that
// does not withdraw the undecorated copy.
func TestSourceAttachCommunityReportsUndecoratedSentCopy(t *testing.T) {
	r, _ := sourceLeaseTestRIB(t, true)
	address := netip.MustParseAddr("192.0.2.248")
	grSourceCommandRoute(t, r, address, 771, 131, 91, 60, nil)
	grSourceCommandRoute(t, r, address, 771, 131, 91, 61, nil)
	grSourceCommandRun(t, r, "retain-routes", 771, 131, "on-down", "families", "ipv4/unicast")
	r.peerMeta[781] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.249"), ConnectionID: 141, Session: 93}
	sent := testRibOutMap(map[string]*Route{
		"60.0.0.0/8": {MsgID: 301, NextHop: "192.0.2.1"},
		"61.0.0.0/8": {MsgID: 302, NextHop: "192.0.2.1"},
	})
	for key, entry := range sent {
		entry.DestinationSession = 93
		entry.SourceOwner = 771
		entry.SourceConnectionID = 131
		entry.SourceMessageID = 1091
		sent[key] = entry
	}
	setTestRibOutEntries(&r.ribOut, 781, family.IPv4Unicast, sent)
	t.Cleanup(func() {
		for _, entry := range sent {
			entry.release()
		}
	})
	grSourceCommandRun(t, r, "mark-stale", 771, 131, "restart-time", "0")
	missedKey := ribOutKey{Prefix: netip.MustParsePrefix("61.0.0.0/8")}
	decoratedKey := ribOutKey{Prefix: netip.MustParsePrefix("60.0.0.0/8")}
	missed := breakSentCopy(t, &r.ribOut, 781, family.IPv4Unicast, missedKey)

	status, _, err := r.handleCommand("request bgp rib source attach-community", "*",
		[]string{"owner", "771", "connection", "131", "family", "ipv4/unicast", "community", "ffff0006"})

	require.Equal(t, statusError, status, "a missed copy is never answered as done")
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal is an operator error: %v", err)
	require.Contains(t, refusal.Problem(), "connection 131, family ipv4/unicast: 0 received, 1 sent to neighbors")
	require.Equal(t, "ze request bgp rib source purge-stale owner 771 connection 131 family ipv4/unicast", refusal.Fix())
	decoratedEntry, decoratedOK := r.ribOut.Get(781, family.IPv4Unicast, decoratedKey)
	require.True(t, decoratedOK)
	require.Equal(t, storage.DepreferenceThreshold, decoratedEntry.StaleLevel, "the other copy is decorated")
	missedEntry, missedOK := r.ribOut.Get(781, family.IPv4Unicast, missedKey)
	require.True(t, missedOK)
	require.Equal(t, missed, missedEntry, "the missed copy is left as it was")
}
