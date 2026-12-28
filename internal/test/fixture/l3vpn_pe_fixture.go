// Design: docs/architecture/plugin/rib-storage-design.md -- L3VPN PE BGP backbone peer, CLI JSON verification, and check driver
// Design: docs/architecture/mpls/mpls-kernel.md -- per-(VRF, AF) OpPop label range (100000..1048575) and table-id readback
// Related: register_l3vpn_pe.go -- fixture registrations
// Related: l3vpn_pe_fixture_linux.go -- Linux kernel netlink checks for L3VPN PE VRFs
// Related: l3vpn_pe_fixture_other.go -- non-Linux stub
// Related: vpp_l3vpn_pe_fixture.go -- VPP stub L3VPN PE fixture

package fixture

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	l3vpnPEPeerDriverName  = "plugin/ni-l3vpn-pe-peer"
	l3vpnPECheckDriverName = "plugin/ni-l3vpn-pe-check"

	l3vpnPEKernelModeInitial  = "initial"
	l3vpnPEKernelModeReloaded = "reloaded"
	l3vpnPEKernelModeForked   = "forked"

	l3vpnPEKernelTableCustA  = uint32(1001)
	l3vpnPEKernelTableCustB  = uint32(1002)
	l3vpnPEKernelTableStatic = uint32(1003)

	l3vpnPEVRFNameCustA  = "cust-a"
	l3vpnPEVRFNameCustB  = "cust-b"
	l3vpnPEVRFNameStatic = "cust-static"

	l3vpnPELabelMin = uint32(100000)
	l3vpnPELabelMax = mplsfib.MaxLabel

	l3vpnPEASLocal uint32 = 65000

	l3vpnPECoreTransportV4Pfx  = "203.0.113.1/32"
	l3vpnPECoreTransportV4NH   = "192.0.2.1"
	l3vpnPECoreTransportV4Addr = "203.0.113.1"
	l3vpnPECoreTransportV4Lbl  = uint32(100)

	l3vpnPECoreTransportV6Pfx  = "2001:db8:ffff::1/128"
	l3vpnPECoreTransportV6NH   = "2001:db8:2::1"
	l3vpnPECoreTransportV6Addr = "2001:db8:ffff::1"
	l3vpnPECoreTransportV6Lbl  = uint32(101)

	l3vpnPECustAV4Pfx   = "10.10.0.0/24"
	l3vpnPECustAV4Lbl   = uint32(200)
	l3vpnPECustAV6Pfx   = "2001:db8:10::/48"
	l3vpnPECustAV6Lbl   = uint32(300)
	l3vpnPECustBV4Pfx   = "10.20.0.0/24"
	l3vpnPECustBV4Lbl   = uint32(201)
	l3vpnPECustBV6Pfx   = "2001:db8:20::/48"
	l3vpnPECustBV6Lbl   = uint32(301)
	l3vpnPEStaticV4Pfx  = "10.30.0.0/24"
	l3vpnPEStaticV4Lbl  = uint32(202)
	l3vpnPEStaticV6Pfx  = "2001:db8:30::/48"
	l3vpnPEStaticV6Lbl  = uint32(302)
	l3vpnPEStaticOwnPfx = "10.30.1.0/24"
	l3vpnPEStaticOwnNH  = "192.0.30.2"
	l3vpnPEUnmatchV4Pfx = "10.99.0.0/24"
	l3vpnPEUnmatchV4Lbl = uint32(299)
	l3vpnPEUnmatchV6Pfx = "2001:db8:99::/48"
	l3vpnPEUnmatchV6Lbl = uint32(399)

	l3vpnPERDCustA     = "65000:10"
	l3vpnPERDRemoteRed = "65001:10"
	l3vpnPERDCustB     = "65000:20"
	l3vpnPERDStatic    = "65000:30"
	l3vpnPERTCustA     = "65000:10"
	l3vpnPERTCustB     = "65000:20"
	l3vpnPERTStatic    = "65000:30"
	l3vpnPERTUnmatch   = "65000:99"

	l3vpnPEFamVPNv4 = "ipv4/mpls-vpn"
	l3vpnPEFamVPNv6 = "ipv6/mpls-vpn"

	l3vpnPEPeerListeningBanner = "L3VPN-PE-PEER: listening on "
)

