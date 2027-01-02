//go:build integration && linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the forward entry and the delivery entry, which a tunnel with one prefix on both sides does not have
// Related: tunnel_every_address_integration_linux_test.go -- the tests that use this lab
// Related: tunnel_hold_outside_integration_linux_test.go -- answeredTunnel, which brings the tunnel up
// Related: rfc4301_fragment_forward_integration_linux_test.go -- fragmentForwardPeers and fragmentForwardIPv6Peers, the LAN host and the WAN
// Related: tunnel_hold_route_based_integration_linux_test.go -- the entries of an XFRM interface

package engine

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/net/ipv4"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// everyInternet is an address that no network of the lab holds. It is behind the WAN.
	everyInternet = "203.0.113.9"

	// everyUnknown6 is the start of LAN addresses that no host has. Ze asks for one of them.
	everyUnknown6 = "2001:db8:46::bad:"

	// everySettle is how long the lab reads on once the first sign of a packet was seen, so a
	// packet that goes two ways is seen on both.
	everySettle = 500 * time.Millisecond
	// everyTick is how often the counters are read while no frame arrives.
	everyTick = 50 * time.Millisecond

	// The framing of ESP with AES-CBC and HMAC-SHA-256-128 (testESPGroup).
	everyESPHeader = 8
	everyESPICV    = 16

	// The ICMPv6 types of a neighbor solicitation and of its answer.
	everySolicit   = 135
	everyAdvertise = 136
)

// everyPlace is where a packet was seen.
type everyPlace uint8

const (
	everyUnspecified everyPlace = iota
	everyDropped
	everyTunnel
	everyWAN
	everyLAN
	everyZe
	everyInterface
)

func (p everyPlace) String() string {
	switch p {
	case everyUnspecified:
		return "unspecified"
	case everyDropped:
		return "dropped"
	case everyTunnel:
		return "into the tunnel"
	case everyWAN:
		return "in the clear on the WAN"
	case everyLAN:
		return "on the LAN"
	case everyZe:
		return "at Ze"
	case everyInterface:
		return "into the XFRM interface and no further"
	}
	return "unknown"
}

// everySender is who sends a packet.
type everySender uint8

const (
	everyFromUnspecified everySender = iota
	// everyFromLAN is the host behind Ze, and everyFromWAN the router on the other side of the
	// WAN link. Both send in the clear.
	everyFromLAN
	everyFromWAN
	// everyFromFar sends inside the tunnel under test.
	everyFromFar
	// everyFromZe is an ordinary UDP socket of Ze.
	everyFromZe
	// everyAsksForLAN is the neighbor solicitation that Ze sends for an address of the LAN.
	everyAsksForLAN
	// everyAsksForZe is the one that the LAN host sends for Ze. The lab looks for the answer.
	everyAsksForZe
)

// everyPacket is one packet of the lab. open is where it goes while no tunnel is configured
// under `unmatched bypass`. It is unspecified for a packet that only the tunnel can bring.
type everyPacket struct {
	name           string
	from           everySender
	source, target string
	open           everyPlace
}

// everyRow is one packet and what has to become of it. counter is the kernel counter that a
// dropped packet has to raise. needed says that an operator needs this packet to go there.
// Otherwise the row is what the code of Ze says, and the packet checks that reading.
type everyRow struct {
	packet  *everyPacket
	want    everyPlace
	counter string
	needed  bool
}

// everyESP seals and opens the ESP of one SA, with the keys that the kernel holds for it.
type everyESP struct {
	spi, seq uint32
	block    cipher.Block
	authKey  []byte
}

