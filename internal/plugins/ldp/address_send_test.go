package ldp

import (
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/core/slogutil"
)

func TestEncodeAddressListRoundTrip(t *testing.T) {
	v4A := netip.MustParseAddr("10.255.0.2")
	v4B := netip.MustParseAddr("172.30.1.2")
	v6A := netip.MustParseAddr("fd00::2")
	v6B := netip.MustParseAddr("2001:db8::1")

	cases := []struct {
		name    string
		msgType uint16
		family  uint16
		addrs   []netip.Addr
		want    []netip.Addr
	}{
		{
			name:    "address ipv4 skips ipv6",
			msgType: MsgTypeAddress,
			family:  AFIIPv4,
			addrs:   []netip.Addr{v4A, v6A, v4B},
			want:    []netip.Addr{v4A, v4B},
		},
		{
			name:    "address withdraw ipv6 skips ipv4",
			msgType: MsgTypeAddressWithdraw,
			family:  AFIIPv6,
			addrs:   []netip.Addr{v6A, v4A, v6B},
			want:    []netip.Addr{v6A, v6B},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf [256]byte
			n := encodeAddressList(buf[:], tc.msgType, addressListMessage{
				MessageID: 42,
				Family:    tc.family,
				Addresses: tc.addrs,
			})
			hdr, err := decodeMessageHeader(buf[:n])
			if err != nil {
				t.Fatalf("decodeMessageHeader: %v", err)
			}
			if hdr.Type != tc.msgType {
				t.Fatalf("msg type = %#x, want %#x", hdr.Type, tc.msgType)
			}
			if int(hdr.Length)+ldpTLVHdrLen != n {
				t.Fatalf("msg length = %d + 4, want %d", hdr.Length, n)
			}
			if binary.BigEndian.Uint16(buf[ldpMsgHdrLen:ldpMsgHdrLen+2]) != TLVTypeAddressList {
				t.Fatalf("unexpected TLV type")
			}
			decoded, err := decodeAddressList(hdr.MessageID, buf[ldpMsgHdrLen:n])
			if err != nil {
				t.Fatalf("decodeAddressList: %v", err)
			}
			if decoded.Family != tc.family {
				t.Fatalf("family = %d, want %d", decoded.Family, tc.family)
			}
			if !slices.Equal(decoded.Addresses, tc.want) {
				t.Fatalf("addresses = %v, want %v", decoded.Addresses, tc.want)
			}
		})
	}
}

func TestLocalAddressesFiltersAndDeduplicates(t *testing.T) {
	lsr := netip.MustParseAddr("10.255.0.2")
	mappedLSR := netip.AddrFrom16(netip.MustParseAddr("::ffff:10.255.0.2").As16())
	loopback := netip.MustParseAddr("127.0.0.1")
	linkLocal := netip.MustParseAddr("fe80::1")
	unspec := netip.IPv4Unspecified()
	mcast := netip.MustParseAddr("224.0.0.2")

	got := localAddresses(lsr, mappedLSR, nil, slogutil.DiscardLogger())
	want := []netip.Addr{lsr}
	if !slices.Equal(got, want) {
		t.Fatalf("localAddresses(lsr, mapped) = %v, want %v", got, want)
	}

	for _, bad := range []netip.Addr{loopback, linkLocal, unspec, mcast} {
		if _, ok := advertisableAddr(bad); ok {
			t.Errorf("advertisableAddr(%s) = true, want false", bad)
		}
	}
	if clean, ok := advertisableAddr(mappedLSR); !ok || clean != lsr {
		t.Errorf("advertisableAddr(%s) = (%v, %v), want (%s, true)", mappedLSR, clean, ok, lsr)
	}
}

func TestFilterAddressesForPeer(t *testing.T) {
	v4A := netip.MustParseAddr("10.255.0.2")
	v4B := netip.MustParseAddr("172.30.1.2")
	v6A := netip.MustParseAddr("fd00::2")
	all := []netip.Addr{v4A, v6A, v4B}

	if got := filterAddressesForPeer(all, netip.MustParseAddr("10.0.0.2")); !slices.Equal(got, []netip.Addr{v4A, v4B}) {
		t.Errorf("IPv4 peer filter = %v, want [%s %s]", got, v4A, v4B)
	}
	if got := filterAddressesForPeer(all, netip.MustParseAddr("fd00::3")); !slices.Equal(got, []netip.Addr{v6A}) {
		t.Errorf("IPv6 peer filter = %v, want [%s]", got, v6A)
	}
	if got := filterAddressesForPeer(all, netip.Addr{}); !slices.Equal(got, all) {
		t.Errorf("invalid peer filter = %v, want %v", got, all)
	}
}

// TestRunSessionSendsAddressBeforeLabelMapping verifies that once an LDP
// session reaches operational, ze advertises its family-matched local addresses
// before advertising its local label mappings (RFC 5036 Section 2.7 / 3.5.5).
func TestRunSessionSendsAddressBeforeLabelMapping(t *testing.T) {
	local, remote := net.Pipe()
	defer func() { _ = local.Close() }()
	defer func() { _ = remote.Close() }()

	sess := rfcTestSession(local)
	v4A := netip.MustParseAddr("10.255.0.2")
	v4B := netip.MustParseAddr("172.30.1.2")
	v6Only := netip.MustParseAddr("fd00::2")
	sess.lib.SetLocalAddresses([]netip.Addr{v4A, v4B, v6Only})
	if _, err := sess.lib.EnsureLocal(netip.MustParsePrefix("10.255.0.2/32")); err != nil {
		t.Fatalf("EnsureLocal: %v", err)
	}

	stop := runSessionToOperational(t, sess, remote, 60)
	defer stop()

	_, addrHdr, addrBody := readLDPPDU(t, remote)
	if addrHdr.Type != MsgTypeAddress {
		t.Fatalf("first operational message = %#x, want MsgTypeAddress (%#x)", addrHdr.Type, MsgTypeAddress)
	}
	decoded, err := decodeAddressList(addrHdr.MessageID, addrBody)
	if err != nil {
		t.Fatalf("decodeAddressList: %v", err)
	}
	if decoded.Family != AFIIPv4 {
		t.Fatalf("address family = %d, want AFIIPv4 (%d)", decoded.Family, AFIIPv4)
	}
	if !slices.Equal(decoded.Addresses, []netip.Addr{v4A, v4B}) {
		t.Fatalf("advertised addresses = %v, want [%s %s]", decoded.Addresses, v4A, v4B)
	}

	_, labelHdr, _ := readLDPPDU(t, remote)
	if labelHdr.Type != MsgTypeLabelMapping {
		t.Fatalf("second operational message = %#x, want MsgTypeLabelMapping (%#x)", labelHdr.Type, MsgTypeLabelMapping)
	}
}