type l3vpnPEPeerUpdate struct {
	Family        string   `json:"family"`
	RD            string   `json:"rd"`
	Prefix        string   `json:"prefix"`
	Labels        []uint32 `json:"labels"`
	RouteTargets  []string `json:"route-targets"`
	KernelPopSeen bool     `json:"kernel-pop-seen"`
	KernelPopVRF  string   `json:"kernel-pop-vrf,omitempty"`
	KernelPopTbl  uint32   `json:"kernel-pop-table,omitempty"`
	KernelPopErr  string   `json:"kernel-pop-error,omitempty"`
}

type l3vpnPEPeerState struct {
	SessionCount int                 `json:"session-count"`
	Established  bool                `json:"established"`
	ReceivedVPN  []l3vpnPEPeerUpdate `json:"received-vpn"`
}

type l3vpnNetworkInstanceRow struct {
	Name               string   `json:"name"`
	TableID            uint32   `json:"table-id"`
	State              string   `json:"state"`
	RouteDistinguisher string   `json:"route-distinguisher,omitempty"`
	RouteTargetImport  []string `json:"route-target-import,omitempty"`
	RouteTargetExport  []string `json:"route-target-export,omitempty"`
}

type l3vpnVPPRouteSpec struct {
	af          string
	rd          string
	prefix      string
	nextHop     string
	labels      []uint32
	routeTarget string
}

type l3vpnPEPeerConfig struct {
	port            int
	stateFile       string
	sendV6Transport bool
	vppOnly         bool
	verifyKernelPop bool
}

type l3vpnPEPeerServer struct {
	cfg      l3vpnPEPeerConfig
	listener net.Listener
	mu       sync.Mutex
	state    l3vpnPEPeerState
	done     chan struct{}
}

func startL3VPNPEPeerServer(ctx context.Context, cfg l3vpnPEPeerConfig) (*l3vpnPEPeerServer, error) {
	addr := net.JoinHostPort(addrLoopback, strconv.Itoa(cfg.port))
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp4", addr)
	if err != nil {
		return nil, fmt.Errorf("listen L3VPN PE BGP peer on %s: %w", addr, err)
	}
	srv := &l3vpnPEPeerServer{
		cfg:      cfg,
		listener: ln,
		done:     make(chan struct{}),
	}
	go srv.acceptLoop(ctx)
	return srv, nil
}

func (s *l3vpnPEPeerServer) stop() {
	_ = s.listener.Close()
	<-s.done
}

func (s *l3vpnPEPeerServer) acceptLoop(ctx context.Context) {
	defer close(s.done)
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.handleConnection(ctx, conn)
	}
}

func (s *l3vpnPEPeerServer) handleConnection(ctx context.Context, conn net.Conn) {
	defer conn.Close() //nolint:errcheck // session cleanup

	if err := s.completeHandshake(conn); err != nil {
		return
	}

	s.mu.Lock()
	s.state.SessionCount++
	s.state.Established = true
	s.state.ReceivedVPN = nil
	s.mu.Unlock()
	s.flushState()

	if err := s.sendInitialRoutes(conn); err != nil {
		return
	}

	for ctx.Err() == nil {
		if err := conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
			return
		}
		msgType, payload, err := l3vpnReadBGPMessage(conn)
		if err != nil {
			if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
				continue
			}
			return
		}
		switch msgType {
		case msgtype.TypeKEEPALIVE:
			if _, werr := conn.Write(message.PackTo(&message.Keepalive{}, nil)); werr != nil {
				return
			}
		case msgtype.TypeUPDATE:
			if len(payload) == 0 {
				continue
			}
			s.recordReceivedUpdate(payload)
		case msgtype.TypeNOTIFICATION:
			return
		case msgtype.TypeOPEN, msgtype.TypeROUTEREFRESH:
			continue
		default:
			// Open wire message type set; ignore unexpected codes.
			continue
		}
	}
}

