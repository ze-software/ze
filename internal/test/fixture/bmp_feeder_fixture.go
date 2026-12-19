// Design: docs/functional-tests.md -- the BMP feeder, a monitored router whose routes stay installed
// Related: register_bmp_feeder.go -- the registration of this client
// Related: plugin_fixture_04_bmp.go -- bmpHeader04, the RFC 7854 common header
// Related: bmp_peer_keys_fixture.go -- the check that reads the keys of this router's peers

package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bmpFeederUsage       = "usage: client/bmp-feeder <port> <router-name> provider|shared"
	bmpFeederDescription = "ze-functional-test"
	bmpFeederDialTimeout = 10 * time.Second

	// BMP message types (RFC 7854 Section 4.1).
	bmpFeederRouteMonitoring = 0
	bmpFeederPeerUp          = 3
	bmpFeederInitiation      = 4

	// bmpFeederPostPolicy is the L flag of the per-peer header.
	bmpFeederPostPolicy = 0x40

	bmpFeederHeaderOctets = 42
	bmpFeederLocalAS      = 65000
	bmpFeederHoldTime     = 90
)

var (
	// bmpFeederPeerA and bmpFeederPeerB are the two peers the router monitors.
	bmpFeederPeerA = bmpFeederPeer{address: netip.MustParseAddr(addrPeerOne), as: 65001, id: netip.MustParseAddr("1.2.3.4")}
	bmpFeederPeerB = bmpFeederPeer{address: netip.MustParseAddr(addrPeerTwo), as: 65002, id: netip.MustParseAddr("1.2.3.5")}

	// bmpFeederLocalAddress and bmpFeederLocalID are the router's own side of
	// both sessions, as its Peer Up messages report it.
	bmpFeederLocalAddress = netip.MustParseAddr("10.0.0.100")
	bmpFeederLocalID      = netip.MustParseAddr("1.2.3.5")

	bmpFeederNextHopA  = netip.MustParseAddr("192.0.2.1")
	bmpFeederNextHopB  = netip.MustParseAddr("192.0.2.2")
	bmpFeederNextHopA6 = netip.MustParseAddr("2001:db8::1")
)

// bmpFeederPeer is one BGP peer of the monitored router.
type bmpFeederPeer struct {
	address netip.Addr
	id      netip.Addr
	as      uint16
}

// bmpFeederFrames builds what the router named name sends, one BMP message a
// frame, with at in every per-peer timestamp.
type bmpFeederFrames func(name string, at uint32) [][]byte

// bmpFeeder implements `le test fixture client/bmp-feeder <port> <router-name>
// provider|shared`. It connects once to the BMP receiver on 127.0.0.1:<port>,
// sends every message of the named feed, prints `BMP-FEEDER: sent` on stderr,
// and holds the session so the routes stay installed. The session ends when
// the daemon closes it or when the runner stops this process.
func bmpFeeder(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New(bmpFeederUsage)
	}
	port, name := args[0], args[1]
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("port: %w; %s", err, bmpFeederUsage)
	}
	if name == "" {
		return fmt.Errorf("an empty router name; %s", bmpFeederUsage)
	}
	frames, err := bmpFeederFeed(args[2])
	if err != nil {
		return err
	}
	dialer := net.Dialer{Timeout: bmpFeederDialTimeout}
	server := net.JoinHostPort(addrLoopback, port)
	conn, err := dialer.DialContext(ctx, "tcp", server)
	if err != nil {
		return fmt.Errorf("connect to the BMP receiver: %w", err)
	}
	defer conn.Close() //nolint:errcheck // the session is over, and the .ci judges what the daemon held
	stop := context.AfterFunc(ctx, func() {
		_ = conn.Close() //nolint:errcheck // it ends the read below; the deferred close is the second call
	})
	defer stop()
	if _, err := conn.Write(slices.Concat(frames(name, uint32(time.Now().Unix()))...)); err != nil {
		return fmt.Errorf("send to the BMP receiver %s: %w", server, err)
	}
	var tb textbuf.Buffer
	if err := tb.Str("BMP-FEEDER: sent\n").StdErr(); err != nil {
		return err
	}
	return holdBMPSession(ctx, conn)
}