func newEveryESP(t *testing.T, destination net.IP, spi uint32) *everyESP {
	t.Helper()
	state, err := netlink.XfrmStateGet(&netlink.XfrmState{Dst: destination, Spi: int(spi), Proto: netlink.XFRM_PROTO_ESP})
	if err != nil {
		t.Fatalf("read back the SA %#x: %v", spi, err)
	}
	if state.Crypt == nil {
		t.Fatalf("the SA %#x has no cipher of its own, so this lab cannot read its packets", spi)
	}
	if state.Auth == nil {
		t.Fatalf("the SA %#x has no integrity key, so this lab cannot make its packets", spi)
	}
	if state.Auth.TruncateLen != 8*everyESPICV {
		t.Fatalf("the SA %#x has an integrity value of %d bits, want %d", spi, state.Auth.TruncateLen, 8*everyESPICV)
	}
	block, err := aes.NewCipher(state.Crypt.Key)
	if err != nil {
		t.Fatalf("use the cipher key of the SA %#x: %v", spi, err)
	}
	return &everyESP{spi: spi, block: block, authKey: state.Auth.Key}
}

// seal makes one ESP packet: SPI at octet 0, sequence number at 4, IV at 8, then the
// encrypted packet with its padding, pad length and next header, and the ICV.
func (e *everyESP) seal(next byte, inner []byte) []byte {
	e.seq++
	iv := make([]byte, aes.BlockSize)
	binary.BigEndian.PutUint32(iv, e.seq)
	e.block.Encrypt(iv, iv)
	padding := (aes.BlockSize - (len(inner)+2)%aes.BlockSize) % aes.BlockSize
	plain := slices.Clone(inner)
	for i := range padding {
		plain = append(plain, byte(i+1))
	}
	plain = append(plain, byte(padding), next)
	cipher.NewCBCEncrypter(e.block, iv).CryptBlocks(plain, plain)

	packet := binary.BigEndian.AppendUint32(nil, e.spi)
	packet = binary.BigEndian.AppendUint32(packet, e.seq)
	packet = append(append(packet, iv...), plain...)
	mac := hmac.New(sha256.New, e.authKey)
	mac.Write(packet)
	return append(packet, mac.Sum(nil)[:everyESPICV]...)
}

// open answers the packet inside esp, with the padding after it, and false when esp is not of
// this SA.
func (e *everyESP) open(esp []byte) ([]byte, bool) {
	sealed := len(esp) - everyESPHeader - aes.BlockSize - everyESPICV
	if sealed < aes.BlockSize {
		return nil, false
	}
	if sealed%aes.BlockSize != 0 {
		return nil, false
	}
	if binary.BigEndian.Uint32(esp) != e.spi {
		return nil, false
	}
	iv, body := esp[everyESPHeader:everyESPHeader+aes.BlockSize], esp[everyESPHeader+aes.BlockSize:]
	plain := make([]byte, sealed)
	cipher.NewCBCDecrypter(e.block, iv).CryptBlocks(plain, body[:sealed])
	return plain, true
}

// everyMark tells one packet from every other one. A UDP packet has its token in the body. A
// neighbor message has its ICMPv6 type and the address that it is about.
type everyMark struct {
	source, target net.IP
	token          []byte
	kind           byte
	about          net.IP
}

// in reports whether the IP packet p is the marked one. An ICMP error that quotes the packet
// has other addresses, so it is not.
func (m *everyMark) in(p []byte) bool {
	if len(p) < 28 {
		return false
	}
	var source, target net.IP
	var protocol byte
	switch p[0] >> 4 {
	case 4:
		source, target, protocol = net.IP(p[12:16]), net.IP(p[16:20]), p[9]
	case 6:
		if len(p) < 64 {
			return false
		}
		source, target, protocol = net.IP(p[8:24]), net.IP(p[24:40]), p[6]
	default: // Not IP, such as ARP.
		return false
	}
	if m.about != nil {
		return p[0]>>4 == 6 && protocol == unix.IPPROTO_ICMPV6 && p[40] == m.kind && m.about.Equal(net.IP(p[48:64]))
	}
	if protocol != unix.IPPROTO_UDP {
		return false
	}
	return source.Equal(m.source) && target.Equal(m.target) && bytes.Contains(p, m.token)
}

