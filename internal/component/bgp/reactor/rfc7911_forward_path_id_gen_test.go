// Design: docs/architecture/edge-cases/addpath.md -- locally significant Path Identifiers.
// Related: forward_path_id.go -- local generation and withdrawal lookup.
// RFC: standards/rfc/short/rfc7911.md — Section 2, a re-advertised route carries the speaker's own Path Identifier
package reactor

import (
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/source"
)

// The generator's tests. The reproduction that opened
// plan/spec-rfc7911-generate-own-path-id.md lives beside this file in
// forward_path_id_test.go and drives the same entry point; these cover the
// halves a reproduction does not: the withdraw, the source that negotiated no
// ADD-PATH, the destination that negotiated none, the boundary values, and the
// stability at each destination.
//
// Every fixture sets a SourceID on its WireUpdate, which is what the receive
// path does to every UPDATE it accepts (session_read.go, sourceID is set before
// the update is published). The identifier ze assigns is keyed on that source
// and on the identifier the source used, so a fixture that leaves it unset is
// not two peers, it is one peer replacing its own path.

const (
	fwdTestSourceA source.SourceID = 4101
	fwdTestSourceB source.SourceID = 4102
)

// TestForwardPathIDDiffersForTwoSourcePeers is the route-server route loss.
//
// VALIDATES: AC-2 -- two peers that both chose Path Identifier 1 for one prefix
// reach a third ADD-PATH peer under DIFFERENT identifiers, so it keeps both.
// PREVENTS: relaying the source's identifier, which makes the two paths one
// (prefix, Path Identifier) pair and the second a replacement for the first
// (RFC 7911 Section 5).
// RFC requirement: RFC7911-2-2 positive -- "A BGP speaker that re-advertises a
// route MUST generate its own Path Identifier to be associated with the
// re-advertised route." Path Identifiers are chosen by each peer alone, so two
// peers choosing 1 is ordinary rather than unlucky.
func TestForwardPathIDDiffersForTwoSourcePeers(t *testing.T) {
	ctx, ctxID := registerForwardBodyTestContext(t, true, true)
	require.True(t, ctx.AddPath(family.IPv4Unicast), "destination must have ADD-PATH negotiated")
	peer := forwardBodyTestPeer(ctx, ctxID)

	const collidingPathID = 1
	fromA := fwdPathIDWire(pathIDTestBody(t, 65001, collidingPathID), ctxID, fwdTestSourceA)
	fromB := fwdPathIDWire(pathIDTestBody(t, 65002, collidingPathID), ctxID, fwdTestSourceB)

	first := fwdForwardOnePathID(t, fromA, ctxID, peer)
	second := fwdForwardOnePathID(t, fromB, ctxID, peer)

	assert.NotEqual(t, first, second,
		"both peers' paths for 10.0.0.0/24 left under Path Identifier %d, so the destination sees one path where two were sent", first)
}

// TestForwardPathIDMatchesAnnounceAndWithdraw is the other half of the fix.
//
// VALIDATES: AC-4 -- the identifier a withdrawn route carries is the one its
// announcement carried.
// PREVENTS: a generator wired into the announcement alone. A receiver matches
// a withdrawal on (prefix, Path Identifier), so both colliding ingress paths
// must be withdrawn under their respective advertised identities.
// RFC requirement: RFC7911-2-2 positive -- the identifier ze generates
// identifies the path for as long as ze advertises it, withdraw included.
func TestForwardPathIDMatchesAnnounceAndWithdraw(t *testing.T) {
	ctx, ctxID := registerForwardBodyTestContext(t, true, true)
	peer := forwardBodyTestPeer(ctx, ctxID)

	const receivedPathID = 0x0BADC0DE
	announcedA := fwdForwardOnePathID(t,
		fwdPathIDWire(pathIDTestBody(t, 65001, receivedPathID), ctxID, fwdTestSourceA), ctxID, peer)
	announcedB := fwdForwardOnePathID(t,
		fwdPathIDWire(pathIDTestBody(t, 65002, receivedPathID), ctxID, fwdTestSourceB), ctxID, peer)
	require.NotEqual(t, announcedA, announcedB, "one recipient must retain both paths for the same prefix")
	for _, path := range []struct {
		source source.SourceID
		id     uint32
	}{{fwdTestSourceA, announcedA}, {fwdTestSourceB, announcedB}} {
		withdraw := fwdPathIDWire(fwdShapeBody(fwdPathIDNLRI(receivedPathID), nil, nil), ctxID, path.source)
		assert.Equal(t, path.id, fwdForwardOneWithdrawnPathID(t, withdraw, ctxID, peer),
			"the withdrawal must name exactly the path this source advertised")
	}
}

