package packet

import (
	"net/netip"
	"testing"
)

// referenceChecksum is an independent, straight-line RFC 1071 implementation
// used to cross-check the package's folded-32-bit variant (R-3). It must agree
// with checksum16 on every input, including odd-length data.
func referenceChecksum(data []byte, initial uint32) uint16 {
	sum := initial
	for i := 0; i+1 < len(data); i += 2 {
		sum += uint32(data[i])<<8 | uint32(data[i+1])
	}
	if len(data)%2 == 1 {
		sum += uint32(data[len(data)-1]) << 8
	}
	for sum > 0xFFFF {
		sum = (sum & 0xFFFF) + (sum >> 16)
	}
	return ^uint16(sum)
}

// VALIDATES: the package RFC 1071 sum/fold/complement agrees with an independent
// reference on even- and odd-length inputs, and that summing a packet including
// its own correct checksum folds to 0xFFFF (the rx verification invariant).
// PREVENTS: carry-fold bugs and odd-byte-padding bugs (R-3).
//
// RFC requirement: RFC1071-1-2 positive -- checksum16's 16-bit one's-complement sum with end-around carry matches an independent straight-line RFC 1071 reference on even- and odd-length inputs (onesComplementSum + fold, checksum.go:19-38).
func TestChecksumRFC1071(t *testing.T) {
	inputs := [][]byte{
		{},
		{0x00},
		{0xFF},
		{0x12, 0x34},
		{0x12, 0x34, 0x56},
		{0xDE, 0xAD, 0xBE, 0xEF, 0x01},
		mustHex(t, goldenV2Hex),
		mustHex(t, goldenV3v4Hex),
	}
	for i, in := range inputs {
		got := checksum16(in, 0)
		want := referenceChecksum(in, 0)
		if got != want {
			t.Fatalf("case %d: checksum16=%#04x, reference=%#04x", i, got, want)
		}
		// Summing data plus its own complement folds to all-ones. The checksum
		// field must sit on a 16-bit boundary (as it does in a real VRRP
		// message: even length, checksum at byte 6), so pad an odd input with
		// the same implicit zero byte the checksum computation used.
		full := append([]byte{}, in...)
		if len(full)%2 == 1 {
			full = append(full, 0)
		}
		full = append(full, byte(got>>8), byte(got))
		if !verifyChecksumSum(full, 0) {
			t.Fatalf("case %d: verify of data+checksum did not fold to 0xFFFF", i)
		}
	}
}

// VALIDATES: FillChecksum backfills the message-only sum for v2, the RFC 5798
// IPv4 pseudo-header sum for v3/IPv4 in rfc5798-compatible mode (the form
// keepalived requires), and the RFC 8200 pseudo-header sum for v3/IPv6,
// matching the golden vectors.
// PREVENTS: the compatible mode losing its pseudo-header, the v6 pseudo-header
// being dropped, or a pseudo-header leaking into v2.
// RFC requirement: RFC5798-5.2.8-1 positive -- FillChecksum computes the RFC 5798 Section 5.2.8 form for BOTH address families -- the v3v4 case pins the IPv4 pseudo-header sum 0xDEFB and the v3v6 case the RFC 2460 / RFC 8200 pseudo-header sum, each with next header 112 and the checksum field zeroed (FillChecksum checksum.go:86, pseudoSumV4 checksum.go, pseudoSumV6 checksum.go:55).
func TestFillChecksumFamilies(t *testing.T) {
	cases := []struct {
		name   string
		golden string
		src    string
		dst    netip.Addr
		maxLen int
		mode   ChecksumMode
	}{
		{"v2", goldenV2Hex, "192.0.2.251", MulticastV4, MaxLenV2, ChecksumRFC9568},
		// v3/IPv4 in rfc5798-compatible mode is the pseudo-header form (G2c);
		// 0xDEFB is its sum for src 192.0.2.251 -> dst 224.0.0.18.
		{"v3v4", goldenV3v4CompatHex, "192.0.2.251", MulticastV4, MaxLenV3v4, ChecksumRFC5798Compatible},
		{"v3v6", goldenV3v6Hex, "fe80::c8", MulticastV6, MaxLenV3v6, ChecksumRFC9568},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := mustHex(t, tc.golden)
			buf := make([]byte, tc.maxLen)
			copy(buf, want)
			buf[6], buf[7] = 0, 0 // clear checksum then recompute
			FillChecksum(buf, 0, len(want), addr(t, tc.src), tc.dst, tc.mode)
			if buf[6] != want[6] || buf[7] != want[7] {
				t.Fatalf("checksum: got %02x%02x, want %02x%02x", buf[6], buf[7], want[6], want[7])
			}
		})
	}
}