func (s *l3vpnPEPeerServer) completeHandshake(conn net.Conn) error {
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	msgType, _, err := l3vpnReadBGPMessage(conn)
	if err != nil {
		return err
	}
	if msgType != msgtype.TypeOPEN {
		return fmt.Errorf("expected BGP OPEN, got type %d", msgType)
	}

	openMsg := l3vpnBuildPeerOpen(l3vpnPEASLocal, netip.MustParseAddr(l3vpnPECoreTransportV4NH), s.cfg.sendV6Transport)
	if _, err := conn.Write(message.PackTo(openMsg, nil)); err != nil {
		return err
	}
	if _, err := conn.Write(message.PackTo(&message.Keepalive{}, nil)); err != nil {
		return err
	}
	msgType, _, err = l3vpnReadBGPMessage(conn)
	if err != nil {
		return err
	}
	if msgType != msgtype.TypeKEEPALIVE {
		return fmt.Errorf("expected BGP KEEPALIVE, got type %d", msgType)
	}
	return conn.SetDeadline(time.Time{})
}

func (s *l3vpnPEPeerServer) sendInitialRoutes(conn net.Conn) error {
	ub := message.NewUpdateBuilder(l3vpnPEASLocal, true, true, false)

	// Transport LSP 1/4 for 203.0.113.1/32 via 192.0.2.1 (label 100).
	if err := l3vpnSendLabeledRoute(conn, ub, l3vpnPECoreTransportV4Pfx, l3vpnPECoreTransportV4NH, l3vpnPECoreTransportV4Lbl); err != nil {
		return err
	}
	if s.cfg.sendV6Transport {
		// Transport LSP 2/4 for 2001:db8:ffff::1/128 via 2001:db8:2::1 (label 101).
		if err := l3vpnSendLabeledRoute(conn, ub, l3vpnPECoreTransportV6Pfx, l3vpnPECoreTransportV6NH, l3vpnPECoreTransportV6Lbl); err != nil {
			return err
		}
	}

	specs := l3vpnPeerRoutesForMode(s.cfg.vppOnly, s.cfg.sendV6Transport)
	for _, spec := range specs {
		if err := l3vpnSendVPNRoute(conn, ub, spec); err != nil {
			return err
		}
	}
	// End-of-RIB for IPv4 unicast + MP EORs for negotiated families.
	if _, err := conn.Write(message.PackTo(&message.Update{}, nil)); err != nil {
		return err
	}
	eorFamilies := [][2]uint16{{1, 4}, {1, 128}, {2, 128}}
	if s.cfg.sendV6Transport {
		eorFamilies = append(eorFamilies, [2]uint16{2, 4})
	}
	for _, afiSafi := range eorFamilies {
		if err := l3vpnSendMPEOR(conn, afiSafi[0], byte(afiSafi[1])); err != nil {
			return err
		}
	}
	return nil
}