// TestForwardPathIDSurvivesAttributeChange guards the replacement.
//
// VALIDATES: AC-3 -- one path re-advertised with changed attributes keeps its
// identifier.
// PREVENTS: keying the identifier on the attribute bytes. RFC 7911 Section 5:
// "a new advertisement for a given address prefix and a given Path Identifier
// replaces a previous advertisement for the same address prefix and Path
// Identifier". A source that re-announces a path under the identifier it
// already used is replacing that path, so a fresh identifier here would leave
// the superseded path in the destination's table with nothing left to withdraw
// it.
// RFC requirement: RFC7911-2-2 positive -- ze's identifier names the path, and
// the path is what the source identified, not the attributes it last carried.
func TestForwardPathIDSurvivesAttributeChange(t *testing.T) {
	ctx, ctxID := registerForwardBodyTestContext(t, true, true)
	peer := forwardBodyTestPeer(ctx, ctxID)

	const receivedPathID = 77
	firstAttrs := fwdPathIDWire(pathIDTestBody(t, 65001, receivedPathID), ctxID, fwdTestSourceA)
	// Same peer, same prefix, same identifier, a different AS_PATH: the ordinary
	// shape of a path whose attributes moved.
	changedAttrs := fwdPathIDWire(pathIDTestBody(t, 65010, receivedPathID), ctxID, fwdTestSourceA)

	before := fwdForwardOnePathID(t, firstAttrs, ctxID, peer)
	after := fwdForwardOnePathID(t, changedAttrs, ctxID, peer)

	assert.Equal(t, before, after,
		"the same path left under two Path Identifiers, so the destination keeps the superseded one forever")
}

// TestForwardPathIDSeparatesNonAddPathSources covers the ordinary mixed
// deployment.
//
// VALIDATES: AC-1, AC-5 -- a source that negotiated no ADD-PATH sends every
// path with no identifier at all, and each such source's paths still reach an
// ADD-PATH destination under an identifier of their own.
// PREVENTS: the re-encode rail writing 0 for every prefix of every such source,
// which is what nlri.NLRIIterator reports when it is not reading ADD-PATH
// framing. Every path from every non-ADD-PATH client then shares the pair
// (prefix, 0) at the destination, and only one survives.
// RFC requirement: RFC7911-2-2 positive -- the re-advertised identifier is ze's
// own for a source that never sent one.
func TestForwardPathIDSeparatesNonAddPathSources(t *testing.T) {
	_, srcCtxID := registerForwardBodyTestContext(t, true, false)
	destCtx, destCtxID := registerForwardBodyTestContext(t, true, true)
	peer := forwardBodyTestPeer(destCtx, destCtxID)

	body := buildRawUpdateBody(nil, forwardBodyBaseAttrs(t, 65001), [][]byte{fwdPathIDBareNLRI()})
	fromA := fwdPathIDWire(body, srcCtxID, fwdTestSourceA)
	fromB := fwdPathIDWire(body, srcCtxID, fwdTestSourceB)

	first := fwdForwardOnePathID(t, fromA, destCtxID, peer)
	second := fwdForwardOnePathID(t, fromB, destCtxID, peer)
	again := fwdForwardOnePathID(t, fwdPathIDWire(body, srcCtxID, fwdTestSourceA), destCtxID, peer)

	assert.NotEqual(t, first, second,
		"two clients that sent no Path Identifier both left under %d, so the destination sees one path", first)
	assert.Equal(t, first, again,
		"one client's path left under two identifiers, so a refresh reads as a new path")
}

