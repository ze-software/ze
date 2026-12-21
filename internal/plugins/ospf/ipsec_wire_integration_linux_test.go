//go:build linux

// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- the kernel state the RFC 4552 installer writes
// Related: ipsec_install.go -- buildIPsecSA, buildIPsecPolicies, the state under test
// Related: rfc4302_ipsec_pmtu_integration_linux_test.go -- pmtuLink, the veth pair, and xfrmStat
// Related: rfc4302_ah_unknown_spi_linux_test.go -- ahProbeAwaitLocalRoute
//
// The bench the RFC 4302, RFC 4552, RFC 4301 and RFC 5340 wire tests share.
// Ze's installer programs one end of a veth pair. The other end is a packet
// socket: the test reads what the kernel sends there, and writes the packets a
// neighbor would send. The test builds and checks AH and ESP with its own code,
// from the RFC text, so the kernel is never compared with itself.
package ospf

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // HMAC-SHA-1-96 is an AH algorithm Ze installs (RFC 2404)
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"hash"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

const (
	wirePeerLink = "zepmtu0p" // the far end of the pair pmtuLink creates
	wireName     = "ipsec-wire"
	wireSPI      = 0x4552d1

	// wireWait bounds every wait for the kernel. A veth answers in milliseconds.
	wireWait = 5 * time.Second

	wireIPv6Octets = 40
	wireEthOctets  = 14

	// wireAHFixed is the AH header up to the ICV (RFC 4302 Section 2).
	wireAHFixed = 12

	wireSentClass = 0xc0 // the traffic class the bench's socket sends with
	wireSentHops  = 7    // the hop limit the bench's socket sends with

	// The /proc/net/xfrm_stat counter each refusal advances.
	wireStatUnprotected = "XfrmInTmplMismatch"
	wireStatForged      = "XfrmInStateProtoError"
	wireStatReplayed    = "XfrmInStateSeqError"
	wireStatNoSA        = "XfrmInNoStates"
)

var (
	wireZe    = netip.MustParseAddr("fe80::1") // the address pmtuLink gives Ze's end
	wirePeer  = netip.MustParseAddr("fe80::2")
	wireGroup = ospfv3transport.AllSPFRouters
)

// wireAuth is one integrity algorithm: its hash and the ICV length in octets
// (RFC 2404 for SHA-1, RFC 4868 Section 2.3 for SHA-2).
type wireAuth struct {
	hash func() hash.Hash
	icv  int
}

var wireAuths = map[string]wireAuth{
	ipsecAuthSHA1:   {hash: sha1.New, icv: 12},
	ipsecAuthSHA256: {hash: sha256.New, icv: 16},
	ipsecAuthSHA384: {hash: sha512.New384, icv: 24},
	ipsecAuthSHA512: {hash: sha512.New, icv: 32},
}

// wireSA is the neighbor's half of one manual SA.
type wireSA struct {
	ah      bool
	spi     uint32
	auth    wireAuth
	authKey []byte
	encKey  []byte // AES-CBC key, nil for ESP with NULL encryption
}

func wireSAFrom(c ipsecInterfaceConfig) wireSA {
	return wireSA{
		ah: c.Protocol == ipsecProtoAH, spi: c.SPI, auth: wireAuths[c.AuthAlgo],
		authKey: c.authKeyBytes(), encKey: c.encKeyBytes(),
	}
}

// wireHeader is the IPv6 base header of a packet the neighbor sends.
type wireHeader struct {
	src, dst    netip.Addr
	class, hops uint8
	flow        uint32
}

func wireTo(dst netip.Addr) wireHeader {
	return wireHeader{src: wirePeer, dst: dst, hops: 1}
}

// wireIPv6 builds an IPv6 packet (RFC 8200 Section 3).
func wireIPv6(h wireHeader, next uint8, payload []byte) []byte {
	packet := make([]byte, wireIPv6Octets, wireIPv6Octets+len(payload))
	binary.BigEndian.PutUint32(packet[0:4], 6<<28|uint32(h.class)<<20|h.flow&0xfffff)
	binary.BigEndian.PutUint16(packet[4:6], uint16(len(payload)))
	packet[6], packet[7] = next, h.hops
	copy(packet[8:24], h.src.AsSlice())
	copy(packet[24:40], h.dst.AsSlice())
	return append(packet, payload...)
}