func l3vpnPeerRoutesForMode(vppOnly, sendV6Transport bool) []l3vpnVPPRouteSpec {
	if vppOnly {
		return []l3vpnVPPRouteSpec{
			{
				af:          l3vpnPEFamVPNv4,
				rd:          l3vpnPERDRemoteRed,
				prefix:      "10.99.0.0/24",
				nextHop:     l3vpnPECoreTransportV4Addr,
				labels:      []uint32{l3vpnPECustAV4Lbl},
				routeTarget: l3vpnPERTCustA,
			},
			{
				af:          l3vpnPEFamVPNv6,
				rd:          l3vpnPERDRemoteRed,
				prefix:      "2001:db8:99::/48",
				nextHop:     "::ffff:" + l3vpnPECoreTransportV4Addr,
				labels:      []uint32{l3vpnPECustAV6Lbl},
				routeTarget: l3vpnPERTCustA,
			},
			{
				af:          l3vpnPEFamVPNv4,
				rd:          "65001:98",
				prefix:      fibWithholdPrefix,
				nextHop:     l3vpnPECoreTransportV4Addr,
				labels:      []uint32{l3vpnPEUnmatchV4Lbl},
				routeTarget: l3vpnPERTUnmatch,
			},
		}
	}
	v6NH := "::ffff:" + l3vpnPECoreTransportV4Addr
	if sendV6Transport {
		v6NH = l3vpnPECoreTransportV6Addr
	}
	return []l3vpnVPPRouteSpec{
		{af: l3vpnPEFamVPNv4, rd: l3vpnPERDRemoteRed, prefix: l3vpnPECustAV4Pfx, nextHop: l3vpnPECoreTransportV4Addr, labels: []uint32{l3vpnPECustAV4Lbl}, routeTarget: l3vpnPERTCustA},
		{af: l3vpnPEFamVPNv6, rd: l3vpnPERDRemoteRed, prefix: l3vpnPECustAV6Pfx, nextHop: v6NH, labels: []uint32{l3vpnPECustAV6Lbl}, routeTarget: l3vpnPERTCustA},
		{af: l3vpnPEFamVPNv4, rd: "65001:20", prefix: l3vpnPECustBV4Pfx, nextHop: l3vpnPECoreTransportV4Addr, labels: []uint32{l3vpnPECustBV4Lbl}, routeTarget: l3vpnPERTCustB},
		{af: l3vpnPEFamVPNv6, rd: "65001:20", prefix: l3vpnPECustBV6Pfx, nextHop: v6NH, labels: []uint32{l3vpnPECustBV6Lbl}, routeTarget: l3vpnPERTCustB},
		{af: l3vpnPEFamVPNv4, rd: "65001:30", prefix: l3vpnPEStaticV4Pfx, nextHop: l3vpnPECoreTransportV4Addr, labels: []uint32{l3vpnPEStaticV4Lbl}, routeTarget: l3vpnPERTStatic},
		{af: l3vpnPEFamVPNv6, rd: "65001:30", prefix: l3vpnPEStaticV6Pfx, nextHop: v6NH, labels: []uint32{l3vpnPEStaticV6Lbl}, routeTarget: l3vpnPERTStatic},
		{af: l3vpnPEFamVPNv4, rd: "65001:99", prefix: l3vpnPEUnmatchV4Pfx, nextHop: l3vpnPECoreTransportV4Addr, labels: []uint32{l3vpnPEUnmatchV4Lbl}, routeTarget: l3vpnPERTUnmatch},
		{af: l3vpnPEFamVPNv6, rd: "65001:99", prefix: l3vpnPEUnmatchV6Pfx, nextHop: v6NH, labels: []uint32{l3vpnPEUnmatchV6Lbl}, routeTarget: l3vpnPERTUnmatch},
	}
}

func (s *l3vpnPEPeerServer) recordReceivedUpdate(payload []byte) {
	sections, err := wire.ParseUpdateSections(payload)
	if err != nil {
		return
	}
	attrs := sections.Attrs(payload)
	if len(attrs) == 0 {
		return
	}
	_, _, mpVal, hasMP := attribute.AttrFind(attrs, attribute.AttrMPReachNLRI)
	if !hasMP {
		return
	}
	if len(mpVal) < 5 {
		return
	}
	afi := binary.BigEndian.Uint16(mpVal[0:2])
	safi := mpVal[2]
	if safi != byte(attribute.SAFIVPN) {
		return
	}
	nhLen := int(mpVal[3])
	nlriOff := 4 + nhLen + 1
	if nlriOff >= len(mpVal) {
		return
	}

	rts, hasRTs := l3vpnExtractWireRTs(attrs)
	if !hasRTs {
		rts = nil
	}
	decoded := l3vpnDecodeWireVPNNLRIs(afi, mpVal[nlriOff:])
	if len(decoded) == 0 {
		return
	}

	famName := l3vpnPEFamVPNv4
	if afi == 2 {
		famName = l3vpnPEFamVPNv6
	}

	for i := range decoded {
		rec := l3vpnPEPeerUpdate{
			Family:       famName,
			RD:           decoded[i].rd,
			Prefix:       decoded[i].prefix,
			Labels:       decoded[i].labels,
			RouteTargets: rts,
		}
		if s.cfg.verifyKernelPop && len(decoded[i].labels) > 0 {
			vrfName, tableID, seen, popErr := l3vpnVerifyKernelPopForLabel(decoded[i].labels[0])
			rec.KernelPopSeen = seen
			rec.KernelPopVRF = vrfName
			rec.KernelPopTbl = tableID
			if popErr != nil {
				rec.KernelPopErr = popErr.Error()
			}
		}
		s.mu.Lock()
		s.state.ReceivedVPN = append(s.state.ReceivedVPN, rec)
		s.mu.Unlock()
	}
	s.flushState()
}