// everyTap is one point where the lab looks for a packet. The one at everyZe is the UDP socket
// of Ze, and the others read IP packets that Ze sends on a link.
type everyTap struct {
	place everyPlace
	fd    int
}

// everyLab is Ze between a LAN host and a WAN, with one tunnel whose far end the test plays.
// Its methods MUST run on the locked thread of the lab, in the namespace of Ze.
type everyLab struct {
	ipv6 bool
	// lan4 or lan6 sends as the LAN host, and wan4 or wan6 as the router on the WAN.
	lan4, wan4 *ipv4.RawConn
	lan6, wan6 int
	// far is the raw ESP socket of the far end.
	far  *net.IPConn
	taps []everyTap
	// inbound makes what the tunnel brings, and outbound reads what it takes. Both are nil
	// while no tunnel is up.
	inbound, outbound *everyESP
	state             *ikeEngineState
	sent              int
}

// newEveryLab builds the lab with IPv4 or with IPv6 inside the tunnel. The tunnel itself has
// IPv4 addresses in both.
func newEveryLab(t *testing.T, ipv6 bool) *everyLab {
	t.Helper()
	lab := newEspPolLab(t)
	l := &everyLab{ipv6: ipv6, state: &ikeEngineState{log: slogutil.DiscardLogger()}}
	zeMAC := espPolLink(t, espPolZeLink).Attrs().HardwareAddr
	lanPrefix, gateway := "10.2.0.0/24", espPolZeOuter
	if ipv6 {
		l.lan6, _, _ = fragmentForwardIPv6Peers(t, lab)
		lanPrefix, gateway = fragmentIPv6HostPrefix, fragmentIPv6ZeAddress
	} else {
		l.lan4, _ = fragmentForwardPeers(t, lab)
	}
	// Ze's end of the LAN link came up before the host's, so its queue can still be inactive.
	espPolAwaitOperUp(t, fragmentRouterLink)
	espPolSPD(t)

	lab.enter(t, lab.peer)
	peerLink := espPolLink(t, espPolPeerLink).Attrs().Index
	// Every EtherType, because the packets of the tunnel are IPv4 and those in the clear can be
	// IPv6. The socket reads only what arrives from Ze.
	l.taps = append(l.taps, everyTap{everyWAN, fragmentCaptureSocketFor(t, peerLink, unix.ETH_P_ALL)})
	if ipv6 {
		if err := netlink.NeighAdd(&netlink.Neigh{
			LinkIndex: peerLink, Family: unix.AF_INET6,
			State: netlink.NUD_PERMANENT, IP: net.ParseIP(gateway), HardwareAddr: zeMAC,
		}); err != nil {
			t.Fatalf("give the router on the WAN the link address of Ze: %v", err)
		}
	}
	if err := netlink.RouteAdd(&netlink.Route{LinkIndex: peerLink, Dst: mustCIDRNet(t, lanPrefix), Gw: net.ParseIP(gateway)}); err != nil {
		t.Fatalf("route the LAN through Ze on the WAN: %v", err)
	}
	if ipv6 {
		l.wan6 = fragmentIPv6RawSender(t)
	} else {
		l.wan4 = fragmentRawSender(t, espPolPeerOuter)
	}
	far, err := net.ListenIP("ip4:50", &net.IPAddr{IP: net.ParseIP(espPolPeerOuter)})
	lab.enter(t, lab.ze)
	if err != nil {
		t.Fatalf("open the ESP socket of the far end: %v", err)
	}
	l.far = far
	t.Cleanup(func() {
		if err := far.Close(); err != nil {
			t.Errorf("close the ESP socket of the far end: %v", err)
		}
	})
	l.taps = append(l.taps,
		everyTap{everyLAN, transitEgressCapture(t, espPolLink(t, fragmentRouterLink).Attrs().Index)},
		everyTap{everyZe, everyReceiver(t, ipv6)})
	return l
}