func (s wireSA) mac(data []byte) []byte {
	h := hmac.New(s.auth.hash, s.authKey)
	h.Write(data)
	return h.Sum(nil)[:s.auth.icv]
}

// ahICV computes the ICV of the packet whose AH header starts at offset ah.
//
// RFC 4302 Section 3.3.3.1: "If a field may be modified during transit, the value of the field is
// set to zero for purposes of the ICV computation."
// Section 3.3.3.1.2.1 lists the IPv6 fields: DSCP, ECN, Flow Label and Hop Limit.
func (s wireSA) ahICV(packet []byte, ah int) []byte {
	input := bytes.Clone(packet)
	input[0], input[1], input[2], input[3] = 0x60, 0, 0, 0
	input[7] = 0
	clear(input[ah+wireAHFixed : ah+wireAHFixed+s.auth.icv])
	return s.mac(input)
}

// protect builds the packet a neighbor holding this SA sends for payload.
func (s wireSA) protect(t *testing.T, h wireHeader, seq uint32, payload []byte) []byte {
	t.Helper()
	if s.ah {
		return s.protectAH(h, seq, payload)
	}
	return s.protectESP(t, h, seq, payload)
}

func (s wireSA) protectAH(h wireHeader, seq uint32, payload []byte) []byte {
	octets := (wireAHFixed + s.auth.icv + 7) &^ 7
	body := make([]byte, octets, octets+len(payload))
	body[0], body[1] = ospfv3transport.Protocol, uint8(octets/4-2)
	binary.BigEndian.PutUint32(body[4:8], s.spi)
	binary.BigEndian.PutUint32(body[8:12], seq)
	packet := wireIPv6(h, unix.IPPROTO_AH, append(body, payload...))
	copy(packet[wireIPv6Octets+wireAHFixed:], s.ahICV(packet, wireIPv6Octets))
	return packet
}

func (s wireSA) protectESP(t *testing.T, h wireHeader, seq uint32, payload []byte) []byte {
	t.Helper()
	align := 4
	if s.encKey != nil {
		align = aes.BlockSize
	}
	plain := bytes.Clone(payload)
	pad := (align - (len(payload)+2)%align) % align
	for i := range pad {
		plain = append(plain, byte(i+1))
	}
	plain = append(plain, byte(pad), ospfv3transport.Protocol)

	body := make([]byte, 8, 8+aes.BlockSize+len(plain)+s.auth.icv)
	binary.BigEndian.PutUint32(body[0:4], s.spi)
	binary.BigEndian.PutUint32(body[4:8], seq)
	if s.encKey != nil {
		block, err := aes.NewCipher(s.encKey)
		if err != nil {
			t.Fatalf("AES key of the neighbor's SA: %v", err)
		}
		iv := bytes.Repeat([]byte{0x5c}, aes.BlockSize)
		body = append(body, iv...)
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(plain, plain)
	}
	body = append(body, plain...)
	body = append(body, s.mac(body)...)
	return wireIPv6(h, unix.IPPROTO_ESP, body)
}

// wirePayload is a 52-octet upper-layer payload a test recognizes by its tag.
func wirePayload(tag string) []byte {
	payload := make([]byte, 52)
	copy(payload, tag)
	return payload
}

// ipsecWire is the installed interface and the two sockets around it.
type ipsecWire struct {
	t         *testing.T
	inst      *ipsecInstaller
	zeIndex   int
	zeMAC     net.HardwareAddr
	peerMAC   net.HardwareAddr
	peerIndex int
	packetFD  int // the neighbor: a packet socket on the peer end
	ospfFD    int // the OSPF speaker: a raw proto-89 socket on Ze's end

	refused    [][]byte // payloads that MUST never reach ospfFD
	accepted   int      // payloads that reached ospfFD
	icmpErrors int      // ICMPv6 errors Ze's end sent
}

// newIPsecWire builds the pair and has Ze's installer protect its near end with
// spec. The caller MUST have entered userns.Enter and called requireXFRM.
func newIPsecWire(t *testing.T, spec ipsecInterfaceConfig) *ipsecWire {
	t.Helper()
	w, name := newWireEnds(t)
	w.inst = newIPsecInstaller(nil, nil)
	w.ospfFD = w.openOSPFSocket(name)

	w.inst.setTransportSource(func(string) (netip.Addr, int, bool) { return wireZe, w.zeIndex, true })
	w.inst.setSocketProtector(func(_ string, want dataplane.SocketIPsec) error {
		return dataplane.RequireSocketIPsec(wireSocket(w.ospfFD), want)
	})
	w.inst.setConfig([]interfaceConfig{{Name: wireName, IPsec: &spec}})
	w.up()
	t.Cleanup(func() {
		w.inst.onInterfaceDown(w.zeIndex, wireName)
		w.inst.Close()
	})
	return w
}