func (s *l3vpnPEPeerServer) flushState() {
	if s.cfg.stateFile == "" {
		return
	}
	s.mu.Lock()
	data, err := json.Marshal(&s.state)
	s.mu.Unlock()
	if err != nil {
		return
	}
	_ = busWriteAtomicFile(s.cfg.stateFile, string(data)+"\n")
}

type decodedWireVPN struct {
	rd     string
	labels []uint32
	prefix string
}

func l3vpnDecodeWireVPNNLRIs(afi uint16, buf []byte) []decodedWireVPN {
	var out []decodedWireVPN
	for len(buf) > 0 {
		bitLen := int(buf[0])
		byteLen := (bitLen + 7) / 8
		if 1+byteLen > len(buf) {
			break
		}
		entry := buf[1 : 1+byteLen]
		buf = buf[1+byteLen:]

		labelEntries, rem, err := nlri.ParseLabelStack(entry)
		if err != nil {
			continue
		}
		if len(rem) < 8 {
			continue
		}
		rd, err := nlri.ParseRouteDistinguisher(rem[:8])
		if err != nil {
			continue
		}
		pfxBits := bitLen - len(labelEntries)*24 - 64
		if pfxBits < 0 {
			continue
		}
		pfxBytes := nlri.PrefixBytes(pfxBits)
		if len(rem[8:]) < pfxBytes {
			continue
		}
		var addr netip.Addr
		if afi == 2 {
			var b [16]byte
			copy(b[:], rem[8:8+pfxBytes])
			addr = netip.AddrFrom16(b)
		} else {
			var b [4]byte
			copy(b[:], rem[8:8+pfxBytes])
			addr = netip.AddrFrom4(b)
		}
		pfx, err := addr.Prefix(pfxBits)
		if err != nil {
			continue
		}
		out = append(out, decodedWireVPN{
			rd:     rd.String(),
			labels: nlri.LabelValues(labelEntries),
			prefix: pfx.String(),
		})
	}
	return out
}

func l3vpnExtractWireRTs(attrs []byte) ([]string, bool) {
	_, _, val, ok := attribute.AttrFind(attrs, attribute.AttrExtCommunity)
	if !ok {
		return nil, false
	}
	var out []string
	for off := 0; off+8 <= len(val); off += 8 {
		var ec attribute.ExtendedCommunity
		copy(ec[:], val[off:off+8])
		if !attribute.IsRouteTarget(ec) {
			continue
		}
		if s, err := attribute.FormatRouteTarget(ec); err == nil {
			out = append(out, s)
		}
	}
	return out, true
}

func l3vpnBuildPeerOpen(asn uint32, routerID netip.Addr, sendV6Transport bool) *message.Open {
	caps := make([]byte, 0, 38)
	families := [][2]uint16{{1, 1}, {1, 4}, {1, 128}, {2, 128}}
	if sendV6Transport {
		families = append(families, [2]uint16{2, 4})
	}
	for _, fam := range families {
		caps = append(caps, 1, 4, byte(fam[0]>>8), byte(fam[0]), 0, byte(fam[1]))
	}
	// Route Refresh (code 2) followed by 4-Octet AS (code 65).
	caps = append(caps, 2, 0, 65, 4, byte(asn>>24), byte(asn>>16), byte(asn>>8), byte(asn))

	optParams := make([]byte, 2+len(caps))
	optParams[0] = 2 // Capabilities Optional Parameter
	optParams[1] = byte(len(caps))
	copy(optParams[2:], caps)

	id := routerID.As4()
	myAS := uint16(asn)
	if asn > 65535 {
		myAS = message.AS_TRANS
	}
	return &message.Open{
		Version:        4,
		MyAS:           myAS,
		ASN4:           asn,
		HoldTime:       180,
		BGPIdentifier:  binary.BigEndian.Uint32(id[:]),
		OptionalParams: optParams,
	}
}

