// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- from a packet Linux samples to the datagram a collector receives
// Related: sampling/sflow_v5_stripped_integration_linux_test.go -- the same path without the worker
//
// Each test runs the production worker over a real interface in a namespace of
// its own and reads what a UDP collector receives. The psample group is never the
// sampling rate, so a rate read from the group's attribute fails.

//go:build integration && linux

package flowexport_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"os"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/flowexport"
	"github.com/ze-software/ze/internal/plugins/flowexport/sflow"
	_ "github.com/ze-software/ze/internal/plugins/iface/netlink" // registers the kernel backend the worker resolves names with
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	samplingLinkName = "zesmp0"
	// psample carries only the 5000. No other interface can have that index: Linux can
	// create a tunnel interface of each kind (tunl0, gre0, sit0) in a new namespace,
	// which take the indexes below 10.
	samplingLinkIndex = 1<<16 + 5000
	samplingGroup     = 9
	samplingTrunc     = 128
	samplingEtherType = 0x88b5 // IEEE 802 Local Experimental EtherType 1
	samplingWait      = 5 * time.Second
)

// VALIDATES: a frame sent to a sampled interface reaches a UDP collector whole,
// with the configured rate and the interface's whole index, though Linux gives
// the worker only the low 16 bits of it.
// PREVENTS: a sampling configuration that installs, warns of nothing and exports
// nothing, or exports the traffic of another interface.
func TestSamplingWorkerExportsWhatLinuxSamples(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	peer := samplingVeth(t)
	collector := samplingStart(t)
	frame := samplingFrame(60)
	samplingSend(t, peer, frame)

	got := samplingAwait(t, collector, sflow.HeaderProtocolEthernet)
	if !bytes.Equal(got.header, frame) {
		t.Errorf("the sampled header is %x, want the frame %x", got.header, frame)
	}
	if got.rate != 1 {
		t.Errorf("sampling_rate = %d, want 1", got.rate)
	}
	if got.source != samplingLinkIndex {
		t.Errorf("source ifIndex = %d, want %d", got.source, samplingLinkIndex)
	}
	if got.input != samplingLinkIndex {
		t.Errorf("input ifIndex = %d, want %d", got.input, samplingLinkIndex)
	}
}

// VALIDATES: a frame longer than trunc-size is exported as its first trunc-size
// octets, with its whole length.
// PREVENTS: a collector that counts 128 octets for each large packet.
func TestSamplingWorkerExportsTheWholeLengthOfATruncatedFrame(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	peer := samplingVeth(t)
	collector := samplingStart(t)
	frame := samplingFrame(1000)
	samplingSend(t, peer, frame)

	got := samplingAwait(t, collector, sflow.HeaderProtocolEthernet)
	if !bytes.Equal(got.header, frame[:samplingTrunc]) {
		t.Errorf("the sampled header is %x, want the first %d octets of the frame", got.header, samplingTrunc)
	}
	if got.frameLength != 1004 {
		t.Errorf("frame_length = %d, want 1004", got.frameLength)
	}
}

// VALIDATES: Linux removes a VLAN tag before it samples the frame, so the tag is
// in neither the header nor the length a collector receives.
// PREVENTS: the guide saying otherwise, and a kernel that changes it unseen.
func TestSamplingWorkerExportsAVLANFrameWithoutItsTag(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	peer := samplingVeth(t)
	collector := samplingStart(t)
	untagged := samplingFrame(80)
	tagged := append(append(append([]byte{}, untagged[:12]...), 0x81, 0x00, 0x00, 0x2a), untagged[12:]...)
	samplingSend(t, peer, tagged)

	got := samplingAwait(t, collector, sflow.HeaderProtocolEthernet)
	if !bytes.Equal(got.header, untagged) {
		t.Errorf("the sampled header is %x, want the frame without its tag %x", got.header, untagged)
	}
	if got.frameLength != 84 {
		t.Errorf("frame_length = %d, want 84: 80 octets and the FCS, without the tag", got.frameLength)
	}
	if got.stripped != 4 {
		t.Errorf("stripped = %d, want 4: the FCS, without the tag", got.stripped)
	}
}

