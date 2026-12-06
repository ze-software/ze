// VALIDATES: SplitWireUpdate / buildCombinedUpdates relays a prefix that
//            appears in both withdrawn and announced fields of the same UPDATE
//            as an announcement only across IPv4 unicast and MP families
//            (RFC 4271 Section 4.3, RFC 7606 Section 5.1), while keeping
//            distinct withdrawn prefixes intact.
// PREVENTS: relaying a same-UPDATE withdrawal ahead of the announcement and
//           flapping downstream peers withdraw-then-announce.

package wireu

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
)

// TestBuildCombinedUpdatesSamePrefixAnnounceOnly verifies same-prefix
// withdraw+announce deduplication across IPv4 unicast, IPv6 unicast, labeled
// unicast (RFC 8277 Compatibility field), and ADD-PATH path-ID isolation.
//
// VALIDATES: overlapping withdrawn prefixes are dropped so only the
// announcement is emitted; distinct withdrawn prefixes in the same UPDATE still
// emit withdrawals ahead of the announcement; ADD-PATH distinguishes different
// path IDs for the same prefix; and RFC 7606 single-field framing is preserved.
// PREVENTS: buildCombinedUpdates emitting a spurious withdrawal before the
// announcement or forging an empty MP_UNREACH EoR when all withdrawals drop.
func TestBuildCombinedUpdatesSamePrefixAnnounceOnly(t *testing.T) {
	t.Parallel()

	originAttr := []byte{0x40, 0x01, 0x01, 0x00} // ORIGIN = IGP

	t.Run("ipv4 unicast same prefix only", func(t *testing.T) {
		t.Parallel()

		p1 := []byte{0x18, 0xc0, 0x00, 0x02} // 192.0.2.0/24
		body := buildTestUpdatePayload(p1, originAttr, p1)
		wu := NewWireUpdate(body, 0)

		chunks, err := SplitWireUpdate(wu, 4096, nil)
		require.NoError(t, err)
		require.Len(t, chunks, 1, "only announcement UPDATE should be emitted")

		wd, err := chunks[0].Withdrawn()
		require.NoError(t, err)
		assert.Empty(t, wd, "duplicate withdrawal must be dropped")

		nlri, err := chunks[0].NLRI()
		require.NoError(t, err)
		assert.Equal(t, p1, nlri)
	})

	t.Run("ipv4 unicast mixed same and distinct withdrawn", func(t *testing.T) {
		t.Parallel()

		same := []byte{0x18, 0xc0, 0x00, 0x02}     // 192.0.2.0/24
		distinct := []byte{0x18, 0xc6, 0x33, 0x64} // 198.51.100.0/24
		withdrawn := append(append([]byte(nil), same...), distinct...)
		body := buildTestUpdatePayload(withdrawn, originAttr, same)
		wu := NewWireUpdate(body, 0)

		chunks, err := SplitWireUpdate(wu, 4096, nil)
		require.NoError(t, err)
		require.Len(t, chunks, 2, "distinct withdrawal + announcement expected")

		wd0, err := chunks[0].Withdrawn()
		require.NoError(t, err)
		assert.Equal(t, distinct, wd0, "only distinct prefix remains withdrawn")
		nlri0, err := chunks[0].NLRI()
		require.NoError(t, err)
		assert.Empty(t, nlri0)

		wd1, err := chunks[1].Withdrawn()
		require.NoError(t, err)
		assert.Empty(t, wd1)
		nlri1, err := chunks[1].NLRI()
		require.NoError(t, err)
		assert.Equal(t, same, nlri1)
	})

	t.Run("ipv6 mp same prefix only emits no mp_unreach", func(t *testing.T) {
		t.Parallel()

		p6 := []byte{0x40, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01, 0x00, 0x00} // 2001:db8:0:1::/64
		mpUnreach := buildMPUnreachIPv6(p6)
		mpReach := buildMPReachIPv6(p6)
		attrs := append(append(append([]byte(nil), originAttr...), mpUnreach...), mpReach...)
		wu := NewWireUpdate(buildTestUpdatePayload(nil, attrs, nil), 0)

		chunks, err := SplitWireUpdate(wu, 4096, nil)
		require.NoError(t, err)
		require.Len(t, chunks, 1, "all MP withdrawals overlapped; must emit announce only and no EoR")

		mpu, err := chunks[0].MPUnreach()
		require.NoError(t, err)
		assert.Nil(t, mpu, "must not emit MP_UNREACH or forge an End-of-RIB")

		mpr, err := chunks[0].MPReach()
		require.NoError(t, err)
		require.NotNil(t, mpr)
		assert.Equal(t, p6, mpr.NLRIBytes())
	})

	t.Run("ipv6 mp mixed same and distinct withdrawn", func(t *testing.T) {
		t.Parallel()

		same := []byte{0x40, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01, 0x00, 0x00}     // 2001:db8:0:1::/64
		distinct := []byte{0x40, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x02, 0x00, 0x00} // 2001:db8:0:2::/64
		mpUnreach := buildMPUnreachIPv6(append(append([]byte(nil), same...), distinct...))
		mpReach := buildMPReachIPv6(same)
		attrs := append(append(append([]byte(nil), originAttr...), mpUnreach...), mpReach...)
		wu := NewWireUpdate(buildTestUpdatePayload(nil, attrs, nil), 0)

		chunks, err := SplitWireUpdate(wu, 4096, nil)
		require.NoError(t, err)
		require.Len(t, chunks, 2, "distinct MP withdrawal + MP announcement expected")

		mpu0, err := chunks[0].MPUnreach()
		require.NoError(t, err)
		require.NotNil(t, mpu0)
		assert.Equal(t, distinct, mpu0.WithdrawnBytes(), "only distinct IPv6 prefix stays in MP_UNREACH")

		mpr1, err := chunks[1].MPReach()
		require.NoError(t, err)
		require.NotNil(t, mpr1)
		assert.Equal(t, same, mpr1.NLRIBytes())
	})

	t.Run("labeled ipv4 safi 4 compatibility withdraw deduplicated against labeled announce", func(t *testing.T) {
		t.Parallel()

		// RFC 8277 Section 2.4: withdraw carries 3-octet Compatibility field 0x800000;
		// announce carries label 100 (0x000641) for the same 192.0.2.0/24 prefix.
		wdNLRI := []byte{48, 0x80, 0x00, 0x00, 192, 0, 2}
		annNLRI := []byte{48, 0x00, 0x06, 0x41, 192, 0, 2}
		mpUnreach := buildMPAttribute(0x80, 15, []byte{0x00, 0x01, 0x04}, wdNLRI)
		mpReach := buildMPAttribute(0x80, 14, []byte{0x00, 0x01, 0x04, 0x04, 192, 0, 2, 1, 0x00}, annNLRI)
		attrs := append(append(append([]byte(nil), originAttr...), mpUnreach...), mpReach...)
		wu := NewWireUpdate(buildTestUpdatePayload(nil, attrs, nil), 0)

		chunks, err := SplitWireUpdate(wu, 4096, nil)
		require.NoError(t, err)
		require.Len(t, chunks, 1, "same labeled prefix must emit announce only")

		mpu, err := chunks[0].MPUnreach()
		require.NoError(t, err)
		assert.Nil(t, mpu)

		mpr, err := chunks[0].MPReach()
		require.NoError(t, err)
		require.NotNil(t, mpr)
		assert.Equal(t, annNLRI, mpr.NLRIBytes())
	})

	t.Run("add-path isolates distinct path IDs for same prefix", func(t *testing.T) {
		t.Parallel()

		addPathCtx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{
			family.IPv4Unicast: true,
		})

		path1 := []byte{0x00, 0x00, 0x00, 0x01, 0x18, 0xc0, 0x00, 0x02} // path-id 1, 192.0.2.0/24
		path2 := []byte{0x00, 0x00, 0x00, 0x02, 0x18, 0xc0, 0x00, 0x02} // path-id 2, 192.0.2.0/24
		withdrawn := append(append([]byte(nil), path1...), path2...)
		wu := NewWireUpdate(buildTestUpdatePayload(withdrawn, originAttr, path1), 0)

		chunks, err := SplitWireUpdate(wu, 4096, addPathCtx)
		require.NoError(t, err)
		require.Len(t, chunks, 2, "path-id 2 withdrawal survives while path-id 1 is announce-only")

		wd0, err := chunks[0].Withdrawn()
		require.NoError(t, err)
		assert.Equal(t, path2, wd0, "different path-id must still be withdrawn")

		nlri1, err := chunks[1].NLRI()
		require.NoError(t, err)
		assert.Equal(t, path1, nlri1)
	})
}

func buildMPUnreachIPv6(nlri []byte) []byte {
	return buildMPAttribute(0x80, 15, []byte{0x00, 0x02, 0x01}, nlri)
}

func buildMPReachIPv6(nlri []byte) []byte {
	fixed := []byte{
		0x00, 0x02, 0x01, 0x10,
		0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x01,
		0x00,
	}
	return buildMPAttribute(0x80, 14, fixed, nlri)
}
