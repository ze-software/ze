// Design: docs/architecture/testing/interop.md -- real VPP VLAN QoS reload proof

package testdeployment

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

// A retained key 5 must differ from the replacement row; malformed CLI output
// can never stand in for an empty map.
func TestVLANQoSRowRequiresCompleteReadback(t *testing.T) {
	values := strings.Split(strings.Repeat("0,", 255)+"0", ",")
	values[3], values[5] = "3", "5"
	initial := " Map-ID:7\n vlan:[" + strings.Join(values, ",") + "]\n"
	row, err := qosVLANRow(initial)
	if err != nil {
		t.Fatal(err)
	}
	if row[3] != 3 || row[5] != 5 {
		t.Fatalf("wrong installed row: %v", row)
	}
	values[5] = "0"
	replaced := " vlan:[" + strings.Join(values, ",") + "]\n"
	changed, err := qosVLANRow(replaced)
	if err != nil {
		t.Fatal(err)
	}
	if changed == row {
		t.Fatal("stale key 5 indistinguishable from replacement")
	}
	var expected [256]byte
	expected[3] = 3
	if changed != expected {
		t.Fatal("replacement contains an unexpected mapping")
	}
	for _, bad := range []string{"", "unknown input", "vlan:[0,3]", "vlan:" + strings.Join(values, ","), initial + initial, strings.Replace(initial, "3,", "256,", 1)} {
		if _, err := qosVLANRow(bad); err == nil {
			t.Errorf("accepted malformed row %q", bad)
		}
	}
}

// A missing or ambiguous interface cannot prove mark removal, and an unrelated
// source's mark cannot prove that VLAN rewriting is installed.
func TestVLANQoSInterfaceAndMarkReadback(t *testing.T) {
	name, index, err := qosVLANInterface("Name Idx State\nloop2.100 7 up\nloop2 6 up\n")
	if err != nil {
		t.Fatal(err)
	}
	if name != "loop2.100" || index != 7 {
		t.Fatalf("got %s/%d", name, index)
	}
	for _, bad := range []string{"", "loop2 6 up", "loop2.100 nope up", "loop2.100 7 up\nloop3.100 8 up"} {
		if _, _, err := qosVLANInterface(bad); err == nil {
			t.Errorf("accepted interface table %q", bad)
		}
	}
	if !qosVLANMarked(" loop2.100:\n  vlan: map:0\n", name) {
		t.Fatal("valid VLAN mark rejected")
	}
	for _, bad := range []string{"", "unknown input", "loop3.100:\n vlan: map:0", "loop2.100:\n ip: map:0", "loop2.100:\n vlan: map:unknown", "loop2.100:\n vlan: map:1"} {
		if qosVLANMarked(bad, name) {
			t.Errorf("accepted wrong mark %q", bad)
		}
	}
}

// Only the VLAN's own record proves the arriving priority is read: another
// source, another interface or no output at all does not.
func TestVLANQoSRecordReadback(t *testing.T) {
	if !qosVLANRecorded(" loop2.100:\n  vlan\n", "loop2.100") {
		t.Fatal("valid VLAN record rejected")
	}
	for _, bad := range []string{"", "unknown input", "loop3.100:\n vlan", "loop2.100:\n ip", "loop2.100:\n ip\n vlan"} {
		if qosVLANRecorded(bad, "loop2.100") {
			t.Errorf("accepted wrong record %q", bad)
		}
	}
}

// The external row and internal mark must describe the same sole allocation.
func TestVLANQoSRequiresTheOnlyMap(t *testing.T) {
	if err := qosOnlyMap(" Map-ID:7\n vlan:[0]\n", 7); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "Map-ID:8", "Map-ID:7\nMap-ID:8", "Map-ID:7\nMap-ID:7", "Map-ID:unknown"} {
		if err := qosOnlyMap(bad, 7); err == nil {
			t.Errorf("accepted ambiguous map binding %q", bad)
		}
	}
}