// wireSocket is a socket the bench opened itself, as the installer's socket protector
// takes it. The bench never reads or writes through it.
type wireSocket int

func (s wireSocket) Control(f func(fd uintptr)) error { f(uintptr(s)); return nil }
func (wireSocket) Read(func(fd uintptr) bool) error   { return errors.ErrUnsupported }
func (wireSocket) Write(func(fd uintptr) bool) error  { return errors.ErrUnsupported }

// newWireEnds builds the pair and the neighbor's packet socket, with no OSPF socket and
// no installer, and returns the name of Ze's end.
func newWireEnds(t *testing.T) (*ipsecWire, string) {
	t.Helper()
	pmtuLink(t)
	ze, err := netlink.LinkByIndex(pmtuIfIndex)
	if err != nil {
		t.Fatalf("look up Ze's end: %v", err)
	}
	peer, err := netlink.LinkByName(wirePeerLink)
	if err != nil {
		t.Fatalf("look up the peer end: %v", err)
	}
	// Both ends share the namespace. The peer end is the test's own, so the
	// kernel must not answer on it.
	if err := os.WriteFile("/proc/sys/net/ipv6/conf/"+wirePeerLink+"/disable_ipv6", []byte("1"), 0o644); err != nil {
		t.Fatalf("silence the peer end: %v", err)
	}
	w := &ipsecWire{
		t:       t,
		zeIndex: pmtuIfIndex, zeMAC: ze.Attrs().HardwareAddr,
		peerMAC: peer.Attrs().HardwareAddr, peerIndex: peer.Attrs().Index,
	}
	ahProbeAwaitLocalRoute(t, w.zeIndex, wireZe)
	w.packetFD = w.openPacketSocket()
	return w, ze.Attrs().Name
}

// up has the installer write the interface's states and policies.
func (w *ipsecWire) up() {
	w.t.Helper()
	w.inst.onInterfaceUp(w.zeIndex, wireName)
	if _, ok := w.inst.status(wireName); !ok {
		w.t.Fatal("the installer recorded no IPsec state; the kernel refused the install")
	}
}

func (w *ipsecWire) openPacketSocket() int {
	w.t.Helper()
	const order = uint16(unix.ETH_P_IPV6>>8 | (unix.ETH_P_IPV6&0xff)<<8)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, int(order))
	if err != nil {
		w.t.Fatalf("packet socket on the peer end: %v", err)
	}
	w.t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Ifindex: w.peerIndex, Protocol: order}); err != nil {
		w.t.Fatalf("bind the packet socket to the peer end: %v", err)
	}
	return fd
}

func (w *ipsecWire) openOSPFSocket(device string) int {
	w.t.Helper()
	fd, err := unix.Socket(unix.AF_INET6, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, int(ospfv3transport.Protocol))
	if err != nil {
		w.t.Fatalf("raw OSPF socket on Ze's end: %v", err)
	}
	w.t.Cleanup(func() { _ = unix.Close(fd) })
	if err := unix.BindToDevice(fd, device); err != nil {
		w.t.Fatalf("bind the OSPF socket to %s: %v", device, err)
	}
	for _, option := range []struct {
		name  string
		opt   int
		value int
	}{
		{"IPV6_MULTICAST_IF", unix.IPV6_MULTICAST_IF, w.zeIndex},
		{"IPV6_MULTICAST_LOOP", unix.IPV6_MULTICAST_LOOP, 0},
		{"IPV6_MULTICAST_HOPS", unix.IPV6_MULTICAST_HOPS, wireSentHops},
		{"IPV6_TCLASS", unix.IPV6_TCLASS, wireSentClass},
	} {
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, option.opt, option.value); err != nil {
			w.t.Fatalf("%s on the OSPF socket: %v", option.name, err)
		}
	}
	for _, group := range []netip.Addr{ospfv3transport.AllSPFRouters, ospfv3transport.AllDRouters} {
		mreq := &unix.IPv6Mreq{Multiaddr: group.As16(), Interface: uint32(w.zeIndex)}
		if err := unix.SetsockoptIPv6Mreq(fd, unix.IPPROTO_IPV6, unix.IPV6_JOIN_GROUP, mreq); err != nil {
			w.t.Fatalf("join %s: %v", group, err)
		}
	}
	return fd
}