// everyReceiver opens the UDP socket of Ze on port sadSelPort of every address.
func everyReceiver(t *testing.T, ipv6 bool) int {
	t.Helper()
	family, address := unix.AF_INET, unix.Sockaddr(&unix.SockaddrInet4{Port: sadSelPort})
	if ipv6 {
		family, address = unix.AF_INET6, &unix.SockaddrInet6{Port: sadSelPort}
	}
	fd, err := unix.Socket(family, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("open the UDP socket of Ze: %v", err)
	}
	t.Cleanup(func() {
		if err := unix.Close(fd); err != nil {
			t.Errorf("close the UDP socket of Ze: %v", err)
		}
	})
	if err := unix.Bind(fd, address); err != nil {
		t.Fatalf("bind the UDP socket of Ze: %v", err)
	}
	return fd
}

// everyUDP is a UDP packet with body, for port sadSelPort of target, in the family of its
// addresses. IPv4 permits it to have no checksum, and IPv6 does not.
func everyUDP(source, target string, body []byte) []byte {
	segment := binary.BigEndian.AppendUint16(nil, sadSelSourcePort)
	segment = binary.BigEndian.AppendUint16(segment, sadSelPort)
	segment = binary.BigEndian.AppendUint16(segment, uint16(8+len(body)))
	segment = append(append(segment, 0, 0), body...)
	if net.ParseIP(target).To4() != nil {
		packet := sadSelIPv4(source, sadSelProtoUDP, segment)
		copy(packet[16:20], net.ParseIP(target).To4())
		fragmentPacketID(packet, 0x6e00)
		return packet
	}
	return everyIPv6(source, target, unix.IPPROTO_UDP, 6, segment)
}

// everyIPv6 is an IPv6 packet of payload, whose checksum it writes at octet checksumAt of the
// payload, over the pseudo-header of RFC 8200 Section 8.1. The hop limit is 255, because a host
// refuses a neighbor message with another one.
func everyIPv6(source, target string, next byte, checksumAt int, payload []byte) []byte {
	addresses := slices.Concat(net.ParseIP(source).To16(), net.ParseIP(target).To16())
	pseudo := binary.BigEndian.AppendUint32(slices.Clone(addresses), uint32(len(payload)))
	pseudo = append(append(pseudo, 0, 0, 0, next), payload...)
	if len(pseudo)%2 != 0 {
		pseudo = append(pseudo, 0)
	}
	checksum := sadSelChecksum(pseudo)
	if checksum == 0 {
		checksum = 0xffff
	}
	binary.BigEndian.PutUint16(payload[checksumAt:], checksum)
	header := []byte{0x60, 0, 0, 0, 0, 0, next, 255}
	binary.BigEndian.PutUint16(header[4:], uint16(len(payload)))
	return slices.Concat(header, addresses, payload)
}

// everySend4 sends packet through conn. A packet for everyInternet takes the route of the far
// network, because the LAN host has no default route.
func everySend4(conn *ipv4.RawConn, packet []byte) error {
	header, err := ipv4.ParseHeader(packet)
	if err != nil {
		return err
	}
	via := header.Dst
	if via.Equal(net.ParseIP(everyInternet)) {
		via = net.ParseIP(sadSelInnerRemote)
	}
	return conn.WriteTo(header, packet[header.Len:], &ipv4.ControlMessage{Dst: via})
}

func everySend6(fd int, packet []byte) error {
	to := &unix.SockaddrInet6{}
	copy(to.Addr[:], packet[24:40])
	return unix.Sendto(fd, packet, 0, to)
}