// VALIDATES: raw 802.1Q Ethernet frame construction and decoding over all eight
// PCP values (0..7), valid and invalid VID boundaries (0, 1, 100, 200, 4094,
// 4095), untagged frames, minimum/truncated frame lengths (17 vs 18 octets),
// and PACKET_AUXDATA VLAN tag reconstruction.
// PREVENTS: TCI bit-shift errors or tcpdump text parsing hiding wire PCP bugs.
func TestVLANQoSWireFrameDecodeAndBuild(t *testing.T) {
	dst := [6]byte{0x02, 0xfe, 0x00, 0x00, 0x10, 0x01}
	src := [6]byte{0x02, 0xfe, 0x00, 0x00, 0x10, 0x02}
	tag := []byte("ze-vlan-qos-unit")

	for pcp := range uint8(8) {
		for _, vid := range []uint16{1, 100, 200, 4094} {
			frame, err := buildVLANQoSFrame(dst, src, vid, pcp, [4]byte{10, 100, 0, 2}, [4]byte{10, 200, 0, 2}, tag)
			if err != nil {
				t.Fatalf("buildVLANQoSFrame(vid=%d, pcp=%d): %v", vid, pcp, err)
			}
			gotPCP, gotDEI, gotVID, gotInner, err := decodeVLAN8021Q(frame)
			if err != nil {
				t.Fatalf("decodeVLAN8021Q(vid=%d, pcp=%d): %v", vid, pcp, err)
			}
			if gotPCP != pcp || gotDEI != 0 || gotVID != vid || gotInner != ethTypeIPv4 {
				t.Fatalf("decoded (pcp=%d, dei=%d, vid=%d, inner=0x%04x), want (%d, 0, %d, 0x%04x)",
					gotPCP, gotDEI, gotVID, gotInner, pcp, vid, ethTypeIPv4)
			}
			if !bytes.Contains(frame, tag) {
				t.Fatalf("built frame does not carry payload tag %q", tag)
			}
		}
	}

	// Exact 18-byte minimum valid 802.1Q frame passes; 17-byte truncated frame fails.
	minFrame := make([]byte, 18)
	binary.BigEndian.PutUint16(minFrame[12:14], ethType8021Q)
	binary.BigEndian.PutUint16(minFrame[14:16], uint16(3)<<13|200)
	binary.BigEndian.PutUint16(minFrame[16:18], ethTypeIPv4)
	if pcp, _, vid, inner, err := decodeVLAN8021Q(minFrame); err != nil || pcp != 3 || vid != 200 || inner != ethTypeIPv4 {
		t.Fatalf("18-byte minimum frame decoded as (%d, %d, 0x%04x, %v), want (3, 200, 0x0800, nil)", pcp, vid, inner, err)
	}
	if _, _, _, _, err := decodeVLAN8021Q(minFrame[:17]); err == nil {
		t.Error("accepted 17-byte truncated 802.1Q frame")
	}

	// Reject untagged frames (0x0800 at offset 12) and invalid VIDs (0, 4095).
	untagged := make([]byte, 64)
	binary.BigEndian.PutUint16(untagged[12:14], ethTypeIPv4)
	if _, _, _, _, err := decodeVLAN8021Q(untagged); err == nil {
		t.Error("accepted untagged IPv4 frame as 802.1Q")
	}
	for _, badVID := range []uint16{0, 4095} {
		if _, err := buildVLANQoSFrame(dst, src, badVID, 5, [4]byte{10, 1, 0, 2}, [4]byte{10, 2, 0, 2}, tag); err == nil {
			t.Errorf("buildVLANQoSFrame accepted invalid VID %d", badVID)
		}
		bad := make([]byte, 18)
		binary.BigEndian.PutUint16(bad[12:14], ethType8021Q)
		binary.BigEndian.PutUint16(bad[14:16], uint16(5)<<13|badVID)
		if _, _, _, _, err := decodeVLAN8021Q(bad); err == nil {
			t.Errorf("decodeVLAN8021Q accepted invalid VID %d", badVID)
		}
	}
	if _, err := buildVLANQoSFrame(dst, src, 100, 8, [4]byte{10, 1, 0, 2}, [4]byte{10, 2, 0, 2}, tag); err == nil {
		t.Error("buildVLANQoSFrame accepted invalid PCP 8")
	}

	// Reconstructing an auxdata-offloaded VLAN tag restores raw 802.1Q bytes.
	reconstructed := reconstructAuxVLANFrame(untagged, ethType8021Q, uint16(3)<<13|200)
	pcp, _, vid, inner, err := decodeVLAN8021Q(reconstructed)
	if err != nil || pcp != 3 || vid != 200 || inner != ethTypeIPv4 {
		t.Fatalf("reconstructAuxVLANFrame produced (%d, %d, 0x%04x, %v), want (3, 200, 0x0800, nil)", pcp, vid, inner, err)
	}
	// Already-tagged frames are not double-tagged.
	again := reconstructAuxVLANFrame(reconstructed, ethType8021Q, uint16(3)<<13|200)
	if len(again) != len(reconstructed) {
		t.Fatalf("reconstructAuxVLANFrame double-tagged frame: len %d, want %d", len(again), len(reconstructed))
	}
}