func l3vpnReadBGPMessage(conn net.Conn) (msgtype.MessageType, []byte, error) {
	var hdr [19]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return 0, nil, err
	}
	length := int(binary.BigEndian.Uint16(hdr[16:18]))
	if length < 19 {
		return 0, nil, fmt.Errorf("invalid BGP length %d", length)
	}
	bodyLen := length - 19
	var body []byte
	if bodyLen > 0 {
		body = make([]byte, bodyLen)
		if _, err := io.ReadFull(conn, body); err != nil {
			return 0, nil, err
		}
	}
	return msgtype.MessageType(hdr[18]), body, nil
}

func l3vpnSendLabeledRoute(conn net.Conn, ub *message.UpdateBuilder, prefix, nextHop string, label uint32) error {
	pfx, err := netip.ParsePrefix(prefix)
	if err != nil {
		return err
	}
	nh, err := netip.ParseAddr(nextHop)
	if err != nil {
		return err
	}
	upd := ub.BuildLabeledUnicast(&message.LabeledUnicastParams{
		Prefix:             pfx,
		NextHop:            nh,
		Labels:             []uint32{label},
		Origin:             attribute.OriginIGP,
		LocalPreference:    100,
		HasLocalPreference: true,
	})
	if upd == nil {
		return fmt.Errorf("BuildLabeledUnicast returned nil for %s via %s", prefix, nextHop)
	}
	return l3vpnWritePacket(conn, message.PackTo(upd, nil))
}

func l3vpnSendVPNRoute(conn net.Conn, ub *message.UpdateBuilder, spec l3vpnVPPRouteSpec) error {
	rd, err := nlri.ParseRDString(spec.rd)
	if err != nil {
		return err
	}
	pfx, err := netip.ParsePrefix(spec.prefix)
	if err != nil {
		return err
	}
	nh, err := netip.ParseAddr(spec.nextHop)
	if err != nil {
		return err
	}
	rt, err := attribute.ParseRouteTarget(spec.routeTarget)
	if err != nil {
		return err
	}
	upd := ub.BuildVPN(&message.VPNParams{
		Prefix:             pfx,
		NextHop:            nh,
		Labels:             spec.labels,
		RDBytes:            [8]byte(rd.Bytes()),
		Origin:             attribute.OriginIGP,
		LocalPreference:    100,
		HasLocalPreference: true,
		ExtCommunityBytes:  rt[:],
	})
	if upd == nil {
		return fmt.Errorf("BuildVPN returned nil for %s", spec.prefix)
	}
	return l3vpnWritePacket(conn, message.PackTo(upd, nil))
}

func l3vpnSendMPEOR(conn net.Conn, afi uint16, safi byte) error {
	attr := []byte{
		byte(attribute.FlagOptional),
		byte(attribute.AttrMPUnreachNLRI),
		3,
		byte(afi >> 8), byte(afi), safi,
	}
	return l3vpnWritePacket(conn, message.PackTo(&message.Update{PathAttributes: attr}, nil))
}

func l3vpnWritePacket(conn net.Conn, packet []byte) error {
	if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	n, err := conn.Write(packet)
	if err != nil {
		return err
	}
	if n != len(packet) {
		return io.ErrShortWrite
	}
	return conn.SetWriteDeadline(time.Time{})
}

