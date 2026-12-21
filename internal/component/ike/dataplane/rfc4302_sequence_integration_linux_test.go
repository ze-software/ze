//go:build linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the XFRM state Ze installs
// Related: xfrm_linux.go -- xfrmStateFromParams, OSeqMayWrap
// Related: rfc4301_sad_items_linux_test.go -- the same flag, read off the state Ze builds
// Related: rfc4106_iv_integration_linux_test.go -- the IV of each packet, on the same bench
//
// VALIDATES: the kernel stops sending on an SA Ze installed when the next
// packet would cycle the 32-bit sequence number.
// PREVENTS: an SA that keeps sending past its sequence space, which repeats a
// sequence number under AH and a nonce under a combined-mode cipher.
package dataplane

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

const (
	seqWireLink  = "zeseq0"
	seqWirePeer  = "zeseq0p"
	seqWireSPI   = 0x43020001
	seqWireReqID = 0x4302
	seqWirePort  = 4302
	seqWireWait  = 5 * time.Second

	seqWireLast = 0xffffffff // the last sequence number before the counter cycles
	seqWireStat = "XfrmOutStateSeqError"
)

var (
	seqWireLocal  = netip.MustParseAddr("fd00:4302::1")
	seqWireRemote = netip.MustParseAddr("fd00:4302::2")
)

// seqWire is one outbound transport mode SA over a veth pair, a UDP socket whose
// datagrams its policy protects, and a packet socket on the far end.
type seqWire struct {
	t        *testing.T
	proto    uint8
	udpFD    int
	packetFD int
}

// newSeqWire installs the SA and its policy through the XFRM backend. sa states
// the protocol and the algorithms; the bench fills in the rest. The caller MUST
// have entered userns.Enter.
func newSeqWire(t *testing.T, sa *SAParams) *seqWire {
	t.Helper()
	link := &netlink.Veth{PeerName: seqWirePeer}
	link.Name = seqWireLink
	if err := netlink.LinkAdd(link); err != nil {
		t.Fatalf("create the veth pair: %v", err)
	}
	t.Cleanup(func() { _ = netlink.LinkDel(link) })
	near, err := netlink.LinkByName(seqWireLink)
	if err != nil {
		t.Fatalf("look up %s: %v", seqWireLink, err)
	}
	far, err := netlink.LinkByName(seqWirePeer)
	if err != nil {
		t.Fatalf("look up %s: %v", seqWirePeer, err)
	}
	if err := os.WriteFile("/proc/sys/net/ipv6/conf/"+seqWirePeer+"/disable_ipv6", []byte("1"), 0o644); err != nil {
		t.Fatalf("silence the far end: %v", err)
	}
	for _, end := range []netlink.Link{near, far} {
		if err := netlink.LinkSetUp(end); err != nil {
			t.Fatalf("bring %s up: %v", end.Attrs().Name, err)
		}
	}
	address := &netlink.Addr{
		IPNet: &net.IPNet{IP: seqWireLocal.AsSlice(), Mask: net.CIDRMask(64, 128)},
		Flags: unix.IFA_F_NODAD,
	}
	if err := netlink.AddrAdd(near, address); err != nil {
		t.Fatalf("address %s: %v", seqWireLink, err)
	}
	if err := netlink.NeighSet(&netlink.Neigh{
		LinkIndex: near.Attrs().Index, Family: unix.AF_INET6, State: netlink.NUD_PERMANENT,
		IP: seqWireRemote.AsSlice(), HardwareAddr: far.Attrs().HardwareAddr,
	}); err != nil {
		t.Fatalf("pin the far end's neighbor entry: %v", err)
	}

	w := &seqWire{t: t, proto: sa.Proto}
	w.udpFD = w.openUDP()
	w.packetFD = w.openPacket(far.Attrs().Index)

	b := &xfrmBackend{}
	sa.SPI, sa.ReqID, sa.Mode, sa.Dir = seqWireSPI, seqWireReqID, ModeTransport, SADirOut
	sa.Src, sa.Dst = seqWireLocal.AsSlice(), seqWireRemote.AsSlice()
	if err := b.InstallSA(*sa); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	t.Cleanup(func() { _ = b.RemoveSA(sa.SPI, sa.Dst, sa.Proto) })
	policy := SPParams{
		Src: &net.IPNet{IP: sa.Src, Mask: net.CIDRMask(128, 128)},
		Dst: &net.IPNet{IP: sa.Dst, Mask: net.CIDRMask(128, 128)},
		Dir: SADirOut, Proto: sa.Proto, Mode: ModeTransport, ReqID: seqWireReqID,
		UpperProto: unix.IPPROTO_UDP,
	}
	if err := b.InstallPolicy(policy); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	t.Cleanup(func() { _ = b.RemovePolicyParams(policy) })
	return w
}

// openUDP binds the sender to the near address. The kernel makes a new IPv6
// address usable from a work item, so the bind is retried until it holds.
func (w *seqWire) openUDP() int {
	w.t.Helper()
	fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		w.t.Fatalf("UDP socket: %v", err)
	}
	w.t.Cleanup(func() { _ = unix.Close(fd) })
	deadline := time.Now().Add(seqWireWait)
	for {
		err := unix.Bind(fd, &unix.SockaddrInet6{Addr: seqWireLocal.As16(), Port: seqWirePort})
		if err == nil {
			return fd
		}
		if !errors.Is(err, unix.EADDRNOTAVAIL) {
			w.t.Fatalf("bind %s: %v", seqWireLocal, err)
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("%s is not usable after %s", seqWireLocal, seqWireWait)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (w *seqWire) openPacket(ifindex int) int {
	w.t.Helper()
	const order = uint16(unix.ETH_P_IPV6>>8 | (unix.ETH_P_IPV6&0xff)<<8)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, int(order))
	if err != nil {
		w.t.Fatalf("packet socket: %v", err)
	}
	w.t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Ifindex: ifindex, Protocol: order}); err != nil {
		w.t.Fatalf("bind the packet socket: %v", err)
	}
	return fd
}