// TestForwardPathIDBoundaryReceivedValues covers the numeric edges of the
// received field.
//
// VALIDATES: AC-5 -- 0 and 2^32-1 are legal received values and neither is
// treated as unset or reserved.
// PREVENTS: treating zero as absence or overflowing the maximum. Distinct
// received paths for the same prefix must remain distinct at the recipient;
// a locally assigned number may equal either received number.
// RFC requirement: RFC7911-2-2 positive -- paths received under zero and the
// maximum identifier each retain their own locally generated identity.
func TestForwardPathIDBoundaryReceivedValues(t *testing.T) {
	ctx, ctxID := registerForwardBodyTestContext(t, true, true)
	peer := forwardBodyTestPeer(ctx, ctxID)

	var assigned [2]uint32
	for index, received := range []uint32{0, ^uint32(0)} {
		wire := fwdPathIDWire(pathIDTestBody(t, 65001, received), ctxID, fwdTestSourceA)
		assigned[index] = fwdForwardOnePathID(t, wire, ctxID, peer)
		other := fwdForwardOnePathID(t,
			fwdPathIDWire(pathIDTestBody(t, 65002, received), ctxID, fwdTestSourceB), ctxID, peer)
		assert.NotEqual(t, assigned[index], other, "colliding sources must remain distinct for received identifier %d", received)
		same := fwdForwardOnePathID(t, wire, ctxID, peer)
		assert.Equal(t, assigned[index], same, "the identifier for one path must not move between UPDATEs")
		withdraw := fwdPathIDWire(fwdShapeBody(fwdPathIDNLRI(received), nil, nil), ctxID, fwdTestSourceA)
		assert.Equal(t, assigned[index], fwdForwardOneWithdrawnPathID(t, withdraw, ctxID, peer))
	}
	assert.NotEqual(t, assigned[0], assigned[1], "zero and maximum identify different paths of the same source and prefix")
}

// TestForwardPathIDStableForEachDestination checks each neighbor's namespace
// independently. RFC 7911 does not require the same number across neighbors.
//
// RFC requirement: RFC7911-2-2 positive -- both recipients retain two paths of
// the same prefix, and a repeat advertisement replaces its own path at each.
func TestForwardPathIDStableForEachDestination(t *testing.T) {
	ctx, ctxID := registerForwardBodyTestContext(t, true, true)
	for _, address := range []string{"192.0.2.40", "192.0.2.41"} {
		t.Run(address, func(t *testing.T) {
			peer := forwardBodyTestPeer(ctx, ctxID)
			destination := netip.MustParseAddr(address)
			emit := func(src source.SourceID) uint32 {
				t.Helper()
				wire := fwdPathIDWire(pathIDTestBody(t, 65001, 12), ctxID, src)
				result, ok := buildFwdBody(wire, message.MaxMsgLen, ctxID, peer, destination, &fwdParseCache{}, fwdPathIDFixtureOrigin(wire))
				require.True(t, ok)
				defer returnReadBuffer(result.transcodeBuf)
				return forwardedPathID(t, result)
			}
			first, second := emit(fwdTestSourceA), emit(fwdTestSourceB)
			assert.NotEqual(t, first, second, "this recipient must distinguish the colliding ingress paths")
			assert.Equal(t, first, emit(fwdTestSourceA), "a repeat must replace only this source's path")
			assert.Equal(t, second, emit(fwdTestSourceB), "the sibling path must keep its identity")
		})
	}
}