// l3vpnPEPeerDriver implements `le test fixture plugin/ni-l3vpn-pe-peer <port> <state-file>`.
func l3vpnPEPeerDriver(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: plugin/ni-l3vpn-pe-peer <port> <state-file>")
	}
	port, err := parsePort(args, 0)
	if err != nil {
		return err
	}
	srv, err := startL3VPNPEPeerServer(ctx, l3vpnPEPeerConfig{
		port:            port,
		stateFile:       args[1],
		sendV6Transport: true,
		verifyKernelPop: true,
	})
	if err != nil {
		return err
	}
	defer srv.stop()

	var msg textbuf.Buffer
	msg.Str(l3vpnPEPeerListeningBanner).Str(addrLoopback).Byte(':').Int(int64(port)).Byte('\n')
	if err := msg.StdErr(); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}

// l3vpnCLIRunJSON executes `ze cli -c <cmd>` against the active CLI env (or an
// explicit SSH env override) and JSON-unmarshals stdout into dst.
func l3vpnCLIRunJSON(ctx context.Context, envSlice []string, cmd string, dst any) error {
	cli := exec.CommandContext(ctx, "ze", "cli", "-c", cmd) //nolint:gosec // fixture executes fixed ze CLI show command
	if len(envSlice) > 0 {
		cli.Env = envSlice
	}
	var diagnostics bytes.Buffer
	cli.Stderr = &diagnostics
	output, err := cli.Output()
	if err != nil {
		return fmt.Errorf("ze cli -c %q: %w: %s%s", cmd, err, output, diagnostics.Bytes())
	}
	if err := json.Unmarshal(output, dst); err != nil {
		return fmt.Errorf("decode %q: %w: %s", cmd, err, output)
	}
	return nil
}

func l3vpnCanonicalRD(raw string) string {
	rd, err := nlri.ParseRDString(raw)
	if err != nil {
		return raw
	}
	return rd.String()
}

func l3vpnVerifyNetworkInstanceRow(
	rows []l3vpnNetworkInstanceRow,
	name string,
	wantTable uint32,
	wantRD string,
	wantImports []string,
	wantExports []string,
) error {
	wantCanonicalRD := l3vpnCanonicalRD(wantRD)
	for i := range rows {
		r := &rows[i]
		if r.Name != name {
			continue
		}
		if r.TableID != wantTable {
			return fmt.Errorf("network instance %s table-id = %d, want %d", name, r.TableID, wantTable)
		}
		if r.RouteDistinguisher != wantCanonicalRD {
			return fmt.Errorf("network instance %s route-distinguisher = %q, want %q", name, r.RouteDistinguisher, wantCanonicalRD)
		}
		if !slices.Equal(r.RouteTargetImport, wantImports) {
			return fmt.Errorf("network instance %s route-target-import = %v, want %v", name, r.RouteTargetImport, wantImports)
		}
		if !slices.Equal(r.RouteTargetExport, wantExports) {
			return fmt.Errorf("network instance %s route-target-export = %v, want %v", name, r.RouteTargetExport, wantExports)
		}
		return nil
	}
	return fmt.Errorf("network instance %s missing from show network instance | json", name)
}

// l3vpnVerifyForwardingVRFPops verifies that show mpls forwarding | json lists
// exact count distinct VRF pop rows for tableID in the L3VPN range
// 100000..1048575 (and optionally matching device name).
func l3vpnVerifyForwardingVRFPops(entries []mplsfib.ForwardingEntry, tableID uint32, wantDevice string, wantCount int) ([]uint32, error) {
	var labels []uint32
	for i := range entries {
		e := &entries[i]
		if e.Operation != l3vpnOpPop {
			continue
		}
		if e.TableID == nil {
			continue
		}
		if *e.TableID != tableID {
			continue
		}
		if wantDevice != "" && e.Device != wantDevice {
			continue
		}
		if len(e.OutLabels) != 0 {
			return nil, fmt.Errorf("VRF pop in-label %d (table %d) unexpectedly carries out-labels %v", e.InLabel, tableID, e.OutLabels)
		}
		lbl := uint32(e.InLabel)
		if lbl < l3vpnPELabelMin {
			return nil, fmt.Errorf("VRF pop in-label %d (table %d) outside partitioned range [%d..%d]", lbl, tableID, l3vpnPELabelMin, l3vpnPELabelMax)
		}
		if lbl > l3vpnPELabelMax {
			return nil, fmt.Errorf("VRF pop in-label %d (table %d) outside partitioned range [%d..%d]", lbl, tableID, l3vpnPELabelMin, l3vpnPELabelMax)
		}
		if !slices.Contains(labels, lbl) {
			labels = append(labels, lbl)
		}
	}
	if len(labels) != wantCount {
		return nil, fmt.Errorf("table %d VRF pop count = %d (%v), want %d", tableID, len(labels), labels, wantCount)
	}
	return labels, nil
}

