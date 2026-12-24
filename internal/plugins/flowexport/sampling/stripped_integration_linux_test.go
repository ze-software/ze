// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- from a psample message to a sampled_header
// Related: tc_linux.go -- SetupSampling, the filter that samples the frames
// Related: psample_linux.go -- PsampleReader, which reads what the kernel sampled
//
// VALIDATES: the sampled_header Ze exports for a frame Linux sampled, against
// the frame that was sent.
// PREVENTS: octets after the end of the frame in the exported header, and a
// sampler that installs on Linux and exports nothing.

//go:build integration && linux

// The external package lets this test import sflow, which imports flowexport,
// which imports sampling.
package sampling_test

import (
	"bytes"
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/flowexport"
	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
	"github.com/ze-software/ze/internal/plugins/flowexport/sflow"
	_ "github.com/ze-software/ze/internal/plugins/iface/netlink" // registers the kernel backend SetupSampling resolves names with
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	strippedLink      = "zesfs0"
	strippedEtherType = 0x88b5 // IEEE 802 Local Experimental EtherType 1
	strippedWait      = 5 * time.Second
)

// TestSampledHeaderHoldsTheFrameAndNothingAfterIt sends frames shorter than the
// sample size over a veth pair, samples each one with the filter SetupSampling
// installs, and encodes what PsampleReader returns.
//
// A veth pair carries no frame check sequence, so this does not show a NIC
// removing one. It shows the two halves Linux and Ze each own on the way out:
// Linux samples the frame as sent and adds no octet after it, and Ze's encoder
// copies that header and counts the four FCS octets as stripped.
//
// The group differs from the rate, so a rate read from the group's attribute
// fails. The rate is 1 because any other rate samples a frame only by chance.
func TestSampledHeaderHoldsTheFrameAndNothingAfterIt(t *testing.T) {
	const rate, group = 1, 9
	if !userns.Enter(t) {
		return
	}
	link, peer := strippedVeth(t)
	if err := iface.LoadBackend("kernel"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Error(err)
		}
	})
	if err := sampling.SetupSampling(strippedLink, rate, group, sampling.DefaultTruncSize); err != nil {
		t.Fatalf("install the sampler (requires cls_matchall and act_sample): %v", err)
	}
	samples := strippedSamples(t)
	collector, sender := strippedCollector(t)
	encoder := sflow.NewFlowEncoder(netip.MustParseAddr("10.0.0.1"), 1, time.Unix(1716000000, 0))

	// 61 octets need XDR padding in the record, which is not part of the header.
	for _, octets := range []uint32{60, 61} {
		frame := strippedFrame(link, peer, octets)
		strippedSend(t, peer, frame)
		sample := strippedAwait(t, samples)
		if sample.IfIndex != uint32(link.Attrs().Index) {
			t.Errorf("%d octets: sampled on ifindex %d, want %d", octets, sample.IfIndex, link.Attrs().Index)
		}
		// Checked on the sample, because the encoder exports whatever rate it is given.
		if sample.Rate != rate {
			t.Errorf("%d octets: sampled at rate %d, want %d", octets, sample.Rate, rate)
		}
		if err := encoder.EncodeFlowSample(flowexport.FlowSample{
			IfIndex: sample.IfIndex, Rate: sample.Rate, OrigSize: sample.OrigSize, Header: sample.Header,
		}, sender); err != nil {
			t.Fatal(err)
		}
		record := strippedRecord(t, collector)
		if !bytes.Equal(record.header, frame) {
			t.Errorf("%d octets: the sampled header is %x, want the frame %x", octets, record.header, frame)
		}
		if record.stripped != 4 {
			t.Errorf("%d octets: stripped = %d, want 4", octets, record.stripped)
		}
		if record.frameLength != octets+4 {
			t.Errorf("%d octets: frame_length = %d, want %d", octets, record.frameLength, octets+4)
		}
	}
}