// TestForwardPathIDLeavesNonAddPathDestinationAlone keeps the cost off the
// sessions that cannot use it.
//
// VALIDATES: AC-6 -- a destination that negotiated no ADD-PATH receives the
// source frame unchanged, and the forward borrows nothing to do it.
// PREVENTS: paying the rewrite, and its pooled copy, on every session in a
// deployment that negotiated ADD-PATH nowhere.
// RFC requirement: RFC7911-5-3 negative -- with no ADD-PATH negotiated for the
// <AFI, SAFI>, ze follows the RFC 4271 procedures and emits no Path Identifier
// field.
func TestForwardPathIDLeavesNonAddPathDestinationAlone(t *testing.T) {
	ctx, ctxID := registerForwardBodyTestContext(t, true, false)
	peer := forwardBodyTestPeer(ctx, ctxID)

	body := buildRawUpdateBody(nil, forwardBodyBaseAttrs(t, 65001), [][]byte{fwdPathIDBareNLRI()})
	wire := fwdPathIDWire(body, ctxID, fwdTestSourceA)

	result, ok := buildFwdBody(wire, message.MaxMsgLen, ctxID, peer, netip.MustParseAddr("192.0.2.42"), &fwdParseCache{}, fwdPathIDFixtureOrigin(wire))
	require.True(t, ok)

	require.Len(t, result.rawBodies, 1, "a same-context forward must stay on the raw path")
	assert.Equal(t, &body[0], &result.rawBodies[0][0],
		"the frame was copied for a destination that reads no Path Identifiers, so the zero-copy forward was lost")
	assert.Nil(t, result.transcodeBuf.Buf, "nothing may be borrowed when nothing is rewritten")
}

// TestForwardPathIDFiniteNamespace seeds valid boundary identifiers as local
// assignments, then checks their native wire pairs and inverse withdrawals.
// The fixture selects 1, the lowest identifier ze issues, and the maximum; no
// RFC allocator policy does.
// A third source meets an occupied candidate at wrap and must remain distinct.
// RFC requirement: RFC7911-2-2 positive -- locally assigned lowest and maximum
// identifiers retain their association with the re-advertised path.
// RFC requirement: RFC7911-2-2 negative -- wrap cannot give a third source an
// identifier already advertising another path of the same prefix to this peer.
// MUTATION: Return an occupied candidate from mintLocked; the third source
// then collides. Treat a mapped lowest identifier as missing; its advertisement then moves.
func TestForwardPathIDFiniteNamespace(t *testing.T) {
	// This serial test owns the isolated table until all synchronous body
	// generation and inverse withdrawals finish. It starts no forward workers.
	saved := fwdPathIDs
	fwdPathIDs = newFwdPathIDTable()
	t.Cleanup(func() { fwdPathIDs = saved })

	const received = 11
	var key fwdPathKey
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	require.NoError(t, fwdPathKeyFor(&key, family.IPv4Unicast, received,
		fwdPathIDBareNLRI(), false, scratch[:]))
	paths := []struct {
		source source.SourceID
		id     uint32
	}{{4501, 1}, {4502, ^uint32(0)}}
	for _, path := range paths {
		origin := fwdPathOrigin{source: fwdPathSource{sourceID: path.source, peerOwner: uint64(path.source) + 1}, connectionID: 41, messageID: 1}
		fwdPathIDs.byPath[origin.source] = map[fwdPathKey]fwdPathMapping{key: {id: path.id, origin: origin}}
		fwdPathIDs.used[path.id] = 1
	}
	fwdPathIDs.next = ^uint32(0)

	ctx, ctxID := registerForwardBodyTestContext(t, true, true)
	peer := forwardBodyTestPeer(ctx, ctxID)
	for _, path := range paths {
		wire := fwdPathIDWire(pathIDTestBody(t, 65001, received), ctxID, path.source)
		require.Equal(t, path.id, fwdForwardOnePathID(t, wire, ctxID, peer),
			"every valid local identifier must remain attached to its native prefix")
	}
	thirdWire := fwdPathIDWire(pathIDTestBody(t, 65002, received), ctxID, 4503)
	third := fwdForwardOnePathID(t, thirdWire, ctxID, peer)
	for _, path := range paths {
		require.NotEqual(t, path.id, third, "wrap must not merge two paths at the recipient")
	}
	paths = append(paths, struct {
		source source.SourceID
		id     uint32
	}{4503, third})
	for _, path := range paths {
		wire := fwdPathIDWire(pathIDTestBody(t, 65010, received), ctxID, path.source)
		require.Equal(t, path.id, fwdForwardOnePathID(t, wire, ctxID, peer),
			"collision avoidance must not renumber a retained path")
		withdraw := fwdPathIDWire(fwdShapeBody(fwdPathIDNLRI(received), nil, nil), ctxID, path.source)
		require.Equal(t, path.id, fwdForwardOneWithdrawnPathID(t, withdraw, ctxID, peer),
			"the native path must remain withdrawable, including the lowest identifier")
	}
}

