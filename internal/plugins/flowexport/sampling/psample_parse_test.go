package sampling

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestParsePsampleMessage(t *testing.T) {
	// Build a synthetic netlink attribute payload matching psample format.
	// Netlink attributes: 4-byte header (len u16, type u16) + data, padded to 4 bytes.
	// The types are the kernel's numbers (include/uapi/linux/psample.h), never
	// Ze's constants: a wrong constant must fail here.
	var buf []byte

	// PSAMPLE_ATTR_IIFINDEX (type=0), in the four octets Ze also accepts. Linux
	// writes two: TestParsePsampleMessageAsLinuxWritesIt.
	buf = appendNLA(buf, 0, uint32ToBytes(42))

	// PSAMPLE_ATTR_ORIGSIZE (type=2, uint32)
	buf = appendNLA(buf, 2, uint32ToBytes(1500))

	// PSAMPLE_ATTR_SAMPLE_RATE (type=5, uint32)
	buf = appendNLA(buf, 5, uint32ToBytes(2048))

	// PSAMPLE_ATTR_DATA (type=6, variable bytes)
	header := []byte{0xDE, 0xAD, 0xBE, 0xEF, 0xCA, 0xFE}
	buf = appendNLA(buf, 6, header)

	pkt, err := parsePsampleMessage(buf)
	if err != nil {
		t.Fatalf("parsePsampleMessage: %v", err)
	}

	if pkt.IfIndex != 42 {
		t.Errorf("IfIndex = %d, want 42", pkt.IfIndex)
	}
	if pkt.OrigSize != 1500 {
		t.Errorf("OrigSize = %d, want 1500", pkt.OrigSize)
	}
	if pkt.Rate != 2048 {
		t.Errorf("Rate = %d, want 2048", pkt.Rate)
	}
	if len(pkt.Header) != len(header) {
		t.Fatalf("Header length = %d, want %d", len(pkt.Header), len(header))
	}
	for i := range header {
		if pkt.Header[i] != header[i] {
			t.Errorf("Header[%d] = %02x, want %02x", i, pkt.Header[i], header[i])
		}
	}
}

// VALIDATES: the message Linux 7.3 builds for a packet sampled at ingress
// (psample_sample_packet, net/psample/psample.c), with every attribute it
// writes, in its order, number and width, parses whole.
// PREVENTS: every sample being refused because Ze numbers or sizes an attribute
// differently, which left packet sampling installed and exporting nothing.
func TestParsePsampleMessageAsLinuxWritesIt(t *testing.T) {
	frame := []byte{0x02, 0, 0, 0, 0, 1, 0x02, 0, 0, 0, 0, 2, 0x88, 0xb5, 0xa5}

	buf := appendNLA(nil, 0, uint16ToBytes(0x0102))                          // IIFINDEX
	buf = appendNLA(buf, 5, uint32ToBytes(1024))                             // SAMPLE_RATE
	buf = appendNLA(buf, 2, uint32ToBytes(1514))                             // ORIGSIZE
	buf = appendNLA(buf, 3, uint32ToBytes(9))                                // SAMPLE_GROUP
	buf = appendNLA(buf, 4, uint32ToBytes(77))                               // GROUP_SEQ
	buf = appendNLA(buf, 13, binary.NativeEndian.AppendUint64(nil, 1<<60+5)) // TIMESTAMP
	buf = appendNLA(buf, 14, uint16ToBytes(0x88b5))                          // PROTO
	buf = appendNLA(buf, 6, frame)                                           // DATA

	pkt, err := parsePsampleMessage(buf)
	if err != nil {
		t.Fatalf("parsePsampleMessage: %v", err)
	}
	if pkt.IfIndex != 0x0102 {
		t.Errorf("IfIndex = %#x, want 0x102", pkt.IfIndex)
	}
	if pkt.Rate != 1024 {
		t.Errorf("Rate = %d, want 1024", pkt.Rate)
	}
	if pkt.OrigSize != 1514 {
		t.Errorf("OrigSize = %d, want 1514", pkt.OrigSize)
	}
	if !bytes.Equal(pkt.Header, frame) {
		t.Errorf("Header = % x, want % x", pkt.Header, frame)
	}
}

// VALIDATES: an ingress ifindex of a width that is no ifindex is an error.
// PREVENTS: a sample attributed to interface 0, or to a guessed one.
func TestParsePsampleMessageIfIndexBadWidth(t *testing.T) {
	for _, octets := range []int{0, 1, 3, 8} {
		buf := appendNLA(nil, 0, make([]byte, octets)) // PSAMPLE_ATTR_IIFINDEX
		if pkt, err := parsePsampleMessage(buf); err == nil {
			t.Errorf("an ifindex of %d octets parsed as %d, want an error", octets, pkt.IfIndex)
		}
	}
}

func TestParsePsampleMessageEmpty(t *testing.T) {
	pkt, err := parsePsampleMessage(nil)
	if err != nil {
		t.Fatalf("parsePsampleMessage(nil): %v", err)
	}
	if pkt.IfIndex != 0 || pkt.Rate != 0 || pkt.OrigSize != 0 || pkt.Header != nil {
		t.Errorf("expected zero SampledPacket, got %+v", pkt)
	}
}

func TestParsePsampleHeaderIsCopy(t *testing.T) {
	data := []byte{0x01, 0x02, 0x03, 0x04}
	buf := appendNLA(nil, 6, data) // PSAMPLE_ATTR_DATA

	pkt, err := parsePsampleMessage(buf)
	if err != nil {
		t.Fatalf("parsePsampleMessage: %v", err)
	}

	// Overwrite the buffer the decoder read; the parsed copy must not change.
	for i := range buf {
		buf[i] = 0xFF
	}
	if !bytes.Equal(pkt.Header, data) {
		t.Errorf("Header = % x, want % x: it shares the message's buffer", pkt.Header, data)
	}
}

// appendNLA appends a netlink attribute (NLA header + data + padding).
func appendNLA(buf []byte, attrType uint16, data []byte) []byte {
	nlaLen := 4 + len(data)
	padLen := (4 - nlaLen%4) % 4

	var hdr [4]byte
	binary.NativeEndian.PutUint16(hdr[0:], uint16(nlaLen))
	binary.NativeEndian.PutUint16(hdr[2:], attrType)

	buf = append(buf, hdr[:]...)
	buf = append(buf, data...)
	for range padLen {
		buf = append(buf, 0)
	}
	return buf
}

func uint16ToBytes(v uint16) []byte {
	return binary.NativeEndian.AppendUint16(nil, v)
}

func uint32ToBytes(v uint32) []byte {
	var b [4]byte
	binary.NativeEndian.PutUint32(b[:], v)
	return b[:]
}
