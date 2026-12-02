// Design: docs/architecture/plugin/rib-storage-design.md — BGP stop-drain verdict tests
// RFC: standards/rfc/short/rfc8326.md — GRACEFUL_SHUTDOWN community and LOCAL_PREF 0
// RFC: standards/rfc/short/rfc4456.md — Section 10 route reflection
// RFC: standards/rfc/short/rfc7947.md — Section 2.2.4 route server transparency
// RFC: standards/rfc/short/rfc4271.md — Section 9.2 duplicate suppression
package drainverdict

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/wire"
)

func packTestAttr(flags attribute.AttributeFlags, code attribute.AttributeCode, val []byte) []byte {
	ext := flags&attribute.FlagExtLength != 0 || len(val) > 255
	if ext {
		out := make([]byte, 4+len(val))
		out[0] = byte(flags | attribute.FlagExtLength)
		out[1] = byte(code)
		binary.BigEndian.PutUint16(out[2:4], uint16(len(val)))
		copy(out[4:], val)
		return out
	}
	out := make([]byte, 3+len(val))
	out[0] = byte(flags)
	out[1] = byte(code)
	out[2] = byte(len(val))
	copy(out[3:], val)
	return out
}

func buildTestUpdateBody(withdrawn, attrs, nlri []byte) []byte {
	body := make([]byte, 4+len(withdrawn)+len(attrs)+len(nlri))
	binary.BigEndian.PutUint16(body[0:2], uint16(len(withdrawn)))
	copy(body[2:], withdrawn)
	off := 2 + len(withdrawn)
	binary.BigEndian.PutUint16(body[off:off+2], uint16(len(attrs)))
	copy(body[off+2:], attrs)
	copy(body[off+2+len(attrs):], nlri)
	return body
}

func makeCommBytes(comms ...uint32) []byte {
	buf := make([]byte, 4*len(comms))
	for i, c := range comms {
		binary.BigEndian.PutUint32(buf[4*i:], c)
	}
	return buf
}

func makeUint32Attr(v uint32) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return b[:]
}

func attrCodesOfBody(t *testing.T, body []byte) []attribute.AttributeCode {
	t.Helper()
	sec, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	var codes []attribute.AttributeCode
	it := attribute.NewAttrIterator(sec.Attrs(body))
	for code, _, _, ok := it.Next(); ok; code, _, _, ok = it.Next() {
		codes = append(codes, code)
	}
	require.Zero(t, it.Remaining())
	return codes
}

// TestEpochOrderingAndScopeReplaced verifies epoch comparison and EqualsReplaced.
//
// VALIDATES: Epoch compares Generation first then Counter; Scope.EqualsReplaced
// is true only for the initial scope (where active fields equal Replaced).
// PREVENTS: Reordered drain-replay epochs being accepted or epoch-0 replays
// being withheld instead of demoted to refresh.
func TestEpochOrderingAndScopeReplaced(t *testing.T) {
	e00 := Epoch{Generation: 0, Counter: 0}
	e01 := Epoch{Generation: 0, Counter: 1}
	e02 := Epoch{Generation: 0, Counter: 2}
	e10 := Epoch{Generation: 1, Counter: 0}
	e11 := Epoch{Generation: 1, Counter: 1}

	assert.True(t, e00.IsZero())
	assert.False(t, e01.IsZero())
	assert.False(t, e10.IsZero())

	assert.True(t, e00.Before(e01))
	assert.True(t, e01.Before(e02))
	assert.True(t, e02.Before(e10), "higher generation beats higher counter")
	assert.True(t, e10.Before(e11))
	assert.False(t, e01.Before(e01))
	assert.False(t, e10.Before(e02))
	e10Copy := Epoch{Generation: 1, Counter: 0}
	assert.Equal(t, 0, e10.Compare(e10Copy))
	assert.Equal(t, 1, e10.Compare(e02))
	assert.Equal(t, "generation 1 epoch 2", Epoch{Generation: 1, Counter: 2}.String())

	initial := Scope{}
	assert.True(t, initial.EqualsReplaced())

	drained := Scope{Router: true, Epoch: e01, Replaced: ScopeFields{Router: false}}
	assert.False(t, drained.EqualsReplaced())
	assert.False(t, drained.ReplacedScope().Router)

	undrained := Scope{Router: false, Epoch: e02, Replaced: ScopeFields{Router: true}}
	assert.False(t, undrained.EqualsReplaced())
	assert.True(t, undrained.ReplacedScope().Router)
}

