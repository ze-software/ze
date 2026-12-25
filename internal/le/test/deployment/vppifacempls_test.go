// Design: docs/architecture/testing/interop.md -- real VPP MPLS LCP TAP and index-reuse proof

package testdeployment

import (
	"encoding/binary"
	"strings"
	"testing"
)

// VALIDATES: raw 0x8847 MPLS Ethernet frame construction, decoding, label-stack
// matching (including reserved and overflow label bounds), and strict
// new.sw_if_index == oldGoneTapIndex verification.
// PREVENTS: vacuous AC-5 runs that accept a different VPP sw_if_index or
// mis-decode MPLS labels.
func TestMPLSTAPReuseFrameAndIndexMatch(t *testing.T) {
	dst := [6]byte{0x02, 0xfe, 0x00, 0x00, 0x40, 0x01}
	src := [6]byte{0x02, 0xfe, 0x00, 0x00, 0x40, 0x02}
	tag := []byte("ze-mpls-unit-probe")

	for _, label := range []uint32{mplsLabelMin, 100, mplsTapLabel, mplsReuseInLabel, mplsLabelMax} {
		frame, err := buildMPLSFrame(dst, src, label, 64, [4]byte{10, 88, 4, 2}, [4]byte{10, 88, 1, 2}, tag)
		if err != nil {
			t.Fatalf("buildMPLSFrame(label=%d): %v", label, err)
		}
		decoded, err := decodeMPLSFrame(frame)
		if err != nil {
			t.Fatalf("decodeMPLSFrame(label=%d): %v", label, err)
		}
		if decoded.label != label || decoded.tc != 0 || !decoded.bos || decoded.ttl != 64 {
			t.Fatalf("decoded (label=%d, tc=%d, bos=%t, ttl=%d), want (%d, 0, true, 64)",
				decoded.label, decoded.tc, decoded.bos, decoded.ttl, label)
		}
		matched, err := matchMPLSFrame(frame, label, tag)
		if err != nil || !matched {
			t.Fatalf("matchMPLSFrame(label=%d) = (%t, %v), want (true, nil)", label, matched, err)
		}
		wrongLabel, err := matchMPLSFrame(frame, label+1, tag)
		if err != nil || wrongLabel {
			t.Fatalf("matchMPLSFrame matched wrong label: (%t, %v)", wrongLabel, err)
		}
		wrongTag, err := matchMPLSFrame(frame, label, []byte("other-tag"))
		if err != nil || wrongTag {
			t.Fatalf("matchMPLSFrame matched wrong payload tag: (%t, %v)", wrongTag, err)
		}
	}

	// Reject reserved labels (<= 15), 20-bit overflow (>= 1048576), and TTL 0.
	for _, badLabel := range []uint32{0, 1, 15, mplsLabelMax + 1} {
		if _, err := buildMPLSFrame(dst, src, badLabel, 64, [4]byte{10, 88, 4, 2}, [4]byte{10, 88, 1, 2}, tag); err == nil {
			t.Errorf("buildMPLSFrame accepted invalid label %d", badLabel)
		}
	}
	if _, err := buildMPLSFrame(dst, src, 100, 0, [4]byte{10, 88, 4, 2}, [4]byte{10, 88, 1, 2}, tag); err == nil {
		t.Error("buildMPLSFrame accepted TTL 0")
	}

	// Reject truncated (17-byte) and non-MPLS frames; accept 18-byte minimum.
	minMPLS := make([]byte, 18)
	binary.BigEndian.PutUint16(minMPLS[12:14], ethTypeMPLS)
	binary.BigEndian.PutUint32(minMPLS[14:18], 401<<12|1<<8|63)
	if decoded, err := decodeMPLSFrame(minMPLS); err != nil || decoded.label != 401 || !decoded.bos || decoded.ttl != 63 {
		t.Fatalf("18-byte minimum MPLS frame decoded as (%+v, %v)", decoded, err)
	}
	if _, err := decodeMPLSFrame(minMPLS[:17]); err == nil {
		t.Error("decodeMPLSFrame accepted 17-byte truncated frame")
	}
	nonMPLS := make([]byte, 64)
	binary.BigEndian.PutUint16(nonMPLS[12:14], ethTypeIPv4)
	if _, err := decodeMPLSFrame(nonMPLS); err == nil {
		t.Error("decodeMPLSFrame accepted non-MPLS EtherType 0x0800")
	}

	// Strict sw_if_index reuse verification.
	indexes := map[string]uint32{"host-veth-keep": 1, "host-veth-new": 4}
	if err := verifyReusedTAPIndex(indexes, "host-veth-new", 4); err != nil {
		t.Fatalf("verifyReusedTAPIndex rejected exact match: %v", err)
	}
	if err := verifyReusedTAPIndex(indexes, "host-veth-new", 3); err == nil {
		t.Error("verifyReusedTAPIndex accepted mismatched index 4 != 3")
	}
	if err := verifyReusedTAPIndex(indexes, "host-veth-missing", 4); err == nil {
		t.Error("verifyReusedTAPIndex accepted missing interface")
	}
	if err := verifyReusedTAPIndex(nil, "host-veth-new", 4); err == nil {
		t.Error("verifyReusedTAPIndex accepted empty interface map")
	}

	// Config stages cover keep0, gone0 address update, gone0 delete, and new0 add.
	s0 := mplsTapReuseConfig(mplsGoneAddrFirst, false)
	s1 := mplsTapReuseConfig(mplsGoneAddrSecond, false)
	s2 := mplsTapReuseConfig("", false)
	s3 := mplsTapReuseConfig("", true)
	for _, tc := range []struct {
		name, cfg, needle string
		want              bool
	}{
		{"stage 0 has keep0", s0, "ethernet keep0", true},
		{"stage 0 has gone0 initial addr", s0, mplsGoneAddrFirst, true},
		{"stage 1 has gone0 updated addr", s1, mplsGoneAddrSecond, true},
		{"stage 2 drops gone0", s2, "dummy gone0", false},
		{"stage 2 keeps keep0", s2, "ethernet keep0", true},
		{"stage 3 adds new0", s3, "ethernet new0", true},
		{"stage 3 keeps gone0 absent", s3, "dummy gone0", false},
	} {
		if got := strings.Contains(tc.cfg, tc.needle); got != tc.want {
			t.Errorf("%s: contains(%q) = %v, want %v", tc.name, tc.needle, got, tc.want)
		}
	}
}