// VALIDATES: a packet from a tun interface, which has no Ethernet header, is
// exported as IPv4 or IPv6 with its own length and nothing stripped.
// PREVENTS: a collector that decodes the start of an IP packet as MAC addresses.
func TestSamplingWorkerExportsATunPacketAsIP(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	samplingBackend(t)
	if _, err := os.Stat("/dev/net/tun"); errors.Is(err, os.ErrNotExist) {
		t.Skip("this kernel has no tun driver")
	}
	tun := &netlink.Tuntap{
		Mode:       netlink.TUNTAP_MODE_TUN,
		Flags:      netlink.TUNTAP_MULTI_QUEUE_DEFAULTS,
		NonPersist: true,
		Queues:     1,
	}
	tun.Name = samplingLinkName
	if err := netlink.LinkAdd(tun); err != nil {
		t.Fatalf("create the tun interface: %v", err)
	}
	t.Cleanup(func() { _ = tun.Fds[0].Close() })
	link, err := netlink.LinkByName(samplingLinkName)
	if err != nil {
		t.Fatal(err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatal(err)
	}
	collector := samplingStart(t)

	ipv4 := bytes.Repeat([]byte{0xa5}, 61)
	copy(ipv4, []byte{0x45, 0, 0, 61, 0, 0, 0, 0, 64, 253, 0, 0, 192, 0, 2, 1, 192, 0, 2, 2})
	ipv6 := bytes.Repeat([]byte{0xa5}, 61)
	copy(ipv6, []byte{0x60, 0, 0, 0, 0, 21, 59, 64})
	for _, step := range []struct {
		packet   []byte
		protocol uint32
	}{
		{packet: ipv4, protocol: sflow.HeaderProtocolIPv4},
		{packet: ipv6, protocol: sflow.HeaderProtocolIPv6},
	} {
		if _, err := tun.Fds[0].Write(step.packet); err != nil {
			t.Fatalf("send a packet of header_protocol %d: %v", step.protocol, err)
		}
		got := samplingAwait(t, collector, step.protocol)
		if !bytes.Equal(got.header, step.packet) {
			t.Errorf("header_protocol %d: the sampled header is %x, want the packet %x", step.protocol, got.header, step.packet)
		}
		if got.frameLength != 61 {
			t.Errorf("header_protocol %d: frame_length = %d, want 61", step.protocol, got.frameLength)
		}
		if got.stripped != 0 {
			t.Errorf("header_protocol %d: stripped = %d, want 0", step.protocol, got.stripped)
		}
	}
}

// samplingBackend loads the kernel interface backend for the life of the test, and
// writes the plugin's warnings to the test's output, which a failed test prints.
func samplingBackend(t *testing.T) {
	t.Helper()
	previous := flowexport.SwapLogger(slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { flowexport.SwapLogger(previous) })
	if err := iface.LoadBackend("kernel"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Error(err)
		}
	})
}