// send sends p and answers how to know it again. The error is the one of the kernel, which
// refuses a packet of Ze itself that a policy drops.
func (l *everyLab) send(t *testing.T, p *everyPacket) (*everyMark, error) {
	t.Helper()
	l.sent++
	token := fmt.Appendf(nil, "ze-every-address-%04d", l.sent)
	mark := &everyMark{source: net.ParseIP(p.source), target: net.ParseIP(p.target), token: token}
	switch p.from {
	case everyFromUnspecified:
		t.Fatalf("the packet %q names no sender", p.name)
	case everyFromLAN:
		if l.ipv6 {
			return mark, everySend6(l.lan6, everyUDP(p.source, p.target, token))
		}
		return mark, everySend4(l.lan4, everyUDP(p.source, p.target, token))
	case everyFromWAN:
		if l.ipv6 {
			return mark, everySend6(l.wan6, everyUDP(p.source, p.target, token))
		}
		return mark, everySend4(l.wan4, everyUDP(p.source, p.target, token))
	case everyFromFar:
		next := byte(sadSelProtoIPv4)
		if l.ipv6 {
			next = unix.IPPROTO_IPV6
		}
		_, err := l.far.WriteToIP(l.inbound.seal(next, everyUDP(p.source, p.target, token)), &net.IPAddr{IP: net.ParseIP(espPolZeOuter)})
		return mark, err
	case everyFromZe:
		conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: mark.source})
		if err != nil {
			t.Fatalf("open a UDP socket of Ze on %s: %v", p.source, err)
		}
		_, sendErr := conn.WriteToUDP(token, &net.UDPAddr{IP: mark.target, Port: sadSelPort})
		if err := conn.Close(); err != nil {
			t.Errorf("close the UDP socket of Ze on %s: %v", p.source, err)
		}
		return mark, sendErr
	case everyAsksForLAN:
		// A new address each time: Ze does not ask again for one that it asked for before.
		mark.kind, mark.about = everySolicit, net.ParseIP(everyUnknown6+strconv.Itoa(l.sent))
		if err := netlink.NeighAdd(&netlink.Neigh{
			LinkIndex: espPolLink(t, fragmentRouterLink).Attrs().Index, Family: unix.AF_INET6,
			Flags: netlink.NTF_USE, IP: mark.about,
		}); err != nil {
			t.Fatalf("make Ze ask for %s: %v", mark.about, err)
		}
		return mark, nil
	case everyAsksForZe:
		mark.kind, mark.about = everyAdvertise, mark.target
		body := append([]byte{everySolicit, 0, 0, 0, 0, 0, 0, 0}, mark.target.To16()...)
		return mark, everySend6(l.lan6, everyIPv6(p.source, p.target, unix.IPPROTO_ICMPV6, 2, body))
	}
	return mark, fmt.Errorf("the packet %q has the unknown sender %d", p.name, p.from)
}

// everyFate is what the lab saw of one packet.
type everyFate struct {
	places  map[everyPlace]bool
	moved   map[string]int
	sendErr error
}

// verdict answers the one place where the packet was, and false when it was at several. A
// packet enters the XFRM interface on its way to the tunnel, so that place counts only when it
// is the last one.
func (f *everyFate) verdict() (everyPlace, bool) {
	last := slices.Sorted(maps.Keys(f.places))
	if len(last) > 1 {
		last = slices.DeleteFunc(last, func(p everyPlace) bool { return p == everyInterface })
	}
	switch len(last) {
	case 0:
		return everyDropped, true
	case 1:
		return last[0], true
	}
	return everyUnspecified, false
}

// went reports whether the packet was at place and nowhere else.
func (f *everyFate) went(place everyPlace) bool {
	last, one := f.verdict()
	return one && last == place
}

// seen is the verdict for a reader.
func (f *everyFate) seen() string {
	if place, one := f.verdict(); one {
		return place.String()
	}
	names := make([]string, 0, len(f.places))
	for _, place := range slices.Sorted(maps.Keys(f.places)) {
		names = append(names, place.String())
	}
	return strings.Join(names, ", and ")
}

// counters is each counter of the kernel that moved.
func (f *everyFate) counters() string {
	if len(f.moved) == 0 {
		return "-"
	}
	out := make([]string, 0, len(f.moved))
	for _, name := range slices.Sorted(maps.Keys(f.moved)) {
		out = append(out, name+" +"+strconv.Itoa(f.moved[name]))
	}
	return strings.Join(out, ", ")
}

