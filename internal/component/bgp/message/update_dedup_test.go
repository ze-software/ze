// Design: docs/architecture/wire/messages.md -- RFC 4271 Section 4.3 combined withdraw+announce deduplication on SplitCompliant.
// RFC: standards/rfc/short/rfc4271.md -- Section 4.3 UPDATE Message Handling (same-prefix withdraw+announce).
// Related: update_split.go -- Splitter.SplitCompliant, splitUpdateIPv4, splitUpdateWithMP.

package message

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestSplitCompliantSamePrefixAnnounceOnly proves that Splitter.SplitCompliant
// (used on cross-context relay in reactor/forward_body.go) treats a prefix
// named in both withdrawn routes and NLRI in the same UPDATE as announced only,
// emitting zero withdrawal chunk for the overlapping prefix across both IPv4
// unicast and MP_UNREACH/MP_REACH families while preserving distinct withdrawals.
func TestSplitCompliantSamePrefixAnnounceOnly(t *testing.T) {
	noAddPath := func(family.Family) bool { return false }
	baseAttrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xec, // AS_PATH = 65004
		0x40, 0x03, 0x04, 0xac, 0x1e, 0x00, 0x09, // NEXT_HOP = 172.30.0.9
	}

	t.Run("ipv4_same_prefix_emits_announce_only", func(t *testing.T) {
		p := []byte{24, 203, 0, 113} // 203.0.113.0/24
		u := &Update{
			WithdrawnRoutes: p,
			PathAttributes:  baseAttrs,
			NLRI:            p,
		}
		var chunks []*Update
		err := NewSplitter().SplitCompliant(u, MaxMsgLen, noAddPath, func(c *Update) error {
			chunks = append(chunks, &Update{
				WithdrawnRoutes: append([]byte(nil), c.WithdrawnRoutes...),
				PathAttributes:  append([]byte(nil), c.PathAttributes...),
				NLRI:            append([]byte(nil), c.NLRI...),
			})
			return nil
		})
		require.NoError(t, err)
		require.Len(t, chunks, 1, "overlapping withdrawal must be dropped leaving only the announcement")
		assert.Empty(t, chunks[0].WithdrawnRoutes)
		assert.Equal(t, p, chunks[0].NLRI)
	})

	t.Run("ipv4_distinct_withdrawn_kept_while_overlap_dropped", func(t *testing.T) {
		overlap := []byte{24, 203, 0, 113}
		distinct := []byte{24, 198, 51, 100}
		u := &Update{
			WithdrawnRoutes: append(append([]byte(nil), distinct...), overlap...),
			PathAttributes:  baseAttrs,
			NLRI:            overlap,
		}
		var chunks []*Update
		err := NewSplitter().SplitCompliant(u, MaxMsgLen, noAddPath, func(c *Update) error {
			chunks = append(chunks, &Update{
				WithdrawnRoutes: append([]byte(nil), c.WithdrawnRoutes...),
				PathAttributes:  append([]byte(nil), c.PathAttributes...),
				NLRI:            append([]byte(nil), c.NLRI...),
			})
			return nil
		})
		require.NoError(t, err)
		require.Len(t, chunks, 2)
		assert.Equal(t, distinct, chunks[0].WithdrawnRoutes)
		assert.Empty(t, chunks[0].NLRI)
		assert.Empty(t, chunks[1].WithdrawnRoutes)
		assert.Equal(t, overlap, chunks[1].NLRI)
	})

	t.Run("mp_ipv6_same_prefix_emits_announce_only_without_forged_eor", func(t *testing.T) {
		// MP_UNREACH (IPv6 unicast: 2001:db8::/32) + MP_REACH (IPv6 unicast: 2001:db8::/32)
		mpUnreach := []byte{
			0x80, 15, 8,
			0x00, 0x02, 0x01, // AFI=2, SAFI=1
			32, 0x20, 0x01, 0x0d, 0xb8, // 2001:db8::/32
		}
		mpReach := []byte{
			0x80, 14, 26,
			0x00, 0x02, 0x01, // AFI=2, SAFI=1
			16, 0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, // NH=2001:db8::1
			0,                          // reserved
			32, 0x20, 0x01, 0x0d, 0xb8, // 2001:db8::/32
		}
		attrs := make([]byte, 0, len(baseAttrs)+len(mpUnreach)+len(mpReach))
		attrs = append(attrs, baseAttrs[:13]...) // ORIGIN + AS_PATH
		attrs = append(attrs, mpUnreach...)
		attrs = append(attrs, mpReach...)

		u := &Update{PathAttributes: attrs}
		var chunks []*Update
		err := NewSplitter().SplitCompliant(u, MaxMsgLen, noAddPath, func(c *Update) error {
			chunks = append(chunks, &Update{
				WithdrawnRoutes: append([]byte(nil), c.WithdrawnRoutes...),
				PathAttributes:  append([]byte(nil), c.PathAttributes...),
				NLRI:            append([]byte(nil), c.NLRI...),
			})
			return nil
		})
		require.NoError(t, err)
		require.Len(t, chunks, 1, "fully overlapping MP_UNREACH must drop without emitting an empty EoR")
		assert.False(t, findMPAttribute(chunks[0].PathAttributes, 15).found)
		assert.True(t, findMPAttribute(chunks[0].PathAttributes, 14).found)
	})
}