// holdBMPSession reads until the session ends. A close and a reset are both the
// daemon's way to end it, and a session that ends early withdraws its routes,
// which the steps of the .ci see.
func holdBMPSession(ctx context.Context, conn net.Conn) error {
	_, err := io.Copy(io.Discard, conn)
	var failure error
	switch {
	case err == nil, errors.Is(err, syscall.ECONNRESET):
		// The daemon ended the session.
	case ctx.Err() != nil:
		// The runner stopped this process, and the close that followed ended the read.
	default:
		failure = fmt.Errorf("hold the BMP session: %w", err)
	}
	return failure
}

// bmpFeederFeed answers the messages a feed word names.
func bmpFeederFeed(word string) (bmpFeederFrames, error) {
	switch word {
	case "provider":
		return bmpFeederProvider, nil
	case "shared":
		return bmpFeederShared, nil
	default: // an author can write any word
		return nil, fmt.Errorf("feed %q; %s", word, bmpFeederUsage)
	}
}

// bmpFeederProvider holds five routes of four prefixes: peer A's two IPv4 and
// one IPv6 pre-policy routes, the first of them again on A's post-policy
// stream, and one route of peer B.
func bmpFeederProvider(name string, at uint32) [][]byte {
	attributed := bmpFeederUpdate([]uint32{65001, 65100}, bmpFeederNextHopA, netip.MustParsePrefix("10.1.0.0/24"),
		bmpFeederMED(10), bmpFeederCommunity(65001, 100))
	return [][]byte{
		bmpFeederInitiationMessage(name),
		bmpFeederPeerA.up(at),
		bmpFeederPeerA.route(0, at, attributed),
		bmpFeederPeerA.route(0, at, bmpFeederUpdate([]uint32{65001}, bmpFeederNextHopA,
			netip.MustParsePrefix("10.1.1.0/24"), bmpFeederMED(20))),
		bmpFeederPeerA.route(0, at, bmpFeederUpdate([]uint32{65001}, bmpFeederNextHopA6,
			netip.MustParsePrefix("2001:db8:1::/48"))),
		bmpFeederPeerA.route(bmpFeederPostPolicy, at, attributed),
		bmpFeederPeerB.up(at),
		bmpFeederPeerB.route(0, at, bmpFeederUpdate([]uint32{65002}, bmpFeederNextHopB,
			netip.MustParsePrefix("10.2.0.0/24"), bmpFeederCommunity(65002, 200))),
	}
}

// bmpFeederShared holds the same four prefixes once each, on the pre-policy
// stream, with no optional attribute.
func bmpFeederShared(name string, at uint32) [][]byte {
	return [][]byte{
		bmpFeederInitiationMessage(name),
		bmpFeederPeerA.up(at),
		bmpFeederPeerA.route(0, at, bmpFeederUpdate([]uint32{65001}, bmpFeederNextHopA, netip.MustParsePrefix("10.1.0.0/24"))),
		bmpFeederPeerA.route(0, at, bmpFeederUpdate([]uint32{65001}, bmpFeederNextHopA, netip.MustParsePrefix("10.1.1.0/24"))),
		bmpFeederPeerA.route(0, at, bmpFeederUpdate([]uint32{65001}, bmpFeederNextHopA6, netip.MustParsePrefix("2001:db8:1::/48"))),
		bmpFeederPeerB.up(at),
		bmpFeederPeerB.route(0, at, bmpFeederUpdate([]uint32{65002}, bmpFeederNextHopB, netip.MustParsePrefix("10.2.0.0/24"))),
	}
}

// bmpFeederInitiationMessage builds the Initiation: a sysName and a sysDescr TLV.
//
// RFC 7854 Section 4.3: "The sysDescr and sysName Information TLVs MUST be
// sent, any others are optional."
func bmpFeederInitiationMessage(name string) []byte {
	var payload []byte
	for _, tlv := range []struct {
		kind  uint16
		value string
	}{{2, name}, {1, bmpFeederDescription}} {
		payload = binary.BigEndian.AppendUint16(payload, tlv.kind)
		payload = binary.BigEndian.AppendUint16(payload, uint16(len(tlv.value)))
		payload = append(payload, tlv.value...)
	}
	return bmpHeader04(bmpFeederInitiation, payload)
}

// header builds the per-peer header (RFC 7854 Section 4.2), 42 octets:
//
//	 0  peer type, 0 for a Global Instance Peer
//	 1  flags
//	 2  peer distinguisher, 8 octets, zero
//	10  peer address, 16 octets, here in the IPv4-mapped form ::ffff:a.b.c.d
//	26  peer AS, 4 octets
//	30  peer BGP ID, 4 octets
//	34  timestamp, seconds then microseconds, 4 octets each
func (p *bmpFeederPeer) header(flags byte, at uint32) []byte {
	header := make([]byte, 10, bmpFeederHeaderOctets)
	header[1] = flags
	address, id := p.address.As16(), p.id.As4()
	header = append(header, address[:]...)
	header = binary.BigEndian.AppendUint32(header, uint32(p.as))
	header = append(header, id[:]...)
	header = binary.BigEndian.AppendUint32(header, at)
	return binary.BigEndian.AppendUint32(header, 0)
}

