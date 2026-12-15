// Design: docs/architecture/behavior/fsm-established.md -- the received route set of every family
// Related: session_prefix_set.go -- applyPrefixSetSections, settleWithdrawOnlyBody, compactLongSet
// Related: peer_stats.go -- sessionPrefixCounts.publishRoutes, snapshot
package reactor

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// receivedSetSession builds an Established session whose families keep the
// default `count` and state no maximum: the configuration that kept no set
// before AC-7.
func receivedSetSession(t *testing.T, addPath bool, fams ...family.Family) *Session {
	t.Helper()
	s := prefixReceiveSession(t, fams[0], PrefixCountOffered, 1, addPath, fams[1:]...)
	s.settings.PrefixMaximum = nil
	s.settings.PrefixCount = nil
	s.settings.PrefixTeardown = nil
	s.prefixCounts = newPrefixCounts(s.settings)
	return s
}

// requireReceived asserts a family's routes-received: the set's size.
func requireReceived(t *testing.T, s *Session, fam family.Family, want int) {
	t.Helper()
	require.Equal(t, want, s.prefixCounts.setLen(familyKey(fam)), "%s routes-received", fam)
}

// publishedRoutes reads a family's routes-received as the peer snapshot does.
func publishedRoutes(s *Session, fam family.Family) (uint64, bool) {
	for _, held := range s.sessionPrefixes.snapshot().RoutesReceived {
		if held.Family == fam {
			return held.Routes, true
		}
	}
	return 0, false
}

func ipv4Route(i int) []byte { return []byte{24, 10, byte(i >> 8), byte(i)} }

// VALIDATES: AC-7 -- a family with no `count` setting keeps the exact set: an
// announcement raises the count, a re-announcement and a withdrawal of a route
// never announced move nothing, a withdrawal lowers it, and ADD-PATH
// identities of one prefix count apart.
// PREVENTS: routes-received read from a tally a re-announcement moves.
func TestReceivedSetKeptForDefaultFamily(t *testing.T) {
	v4 := family.IPv4Unicast
	s := receivedSetSession(t, false, v4)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(1), nil), true)
	requireReceived(t, s, v4, 1)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(1), nil), true)
	requireReceived(t, s, v4, 1)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(2), nil), true)
	requireReceived(t, s, v4, 2)
	prefixReceive(t, s, prefixReceiveBody(v4, nil, ipv4Route(9)), true)
	requireReceived(t, s, v4, 2)
	prefixReceive(t, s, prefixReceiveBody(v4, nil, ipv4Route(1)), true)
	requireReceived(t, s, v4, 1)

	const route6 = "2001:db8:1::/48"
	v6 := family.IPv6Unicast
	paths := receivedSetSession(t, true, v6)
	prefixReceive(t, paths, prefixReceiveBody(v6, pathsLimitNLRI(1, route6), nil), true)
	prefixReceive(t, paths, prefixReceiveBody(v6, pathsLimitNLRI(2, route6), nil), true)
	prefixReceive(t, paths, prefixReceiveBody(v6, pathsLimitNLRI(1, route6), nil), true)
	requireReceived(t, paths, v6, 2)
	prefixReceive(t, paths, prefixReceiveBody(v6, nil, pathsLimitNLRI(1, route6)), true)
	requireReceived(t, paths, v6, 1)
}

// VALIDATES: AC-7 -- an UPDATE the prefix limit drops leaves every set as it
// was, for an offered, an installed and a retained (rs-client, offered, with a
// maximum) family alike, while an offered family's tally keeps the dropped
// announcements and a retained family, refused by its set before its tally
// moves, keeps its tally: enforcement answers as today.
// PREVENTS: the count holding a route of a message no reader saw.
func TestReceivedSetDroppedUpdateMovesNoSet(t *testing.T) {
	v4 := family.IPv4Unicast
	fk := familyKey(v4)
	for _, tc := range []struct {
		name     string
		mode     PrefixCountMode
		rsClient bool
		tally    int64
	}{
		{"offered", PrefixCountOffered, false, 3},
		{"installed", PrefixCountInstalled, false, 1},
		{"retained", PrefixCountOffered, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := prefixReceiveSession(t, v4, tc.mode, 1, false)
			s.settings.RSClient = tc.rsClient
			s.prefixCounts = newPrefixCounts(s.settings)
			require.Equal(t, tc.rsClient, s.prefixCounts.retained[fk])
			prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(1), nil), true)
			prefixReceive(t, s, prefixReceiveBody(v4, append(ipv4Route(2), ipv4Route(3)...), nil), false)
			requireReceived(t, s, v4, 1)
			require.False(t, s.prefixCounts.hasKey(fk, ipv4Route(2)), "a dropped announcement stays out of the set")
			require.Equal(t, tc.tally, s.prefixCounts.counts[fk], "the family's count after the drop")
			published, ok := publishedRoutes(s, v4)
			require.True(t, ok)
			require.Equal(t, uint64(1), published)
		})
	}
}