// strippedVeth creates the pair and returns the end that is sampled, then the
// end the frames are sent on.
func strippedVeth(t *testing.T) (link, peer netlink.Link) {
	t.Helper()
	pair := &netlink.Veth{PeerName: strippedLink + "p"}
	pair.Name = strippedLink
	if err := netlink.LinkAdd(pair); err != nil {
		t.Fatalf("create the veth pair: %v", err)
	}
	t.Cleanup(func() { _ = netlink.LinkDel(pair) })
	ends := make([]netlink.Link, 0, 2)
	for _, name := range []string{strippedLink, pair.PeerName} {
		end, err := netlink.LinkByName(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := netlink.LinkSetUp(end); err != nil {
			t.Fatalf("bring %s up: %v", name, err)
		}
		ends = append(ends, end)
	}
	return ends[0], ends[1]
}

// strippedFrame builds an Ethernet frame of the given length. No payload octet
// is zero, so an octet added after the frame cannot pass for one of its own.
func strippedFrame(link, peer netlink.Link, octets uint32) []byte {
	frame := bytes.Repeat([]byte{0xa5}, int(octets))
	copy(frame[0:], link.Attrs().HardwareAddr)
	copy(frame[6:], peer.Attrs().HardwareAddr)
	binary.BigEndian.PutUint16(frame[12:], strippedEtherType)
	return frame
}

func strippedSend(t *testing.T, from netlink.Link, frame []byte) {
	t.Helper()
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("packet socket: %v", err)
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.Sendto(fd, frame, 0, &unix.SockaddrLinklayer{Ifindex: from.Attrs().Index}); err != nil {
		t.Fatalf("send a %d-octet frame: %v", len(frame), err)
	}
}

// strippedSamples reads the kernel's psample messages with Ze's reader until the
// test ends. PsampleReader.Read has no deadline, so one goroutine owns it, and
// closing the reader ends it.
func strippedSamples(t *testing.T) <-chan sampling.SampledPacket {
	t.Helper()
	reader, err := sampling.NewPsampleReader()
	if err != nil {
		t.Fatalf("join the psample group: %v", err)
	}
	samples := make(chan sampling.SampledPacket, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(samples)
		for {
			sample, err := reader.Read()
			if err != nil {
				t.Logf("the psample reader stopped: %v", err)
				return
			}
			select {
			case samples <- sample:
			case <-t.Context().Done():
				return
			}
		}
	}()
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
		<-done
	})
	return samples
}

// strippedAwait returns the next sample of a frame this test sent. The kernel
// also samples the IPv6 neighbor discovery the new link sends.
func strippedAwait(t *testing.T, samples <-chan sampling.SampledPacket) sampling.SampledPacket {
	t.Helper()
	deadline := time.After(strippedWait)
	for {
		select {
		case sample, open := <-samples:
			if !open {
				t.Fatal("Ze's psample reader could not read what the kernel sent")
			}
			if len(sample.Header) < 14 {
				continue
			}
			if binary.BigEndian.Uint16(sample.Header[12:]) == strippedEtherType {
				return sample
			}
		case <-deadline:
			t.Fatalf("no sample of the frame inside %s", strippedWait)
		}
	}
}

// strippedCollector opens a loopback UDP collector and a sender aimed at it.
func strippedCollector(t *testing.T) (net.PacketConn, *flowexport.Sender) {
	t.Helper()
	var config net.ListenConfig
	collector, err := config.ListenPacket(t.Context(), "udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = collector.Close() })
	address, ok := collector.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("a UDP collector has address type %T", collector.LocalAddr())
	}
	sender, err := flowexport.NewSender("127.0.0.1", address.Port, "auto", flowexport.DatagramSizeDefault)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sender.Close() })
	return collector, sender
}

// sampledHeader is what the test reads of one sampled_header record.
type sampledHeader struct {
	frameLength uint32
	stripped    uint32
	header      []byte
}

// strippedRecord reads one datagram and decodes its one sampled_header record.
// sFlow v5 Section 5 puts it after the datagram header, the sample's tag and
// length (8 octets) and the fixed fields of flow_sample_expanded (44): format,
// length, header_protocol, frame_length, stripped, then the header with its
// octet count in front.
func strippedRecord(t *testing.T, collector net.PacketConn) sampledHeader {
	t.Helper()
	const recordAt = sflow.HeaderSizeIPv4 + 8 + 44
	if err := collector.SetReadDeadline(time.Now().Add(strippedWait)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	n, _, err := collector.ReadFrom(buf)
	if err != nil {
		t.Fatalf("read the exported datagram: %v", err)
	}
	if n < recordAt+24 {
		t.Fatalf("the datagram is %d octets, too short for a sampled_header", n)
	}
	record := buf[recordAt:n]
	if format := binary.BigEndian.Uint32(record); format != sflow.DataFormatSampledHeader {
		t.Fatalf("flow record format = %d, want sampled_header", format)
	}
	octets := binary.BigEndian.Uint32(record[20:])
	if octets > uint32(len(record)-24) {
		t.Fatalf("the header counts %d octets and the record holds %d", octets, len(record)-24)
	}
	return sampledHeader{
		frameLength: binary.BigEndian.Uint32(record[12:]),
		stripped:    binary.BigEndian.Uint32(record[16:]),
		header:      record[24 : 24+octets],
	}
}