// send hands one datagram to the kernel and returns its verdict.
func (w *seqWire) send(payload []byte) error {
	w.t.Helper()
	return unix.Sendto(w.udpFD, payload, 0, &unix.SockaddrInet6{Addr: seqWireRemote.As16(), Port: seqWirePort})
}

// next returns the IPsec header onward of the next protected packet on the wire.
func (w *seqWire) next() []byte {
	w.t.Helper()
	buf := make([]byte, 2048)
	deadline := time.Now().Add(seqWireWait)
	for time.Now().Before(deadline) {
		n, _, err := unix.Recvfrom(w.packetFD, buf, 0)
		if err == nil {
			// Ethernet (14) and IPv6 (40); the Next Header is at IPv6 offset 6.
			if n > 14+40 && buf[14+6] == w.proto {
				return buf[14+40 : n]
			}
			continue
		}
		if !errors.Is(err, unix.EAGAIN) {
			w.t.Fatalf("read the packet socket: %v", err)
		}
		poll := []unix.PollFd{{Fd: int32(w.packetFD), Events: unix.POLLIN}}
		if _, err := unix.Poll(poll, 20); err != nil && !errors.Is(err, unix.EINTR) {
			w.t.Fatalf("poll the packet socket: %v", err)
		}
	}
	w.t.Fatalf("no protected packet left inside %s", seqWireWait)
	return nil
}

// sendProtected sends one datagram and returns the packet that carried it.
func (w *seqWire) sendProtected(payload []byte) []byte {
	w.t.Helper()
	if err := w.send(payload); err != nil {
		w.t.Fatalf("send through the SA: %v", err)
	}
	return w.next()
}

// setSent moves the SA's outbound counter to last, as if that many packets had
// left. It touches the replay state alone (XFRM_MSG_NEWAE, struct
// xfrm_aevent_id), so every flag of the SA stays as Ze installed it.
func (w *seqWire) setSent(last uint32) {
	w.t.Helper()
	id := make([]byte, 48)
	copy(id[0:16], seqWireRemote.AsSlice())
	binary.BigEndian.PutUint32(id[16:20], seqWireSPI)
	binary.NativeEndian.PutUint16(id[20:22], unix.AF_INET6)
	id[22] = w.proto
	copy(id[24:40], seqWireLocal.AsSlice())
	binary.NativeEndian.PutUint32(id[44:48], seqWireReqID)
	replay := nl.NewRtAttr(nl.XFRMA_REPLAY_VAL, (&nl.XfrmReplayState{OSeq: last}).Serialize())

	req := nl.NewNetlinkRequest(nl.XFRM_MSG_NEWAE, unix.NLM_F_ACK|unix.NLM_F_REPLACE)
	req.AddRawData(append(id, replay.Serialize()...))
	if _, err := req.Execute(unix.NETLINK_XFRM, 0); err != nil {
		w.t.Fatalf("set the SA's outbound counter: %v", err)
	}
}

// requireRefused sends one datagram the kernel must not protect or send, and
// waits for the kernel to count it.
func (w *seqWire) requireRefused(payload []byte) {
	w.t.Helper()
	before := seqWireCount(w.t)
	err := w.send(payload)
	deadline := time.Now().Add(seqWireWait)
	for seqWireCount(w.t) == before {
		if time.Now().After(deadline) {
			w.t.Fatalf("%s did not rise after a send past the last sequence number (send answered %v)", seqWireStat, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func seqWireCount(t *testing.T) uint64 {
	t.Helper()
	raw, err := os.ReadFile("/proc/net/xfrm_stat")
	if err != nil {
		t.Fatalf("read the XFRM counters: %v", err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != seqWireStat {
			continue
		}
		count, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			t.Fatalf("parse %s: %v", seqWireStat, err)
		}
		return count
	}
	t.Fatalf("/proc/net/xfrm_stat carries no %s", seqWireStat)
	return 0
}

// TestAHSequenceNumberNeverCycles moves an AH SA's counter next to its end and
// sends across it.
func TestAHSequenceNumberNeverCycles(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC4302-3.3.2-1 positive -- on an AH SA Ze installed, the packet with Sequence Number 0xffffffff is sent and the next one, whose number would cycle to zero, is not sent and is counted as a sequence error
	// RFC requirement: RFC4302-3.3.2-1 negative -- the same SA sends again once its counter is moved back, so it was the counter that stopped it
	w := newSeqWire(t, &SAParams{
		Proto: ProtoAH, AuthAlgo: "sha256", AuthKey: bytes.Repeat([]byte{0x43}, 32),
	})
	sequence := func(packet []byte) uint32 { return binary.BigEndian.Uint32(packet[8:12]) }

	if got := sequence(w.sendProtected([]byte("first"))); got != 1 {
		t.Fatalf("first Sequence Number = %d, want 1", got)
	}
	w.setSent(seqWireLast - 1)
	if got := sequence(w.sendProtected([]byte("last"))); got != seqWireLast {
		t.Fatalf("Sequence Number = %#x, want %#x", got, uint32(seqWireLast))
	}
	w.requireRefused([]byte("would cycle"))

	// The packet socket is a queue, so a packet sent past the end would be the
	// next one read here.
	w.setSent(41)
	if got := sequence(w.sendProtected([]byte("alive"))); got != 42 {
		t.Fatalf("the next packet on the wire has Sequence Number %#x, want 42", got)
	}
}