// VALIDATES: AC-7 -- an UPDATE the prefix limit refuses with teardown leaves
// the set as it was.
// PREVENTS: a torn-down message counted in routes-received.
func TestReceivedSetTeardownUpdateMovesNoSet(t *testing.T) {
	v4 := family.IPv4Unicast
	s := prefixReceiveSession(t, v4, PrefixCountOffered, 1, false)
	s.settings.PrefixTeardown[v4.String()] = true
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(1), nil), true)
	body := prefixReceiveBody(v4, append(ipv4Route(2), ipv4Route(3)...), nil)
	header := message.Header{Type: msgtype.TypeUPDATE, Length: uint16(message.HeaderLen + len(body))}
	err, _ := s.processMessage(&header, body, BufHandle{ID: noPoolBufID, Buf: body})
	require.ErrorIs(t, err, ErrPrefixLimitExceeded)
	requireReceived(t, s, v4, 1)
}

// VALIDATES: AC-7 -- an `offered` family with a maximum is judged by its tally
// and never by its set: a set above the maximum refuses nothing once the
// unmatched withdrawals lowered the tally.
// PREVENTS: the set kept for every family changing which count enforces.
func TestReceivedSetOfferedFamilyNeverRefusedBySet(t *testing.T) {
	v4 := family.IPv4Unicast
	s := prefixReceiveSession(t, v4, PrefixCountOffered, 2, false)
	prefixReceive(t, s, prefixReceiveBody(v4, append(ipv4Route(1), ipv4Route(2)...), nil), true)
	prefixReceive(t, s, prefixReceiveBody(v4, nil, append(ipv4Route(8), ipv4Route(9)...)), true)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(3), nil), true)
	requireReceived(t, s, v4, 3)
}

// VALIDATES: AC-7 -- a new session starts at zero and publishes nothing.
// PREVENTS: a count carried over from a torn-down session.
func TestReceivedSetNewSessionStartsAtZero(t *testing.T) {
	v4 := family.IPv4Unicast
	s := receivedSetSession(t, false, v4)
	prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(1), nil), true)
	next := NewSession(s.settings)
	t.Cleanup(next.timers.StopAll)
	requireReceived(t, next, v4, 0)
	require.Nil(t, next.sessionPrefixes.snapshot().RoutesReceived)
}

// VALIDATES: AC-7 -- the peer snapshot carries each family's routes-received.
// PREVENTS: a count kept in the session that no command can read.
func TestPeerSnapshotCarriesRoutesReceived(t *testing.T) {
	v4 := family.IPv4Unicast
	s := receivedSetSession(t, false, v4)
	prefixReceive(t, s, prefixReceiveBody(v4, append(ipv4Route(1), ipv4Route(2)...), nil), true)
	var info plugin.PeerInfo
	populateSessionFactsSnapshot(&info, s.settings, s, nil)
	require.Equal(t, []plugin.FamilyRouteCount{{Family: v4, Routes: 2}}, info.SessionPrefixCounts.RoutesReceived)
}

// VALIDATES: AC-7 -- the published count per family equals the set's size
// after each UPDATE, read from another goroutine (run under -race).
// PREVENTS: a reader touching the receive goroutine's maps.
func TestReceivedSetPublishedCountFollowsSet(t *testing.T) {
	v4 := family.IPv4Unicast
	s := receivedSetSession(t, false, v4)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				_ = s.sessionPrefixes.snapshot()
			}
		}
	}()
	for i := range 32 {
		prefixReceive(t, s, prefixReceiveBody(v4, ipv4Route(i), nil), true)
		published, _ := publishedRoutes(s, v4)
		require.Equal(t, uint64(s.prefixCounts.setLen(familyKey(v4))), published)
	}
	for i := range 16 {
		prefixReceive(t, s, prefixReceiveBody(v4, nil, ipv4Route(i)), true)
		published, _ := publishedRoutes(s, v4)
		require.Equal(t, uint64(32-i-1), published)
	}
	close(stop)
	<-done
}

