// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- what a sampled_header says about the octets that are not in it

package sflow

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/flowexport"
)

// strippedRecord encodes one sample and answers the fields of its sampled_header
// record. sFlow v5 Section 5: format, length, header_protocol, frame_length,
// stripped, then the header with its octet count in front.
func strippedRecord(t *testing.T, sample flowexport.FlowSample) (protocol, frameLength, stripped uint32, header []byte) {
	t.Helper()
	pc, s := newLoopbackFlowTarget(t)
	defer func() { _ = pc.Close() }()
	defer func() { _ = s.Close() }()
	enc := NewFlowEncoder(testAgent, 1, time.Unix(1716000000, 0))
	record := encodeOne(t, enc, s, pc, sample).samples[0].data[44:]
	octets := binary.BigEndian.Uint32(record[20:])
	if octets > uint32(len(record)-24) {
		t.Fatalf("the header counts %d octets and the record holds %d", octets, len(record)-24)
	}
	return binary.BigEndian.Uint32(record[8:]), binary.BigEndian.Uint32(record[12:]),
		binary.BigEndian.Uint32(record[16:]), record[24 : 24+octets]
}

// strippedFrame is an Ethernet frame without its FCS. No octet is zero, so XDR
// padding cannot pass for one of them.
func strippedFrame(octets int) []byte {
	return bytes.Repeat([]byte{0xa5}, octets)
}

// RFC requirement: SFLOW-V5-x-35 positive -- for Ethernet frames of 60 and 61 octets, sampled without their FCS, the sampled_header counts the 4 FCS octets as stripped.
func TestSFlowV5FCSIsCountedAsStripped(t *testing.T) {
	for _, octets := range []int{60, 61} {
		_, _, stripped, _ := strippedRecord(t, flowexport.FlowSample{
			IfIndex: 3, Rate: 64, OrigSize: uint32(octets), Header: strippedFrame(octets),
		})
		if stripped != 4 {
			t.Errorf("%d octets: stripped = %d, want 4", octets, stripped)
		}
	}
}

// RFC requirement: SFLOW-V5-x-35 negative -- for Ethernet frames of 60 and 61 octets, sampled without their FCS, the sampled header is the frame and holds no octet after it, the XDR padding of the 61-octet frame included.
func TestSFlowV5HeaderHoldsNothingAfterTheFrame(t *testing.T) {
	for _, octets := range []int{60, 61} {
		frame := strippedFrame(octets)
		_, _, _, header := strippedRecord(t, flowexport.FlowSample{
			IfIndex: 3, Rate: 64, OrigSize: uint32(octets), Header: frame,
		})
		if !bytes.Equal(header, frame) {
			t.Errorf("%d octets: the sampled header is %x, want the frame %x", octets, header, frame)
		}
	}
}

// VALIDATES: a packet with no Ethernet header is exported under the
// header_protocol of its IP version, with its own length and nothing stripped.
// PREVENTS: an IP packet exported as Ethernet with an FCS it never had.
func TestSFlowV5BareIPPacketHasNoFCS(t *testing.T) {
	for _, tt := range []struct {
		name  string
		start flowexport.HeaderFormat
		want  uint32
	}{
		{name: "IPv4", start: flowexport.HeaderIPv4, want: 11},
		{name: "IPv6", start: flowexport.HeaderIPv6, want: 12},
	} {
		t.Run(tt.name, func(t *testing.T) {
			protocol, frameLength, stripped, _ := strippedRecord(t, flowexport.FlowSample{
				IfIndex: 3, Rate: 64, OrigSize: 84, Start: tt.start, Header: strippedFrame(84),
			})
			if protocol != tt.want {
				t.Errorf("header_protocol = %d, want %d", protocol, tt.want)
			}
			if frameLength != 84 {
				t.Errorf("frame_length = %d, want 84", frameLength)
			}
			if stripped != 0 {
				t.Errorf("stripped = %d, want 0", stripped)
			}
		})
	}
}

// VALIDATES: a header format sFlow has no number for is refused, and nothing is
// sent for it.
// PREVENTS: a sample exported under a guessed header_protocol.
func TestSFlowV5UnknownHeaderFormatIsRefused(t *testing.T) {
	pc, s := newLoopbackFlowTarget(t)
	defer func() { _ = pc.Close() }()
	defer func() { _ = s.Close() }()
	enc := NewFlowEncoder(testAgent, 1, time.Unix(1716000000, 0))
	if err := enc.EncodeFlowSample(flowexport.FlowSample{IfIndex: 3, Rate: 64, OrigSize: 60, Start: 99}, s); err == nil {
		t.Error("header format 99 is encoded, want an error")
	}
	if s.Sequence() != 0 {
		t.Errorf("datagram sequence = %d after a refused sample, want 0", s.Sequence())
	}
}

// VALIDATES: drops adds up the lost samples of its source, and sample_pool counts
// the packets each of them stood for, so that pool divided by exported and
// dropped samples is the sampling rate.
// PREVENTS: a sample_pool that shrinks the traffic estimate when samples are lost.
func TestSFlowV5LostSamplesReachDropsAndPool(t *testing.T) {
	pc, s := newLoopbackFlowTarget(t)
	defer func() { _ = pc.Close() }()
	defer func() { _ = s.Close() }()
	enc := NewFlowEncoder(testAgent, 1, time.Unix(1716000000, 0))
	for i, step := range []struct{ ifIndex, lost, wantPool, wantDrops uint32 }{
		{ifIndex: 3, lost: 0, wantPool: 100, wantDrops: 0},
		{ifIndex: 3, lost: 2, wantPool: 400, wantDrops: 2},
		{ifIndex: 4, lost: 0, wantPool: 100, wantDrops: 0},
		{ifIndex: 3, lost: 1, wantPool: 600, wantDrops: 3},
	} {
		data := encodeOne(t, enc, s, pc, flowexport.FlowSample{
			IfIndex: step.ifIndex, Rate: 100, OrigSize: 60, Lost: step.lost, Header: []byte{1},
		}).samples[0].data
		if pool := binary.BigEndian.Uint32(data[16:]); pool != step.wantPool {
			t.Errorf("sample %d: sample_pool = %d, want %d", i+1, pool, step.wantPool)
		}
		if drops := binary.BigEndian.Uint32(data[20:]); drops != step.wantDrops {
			t.Errorf("sample %d: drops = %d, want %d", i+1, drops, step.wantDrops)
		}
	}
}