// up builds the Peer Up of this peer (RFC 7854 Section 4.10): the per-peer
// header, the local address, the two ports, then the sent and received OPEN.
func (p *bmpFeederPeer) up(at uint32) []byte {
	local := bmpFeederLocalAddress.As16()
	payload := append(p.header(0, at), local[:]...)
	payload = binary.BigEndian.AppendUint16(payload, 179)
	payload = binary.BigEndian.AppendUint16(payload, 54321)
	payload = append(payload, bmpFeederOpen(bmpFeederLocalAS, bmpFeederLocalID)...)
	payload = append(payload, bmpFeederOpen(p.as, p.id)...)
	return bmpHeader04(bmpFeederPeerUp, payload)
}

// route builds a Route Monitoring message that carries update on the stream the
// flags name.
func (p *bmpFeederPeer) route(flags byte, at uint32, update []byte) []byte {
	return bmpHeader04(bmpFeederRouteMonitoring, append(p.header(flags, at), update...))
}

// bmpFeederBGP frames body as one BGP message (RFC 4271 Section 4.1): a
// 16-octet marker, a 2-octet length that counts the header, and the type.
func bmpFeederBGP(kind byte, body []byte) []byte {
	message := slices.Repeat([]byte{0xff}, 16)
	message = binary.BigEndian.AppendUint16(message, uint16(19+len(body)))
	return append(append(message, kind), body...)
}

// bmpFeederOpen builds an OPEN with no optional parameter (RFC 4271 Section 4.2).
func bmpFeederOpen(as uint16, id netip.Addr) []byte {
	identifier := id.As4()
	body := binary.BigEndian.AppendUint16([]byte{4}, as)
	body = binary.BigEndian.AppendUint16(body, bmpFeederHoldTime)
	body = append(body, identifier[:]...)
	return bmpFeederBGP(1, append(body, 0))
}

// bmpFeederUpdate builds an UPDATE that announces prefix (RFC 4271 Section
// 4.3). An IPv4 prefix goes in the NLRI field after a NEXT_HOP attribute, and an
// IPv6 one in MP_REACH_NLRI (RFC 4760 Section 3). optional attributes follow
// the next hop.
func bmpFeederUpdate(path []uint32, nextHop netip.Addr, prefix netip.Prefix, optional ...[]byte) []byte {
	segment := []byte{2, byte(len(path))}
	for _, as := range path {
		segment = binary.BigEndian.AppendUint32(segment, as)
	}
	attributes := slices.Concat(bmpFeederAttribute(0x40, 1, []byte{0}), bmpFeederAttribute(0x40, 2, segment))
	nlri := append([]byte{byte(prefix.Bits())}, prefix.Addr().AsSlice()[:(prefix.Bits()+7)/8]...)
	if prefix.Addr().Is4() {
		attributes = append(attributes, bmpFeederAttribute(0x40, 3, nextHop.AsSlice())...)
	} else {
		// AFI 2, SAFI 1, the next hop's length, the next hop, one reserved octet.
		reach := append([]byte{0, 2, 1, 16}, nextHop.AsSlice()...)
		attributes = append(attributes, bmpFeederAttribute(0x80, 14, slices.Concat(reach, []byte{0}, nlri))...)
		nlri = nil
	}
	attributes = append(attributes, slices.Concat(optional...)...)
	body := binary.BigEndian.AppendUint16([]byte{0, 0}, uint16(len(attributes)))
	return bmpFeederBGP(2, slices.Concat(body, attributes, nlri))
}

// bmpFeederAttribute builds one path attribute with a 1-octet length.
func bmpFeederAttribute(flags, code byte, value []byte) []byte {
	return append([]byte{flags, code, byte(len(value))}, value...)
}

func bmpFeederMED(value uint32) []byte {
	return bmpFeederAttribute(0x80, 4, binary.BigEndian.AppendUint32(nil, value))
}

func bmpFeederCommunity(as, value uint16) []byte {
	return bmpFeederAttribute(0xc0, 8, binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, as), value))
}