// VALIDATES: AC-7 -- a withdrawal counts its arena octets dead, and the arena
// and map are rebuilt compactly once the dead octets exceed the live ones and
// reach a chunk, the count unchanged by the rebuild.
// PREVENTS: an arena that grows with every withdrawn identity.
func TestReceivedSetArenaCompaction(t *testing.T) {
	v6 := family.IPv6Unicast
	fk := familyKey(v6)
	s := NewSession(NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65001, 0x01020301))
	t.Cleanup(s.timers.StopAll)
	const total, kept = 8000, 100
	var nlri []byte
	for i := range total {
		nlri = append(nlri, 64, 0x20, 0x01, 0x0d, 0xb8, 0, 0, byte(i>>8), byte(i))
	}
	settle := func(sec prefixSection) {
		s.applyPrefixSetSection(sec, false)
		s.prefixSetJournal = s.prefixSetJournal[:0]
		s.settlePrefixSets([]prefixSection{sec})
	}
	settle(prefixSection{fk: fk, bytes: nlri, announce: true})
	settle(prefixSection{fk: fk, bytes: nlri[:(total-kept)*9]})
	arena := s.prefixCounts.arenas[fk]
	require.Zero(t, arena.deadOctets, "the rebuild left no dead octet")
	require.Equal(t, kept*9, arena.liveOctets)
	requireReceived(t, s, v6, kept)
	for i := total - kept; i < total; i++ {
		require.True(t, s.prefixCounts.hasKey(fk, []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0, 0, byte(i >> 8), byte(i)}))
	}
}

// treatAsWithdrawTwoFamilies returns an UPDATE that announces route6 path 1 in
// IPv6 and withdraws an IPv4 route, with an undefined ORIGIN (RFC 7606
// Section 7.1: treat-as-withdraw), so the IPv6 withdrawal rides its own
// further body (bodies[1:] of SynthesizeWithdrawFamilies). Same shape as
// TestReceiveCeilingSeesTreatAsWithdrawExtras.
func treatAsWithdrawTwoFamilies(t *testing.T, route6 string) []byte {
	t.Helper()
	malformed := prefixReceiveBody(family.IPv6Unicast, pathsLimitNLRI(1, route6), nil)
	sections, err := wire.ParseUpdateSections(malformed)
	require.NoError(t, err)
	attrs := append(mpUnreachAttrs(family.IPv4Unicast, pathsLimitNLRI(1, pathsLimitRecvOther)), sections.Attrs(malformed)...)
	origin := bytes.Index(attrs, []byte{0x40, 1, 1, 0})
	require.GreaterOrEqual(t, origin, 0, "test body carries no ORIGIN")
	attrs[origin+3] = 3
	return makeUpdateBody(nil, attrs, nil)
}

// VALIDATES: AC-8 -- a treat-as-withdraw UPDATE naming two MP families removes
// the second family's identities from its set before that body is delivered,
// lowers the offered tally, and counts in the session's withdrawn total.
// PREVENTS: the set keeping routes the RIB withdrew.
func TestReceivedSetTreatAsWithdrawFurtherFamily(t *testing.T) {
	const route6 = "2001:db8:1::/48"
	v6 := family.IPv6Unicast
	for _, mode := range []PrefixCountMode{PrefixCountInstalled, PrefixCountOffered} {
		t.Run(mode.String(), func(t *testing.T) {
			s := prefixReceiveSession(t, v6, mode, 100, true, family.IPv4Unicast)
			prefixReceive(t, s, prefixReceiveBody(v6, append(pathsLimitNLRI(1, route6), pathsLimitNLRI(2, route6)...), nil), true)
			requireReceived(t, s, v6, 2)
			withdrawnBefore := s.sessionPrefixes.snapshot().Withdrawn
			deliveries := 0
			s.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte,
				_ *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection,
				_ BufHandle, _ map[string]any, _ string, _ uint64) bool {
				deliveries++
				if deliveries == 1 {
					require.Equal(t, 1, s.prefixCounts.setLen(familyKey(v6)), "the further body is delivered with the set already reduced")
				}
				return false
			}
			recvProcess(t, s, treatAsWithdrawTwoFamilies(t, route6))
			require.Equal(t, 2, deliveries, "the further body, then the primary")
			requireReceived(t, s, v6, 1)
			require.Equal(t, int64(1), s.prefixCounts.counts[familyKey(v6)])
			require.Equal(t, withdrawnBefore+2, s.sessionPrefixes.snapshot().Withdrawn)
		})
	}
}