// samplingVeth creates the interface that is sampled and answers the index of its
// peer, which the frames are sent on.
func samplingVeth(t *testing.T) int {
	t.Helper()
	samplingBackend(t)
	pair := &netlink.Veth{PeerName: samplingLinkName + "p"}
	pair.Name = samplingLinkName
	pair.Index = samplingLinkIndex
	if err := netlink.LinkAdd(pair); err != nil {
		t.Fatalf("create the veth pair: %v", err)
	}
	t.Cleanup(func() { _ = netlink.LinkDel(pair) })
	index := 0
	for _, name := range []string{samplingLinkName, pair.PeerName} {
		end, err := netlink.LinkByName(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := netlink.LinkSetUp(end); err != nil {
			t.Fatalf("bring %s up: %v", name, err)
		}
		index = end.Attrs().Index
	}
	return index
}

// samplingStart runs the worker over the test's interface with one sFlow
// collector, and answers the collector's socket. The worker listens to psample
// when it returns, so no sample is missed after it.
func samplingStart(t *testing.T) net.PacketConn {
	t.Helper()
	collector := exportProducerListener(t)
	address, ok := collector.LocalAddr().(*net.UDPAddr)
	if !ok {
		t.Fatalf("a UDP collector has address type %T", collector.LocalAddr())
	}
	exp := wiredExporter(t, collectorConfig(address.Port, "sflow"))
	exp.StartSampling([]flowexport.SamplingConfig{{
		Interface: samplingLinkName, Rate: 1, Group: samplingGroup, TruncSize: samplingTrunc,
	}})
	return collector
}

// samplingFrame builds an Ethernet frame of the given length. No payload octet is
// zero, so an octet added after the frame cannot pass for one of its own.
func samplingFrame(octets int) []byte {
	frame := bytes.Repeat([]byte{0xa5}, octets)
	copy(frame, []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 2, 0, 0, 0, 0, 1})
	binary.BigEndian.PutUint16(frame[12:], samplingEtherType)
	return frame
}

func samplingSend(t *testing.T, index int, frame []byte) {
	t.Helper()
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("packet socket: %v", err)
	}
	defer func() { _ = unix.Close(fd) }()
	if err := unix.Sendto(fd, frame, 0, &unix.SockaddrLinklayer{Ifindex: index}); err != nil {
		t.Fatalf("send a %d-octet frame: %v", len(frame), err)
	}
}

// samplingRecord is what the tests read of one flow sample.
type samplingRecord struct {
	source, rate          uint32
	input, output         uint32
	frameLength, stripped uint32
	header                []byte
}

// samplingAwait returns the next flow sample of a packet the test sent, exported
// under protocol. Linux also samples the IPv6 neighbor discovery a new Ethernet
// link sends, so an Ethernet sample counts only with the test's EtherType.
//
// sFlow v5 Section 5 puts the sample after the datagram header and its own tag
// and length. Its sampled_header record comes after the 44 octets of the fixed
// fields: format, length, header_protocol, frame_length, stripped, then the header
// with its octet count in front.
func samplingAwait(t *testing.T, collector net.PacketConn, protocol uint32) samplingRecord {
	t.Helper()
	const sampleAt, recordAt = sflow.HeaderSizeIPv4 + 8, sflow.HeaderSizeIPv4 + 8 + 44
	if err := collector.SetReadDeadline(time.Now().Add(samplingWait)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 2048)
	for {
		n, _, err := collector.ReadFrom(buf)
		if err != nil {
			t.Fatalf("the collector received no sample of header_protocol %d (requires cls_matchall, act_sample and psample): %v", protocol, err)
		}
		if n < recordAt+24 {
			t.Fatalf("the datagram is %d octets, too short for a sampled_header", n)
		}
		sample, record := buf[sampleAt:n], buf[recordAt:n]
		octets := binary.BigEndian.Uint32(record[20:])
		if octets > uint32(len(record)-24) {
			t.Fatalf("the header counts %d octets and the record holds %d", octets, len(record)-24)
		}
		header := record[24 : 24+octets]
		if binary.BigEndian.Uint32(record[8:]) != protocol {
			continue
		}
		if protocol == sflow.HeaderProtocolEthernet {
			if octets < 14 || binary.BigEndian.Uint16(header[12:]) != samplingEtherType {
				continue
			}
		}
		return samplingRecord{
			source:      binary.BigEndian.Uint32(sample[8:]),
			rate:        binary.BigEndian.Uint32(sample[12:]),
			input:       binary.BigEndian.Uint32(sample[28:]),
			output:      binary.BigEndian.Uint32(sample[36:]),
			frameLength: binary.BigEndian.Uint32(record[12:]),
			stripped:    binary.BigEndian.Uint32(record[16:]),
			header:      bytes.Clone(header),
		}
	}
}