// send has the kernel send payload to AllSPFRouters through the installed state.
func (w *ipsecWire) send(payload []byte) {
	w.t.Helper()
	to := &unix.SockaddrInet6{Addr: wireGroup.As16(), ZoneId: uint32(w.zeIndex)}
	if err := unix.Sendto(w.ospfFD, payload, 0, to); err != nil {
		w.t.Fatalf("send an OSPF datagram through the installed state: %v", err)
	}
}

// inject puts packet on the wire as the neighbor.
func (w *ipsecWire) inject(packet []byte) {
	w.t.Helper()
	frame := make([]byte, 0, wireEthOctets+len(packet))
	if packet[24] == 0xff {
		frame = append(frame, 0x33, 0x33, packet[36], packet[37], packet[38], packet[39])
	} else {
		frame = append(frame, w.zeMAC...)
	}
	frame = append(frame, w.peerMAC...)
	frame = append(frame, 0x86, 0xdd)
	frame = append(frame, packet...)
	if err := unix.Sendto(w.packetFD, frame, 0, &unix.SockaddrLinklayer{Ifindex: w.peerIndex, Halen: 6}); err != nil {
		w.t.Fatalf("inject a packet on the peer end: %v", err)
	}
}

// wireRead reads one message, or nil when none arrives inside wait.
func (w *ipsecWire) wireRead(fd int, wait time.Duration) ([]byte, unix.Sockaddr) {
	w.t.Helper()
	buf := make([]byte, 4096)
	deadline := time.Now().Add(wait)
	for {
		n, from, err := unix.Recvfrom(fd, buf, 0)
		if err == nil {
			return buf[:n], from
		}
		if !errors.Is(err, unix.EAGAIN) {
			w.t.Fatalf("read the bench's socket: %v", err)
		}
		if time.Now().After(deadline) {
			return nil, nil
		}
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if _, err := unix.Poll(poll, 20); err != nil && !errors.Is(err, unix.EINTR) {
			w.t.Fatalf("poll the bench's socket: %v", err)
		}
	}
}

// sent reads one IPv6 packet Ze's end put on the wire, or nil after wait. It
// counts every ICMPv6 error it passes (RFC 4443 Section 2.1: types below 128).
func (w *ipsecWire) sent(wait time.Duration) []byte {
	w.t.Helper()
	deadline := time.Now().Add(wait)
	for {
		frame, from := w.wireRead(w.packetFD, time.Until(deadline))
		if frame == nil {
			return nil
		}
		if link, ok := from.(*unix.SockaddrLinklayer); ok && link.Pkttype == unix.PACKET_OUTGOING {
			continue // the test's own injection, seen on its way out
		}
		if len(frame) < wireEthOctets+wireIPv6Octets+1 {
			continue
		}
		packet := frame[wireEthOctets:]
		if packet[6] == unix.IPPROTO_ICMPV6 && packet[wireIPv6Octets] < 128 {
			w.icmpErrors++
		}
		return packet
	}
}

// awaitSent returns the first packet Ze's end sends that match accepts.
func (w *ipsecWire) awaitSent(what string, match func(packet []byte) bool) []byte {
	w.t.Helper()
	deadline := time.Now().Add(wireWait)
	for time.Now().Before(deadline) {
		if packet := w.sent(time.Until(deadline)); packet != nil && match(packet) {
			return packet
		}
	}
	w.t.Fatalf("the kernel sent no %s inside %s", what, wireWait)
	return nil
}

// received records one payload the OSPF socket got and fails on a refused one.
func (w *ipsecWire) received(payload []byte) {
	w.t.Helper()
	w.accepted++
	for _, refused := range w.refused {
		if bytes.Equal(payload, refused) {
			w.t.Fatalf("the kernel delivered %q to OSPF, and it had to discard it", bytes.TrimRight(refused, "\x00"))
		}
	}
}

// requireDelivered injects packet and waits for payload on the OSPF socket.
func (w *ipsecWire) requireDelivered(what string, packet, payload []byte) {
	w.t.Helper()
	w.inject(packet)
	w.awaitDelivered(what, payload)
}