// everyCounters reads each XFRM counter of the namespace of Ze.
func everyCounters(t *testing.T) map[string]int {
	t.Helper()
	raw, err := os.ReadFile("/proc/thread-self/net/xfrm_stat")
	if err != nil {
		t.Fatalf("read the XFRM counters: %v", err)
	}
	counters := make(map[string]int)
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		n, err := strconv.Atoi(fields[1])
		if err != nil {
			t.Fatalf("read the XFRM counter %s: %v", fields[0], err)
		}
		counters[fields[0]] = n
	}
	return counters
}

// fate sends p and looks for it at every tap. It ends everySettle after the first sign of the
// packet, which is a frame or a counter, and after fragmentCaptureWait without one.
func (l *everyLab) fate(t *testing.T, p *everyPacket) *everyFate {
	t.Helper()
	before := everyCounters(t)
	mark, err := l.send(t, p)
	f := &everyFate{places: make(map[everyPlace]bool), moved: make(map[string]int), sendErr: err}
	end, settling := time.Now().Add(fragmentCaptureWait), false
	// The loop is bounded by end.
	for time.Now().Before(end) {
		l.look(t, mark, f)
		clear(f.moved)
		for name, n := range everyCounters(t) {
			if n != before[name] {
				f.moved[name] = n - before[name]
			}
		}
		if settling {
			continue
		}
		if len(f.places)+len(f.moved) > 0 {
			end, settling = time.Now().Add(everySettle), true
		}
	}
	return f
}

// look waits up to everyTick for a frame, and reads one from each tap that has one.
func (l *everyLab) look(t *testing.T, mark *everyMark, f *everyFate) {
	t.Helper()
	polls := make([]unix.PollFd, 0, len(l.taps))
	for _, tap := range l.taps {
		polls = append(polls, unix.PollFd{Fd: int32(tap.fd), Events: unix.POLLIN})
	}
	_, err := unix.Poll(polls, int(everyTick/time.Millisecond))
	if errors.Is(err, unix.EINTR) {
		return
	}
	if err != nil {
		t.Fatalf("wait on the captures: %v", err)
	}
	buf := make([]byte, 65535)
	for i, tap := range l.taps {
		if polls[i].Revents&unix.POLLIN == 0 {
			continue
		}
		n, from, err := unix.Recvfrom(tap.fd, buf, unix.MSG_DONTWAIT)
		if errors.Is(err, unix.EAGAIN) {
			continue
		}
		if err != nil {
			t.Fatalf("read the capture for %q: %v", tap.place, err)
		}
		if place := l.placeOf(tap.place, from, buf[:n], mark); place != everyUnspecified {
			f.places[place] = true
		}
	}
}

// placeOf answers where frame shows the marked packet, and everyUnspecified for every other
// frame.
func (l *everyLab) placeOf(tap everyPlace, from unix.Sockaddr, frame []byte, mark *everyMark) everyPlace {
	// Partial on purpose: the other places have no tap.
	//exhaustive:ignore
	switch tap {
	case everyZe:
		if bytes.Contains(frame, mark.token) {
			return everyZe
		}
		return everyUnspecified
	case everyWAN:
		if l.takes(frame, mark) {
			return everyTunnel
		}
	case everyLAN, everyInterface:
		// The captures on the links of Ze see what arrives there too.
		if !everyOutgoing(from) {
			return everyUnspecified
		}
	}
	if mark.in(frame) {
		return tap
	}
	return everyUnspecified
}

// everyOutgoing reports whether a capture on a link of Ze read a frame that Ze sent.
func everyOutgoing(from unix.Sockaddr) bool {
	link, ok := from.(*unix.SockaddrLinklayer)
	return ok && link.Pkttype == unix.PACKET_OUTGOING
}