// mupGeneration returns a BGP-MUP T1ST NLRI behind its ADD-PATH identifier;
// tail 0xf0 makes the malformed generation of the well-formed one (the shape
// of TestReceiveCeilingSeesTypedWithdrawExtras).
func mupGeneration(id uint32, tail ...byte) []byte {
	return append(binary.BigEndian.AppendUint32(nil, id), mupWireNLRI(3, t1stBody(2, append([]byte{0x00}, tail...)...)...)...)
}

// VALIDATES: AC-8 -- a malformed typed NLRI's withdraw-only body
// (rfc7606Validation.typedWithdrawBodies) removes its identity from the set.
// PREVENTS: the set keeping a typed route the RIB withdrew.
func TestReceivedSetTypedWithdrawBody(t *testing.T) {
	s := prefixReceiveSession(t, mupFam, PrefixCountInstalled, 100, true, family.IPv6Unicast)
	prefixReceive(t, s, prefixReceiveBody(mupFam, append(mupGeneration(1), mupGeneration(2)...), nil), true)
	requireReceived(t, s, mupFam, 2)
	malformed := prefixReceiveBody(mupFam, mupGeneration(1, 0xf0), nil)
	sections, err := wire.ParseUpdateSections(malformed)
	require.NoError(t, err)
	attrs := append(mpUnreachAttrs(family.IPv6Unicast, pathsLimitNLRI(1, "2001:db8:9::/48")), sections.Attrs(malformed)...)
	deliveries := 0
	s.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte,
		_ *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection,
		_ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		deliveries++
		if deliveries == 1 {
			require.Equal(t, 1, s.prefixCounts.setLen(familyKey(mupFam)), "the typed withdrawal is delivered with the set already reduced")
		}
		return false
	}
	recvProcess(t, s, makeUpdateBody(nil, attrs, nil))
	require.Equal(t, 2, deliveries, "the typed withdrawal body, then the primary")
	requireReceived(t, s, mupFam, 1)
}

// VALIDATES: AC-8 -- the typed withdraw-only body's effect stays when the
// primary body is then dropped by the prefix limit: it was delivered.
// PREVENTS: a refused primary rolling back a withdrawal a reader saw.
func TestReceivedSetTypedWithdrawStaysWhenPrimaryDropped(t *testing.T) {
	s := prefixReceiveSession(t, mupFam, PrefixCountInstalled, 2, true, family.IPv6Unicast)
	prefixReceive(t, s, prefixReceiveBody(mupFam, append(mupGeneration(1), mupGeneration(2)...), nil), true)
	malformed := prefixReceiveBody(mupFam, bytes.Join([][]byte{
		mupGeneration(1, 0xf0), mupGeneration(3), mupGeneration(4),
	}, nil), nil)
	sections, err := wire.ParseUpdateSections(malformed)
	require.NoError(t, err)
	attrs := append(mpUnreachAttrs(family.IPv6Unicast, pathsLimitNLRI(1, "2001:db8:9::/48")), sections.Attrs(malformed)...)
	deliveries := 0
	s.onMessageReceived = func(_ *Session, _ netip.Addr, _ msgtype.MessageType, _ []byte,
		_ *wireu.WireUpdate, _ bgpctx.ContextID, _ rpc.MessageDirection,
		_ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		deliveries++
		return false
	}
	recvProcess(t, s, makeUpdateBody(nil, attrs, nil))
	require.Equal(t, 1, deliveries, "the typed withdrawal is delivered and the over-limit primary is not")
	requireReceived(t, s, mupFam, 1)
}
