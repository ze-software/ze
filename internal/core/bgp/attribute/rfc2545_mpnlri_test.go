// Design: docs/architecture/wire/attributes.md -- MP_REACH_NLRI IPv6 next-hop length octet.
// RFC: standards/rfc/short/rfc2545.md -- Section 3 next-hop length values 16 and 32.
// Related: mpnlri.go -- MPReachNLRI.WriteTo, ValidateNextHops, CheckedWriteTo, ParseMPReachNLRI.
// Related: mpnexthop.go -- NextHopProfile.NextHopLen, AdmitsNextHopOctets, DecodeNextHops.

package attribute

import (
	"bytes"
	"errors"
	"net/netip"
	"strconv"
	"testing"

	"github.com/ze-software/ze/internal/core/bgp/wire"
)

const (
	rfc2545TestGlobalNextHop    = "2001:db8::1"
	rfc2545TestLinkLocalNextHop = "fe80::1"
)

// TestRFC2545WriteToNextHopLengthOctet checks that MPReachNLRI.WriteTo sets the
// Length of Next Hop Network Address octet to 16 for a global-only IPv6 next
// hop and to 32 when a link-local IPv6 next hop follows the global address.
//
// VALIDATES: MPReachNLRI.WriteTo writes 0x10 (16) for one global IPv6 address
// and 0x20 (32) for a global plus link-local IPv6 pair, matching Len and
// ParseMPReachNLRI round-trip at both zero and non-zero buffer offsets.
//
// PREVENTS: Encoding an IPv6 MP_REACH_NLRI attribute with a wrong next-hop
// length octet that desynchronizes the Reserved octet and NLRI boundary.
//
// RFC requirement: RFC2545-3-2 positive -- MPReachNLRI.WriteTo sets the Length of Next Hop Network Address octet to 16 (0x10) when only a global IPv6 address is present and 32 (0x20) when a link-local IPv6 address is also included, and MPNextHopProfile admits both widths (internal/core/bgp/attribute/mpnlri.go, MPReachNLRI.WriteTo).
func TestRFC2545WriteToNextHopLengthOctet(t *testing.T) {
	t.Parallel()

	global := netip.MustParseAddr(rfc2545TestGlobalNextHop)
	linkLocal := netip.MustParseAddr(rfc2545TestLinkLocalNextHop)
	nlri := []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x00, 0x00, 0x01}

	profile := MPNextHopProfile(AFIIPv6, SAFIUnicast)
	for _, wantWidth := range []int{16, 32} {
		if !profile.AdmitsNextHopOctets(wantWidth) {
			t.Errorf("MPNextHopProfile(IPv6, Unicast).AdmitsNextHopOctets(%d) = false, want true", wantWidth)
		}
	}

	tests := []struct {
		name     string
		hops     []netip.Addr
		off      int
		wantLen  byte
		wantHops []byte
	}{
		{
			name:     "global only at offset 0 writes length 16",
			hops:     []netip.Addr{global},
			off:      0,
			wantLen:  16,
			wantHops: global.AsSlice(),
		},
		{
			name:     "global plus link-local at offset 0 writes length 32",
			hops:     []netip.Addr{global, linkLocal},
			off:      0,
			wantLen:  32,
			wantHops: append(bytes.Clone(global.AsSlice()), linkLocal.AsSlice()...),
		},
		{
			name:     "global only at non-zero offset writes length 16",
			hops:     []netip.Addr{global},
			off:      7,
			wantLen:  16,
			wantHops: global.AsSlice(),
		},
		{
			name:     "global plus link-local at non-zero offset writes length 32",
			hops:     []netip.Addr{global, linkLocal},
			off:      7,
			wantLen:  32,
			wantHops: append(bytes.Clone(global.AsSlice()), linkLocal.AsSlice()...),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			attr := NewMPReachNLRI(AFIIPv6, SAFIUnicast, tt.hops, nlri)
			buf := make([]byte, tt.off+attr.Len()+16)
			written := attr.WriteTo(buf, tt.off)
			if written != attr.Len() {
				t.Fatalf("WriteTo() wrote %d octets, want Len() = %d", written, attr.Len())
			}

			encoded := buf[tt.off : tt.off+written]
			if encoded[3] != tt.wantLen {
				t.Fatalf("Length of Next Hop Network Address octet = %d (0x%02x), want %d (0x%02x)",
					encoded[3], encoded[3], tt.wantLen, tt.wantLen)
			}

			nhEnd := 4 + int(tt.wantLen)
			if !bytes.Equal(encoded[4:nhEnd], tt.wantHops) {
				t.Fatalf("Next Hop octets = %x, want %x", encoded[4:nhEnd], tt.wantHops)
			}
			if encoded[nhEnd] != 0x00 {
				t.Fatalf("Reserved octet at offset %d = 0x%02x, want 0x00", nhEnd, encoded[nhEnd])
			}
			if !bytes.Equal(encoded[nhEnd+1:], nlri) {
				t.Fatalf("NLRI octets = %x, want %x", encoded[nhEnd+1:], nlri)
			}

			parsed, err := ParseMPReachNLRI(encoded)
			if err != nil {
				t.Fatalf("ParseMPReachNLRI() error = %v", err)
			}
			if parsed.NextHops.Len() != len(tt.hops) {
				t.Fatalf("ParseMPReachNLRI() NextHops.Len() = %d, want %d", parsed.NextHops.Len(), len(tt.hops))
			}
			for i, wantAddr := range tt.hops {
				if parsed.NextHops.Slice()[i] != wantAddr {
					t.Errorf("ParseMPReachNLRI() NextHops[%d] = %v, want %v", i, parsed.NextHops.Slice()[i], wantAddr)
				}
			}
		})
	}
}