// takes reports whether frame is ESP of the tunnel under test with the marked packet inside.
func (l *everyLab) takes(frame []byte, mark *everyMark) bool {
	if l.outbound == nil {
		return false
	}
	header, err := ipv4.ParseHeader(frame)
	if err != nil {
		return false // Not IPv4, and the tunnel has IPv4 addresses.
	}
	if header.Protocol != protoESP {
		return false
	}
	if header.TotalLen > len(frame) {
		return false
	}
	if header.TotalLen < header.Len {
		return false
	}
	inner, ok := l.outbound.open(frame[header.Len:header.TotalLen])
	return ok && mark.in(inner)
}

// control requires that each packet of rows is seen where it goes while no tunnel is
// configured, under `unmatched bypass`. So a packet that is absent later was dropped.
func (l *everyLab) control(t *testing.T, rows []everyRow) {
	t.Helper()
	if err := installUnmatched(dataplane.Get(), dataplane.SPActionBypass, slogutil.DiscardLogger()); err != nil {
		t.Fatalf("set the final entries to bypass for the control: %v", err)
	}
	for i := range rows {
		p := rows[i].packet
		if p.open == everyUnspecified {
			continue
		}
		if f := l.fate(t, p); !f.went(p.open) {
			t.Fatalf("with no tunnel configured, %s: it was %s, want it %s, so this lab cannot judge a tunnel (counters: %s, send error: %v)",
				p.name, f.seen(), p.open, f.counters(), f.sendErr)
		}
	}
	if l.ipv6 {
		l.keepNeighbor(t)
	}
}

// keepNeighbor makes what Ze learned in the control about the LAN host permanent. So a packet
// for the LAN needs no neighbor message, which has rows of its own.
func (l *everyLab) keepNeighbor(t *testing.T) {
	t.Helper()
	index := espPolLink(t, fragmentRouterLink).Attrs().Index
	neighbors, err := netlink.NeighList(index, netlink.FAMILY_V6)
	if err != nil {
		t.Fatalf("list the neighbors of Ze on the LAN: %v", err)
	}
	for i := range neighbors {
		if !neighbors[i].IP.Equal(net.ParseIP(fragmentIPv6HostAddress)) {
			continue
		}
		if err := netlink.NeighSet(&netlink.Neigh{
			LinkIndex: index, Family: unix.AF_INET6, State: netlink.NUD_PERMANENT,
			IP: neighbors[i].IP, HardwareAddr: neighbors[i].HardwareAddr,
		}); err != nil {
			t.Fatalf("keep the link address of the LAN host: %v", err)
		}
		return
	}
	t.Fatal("Ze has no neighbor entry for the LAN host after the control")
}

// configure installs cfg with the producers that an apply calls: the operator entries, the
// holds, the entries of the XFRM interfaces and the final entries.
func (l *everyLab) configure(t *testing.T, cfg *ipsec.IPsecConfig) {
	t.Helper()
	dp, log := dataplane.Get(), slogutil.DiscardLogger()
	if err := reconcileForTest(dp, nil, cfg.Policies, log); err != nil {
		t.Fatalf("install the entries of the operator: %v", err)
	}
	t.Cleanup(func() { removeSPDPolicies(dp, cfg.Policies, log) })
	if _, refused := l.state.installHolds(dp, cfg); len(refused) > 0 {
		t.Fatalf("the kernel refuses a hold: %v", refused)
	}
	t.Cleanup(func() { l.state.pruneHolds(dp, nil) })
	if err := l.state.installXFRMInterfaceEntries(dp, l.state.planXFRMInterfaceEntries(cfg)); err != nil {
		t.Fatalf("install the entries of the XFRM interface: %v", err)
	}
	t.Cleanup(func() { l.state.pruneXFRMInterfaceEntries(dp, newXFRMInterfacePlan()) })
	if err := installUnmatched(dp, cfg.Unmatched, log); err != nil {
		t.Fatalf("set the final entries: %v", err)
	}
}