func l3vpnVerifyForwardingPush(entries []mplsfib.ForwardingEntry, tableID uint32, fec string, wantLabels []int) error {
	for i := range entries {
		e := &entries[i]
		if e.Operation != l3vpnOpPush {
			continue
		}
		if e.TableID == nil {
			continue
		}
		if *e.TableID != tableID {
			continue
		}
		if e.FEC != fec {
			continue
		}
		if !slices.Equal(e.OutLabels, wantLabels) {
			return fmt.Errorf("show mpls forwarding push %s table %d out-labels = %v, want %v", fec, tableID, e.OutLabels, wantLabels)
		}
		return nil
	}
	return fmt.Errorf("show mpls forwarding missing push %s in table %d", fec, tableID)
}

func l3vpnReadPeerState(stateFile string) (l3vpnPEPeerState, error) {
	data, err := os.ReadFile(stateFile) //nolint:gosec // fixture workdir file
	if err != nil {
		return l3vpnPEPeerState{}, err
	}
	var st l3vpnPEPeerState
	if err := json.Unmarshal(data, &st); err != nil {
		return l3vpnPEPeerState{}, err
	}
	return st, nil
}

func l3vpnAwaitPeerOriginatedStatic(ctx context.Context, stateFile string, wantStaticLabels []uint32) error {
	var lastErr error
	ok := Poll(ctx, WaitAttempts(60, 100*time.Millisecond, 150), 100*time.Millisecond, func() bool {
		st, err := l3vpnReadPeerState(stateFile)
		if err != nil {
			lastErr = err
			return false
		}
		for i := range st.ReceivedVPN {
			u := &st.ReceivedVPN[i]
			if u.Family != l3vpnPEFamVPNv4 {
				continue
			}
			if u.RD != l3vpnCanonicalRD(l3vpnPERDStatic) {
				continue
			}
			if u.Prefix != l3vpnPEStaticOwnPfx {
				continue
			}
			if !slices.Contains(u.RouteTargets, l3vpnPERTStatic) {
				lastErr = fmt.Errorf("originated VPNv4 %s missing RT %s (got %v)", l3vpnPEStaticOwnPfx, l3vpnPERTStatic, u.RouteTargets)
				return false
			}
			if len(u.Labels) != 1 {
				lastErr = fmt.Errorf("originated VPNv4 %s label count = %d, want 1", l3vpnPEStaticOwnPfx, len(u.Labels))
				return false
			}
			if !slices.Contains(wantStaticLabels, u.Labels[0]) {
				lastErr = fmt.Errorf("originated VPNv4 %s label %d not in kernel cust-static OpPop labels %v", l3vpnPEStaticOwnPfx, u.Labels[0], wantStaticLabels)
				return false
			}
			if !u.KernelPopSeen {
				lastErr = fmt.Errorf("originated VPNv4 %s advertised before kernel AF_MPLS OpPop existed (%s)", l3vpnPEStaticOwnPfx, u.KernelPopErr)
				return false
			}
			if u.KernelPopTbl != l3vpnPEKernelTableStatic {
				lastErr = fmt.Errorf("originated VPNv4 %s label %d mapped to kernel table %d, want %d", l3vpnPEStaticOwnPfx, u.Labels[0], u.KernelPopTbl, l3vpnPEKernelTableStatic)
				return false
			}
			lastErr = nil
			return true
		}
		lastErr = fmt.Errorf("backbone peer has not yet received originated VPNv4 %s (received=%d)", l3vpnPEStaticOwnPfx, len(st.ReceivedVPN))
		return false
	})
	if !ok {
		return lastErr
	}
	return nil
}