// TestRFC2545RejectsInvalidIPv6NextHopLengths checks that IPv6 unicast
// MP_REACH_NLRI encoding refuses unencodable next hops that would produce a
// zero length octet, that the IPv6 unicast profile admits no width other than
// 16 or 32, and that ParseMPReachNLRI rejects invalid IPv6 next-hop lengths.
//
// VALIDATES: CheckedWriteTo/ValidateNextHops refuses unset IPv6 next hops with
// ErrUnencodableNextHop, AdmitsNextHopOctets rejects every width outside
// {16, 32} (including boundaries 0, 4, 15, 17, 24, 31, 33, 48), and
// ParseMPReachNLRI rejects non-16/32 IPv6 next-hop lengths with
// ErrInvalidNextHopLen.
//
// PREVENTS: Emitting a 0-length IPv6 MP_REACH_NLRI next hop or accepting
// malformed IPv6 next-hop length octets outside {16, 32}.
//
// RFC requirement: RFC2545-3-2 negative -- MPReachNLRI.CheckedWriteTo refuses an unset IPv6 next hop via ValidateNextHops (preventing a 0 length octet), MPNextHopProfile(AFIIPv6, SAFIUnicast).AdmitsNextHopOctets rejects every width outside 16 and 32, and ParseMPReachNLRI rejects invalid IPv6 next-hop length octets with ErrInvalidNextHopLen (internal/core/bgp/attribute/mpnlri.go, MPReachNLRI.ValidateNextHops).
func TestRFC2545RejectsInvalidIPv6NextHopLengths(t *testing.T) {
	t.Parallel()

	global := netip.MustParseAddr(rfc2545TestGlobalNextHop)
	nlri := []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x00, 0x00, 0x01}

	for _, tc := range []struct {
		name string
		hops []netip.Addr
	}{
		{name: "single zero address", hops: []netip.Addr{{}}},
		{name: "global with zero second address", hops: []netip.Addr{global, {}}},
		{name: "zero first with valid second address", hops: []netip.Addr{{}, global}},
	} {
		t.Run("CheckedWriteTo/"+tc.name, func(t *testing.T) {
			t.Parallel()

			attr := NewMPReachNLRI(AFIIPv6, SAFIUnicast, tc.hops, nlri)
			buf := make([]byte, 128)
			written, err := attr.CheckedWriteTo(buf, 0)
			if !errors.Is(err, ErrUnencodableNextHop) {
				t.Fatalf("CheckedWriteTo() error = %v, want ErrUnencodableNextHop", err)
			}
			if written != 0 {
				t.Fatalf("CheckedWriteTo() wrote %d octets on error, want 0", written)
			}
		})
	}

	t.Run("CheckedWriteTo/short buffer", func(t *testing.T) {
		t.Parallel()

		attr := NewMPReachNLRI(AFIIPv6, SAFIUnicast, []netip.Addr{global}, nlri)
		buf := make([]byte, attr.Len()-1)
		written, err := attr.CheckedWriteTo(buf, 0)
		if !errors.Is(err, wire.ErrBufferTooSmall) {
			t.Fatalf("CheckedWriteTo() error = %v, want wire.ErrBufferTooSmall", err)
		}
		if written != 0 {
			t.Fatalf("CheckedWriteTo() wrote %d octets on short buffer, want 0", written)
		}
	})

	profile := MPNextHopProfile(AFIIPv6, SAFIUnicast)
	for _, invalidWidth := range []int{0, 4, 8, 12, 15, 17, 24, 31, 33, 48} {
		if profile.AdmitsNextHopOctets(invalidWidth) {
			t.Errorf("MPNextHopProfile(IPv6, Unicast).AdmitsNextHopOctets(%d) = true, want false", invalidWidth)
		}
	}

	for _, wireLen := range []byte{4, 8, 12, 24, 48} {
		t.Run("ParseMPReachNLRI/len-"+strconv.Itoa(int(wireLen)), func(t *testing.T) {
			t.Parallel()

			data := make([]byte, 0, 4+int(wireLen)+1+len(nlri))
			data = append(data, 0x00, 0x02, byte(SAFIUnicast), wireLen)
			data = append(data, make([]byte, wireLen)...)
			data = append(data, 0x00)
			data = append(data, nlri...)

			parsed, err := ParseMPReachNLRI(data)
			if !errors.Is(err, ErrInvalidNextHopLen) {
				t.Fatalf("ParseMPReachNLRI(nhLen=%d) error = %v, want ErrInvalidNextHopLen", wireLen, err)
			}
			if parsed != nil {
				t.Fatalf("ParseMPReachNLRI(nhLen=%d) returned %v, want nil", wireLen, parsed)
			}
		})
	}
}