// routeBased makes the XFRM interface of a route-based tunnel, and gives it the default route.
// The far end is on the network of the WAN link, so its own route stays there.
// readXFRMInterfaceFn answers for the interface, because no interface backend is loaded here.
func (l *everyLab) routeBased(t *testing.T) {
	t.Helper()
	if err := netlink.LinkAdd(&netlink.Xfrmi{Name: icmpForwardXFRMLink, Ifid: icmpForwardIfID}); err != nil {
		t.Fatalf("add the XFRM interface: %v", err)
	}
	espPolUp(t, icmpForwardXFRMLink)
	index := espPolLink(t, icmpForwardXFRMLink).Attrs().Index
	if err := netlink.RouteReplace(&netlink.Route{
		LinkIndex: index, Scope: netlink.SCOPE_LINK, Dst: mustCIDRNet(t, forwardAnyNet),
	}); err != nil {
		t.Fatalf("give the XFRM interface the default route: %v", err)
	}
	l.taps = append(l.taps, everyTap{everyInterface, transitEgressCapture(t, index)})
	previous := readXFRMInterfaceFn
	readXFRMInterfaceFn = func(name string) (xfrmInterfaceFacts, error) {
		return xfrmInterfaceFacts{device: name, ifIndex: index, ifID: icmpForwardIfID}, nil
	}
	t.Cleanup(func() { readXFRMInterfaceFn = previous })
}

// bringUp brings the tunnel of peer up with the answer local to remote, until the test ends.
func (l *everyLab) bringUp(t *testing.T, peer *ipsec.SiteToSitePeer, local, remote string) {
	t.Helper()
	var ifID uint32
	if peer.VTIBind != "" {
		ifID = icmpForwardIfID
	}
	_, child := answeredTunnel(t, peer, ifID, local, remote)
	t.Cleanup(func() { removeChildSA(child, dataplane.Get(), slogutil.DiscardLogger()) })
	l.inbound = newEveryESP(t, child.LocalAddr, child.InboundSPI)
	l.outbound = newEveryESP(t, child.RemoteAddr, child.OutboundSPI)
}

// measure sends the packet of each row, prints what became of all of them in one table, and
// fails for each one that did not go where its row says.
func (l *everyLab) measure(t *testing.T, step string, rows []everyRow) {
	t.Helper()
	var lines strings.Builder
	lines.WriteString("packet\tfrom -> to\tseen\texpected\tbecause\tcounters\tsend error\n")
	// Deferred, so a row that ends the test still leaves the table of the rows before it.
	defer func() { t.Logf("%s\n%s", step, everyTable(t, lines.String())) }()
	for i := range rows {
		row := &rows[i]
		f := l.fate(t, row.packet)
		because := "read in the code"
		if row.needed {
			because = "has to work"
		}
		fmt.Fprintf(&lines, "%s\t%s -> %s\t%s\t%s\t%s\t%s\t%v\n",
			row.packet.name, row.packet.source, row.packet.target, f.seen(), row.want, because, f.counters(), f.sendErr)
		if !f.went(row.want) {
			t.Errorf("%s: %s: it was %s, want it %s (%s; counters: %s; send error: %v)",
				step, row.packet.name, f.seen(), row.want, because, f.counters(), f.sendErr)
			continue
		}
		if row.counter == "" {
			continue
		}
		if f.moved[row.counter] < 1 {
			t.Errorf("%s: %s: it was dropped and %s did not rise, so something else dropped it (counters: %s)",
				step, row.packet.name, row.counter, f.counters())
		}
	}
}

// everyTable lines the columns of lines up.
func everyTable(t *testing.T, lines string) string {
	t.Helper()
	var table strings.Builder
	out := tabwriter.NewWriter(&table, 0, 4, 2, ' ', 0)
	if _, err := out.Write([]byte(lines)); err != nil {
		t.Errorf("write the table: %v", err)
	}
	if err := out.Flush(); err != nil {
		t.Errorf("write the table: %v", err)
	}
	return table.String()
}