// TestJudgeMatrixAndSendCommunityMask verifies every cell of the 3x3 drain
// verdict matrix plus ProvenanceNone, DestUnspecified, undrained scope, and
// Q-11 send-community suppression.
//
// VALIDATES: RFC 8326 Section 4.2, Section 4, Section 1, Appendix C.1,
// RFC 4456 Section 10, RFC 7947 Section 2.2.4, RFC 4271 Section 5.1.5, and Q-11.
// PREVENTS: Tagging reflected paths, tagging learned RS-client paths, adding
// LOCAL_PREF toward eBGP peers, guessing ProvenanceNone as originated, or
// emitting COMMUNITIES when send-community suppresses code 8.
func TestJudgeMatrixAndSendCommunityMask(t *testing.T) {
	drained := Scope{Router: true, Epoch: Epoch{Counter: 1}}
	undrained := Scope{}

	cases := []struct {
		name            string
		prov            Provenance
		dest            DestClass
		suppressStdComm bool
		scope           Scope
		want            Action
	}{
		// Undrained scope always returns ActionUntouched.
		{"undrained/orig->ebgp", ProvenanceOriginated, DestEBGP, false, undrained, ActionUntouched},
		{"undrained/orig->ibgp", ProvenanceOriginated, DestIBGP, false, undrained, ActionUntouched},
		{"undrained/ebgp->ibgp", ProvenanceEBGP, DestIBGP, false, undrained, ActionUntouched},

		// ProvenanceNone is never guessed as origination or eBGP.
		{"none->ebgp", ProvenanceNone, DestEBGP, false, drained, ActionUntouched},
		{"none->rs-client", ProvenanceNone, DestRSClient, false, drained, ActionUntouched},
		{"none->ibgp", ProvenanceNone, DestIBGP, false, drained, ActionUntouched},

		// DestUnspecified refuses to tag.
		{"orig->unspecified", ProvenanceOriginated, DestUnspecified, false, drained, ActionUntouched},

		// 3x3 matrix without send-community suppression.
		{"orig->ebgp", ProvenanceOriginated, DestEBGP, false, drained, ActionTag},
		{"ebgp->ebgp", ProvenanceEBGP, DestEBGP, false, drained, ActionTag},
		{"ibgp->ebgp", ProvenanceIBGP, DestEBGP, false, drained, ActionTag},

		{"orig->rs-client", ProvenanceOriginated, DestRSClient, false, drained, ActionTag},
		{"ebgp->rs-client", ProvenanceEBGP, DestRSClient, false, drained, ActionUntouched},
		{"ibgp->rs-client", ProvenanceIBGP, DestRSClient, false, drained, ActionUntouched},

		{"orig->ibgp", ProvenanceOriginated, DestIBGP, false, drained, ActionTagLocalPref0},
		{"ebgp->ibgp", ProvenanceEBGP, DestIBGP, false, drained, ActionTagLocalPref0},
		{"ibgp->ibgp (reflection)", ProvenanceIBGP, DestIBGP, false, drained, ActionUntouched},

		// Q-11 send-community suppression masks code 8.
		{"masked/orig->ebgp", ProvenanceOriginated, DestEBGP, true, drained, ActionUntouched},
		{"masked/ebgp->ebgp", ProvenanceEBGP, DestEBGP, true, drained, ActionUntouched},
		{"masked/ibgp->ebgp", ProvenanceIBGP, DestEBGP, true, drained, ActionUntouched},
		{"masked/orig->rs-client", ProvenanceOriginated, DestRSClient, true, drained, ActionUntouched},
		{"masked/ebgp->rs-client", ProvenanceEBGP, DestRSClient, true, drained, ActionUntouched},
		{"masked/orig->ibgp", ProvenanceOriginated, DestIBGP, true, drained, ActionLocalPref0},
		{"masked/ebgp->ibgp", ProvenanceEBGP, DestIBGP, true, drained, ActionLocalPref0},
		{"masked/ibgp->ibgp", ProvenanceIBGP, DestIBGP, true, drained, ActionUntouched},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Judge(tc.prov, tc.dest, tc.suppressStdComm, tc.scope)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestRewriteAndGrowthCases verifies wire attribute rewriting and exact byte
// growth across all community, LOCAL_PREF, type-code ordering, extended-length,
// Partial-flag, and MP_REACH cases.
//
// VALIDATES: Rewrite matches Growth byte-for-byte, preserves existing
// attributes and Partial flags, keeps 65535:0 in place without duplicating,
// inserts created attributes in type-code order while keeping leading MP
// attributes first (RFC 7606 Section 5.1), and reports exact Change flags.
// PREVENTS: Duplicate GRACEFUL_SHUTDOWN communities, off-by-one growth at the
// 255-octet boundary, or misplaced attributes before leading MP_REACH_NLRI.
func TestRewriteAndGrowthCases(t *testing.T) {
	originAttr := packTestAttr(attribute.FlagTransitive, attribute.AttrOrigin, []byte{0})
	asPathAttr := packTestAttr(attribute.FlagTransitive, attribute.AttrASPath, []byte{2, 1, 0, 0, 0xFD, 0xE9})
	nextHopAttr := packTestAttr(attribute.FlagTransitive, attribute.AttrNextHop, []byte{192, 0, 2, 1})
	medAttr := packTestAttr(attribute.FlagOptional, attribute.AttrMED, makeUint32Attr(50))
	lp100Attr := packTestAttr(attribute.FlagTransitive, attribute.AttrLocalPref, makeUint32Attr(100))
	lp0Attr := packTestAttr(attribute.FlagTransitive, attribute.AttrLocalPref, makeUint32Attr(0))
	extCommAttr := packTestAttr(attribute.FlagOptional|attribute.FlagTransitive, attribute.AttrExtCommunity, make([]byte, 8))
	nlri := []byte{24, 198, 51, 100}

	t.Run("untouched copies byte-for-byte with growth 0", func(t *testing.T) {
		attrs := append(append(append([]byte{}, originAttr...), asPathAttr...), nextHopAttr...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionUntouched)
		require.True(t, ok)
		assert.Equal(t, 0, g)

		dst := make([]byte, len(src))
		n, ch, ok := Rewrite(dst, src, ActionUntouched)
		require.True(t, ok)
		assert.Equal(t, len(src), n)
		assert.Equal(t, Change{}, ch)
		assert.Equal(t, src, dst[:n])
	})

	t.Run("create COMMUNITIES in type-code order (growth 7)", func(t *testing.T) {
		var attrs []byte
		attrs = append(attrs, originAttr...)
		attrs = append(attrs, asPathAttr...)
		attrs = append(attrs, nextHopAttr...)
		attrs = append(attrs, extCommAttr...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, 7, g)

		dst := make([]byte, len(src)+g)
		n, ch, ok := Rewrite(dst, src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, len(src)+7, n)
		assert.Equal(t, Change{TagAdded: true}, ch)
		assert.Equal(t, []attribute.AttributeCode{
			attribute.AttrOrigin, attribute.AttrASPath, attribute.AttrNextHop,
			attribute.AttrCommunity, attribute.AttrExtCommunity,
		}, attrCodesOfBody(t, dst[:n]))

		sec, err := wire.ParseUpdateSections(dst[:n])
		require.NoError(t, err)
		_, flags, val, found := attribute.AttrFind(sec.Attrs(dst[:n]), attribute.AttrCommunity)
		require.True(t, found)
		assert.Equal(t, attribute.FlagOptional|attribute.FlagTransitive, flags)
		assert.Equal(t, makeCommBytes(uint32(attribute.CommunityGracefulShutdown)), val)
		assert.Equal(t, nlri, sec.NLRI(dst[:n]))
	})

	t.Run("create LOCAL_PREF and COMMUNITIES in type-code order (growth 14)", func(t *testing.T) {
		var attrs []byte
		attrs = append(attrs, originAttr...)
		attrs = append(attrs, asPathAttr...)
		attrs = append(attrs, medAttr...)
		attrs = append(attrs, extCommAttr...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionTagLocalPref0)
		require.True(t, ok)
		assert.Equal(t, 14, g)

		dst := make([]byte, len(src)+g)
		n, ch, ok := Rewrite(dst, src, ActionTagLocalPref0)
		require.True(t, ok)
		assert.Equal(t, len(src)+14, n)
		assert.Equal(t, Change{TagAdded: true, LocalPrefReplaced: true}, ch)
		assert.Equal(t, []attribute.AttributeCode{
			attribute.AttrOrigin, attribute.AttrASPath, attribute.AttrMED,
			attribute.AttrLocalPref, attribute.AttrCommunity, attribute.AttrExtCommunity,
		}, attrCodesOfBody(t, dst[:n]))

		sec, err := wire.ParseUpdateSections(dst[:n])
		require.NoError(t, err)
		_, lpFlags, lpVal, found := attribute.AttrFind(sec.Attrs(dst[:n]), attribute.AttrLocalPref)
		require.True(t, found)
		assert.Equal(t, attribute.FlagTransitive, lpFlags)
		assert.Equal(t, makeUint32Attr(0), lpVal)
	})

	t.Run("append to existing COMMUNITIES preserves Partial flag (growth 4)", func(t *testing.T) {
		existingComm := packTestAttr(
			attribute.FlagOptional|attribute.FlagTransitive|attribute.FlagPartial,
			attribute.AttrCommunity,
			makeCommBytes(0xFDE90001),
		)
		var attrs []byte
		attrs = append(attrs, originAttr...)
		attrs = append(attrs, existingComm...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, 4, g)

		dst := make([]byte, len(src)+g)
		n, ch, ok := Rewrite(dst, src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, len(src)+4, n)
		assert.Equal(t, Change{TagAdded: true}, ch)

		sec, err := wire.ParseUpdateSections(dst[:n])
		require.NoError(t, err)
		_, flags, val, found := attribute.AttrFind(sec.Attrs(dst[:n]), attribute.AttrCommunity)
		require.True(t, found)
		assert.Equal(t, attribute.FlagOptional|attribute.FlagTransitive|attribute.FlagPartial, flags)
		assert.Equal(t, makeCommBytes(0xFDE90001, uint32(attribute.CommunityGracefulShutdown)), val)
	})

	t.Run("existing 65535:0 not last stays in place with no duplicate (growth 0)", func(t *testing.T) {
		existingComm := packTestAttr(
			attribute.FlagOptional|attribute.FlagTransitive,
			attribute.AttrCommunity,
			makeCommBytes(0xFDE90001, uint32(attribute.CommunityGracefulShutdown), 0xFDE90002),
		)
		var attrs []byte
		attrs = append(attrs, originAttr...)
		attrs = append(attrs, existingComm...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, 0, g)

		dst := make([]byte, len(src))
		n, ch, ok := Rewrite(dst, src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, len(src), n)
		assert.Equal(t, Change{}, ch)
		assert.Equal(t, src, dst[:n])
	})

	t.Run("COMMUNITIES crossing 255-octet boundary takes extended-length (growth 5)", func(t *testing.T) {
		// 63 communities = 252 octets (1-byte length). Adding 4 octets -> 256 octets (2-byte length).
		comms := make([]uint32, 63)
		for i := range comms {
			comms[i] = 0xFDE90000 | uint32(i+1)
		}
		existingComm := packTestAttr(attribute.FlagOptional|attribute.FlagTransitive, attribute.AttrCommunity, makeCommBytes(comms...))
		require.Equal(t, 3+252, len(existingComm))
		attrs := append(append([]byte{}, originAttr...), existingComm...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, 5, g)

		dst := make([]byte, len(src)+g)
		n, ch, ok := Rewrite(dst, src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, len(src)+5, n)
		assert.Equal(t, Change{TagAdded: true}, ch)

		sec, err := wire.ParseUpdateSections(dst[:n])
		require.NoError(t, err)
		_, flags, val, found := attribute.AttrFind(sec.Attrs(dst[:n]), attribute.AttrCommunity)
		require.True(t, found)
		assert.NotZero(t, flags&attribute.FlagExtLength)
		assert.Equal(t, 256, len(val))
		assert.Equal(t, uint32(attribute.CommunityGracefulShutdown), binary.BigEndian.Uint32(val[252:256]))
	})

	t.Run("COMMUNITIES already extended-length grows by 4", func(t *testing.T) {
		comms := make([]uint32, 64)
		for i := range comms {
			comms[i] = 0xFDE90000 | uint32(i+1)
		}
		existingComm := packTestAttr(attribute.FlagOptional|attribute.FlagTransitive|attribute.FlagExtLength, attribute.AttrCommunity, makeCommBytes(comms...))
		require.Equal(t, 4+256, len(existingComm))
		attrs := append(append([]byte{}, originAttr...), existingComm...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, 4, g)

		dst := make([]byte, len(src)+g)
		n, ch, ok := Rewrite(dst, src, ActionTag)
		require.True(t, ok)
		assert.Equal(t, len(src)+4, n)
		assert.Equal(t, Change{TagAdded: true}, ch)
	})

	t.Run("replace existing LOCAL_PREF 100 in place (growth 0) and create COMMUNITIES (growth 7)", func(t *testing.T) {
		var attrs []byte
		attrs = append(attrs, originAttr...)
		attrs = append(attrs, asPathAttr...)
		attrs = append(attrs, lp100Attr...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionTagLocalPref0)
		require.True(t, ok)
		assert.Equal(t, 7, g)

		dst := make([]byte, len(src)+g)
		n, ch, ok := Rewrite(dst, src, ActionTagLocalPref0)
		require.True(t, ok)
		assert.Equal(t, len(src)+7, n)
		assert.Equal(t, Change{TagAdded: true, LocalPrefReplaced: true}, ch)

		sec, err := wire.ParseUpdateSections(dst[:n])
		require.NoError(t, err)
		_, _, lpVal, found := attribute.AttrFind(sec.Attrs(dst[:n]), attribute.AttrLocalPref)
		require.True(t, found)
		assert.Equal(t, makeUint32Attr(0), lpVal)
	})

	t.Run("existing LOCAL_PREF 0 reports LocalPrefReplaced false", func(t *testing.T) {
		var attrs []byte
		attrs = append(attrs, originAttr...)
		attrs = append(attrs, lp0Attr...)
		src := buildTestUpdateBody(nil, attrs, nlri)

		g, ok := Growth(src, ActionLocalPref0)
		require.True(t, ok)
		assert.Equal(t, 0, g)

		dst := make([]byte, len(src))
		n, ch, ok := Rewrite(dst, src, ActionLocalPref0)
		require.True(t, ok)
		assert.Equal(t, len(src), n)
		assert.Equal(t, Change{TagAdded: false, LocalPrefReplaced: false}, ch)
		assert.Equal(t, src, dst[:n])
	})

	t.Run("leading MP_REACH_NLRI stays first per RFC 7606 Section 5.1", func(t *testing.T) {
		// IPv6 unicast MP_REACH_NLRI: AFI=2, SAFI=1, NH len=16, NH, Reserved=0, /64 NLRI.
		mpVal := make([]byte, 0, 30)
		mpVal = append(mpVal,
			0, 2, 1, 16,
			0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1,
			0,
			64, 0x20, 0x01, 0x0d, 0xb8, 0, 1, 0, 0,
		)
		mpReachAttr := packTestAttr(attribute.FlagOptional, attribute.AttrMPReachNLRI, mpVal)

		var attrs []byte
		attrs = append(attrs, mpReachAttr...)
		attrs = append(attrs, originAttr...)
		attrs = append(attrs, asPathAttr...)
		attrs = append(attrs, extCommAttr...)
		src := buildTestUpdateBody(nil, attrs, nil)

		reachable, ok := HasReachableNLRI(src)
		require.True(t, ok)
		assert.True(t, reachable)

		g, ok := Growth(src, ActionTagLocalPref0)
		require.True(t, ok)
		assert.Equal(t, 14, g)

		dst := make([]byte, len(src)+g)
		n, ch, ok := Rewrite(dst, src, ActionTagLocalPref0)
		require.True(t, ok)
		assert.Equal(t, len(src)+14, n)
		assert.Equal(t, Change{TagAdded: true, LocalPrefReplaced: true}, ch)
		assert.Equal(t, []attribute.AttributeCode{
			attribute.AttrMPReachNLRI, attribute.AttrOrigin, attribute.AttrASPath,
			attribute.AttrLocalPref, attribute.AttrCommunity, attribute.AttrExtCommunity,
		}, attrCodesOfBody(t, dst[:n]))
	})

	t.Run("growth 11 (existing COMMUNITIES + created LOCAL_PREF) and growth 12 (crossing 255 + created LOCAL_PREF)", func(t *testing.T) {
		existingComm := packTestAttr(attribute.FlagOptional|attribute.FlagTransitive, attribute.AttrCommunity, makeCommBytes(0xFDE90001))
		attrs := append(append([]byte{}, originAttr...), existingComm...)
		src := buildTestUpdateBody(nil, attrs, nlri)
		g, ok := Growth(src, ActionTagLocalPref0)
		require.True(t, ok)
		assert.Equal(t, 11, g)

		comms63 := make([]uint32, 63)
		for i := range comms63 {
			comms63[i] = 0xFDE90000 | uint32(i+1)
		}
		comm252 := packTestAttr(attribute.FlagOptional|attribute.FlagTransitive, attribute.AttrCommunity, makeCommBytes(comms63...))
		src252 := buildTestUpdateBody(nil, append(append([]byte{}, originAttr...), comm252...), nlri)
		g, ok = Growth(src252, ActionTagLocalPref0)
		require.True(t, ok)
		assert.Equal(t, 12, g)
	})

	t.Run("malformed inputs return ok false", func(t *testing.T) {
		_, ok := Growth([]byte{0, 0}, ActionTag)
		assert.False(t, ok)

		// Truncated attribute header inside valid UPDATE section lengths.
		badAttr := []byte{0x40, 0x01}
		badBody := buildTestUpdateBody(nil, badAttr, nlri)
		_, ok = Growth(badBody, ActionTag)
		assert.False(t, ok)
		_, _, ok = Rewrite(make([]byte, 64), badBody, ActionTag)
		assert.False(t, ok)

		// Destination buffer too small.
		src := buildTestUpdateBody(nil, originAttr, nlri)
		_, _, ok = Rewrite(make([]byte, len(src)), src, ActionTag)
		assert.False(t, ok)
	})
}

// TestHasReachableNLRI verifies withdrawal-only, EOR, IPv4 NLRI, and MP_REACH
// detection.
//
// VALIDATES: Withdraw-only and End-of-RIB bodies return (false, true); IPv4
// and MP_REACH announcements return (true, true); malformed bodies return
// (false, false).
// PREVENTS: Tagging withdrawals or End-of-RIB markers during stop drain.
func TestHasReachableNLRI(t *testing.T) {
	// End-of-RIB (empty body).
	eor := []byte{0, 0, 0, 0}
	r, ok := HasReachableNLRI(eor)
	require.True(t, ok)
	assert.False(t, r)

	// IPv4 withdrawal only.
	wd := buildTestUpdateBody([]byte{24, 198, 51, 100}, nil, nil)
	r, ok = HasReachableNLRI(wd)
	require.True(t, ok)
	assert.False(t, r)

	// MP_UNREACH only.
	mpUnreach := packTestAttr(attribute.FlagOptional, attribute.AttrMPUnreachNLRI, []byte{0, 2, 1, 64, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0})
	mpWd := buildTestUpdateBody(nil, mpUnreach, nil)
	r, ok = HasReachableNLRI(mpWd)
	require.True(t, ok)
	assert.False(t, r)

	// IPv4 announcement.
	ann := buildTestUpdateBody(nil, packTestAttr(attribute.FlagTransitive, attribute.AttrOrigin, []byte{0}), []byte{24, 198, 51, 100})
	r, ok = HasReachableNLRI(ann)
	require.True(t, ok)
	assert.True(t, r)

	// Malformed body.
	_, ok = HasReachableNLRI([]byte{0, 1})
	assert.False(t, ok)
}

// TestWithholdReplay verifies RFC 4271 Section 9.2 withhold decisions across
// initial epoch 0, stop drain, and runtime undrain scopes.
//
// VALIDATES: Initial epoch 0 never withholds (demoted to refresh); stop drain
// withholds untouched cells, masked eBGP, U already carrying 65535:0 toward
// eBGP, and U already carrying 65535:0 + LOCAL_PREF 0 toward iBGP; undrain
// replays paths whose tag was added and withholds paths that were untouched or
// already carried 65535:0.
// PREVENTS: Duplicate UPDATEs on drain replay or withholding epoch-0 refreshes.
func TestWithholdReplay(t *testing.T) {
	originAttr := packTestAttr(attribute.FlagTransitive, attribute.AttrOrigin, []byte{0})
	lp100Attr := packTestAttr(attribute.FlagTransitive, attribute.AttrLocalPref, makeUint32Attr(100))
	lp0Attr := packTestAttr(attribute.FlagTransitive, attribute.AttrLocalPref, makeUint32Attr(0))
	gshutAttr := packTestAttr(attribute.FlagOptional|attribute.FlagTransitive, attribute.AttrCommunity,
		makeCommBytes(0xFDE90001, uint32(attribute.CommunityGracefulShutdown), 0xFDE90002))
	nlri := []byte{24, 198, 51, 100}

	plainBody := buildTestUpdateBody(nil, append(append([]byte{}, originAttr...), lp100Attr...), nlri)
	alreadyTaggedBody := buildTestUpdateBody(nil, append(append(append([]byte{}, originAttr...), lp100Attr...), gshutAttr...), nlri)
	alreadyTaggedLP0Body := buildTestUpdateBody(nil, append(append(append([]byte{}, originAttr...), lp0Attr...), gshutAttr...), nlri)

	initial := Scope{}
	stopDrain := Scope{Router: true, Epoch: Epoch{Counter: 1}, Replaced: ScopeFields{Router: false}}
	undrain := Scope{Router: false, Epoch: Epoch{Counter: 2}, Replaced: ScopeFields{Router: true}}

	cases := []struct {
		name            string
		body            []byte
		prov            Provenance
		dest            DestClass
		suppressStdComm bool
		scope           Scope
		wantWithhold    bool
	}{
		// Initial epoch 0 demotes replay:drain to refresh (never withhold).
		{"epoch0/reflected never withheld", plainBody, ProvenanceIBGP, DestIBGP, false, initial, false},
		{"epoch0/ebgp never withheld", plainBody, ProvenanceOriginated, DestEBGP, false, initial, false},

		// Stop drain (Replaced = undrained).
		{"stop/orig->ebgp plain sent", plainBody, ProvenanceOriginated, DestEBGP, false, stopDrain, false},
		{"stop/orig->ebgp already tagged withheld", alreadyTaggedBody, ProvenanceOriginated, DestEBGP, false, stopDrain, true},
		{"stop/orig->ebgp masked withheld", plainBody, ProvenanceOriginated, DestEBGP, true, stopDrain, true},
		{"stop/ibgp->ibgp reflected withheld", plainBody, ProvenanceIBGP, DestIBGP, false, stopDrain, true},
		{"stop/ebgp->rs-client withheld", plainBody, ProvenanceEBGP, DestRSClient, false, stopDrain, true},
		{"stop/orig->rs-client plain sent", plainBody, ProvenanceOriginated, DestRSClient, false, stopDrain, false},
		{"stop/ebgp->ibgp plain sent", plainBody, ProvenanceEBGP, DestIBGP, false, stopDrain, false},
		{"stop/ebgp->ibgp already tagged lp100 sent", alreadyTaggedBody, ProvenanceEBGP, DestIBGP, false, stopDrain, false},
		{"stop/ebgp->ibgp already tagged lp0 withheld", alreadyTaggedLP0Body, ProvenanceEBGP, DestIBGP, false, stopDrain, true},
		{"stop/ebgp->ibgp masked lp100 sent", plainBody, ProvenanceEBGP, DestIBGP, true, stopDrain, false},
		{"stop/ebgp->ibgp masked lp0 withheld", alreadyTaggedLP0Body, ProvenanceEBGP, DestIBGP, true, stopDrain, true},

		// Undrain (Replaced = drained).
		{"undrain/orig->ebgp plain sent to remove tag", plainBody, ProvenanceOriginated, DestEBGP, false, undrain, false},
		{"undrain/orig->ebgp already tagged withheld", alreadyTaggedBody, ProvenanceOriginated, DestEBGP, false, undrain, true},
		{"undrain/ibgp->ibgp reflected withheld", plainBody, ProvenanceIBGP, DestIBGP, false, undrain, true},
		{"undrain/ebgp->ibgp already tagged lp0 withheld", alreadyTaggedLP0Body, ProvenanceEBGP, DestIBGP, false, undrain, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := WithholdReplay(tc.body, tc.prov, tc.dest, tc.suppressStdComm, tc.scope)
			require.True(t, ok)
			assert.Equal(t, tc.wantWithhold, got)
		})
	}
}

// TestDrainVerdictZeroAlloc verifies that Judge, Growth, EvalChange,
// WithholdReplay, HasReachableNLRI, and Rewrite allocate zero bytes on the hot path.
//
// VALIDATES: Buffer-first zero-allocation contract (ai/rules/performance.md).
// PREVENTS: Per-route heap allocations in Session.writeUpdateBody.
func TestDrainVerdictZeroAlloc(t *testing.T) {
	originAttr := packTestAttr(attribute.FlagTransitive, attribute.AttrOrigin, []byte{0})
	asPathAttr := packTestAttr(attribute.FlagTransitive, attribute.AttrASPath, []byte{2, 1, 0, 0, 0xFD, 0xE9})
	lp100Attr := packTestAttr(attribute.FlagTransitive, attribute.AttrLocalPref, makeUint32Attr(100))
	commAttr := packTestAttr(attribute.FlagOptional|attribute.FlagTransitive, attribute.AttrCommunity, makeCommBytes(0xFDE90001))
	var attrs []byte
	attrs = append(attrs, originAttr...)
	attrs = append(attrs, asPathAttr...)
	attrs = append(attrs, lp100Attr...)
	attrs = append(attrs, commAttr...)
	src := buildTestUpdateBody(nil, attrs, []byte{24, 198, 51, 100})
	dst := make([]byte, len(src)+14)
	scope := Scope{Router: true, Epoch: Epoch{Counter: 1}}

	allocs := testing.AllocsPerRun(100, func() {
		act := Judge(ProvenanceEBGP, DestIBGP, false, scope)
		_, _ = HasReachableNLRI(src)
		_, _ = Growth(src, act)
		_, _ = EvalChange(src, act)
		_, _ = WithholdReplay(src, ProvenanceEBGP, DestIBGP, false, scope)
		_, _, _ = Rewrite(dst, src, act)
	})
	assert.Equal(t, float64(0), allocs)
}