// fwdPathIDWire wraps a body as the receive path does: the source that sent it
// is on the WireUpdate before anything forwards it (session_read.go).
func fwdPathIDWire(body []byte, ctxID bgpctx.ContextID, src source.SourceID) *wireu.WireUpdate {
	wire := wireu.NewWireUpdate(body, ctxID)
	wire.SetSourceID(src)
	return wire
}

// fwdPathIDNLRI builds one ADD-PATH framed 10.0.0.0/24 entry under the given
// Path Identifier.
func fwdPathIDNLRI(pathID uint32) []byte {
	var id [4]byte
	binary.BigEndian.PutUint32(id[:], pathID)
	return append(id[:], fwdPathIDBareNLRI()...)
}

// fwdPathIDBareNLRI builds 10.0.0.0/24 with no Path Identifier, which is what a
// source that negotiated no ADD-PATH sends.
func fwdPathIDBareNLRI() []byte {
	return nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("10.0.0.0/24"), 0, false).Bytes()
}

// fwdForwardOnePathID forwards one UPDATE and returns the single Path
// Identifier the destination frame announces.
func fwdForwardOnePathID(t *testing.T, wire *wireu.WireUpdate, destCtxID bgpctx.ContextID, peer *Peer) uint32 {
	t.Helper()
	result, ok := buildFwdBody(wire, message.MaxMsgLen, destCtxID, peer, netip.MustParseAddr("192.0.2.43"), &fwdParseCache{}, fwdPathIDFixtureOrigin(wire))
	require.True(t, ok, "the UPDATE must forward")
	t.Cleanup(func() { returnReadBuffer(result.transcodeBuf) })
	return forwardedPathID(t, result)
}

// fwdForwardOneWithdrawnPathID forwards one UPDATE and returns the single Path
// Identifier the destination frame withdraws.
func fwdForwardOneWithdrawnPathID(t *testing.T, wire *wireu.WireUpdate, destCtxID bgpctx.ContextID, peer *Peer) uint32 {
	t.Helper()
	result, ok := buildFwdBody(wire, message.MaxMsgLen, destCtxID, peer, netip.MustParseAddr("192.0.2.44"), &fwdParseCache{}, fwdPathIDFixtureOrigin(wire))
	require.True(t, ok, "the withdraw must forward")
	t.Cleanup(func() { returnReadBuffer(result.transcodeBuf) })

	var withdrawn []byte
	switch {
	case len(result.rawBodies) > 0:
		require.Len(t, result.rawBodies, 1, "the fixture must produce one destination frame")
		update, err := message.UnpackUpdate(result.rawBodies[0])
		require.NoError(t, err)
		withdrawn = update.WithdrawnRoutes
	default:
		require.Len(t, result.updates, 1, "the fixture must produce one destination frame")
		withdrawn = result.updates[0].WithdrawnRoutes
	}

	iter := nlri.NewNLRIIterator(withdrawn, true)
	prefix, pathID, ok := iter.Next()
	require.True(t, ok, "the destination frame withdraws nothing")
	require.Equal(t, fwdPathIDBareNLRI(), prefix, "the withdrawal must name the advertised native prefix")
	_, _, more := iter.Next()
	require.False(t, more, "the fixture must withdraw one prefix")
	require.Zero(t, iter.Remaining(), "the destination withdrawn section is malformed")
	return pathID
}
