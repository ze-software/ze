package attrmatch

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// TestCommunityMembership proves WireContainsCommunity and
// WireAttrsContainCommunity evaluate RFC 1997 COMMUNITIES membership over
// empty, single-element, multi-element, and malformed payloads.
//
// VALIDATES: shared COMMUNITIES membership matching used by bgp-rib and
// bgp-adj-rib-in for `| limit community`.
// PREVENTS: duplicate community-matching code drifting between views or
// malformed lengths producing false matches.
func TestCommunityMembership(t *testing.T) {
	raw100, err := attribute.ParseCommunity("65000:100")
	require.NoError(t, err)
	raw200, err := attribute.ParseCommunity("65000:200")
	require.NoError(t, err)
	raw300, err := attribute.ParseCommunity("65000:300")
	require.NoError(t, err)
	comm100 := attribute.Community(raw100)
	comm200 := attribute.Community(raw200)
	comm300 := attribute.Community(raw300)

	encode := func(comms ...attribute.Community) []byte {
		buf := make([]byte, len(comms)*4)
		for i, c := range comms {
			binary.BigEndian.PutUint32(buf[i*4:], uint32(c))
		}
		return buf
	}

	t.Run("empty", func(t *testing.T) {
		require.False(t, WireContainsCommunity(nil, comm100))
		require.False(t, WireContainsCommunity([]byte{}, comm100))
		require.False(t, WireContainsCommunity(nil, attribute.Community(0)))
	})

	t.Run("single element", func(t *testing.T) {
		one := encode(comm100)
		require.True(t, WireContainsCommunity(one, comm100))
		require.False(t, WireContainsCommunity(one, comm200))

		noExport := encode(attribute.CommunityNoExport)
		require.True(t, WireContainsCommunity(noExport, attribute.CommunityNoExport))
		require.False(t, WireContainsCommunity(noExport, attribute.CommunityNoAdvertise))
	})

	t.Run("multi element", func(t *testing.T) {
		many := encode(comm100, attribute.CommunityLLGRStale, comm200)
		require.True(t, WireContainsCommunity(many, comm100))
		require.True(t, WireContainsCommunity(many, attribute.CommunityLLGRStale))
		require.True(t, WireContainsCommunity(many, comm200))
		require.False(t, WireContainsCommunity(many, comm300))
	})

	t.Run("malformed length", func(t *testing.T) {
		require.False(t, WireContainsCommunity([]byte{0xFF}, attribute.CommunityNoExport))
		require.False(t, WireContainsCommunity([]byte{0xFF, 0xFF, 0xFF}, attribute.CommunityNoExport))
		trailing := append(encode(comm100), 0x00)
		require.False(t, WireContainsCommunity(trailing, comm100))
	})

	t.Run("wire path attributes block", func(t *testing.T) {
		// ORIGIN(igp) + COMMUNITIES(65000:100, 65000:200)
		val := encode(comm100, comm200)
		attrs := make([]byte, 0, 4+3+len(val))
		attrs = append(attrs,
			0x40, byte(attribute.AttrOrigin), 1, byte(attribute.OriginIGP),
			0xC0, byte(attribute.AttrCommunity), byte(len(val)),
		)
		attrs = append(attrs, val...)

		require.True(t, WireAttrsContainCommunity(attrs, comm100))
		require.True(t, WireAttrsContainCommunity(attrs, comm200))
		require.False(t, WireAttrsContainCommunity(attrs, comm300))

		// Path attributes without COMMUNITIES match nothing.
		noCommAttrs := []byte{0x40, byte(attribute.AttrOrigin), 1, byte(attribute.OriginIGP)}
		require.False(t, WireAttrsContainCommunity(noCommAttrs, comm100))
		require.False(t, WireAttrsContainCommunity(nil, comm100))
	})
}

// TestOriginMatch proves ParseOrigin, MatchOrigin, MatchOriginWire, and
// WireAttrsMatchOrigin match each RFC 4271 ORIGIN word and ensure a path
// carrying no ORIGIN matches no value (including OriginIGP, whose wire byte is
// zero).
//
// VALIDATES: Spec 5 AC-11 and Spec 11 C-4 ORIGIN matching for igp, egp, and
// incomplete, case-insensitive word parsing, and absent-ORIGIN non-matching.
// PREVENTS: a missing ORIGIN attribute falsely matching `| limit origin igp`
// because attribute.OriginIGP has numeric value 0.
func TestOriginMatch(t *testing.T) {
	t.Run("parse origin words", func(t *testing.T) {
		cases := []struct {
			word string
			want attribute.Origin
			ok   bool
		}{
			{"igp", attribute.OriginIGP, true},
			{"egp", attribute.OriginEGP, true},
			{"incomplete", attribute.OriginIncomplete, true},
			{"IGP", attribute.OriginIGP, true},
			{"Egp", attribute.OriginEGP, true},
			{"INCOMPLETE", attribute.OriginIncomplete, true},
			{"", 0, false},
			{"?", 0, false},
			{"unknown", 0, false},
			{" igp", 0, false},
		}
		for _, tc := range cases {
			got, ok := ParseOrigin(tc.word)
			require.Equal(t, tc.ok, ok, "word=%q", tc.word)
			require.Equal(t, tc.want, got, "word=%q", tc.word)
		}
	})

	t.Run("present origins", func(t *testing.T) {
		all := []attribute.Origin{
			attribute.OriginIGP,
			attribute.OriginEGP,
			attribute.OriginIncomplete,
		}
		for _, pathOrigin := range all {
			for _, targetOrigin := range all {
				want := pathOrigin == targetOrigin
				require.Equal(t, want, MatchOrigin(pathOrigin, true, targetOrigin))
				require.Equal(t, want, MatchOriginWire([]byte{byte(pathOrigin)}, targetOrigin))

				wireAttrs := []byte{0x40, byte(attribute.AttrOrigin), 1, byte(pathOrigin)}
				require.Equal(t, want, WireAttrsMatchOrigin(wireAttrs, targetOrigin))
			}
		}
	})

	t.Run("missing origin matches no value", func(t *testing.T) {
		// OriginIGP is 0, so a path with present=false and zero value MUST NOT match igp.
		for _, target := range []attribute.Origin{
			attribute.OriginIGP,
			attribute.OriginEGP,
			attribute.OriginIncomplete,
		} {
			require.False(t, MatchOrigin(attribute.OriginIGP, false, target))
			require.False(t, MatchOrigin(attribute.OriginEGP, false, target))
			require.False(t, MatchOrigin(attribute.OriginIncomplete, false, target))
			require.False(t, MatchOriginWire(nil, target))
			require.False(t, MatchOriginWire([]byte{}, target))
			require.False(t, WireAttrsMatchOrigin(nil, target))

			// Path attributes carrying only AS_PATH (no ORIGIN).
			asPathOnly := []byte{0x40, byte(attribute.AttrASPath), 6, 2, 1, 0, 0, 0xFD, 0xE9}
			require.False(t, WireAttrsMatchOrigin(asPathOnly, target))
		}
	})

	t.Run("invalid origin wire values match no value", func(t *testing.T) {
		for _, target := range []attribute.Origin{
			attribute.OriginIGP,
			attribute.OriginEGP,
			attribute.OriginIncomplete,
			attribute.Origin(3),
		} {
			require.False(t, MatchOrigin(attribute.Origin(3), true, target))
			require.False(t, MatchOriginWire([]byte{3}, target))
			require.False(t, MatchOriginWire([]byte{0xFF}, target))
			require.False(t, MatchOriginWire([]byte{0, 0}, target))
		}
	})
}