// VALIDATES: VerifyAlternateChecksum detects IPv4 VRRPv3 advertisements signed
// with the opposite checksum mode (RFC 9568 message-only vs RFC 5798
// pseudo-header) in both directions, while rejecting corrupted checksums, v2
// packets, and IPv6 packets.
// PREVENTS: silent split-brain between RFC 9568 and RFC 5798 peers, or false
// positives on unrelated checksum errors.
func TestVerifyAlternateChecksum(t *testing.T) {
	metaV4 := RxMeta{
		TTL:    255,
		Src:    addr(t, "192.0.2.251"),
		Dst:    MulticastV4,
		Family: V4,
	}

	rfc9568Bytes := mustHex(t, goldenV3v4Hex)
	rfc5798Bytes := mustHex(t, goldenV3v4CompatHex)

	if alt, ok := VerifyAlternateChecksum(rfc5798Bytes, metaV4, ChecksumRFC9568); !ok || alt != ChecksumRFC5798Compatible {
		t.Fatalf("rfc9568 receiving rfc5798: got (%v, %v), want (%v, true)", alt, ok, ChecksumRFC5798Compatible)
	}
	if alt, ok := VerifyAlternateChecksum(rfc9568Bytes, metaV4, ChecksumRFC5798Compatible); !ok || alt != ChecksumRFC9568 {
		t.Fatalf("rfc5798 receiving rfc9568: got (%v, %v), want (%v, true)", alt, ok, ChecksumRFC9568)
	}

	// Truly corrupted checksum verifies under neither mode.
	corrupt := append([]byte(nil), rfc9568Bytes...)
	corrupt[6] ^= 0x55
	if alt, ok := VerifyAlternateChecksum(corrupt, metaV4, ChecksumRFC9568); ok {
		t.Fatalf("corrupted packet falsely verified under %v", alt)
	}
	if alt, ok := VerifyAlternateChecksum(corrupt, metaV4, ChecksumRFC5798Compatible); ok {
		t.Fatalf("corrupted packet falsely verified under %v", alt)
	}

	// Off-link packet (TTL != 255) must not trigger alternate-mode detection (GTSM).
	offLink := metaV4
	offLink.TTL = 254
	if alt, ok := VerifyAlternateChecksum(rfc5798Bytes, offLink, ChecksumRFC9568); ok {
		t.Fatalf("off-link TTL=254 packet falsely verified under %v", alt)
	}

	// Trailing garbage / count mismatch must not trigger alternate-mode detection.
	padded := append(append([]byte(nil), rfc5798Bytes...), 0x00, 0x00)
	FillChecksum(padded, 0, len(padded), metaV4.Src, metaV4.Dst, ChecksumRFC5798Compatible)
	if alt, ok := VerifyAlternateChecksum(padded, metaV4, ChecksumRFC9568); ok {
		t.Fatalf("length-mismatched packet falsely verified under %v", alt)
	}

	zeroCount := append([]byte(nil), rfc5798Bytes[:HeaderLen]...)
	zeroCount[3] = 0
	FillChecksum(zeroCount, 0, len(zeroCount), metaV4.Src, metaV4.Dst, ChecksumRFC5798Compatible)
	if alt, ok := VerifyAlternateChecksum(zeroCount, metaV4, ChecksumRFC9568); ok {
		t.Fatalf("count=0 packet falsely verified under %v", alt)
	}

	// VRRPv2 and IPv6 never trigger alternate-mode detection.
	if _, ok := VerifyAlternateChecksum(mustHex(t, goldenV2Hex), metaV4, ChecksumRFC9568); ok {
		t.Fatal("v2 packet must not match VerifyAlternateChecksum")
	}
	metaV6 := RxMeta{
		TTL:    255,
		Src:    addr(t, "fe80::c8"),
		Dst:    MulticastV6,
		Family: V6,
	}
	if _, ok := VerifyAlternateChecksum(mustHex(t, goldenV3v6Hex), metaV6, ChecksumRFC9568); ok {
		t.Fatal("IPv6 packet must not match VerifyAlternateChecksum")
	}
}
