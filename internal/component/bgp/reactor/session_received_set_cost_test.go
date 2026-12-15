// Design: docs/architecture/behavior/fsm-established.md -- the received route set of every family
// Related: session_prefix_set.go -- identityArena, applyPrefixSetSection, settlePrefixSets
// Related: session_received_set_test.go -- what the set holds
package reactor

import (
	"encoding/binary"
	"net/netip"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// costSession is a session whose families keep no `count` setting, so every
// family keeps its received route set for routes-received alone.
func costSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65001, 0x01020301))
	t.Cleanup(s.timers.StopAll)
	return s
}

// settleSetSection applies one section to the set as a received UPDATE that
// passed the prefix limits does: the walk, then the settle that publishes.
// secs is the caller's one-element slice, reused so the helper allocates
// nothing of its own.
func settleSetSection(s *Session, secs []prefixSection) {
	s.applyPrefixSetSection(secs[0], false)
	s.prefixSetJournal = s.prefixSetJournal[:0]
	s.settlePrefixSets(secs)
}

// packedIPv4 is the /24 route i: a four-octet identity, packed into a uint64.
func packedIPv4(i int) []byte { return []byte{24, byte(i >> 16), byte(i >> 8), byte(i)} }

// longIPv6 is the /64 route i: a nine-octet identity, kept in the arena.
func longIPv6(i int) []byte {
	return []byte{64, 0x20, 0x01, 0x0d, 0xb8, byte(i >> 16), byte(i >> 8), byte(i), 0}
}

// pathIPv4 is the ADD-PATH /24 route i, path identifier i: an eight-octet
// identity, kept in the arena.
func pathIPv4(i int) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(i)), packedIPv4(i)...)
}

// flowSpecRule is FlowSpec NLRI i, whose 80 octets after its length octet are
// the rule's identity: over 64 octets, an opaque identity. Octets 1 and 2
// carry i, so rules 0 to 65535 are distinct.
func flowSpecRule(i int) []byte {
	rule := make([]byte, 81)
	rule[0] = 80
	rule[1] = byte(i >> 8)
	rule[2] = byte(i)
	for k := 3; k < len(rule); k++ {
		rule[k] = byte(k)
	}
	return rule
}

// VALIDATES: AC-7 -- an announcement and a withdrawal of a packed identity, of
// a longer identity and of an opaque identity over 64 octets (FlowSpec)
// allocate nothing once the family's map and arena have grown.
// PREVENTS: a per-route allocation on the receive path of every peer.
func TestReceivedSetAnnounceAllocatesNothing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fam   family.Family
		route func(int) []byte
	}{
		{"packed", family.IPv4Unicast, packedIPv4},
		{"long", family.IPv6Unicast, longIPv6},
		{"flowspec", ipv4FlowSpec, flowSpecRule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := costSession(t)
			fk := familyKey(tc.fam)
			var grown []byte
			for i := range 256 {
				grown = append(grown, tc.route(i)...)
			}
			settleSetSection(s, []prefixSection{{fk: fk, bytes: grown, announce: true}})
			require.Equal(t, 256, s.prefixCounts.setLen(fk))
			announce := []prefixSection{{fk: fk, bytes: tc.route(1000), announce: true}}
			withdraw := []prefixSection{{fk: fk, bytes: tc.route(1000)}}
			settleSetSection(s, announce)
			settleSetSection(s, withdraw)
			allocs := testing.AllocsPerRun(100, func() {
				settleSetSection(s, announce)
				settleSetSection(s, withdraw)
			})
			require.Zero(t, allocs, "allocations per announcement and withdrawal")
			require.Equal(t, 256, s.prefixCounts.setLen(fk))
		})
	}
}

// heapAfterGC is the live heap once a collection ran.
func heapAfterGC() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

// fillSet announces routes 0 to count-1 of one family, in batches that
// reuse one input buffer, so the input leaves no heap behind.
func fillSet(s *Session, fam family.Family, addPath bool, count int, route func(int) []byte) {
	const batch = 4096
	fk := familyKey(fam)
	secs := make([]prefixSection, 1)
	var input []byte
	for start := 0; start < count; start += batch {
		input = input[:0]
		for i := start; i < min(start+batch, count); i++ {
			input = append(input, route(i)...)
		}
		secs[0] = prefixSection{fk: fk, bytes: input, addPath: addPath, announce: true}
		settleSetSection(s, secs)
	}
}

// VALIDATES: AC-7 -- 1M packed IPv4 identities hold at most 24 heap octets
// each, amortized, the set kept live.
// PREVENTS: the received route set of a full-table peer costing more than
// the estimate Thomas accepted it at.
func TestReceivedSetMemoryPackedIdentities(t *testing.T) {
	const routes = 1_000_000
	s := costSession(t)
	before := heapAfterGC()
	fillSet(s, family.IPv4Unicast, false, routes, packedIPv4)
	s.prefixSetJournal = nil
	after := heapAfterGC()
	require.Equal(t, routes, s.prefixCounts.setLen(familyKey(family.IPv4Unicast)))
	perIdentity := float64(after-before) / routes
	t.Logf("received route set: %d packed IPv4 identities, %.1f heap octets each", routes, perIdentity)
	require.LessOrEqual(t, perIdentity, 24.0)
	runtime.KeepAlive(s)
}

// VALIDATES: AC-7 -- a set of longer identities (100k IPv6 /64, 100k ADD-PATH
// IPv4 and one opaque FlowSpec identity over 64 octets) holds at most 96 heap
// octets per identity, amortized, the set kept live.
// PREVENTS: the arena or the string-keyed map costing more than the estimate.
func TestReceivedSetMemoryLongIdentities(t *testing.T) {
	const routes = 100_000
	s := costSession(t)
	before := heapAfterGC()
	fillSet(s, family.IPv6Unicast, false, routes, longIPv6)
	fillSet(s, family.IPv4Unicast, true, routes, pathIPv4)
	fillSet(s, ipv4FlowSpec, false, 1, func(int) []byte { return flowSpecRule(1) })
	s.prefixSetJournal = nil
	after := heapAfterGC()
	held := s.prefixCounts.setLen(familyKey(family.IPv6Unicast)) +
		s.prefixCounts.setLen(familyKey(family.IPv4Unicast)) +
		s.prefixCounts.setLen(familyKey(ipv4FlowSpec))
	require.Equal(t, 2*routes+1, held)
	perIdentity := float64(after-before) / float64(held)
	t.Logf("received route set: %d longer identities, %.1f heap octets each", held, perIdentity)
	require.LessOrEqual(t, perIdentity, 96.0)
	runtime.KeepAlive(s)
}