func (w *ipsecWire) awaitDelivered(what string, payload []byte) {
	w.t.Helper()
	deadline := time.Now().Add(wireWait)
	for {
		got, _ := w.wireRead(w.ospfFD, time.Until(deadline))
		if got == nil {
			w.t.Fatalf("the kernel did not deliver %s to OSPF inside %s", what, wireWait)
		}
		w.received(got)
		if bytes.Equal(got, payload) {
			return
		}
	}
}

// requireDiscarded injects packet, waits until the kernel counts it under
// counter, and fails when payload reaches the OSPF socket, now or in any later
// read. The caller MUST show with requireDelivered that a valid packet passes.
func (w *ipsecWire) requireDiscarded(what string, packet, payload []byte, counter string) {
	w.t.Helper()
	w.refused = append(w.refused, payload)
	before := xfrmStat(w.t, counter)
	w.inject(packet)
	deadline := time.Now().Add(wireWait)
	for xfrmStat(w.t, counter) == before {
		if got, _ := w.wireRead(w.ospfFD, 5*time.Millisecond); got != nil {
			w.received(got)
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("the kernel did not count %s under %s inside %s", what, counter, wireWait)
		}
	}
}

// requireSilence fails when Ze's end answered any injected packet with an
// ICMPv6 error. The caller MUST first see a later packet delivered, so every
// answer to an earlier one is already on the wire.
func (w *ipsecWire) requireSilence() {
	w.t.Helper()
	for w.sent(0) != nil {
		continue
	}
	if w.icmpErrors != 0 {
		w.t.Fatalf("Ze's end sent %d ICMPv6 errors for packets it had to discard silently", w.icmpErrors)
	}
}

// wireAH is one AH packet read off the wire.
type wireAH struct {
	packet   []byte // the IPv6 packet, base header first
	at       int    // where the AH header starts
	next     uint8
	octets   int // the AH header length its Payload Len field states
	reserved uint16
	spi      uint32
	seq      uint32
}

// parseAH decodes the AH header at offset at (RFC 4302 Section 2).
func (w *ipsecWire) parseAH(packet []byte, at int) wireAH {
	w.t.Helper()
	if len(packet) < at+wireAHFixed {
		w.t.Fatalf("a %d-octet packet holds no AH header at offset %d", len(packet), at)
	}
	h := packet[at:]
	ah := wireAH{
		packet: packet, at: at, next: h[0], octets: (int(h[1]) + 2) * 4,
		reserved: binary.BigEndian.Uint16(h[2:4]),
		spi:      binary.BigEndian.Uint32(h[4:8]), seq: binary.BigEndian.Uint32(h[8:12]),
	}
	if len(h) < ah.octets {
		w.t.Fatalf("the AH header states %d octets and the packet holds %d after offset %d", ah.octets, len(h), at)
	}
	return ah
}

func (a *wireAH) payload() []byte { return a.packet[a.at+a.octets:] }

func (a *wireAH) icv(octets int) []byte {
	return a.packet[a.at+wireAHFixed : a.at+wireAHFixed+octets]
}

// awaitAH returns the next packet Ze's end sends whose base header is followed
// directly by AH.
func (w *ipsecWire) awaitAH() wireAH {
	w.t.Helper()
	packet := w.awaitSent("AH packet", func(packet []byte) bool { return packet[6] == unix.IPPROTO_AH })
	return w.parseAH(packet, wireIPv6Octets)
}

func wireAHConfig(replay uint64) ipsecInterfaceConfig {
	return ipsecInterfaceConfig{
		SPI: wireSPI, Protocol: ipsecProtoAH, AuthAlgo: ipsecAuthSHA256,
		AuthKey: hexKey(32), ReplayWindow: replay,
	}
}

// wireESPConfig is an ESP interface with the named encryption, or with NULL
// encryption when it names no cipher.
func wireESPConfig(encryption string) ipsecInterfaceConfig {
	c := ipsecInterfaceConfig{
		SPI: wireSPI, Protocol: ipsecProtoESP, AuthAlgo: ipsecAuthSHA256, AuthKey: hexKey(32),
	}
	if octets := ipsecEncKeyLen[encryption]; octets != 0 {
		c.EncAlgo, c.EncKey = encryption, hexKeyOf("cd", octets)
	}
	return c
}
