//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- live Linux kernel verification of single-arbiter IP ownership and AF_MPLS restart reclaim
// Related: ldp_neighbor_linux.go -- two-namespace veth link and RFC 5036 Hello/session neighbor
// Related: register_ldp_label_ownership_linux.go -- fixture registrations
// Related: storage_consumer_tc.go -- multi-daemon crash/restart pattern on disk storage

package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// RFC 5036 message and TLV types used by the label-ownership scenarios on top
// of ldp_neighbor_linux.go.
const (
	ldpWireAddress       uint16 = 0x0300
	ldpWireLabelMapping  uint16 = 0x0400
	ldpWireLabelWithdraw uint16 = 0x0402

	ldpWireFECTLV          uint16 = 0x0100
	ldpWireAddressListTLV  uint16 = 0x0101
	ldpWireGenericLabelTLV uint16 = 0x0200

	ldpWireFECPrefix uint8  = 0x02
	ldpWireAFIIPv4   uint16 = 1
)

// RFC 4271 / RFC 8277 / RFC 4724 wire values for the lightweight passive
// BGP labeled-unicast peer used in the label-ownership scenarios.
const (
	bgpHeaderOctets     = 19
	bgpMsgOpen          = 1
	bgpMsgUpdate        = 2
	bgpMsgNotification  = 3
	bgpMsgKeepalive     = 4
	bgpVersion4         = 4
	bgpHoldTimeSec      = 90
	bgpPeerASN          = 65002
	bgpZeASN            = 65001
	bgpCapMP            = 1
	bgpCapGR            = 64
	bgpCapASN4          = 65
	bgpAFIIPv4          = 1
	bgpSAFIMPLSLabel    = 4
	bgpGRRestartFlag    = 0x80
	bgpGRForwardingFlag = 0x80
	bgpPeerReadWait     = 15 * time.Second
)

// Shared prefixes, labels, and device names for the three label-ownership scenarios.
const (
	ldpOwnerPrefixPrimary = "198.51.100.0/24"
	ldpOwnerPrefixControl = "198.51.101.0/24"
	ldpOwnerPrefixSwept   = "198.51.102.0/24"
	ldpOwnerPrefixPost    = "198.51.103.0/24"
	ldpOwnerExtraLink     = "ldpd0"
	ldpOwnerExtraCIDR     = "10.99.50.1/24"
	ldpOwnerStoreBucket0  = "meta/fib-kernel/label-owner/in-label/0"
	ldpOwnerEBGPPrio      = 20
	ldpOwnerOSPFPrio      = 110
)

// sendAddress sends an RFC 5036 Section 3.5.5 Address message advertising one
// IPv4 interface address so Ze resolves the neighbor's next hop.
func (s *ldpNeighborSession) sendAddress(addr [4]byte) error {
	const tlvValueOctets = 6 // AFI (2) + IPv4 (4)
	const params = ldpWireTLVHeaderOctets + tlvValueOctets
	var buf [ldpWirePDUHeaderOctets + ldpWireMessageHdrOctets + params]byte
	off := writeLDPPDUHeader(buf[:], ldpWireMessageHdrOctets+params)
	off = writeLDPMessageHeader(buf[:], off, ldpWireAddress, params, s.nextMessageID())
	off = writeLDPTLVHeader(buf[:], off, ldpWireAddressListTLV, tlvValueOctets)
	binary.BigEndian.PutUint16(buf[off:off+2], ldpWireAFIIPv4)
	copy(buf[off+2:off+6], addr[:])
	return s.write(buf[:off+6])
}

func writeLDPPrefixFECTLV(buf []byte, off int, prefix netip.Prefix) int {
	p := prefix.Masked()
	prefixBytes := (p.Bits() + 7) / 8
	valueLen := 4 + prefixBytes
	off = writeLDPTLVHeader(buf, off, ldpWireFECTLV, valueLen)
	buf[off] = ldpWireFECPrefix
	binary.BigEndian.PutUint16(buf[off+1:off+3], ldpWireAFIIPv4)
	buf[off+3] = uint8(p.Bits())
	addr4 := p.Addr().As4()
	copy(buf[off+4:off+4+prefixBytes], addr4[:prefixBytes])
	return off + valueLen
}

// sendLabelMapping sends an RFC 5036 Section 3.5.7 Label Mapping for an IPv4 FEC.
func (s *ldpNeighborSession) sendLabelMapping(prefix netip.Prefix, label uint32) error {
	return s.sendLabelFECMessage(ldpWireLabelMapping, prefix, label)
}

// sendLabelWithdraw sends an RFC 5036 Section 3.5.10 Label Withdraw for an IPv4 FEC.
func (s *ldpNeighborSession) sendLabelWithdraw(prefix netip.Prefix, label uint32) error {
	return s.sendLabelFECMessage(ldpWireLabelWithdraw, prefix, label)
}

func (s *ldpNeighborSession) sendLabelFECMessage(msgType uint16, prefix netip.Prefix, label uint32) error {
	p := prefix.Masked()
	prefixBytes := (p.Bits() + 7) / 8
	fecTLVLen := ldpWireTLVHeaderOctets + 4 + prefixBytes
	labelTLVLen := ldpWireTLVHeaderOctets + 4
	params := fecTLVLen + labelTLVLen
	buf := make([]byte, ldpWirePDUHeaderOctets+ldpWireMessageHdrOctets+params)
	off := writeLDPPDUHeader(buf, ldpWireMessageHdrOctets+params)
	off = writeLDPMessageHeader(buf, off, msgType, params, s.nextMessageID())
	off = writeLDPPrefixFECTLV(buf, off, p)
	off = writeLDPTLVHeader(buf, off, ldpWireGenericLabelTLV, 4)
	binary.BigEndian.PutUint32(buf[off:off+4], label)
	return s.write(buf[:off+4])
}

// bgpluTestPeer is a passive RFC 4271 + RFC 8277 (ipv4/mpls-label) + RFC 4724
// BGP peer listening on an ephemeral localhost port inside Ze's netns.
// Callers MUST call close when finished.
type bgpluTestPeer struct {
	listener *net.TCPListener
	port     int

	mu       sync.Mutex
	sessions []*bgpluTestSession
}

func openBGPLUTestPeer(ctx context.Context) (*bgpluTestPeer, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen BGP-LU test peer: %w", err)
	}
	tcpLn, ok := ln.(*net.TCPListener)
	if !ok {
		ln.Close() //nolint:errcheck // best-effort close on error path
		return nil, fmt.Errorf("BGP-LU listener is %T, want *net.TCPListener", ln)
	}
	addr, ok := tcpLn.Addr().(*net.TCPAddr)
	if !ok {
		tcpLn.Close() //nolint:errcheck // best-effort close on error path
		return nil, fmt.Errorf("BGP-LU listener addr is %T, want *net.TCPAddr", tcpLn.Addr())
	}
	return &bgpluTestPeer{listener: tcpLn, port: addr.Port}, nil
}

func (p *bgpluTestPeer) close() error {
	p.mu.Lock()
	sessions := p.sessions
	p.sessions = nil
	p.mu.Unlock()
	var err error
	for _, s := range sessions {
		err = errors.Join(err, s.close())
	}
	if closeErr := p.listener.Close(); closeErr != nil {
		if !errors.Is(closeErr, net.ErrClosed) {
			err = errors.Join(err, closeErr)
		}
	}
	return err
}

// bgpluOpenInfo records the Graceful Restart capability bits observed in Ze's OPEN.
type bgpluOpenInfo struct {
	grFound        bool
	grRestartState bool
	grMPLSFwdState bool
}

// bgpluTestSession is one established TCP session with Ze. One drain worker
// keeps the socket read and answers KEEPALIVEs until close joins it.
type bgpluTestSession struct {
	conn *net.TCPConn
	open bgpluOpenInfo

	writeMu   sync.Mutex
	closeOnce sync.Once
	closeErr  error
	drained   chan struct{}
}

func (p *bgpluTestPeer) acceptSession(deadline time.Time) (*bgpluTestSession, error) {
	if err := p.listener.SetDeadline(deadline); err != nil {
		return nil, fmt.Errorf("arm BGP accept deadline: %w", err)
	}
	conn, err := p.listener.AcceptTCP()
	if err != nil {
		return nil, fmt.Errorf("accept BGP-LU session: %w", err)
	}
	s := &bgpluTestSession{conn: conn}
	p.mu.Lock()
	p.sessions = append(p.sessions, s)
	p.mu.Unlock()

	if err := s.handshake(deadline); err != nil {
		_ = s.close()
		return nil, err
	}
	return s, nil
}

func (s *bgpluTestSession) handshake(deadline time.Time) error {
	msgType, body, err := readBGPMessage(s.conn, deadline)
	if err != nil {
		return fmt.Errorf("read Ze OPEN: %w", err)
	}
	if msgType != bgpMsgOpen {
		return fmt.Errorf("first BGP message type = %d, want OPEN (%d)", msgType, bgpMsgOpen)
	}
	s.open = parseBGPGRFromOpen(body)

	if err := s.writeFrame(buildBGPLUOpen()); err != nil {
		return fmt.Errorf("send peer OPEN: %w", err)
	}
	if err := s.sendKeepalive(); err != nil {
		return fmt.Errorf("send peer KEEPALIVE: %w", err)
	}

	// Wait for Ze's KEEPALIVE confirming OPEN acceptance.
	for {
		msgType, body, err := readBGPMessage(s.conn, deadline)
		if err != nil {
			return fmt.Errorf("read Ze KEEPALIVE: %w", err)
		}
		switch msgType {
		case bgpMsgKeepalive:
			s.drained = make(chan struct{})
			go s.drain()
			return nil
		case bgpMsgNotification:
			if len(body) >= 2 {
				return fmt.Errorf("ze sent NOTIFICATION code=%d subcode=%d", body[0], body[1])
			}
			return errors.New("ze sent truncated NOTIFICATION")
		}
	}
}

func (s *bgpluTestSession) drain() {
	defer close(s.drained)
	// Bounded by the TCP connection lifetime: returns when close() or Ze closes conn.
	for {
		msgType, _, err := readBGPMessage(s.conn, time.Time{})
		if err != nil {
			return
		}
		if msgType == bgpMsgKeepalive {
			if err := s.sendKeepalive(); err != nil {
				return
			}
		}
	}
}

func (s *bgpluTestSession) close() error {
	s.closeOnce.Do(func() {
		if err := s.conn.Close(); err != nil {
			if !errors.Is(err, net.ErrClosed) {
				s.closeErr = err
			}
		}
		if s.drained != nil {
			<-s.drained
		}
	})
	return s.closeErr
}

func (s *bgpluTestSession) writeFrame(frame []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.conn.SetWriteDeadline(time.Now().Add(bgpPeerReadWait)); err != nil {
		return err
	}
	_, err := s.conn.Write(frame)
	return err
}

func (s *bgpluTestSession) sendKeepalive() error {
	var buf [bgpHeaderOctets]byte
	for i := range 16 {
		buf[i] = 0xff
	}
	binary.BigEndian.PutUint16(buf[16:18], bgpHeaderOctets)
	buf[18] = bgpMsgKeepalive
	return s.writeFrame(buf[:])
}

// sendLabelUpdate advertises one IPv4 BGP labeled-unicast route (AFI 1 / SAFI 4)
// with ORIGIN IGP, AS_PATH [65002], and NO MED (RFC 8277).
func (s *bgpluTestSession) sendLabelUpdate(prefix netip.Prefix, nextHop [4]byte, label uint32) error {
	p := prefix.Masked()
	prefixBytes := (p.Bits() + 7) / 8
	addr4 := p.Addr().As4()
	label24 := (label << 4) | 1 // BoS = 1

	// MP_REACH_NLRI value: AFI(2) + SAFI(1) + NHLen(1) + NH(4) + Reserved(1) + NLRI(1 + 3 + prefixBytes)
	mpValLen := 9 + 1 + 3 + prefixBytes
	mpAttr := make([]byte, 3+mpValLen)
	mpAttr[0] = 0x80 // Optional, non-transitive
	mpAttr[1] = 14   // MP_REACH_NLRI
	mpAttr[2] = uint8(mpValLen)
	binary.BigEndian.PutUint16(mpAttr[3:5], bgpAFIIPv4)
	mpAttr[5] = bgpSAFIMPLSLabel
	mpAttr[6] = 4
	copy(mpAttr[7:11], nextHop[:])
	mpAttr[11] = 0
	mpAttr[12] = uint8(24 + p.Bits())
	mpAttr[13] = uint8(label24 >> 16)
	mpAttr[14] = uint8(label24 >> 8)
	mpAttr[15] = uint8(label24)
	copy(mpAttr[16:16+prefixBytes], addr4[:prefixBytes])

	originAttr := []byte{0x40, 0x01, 0x01, 0x00}
	asPathAttr := []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, byte(bgpPeerASN >> 8), byte(bgpPeerASN & 0xff)}

	attrsLen := len(mpAttr) + len(originAttr) + len(asPathAttr)
	totalLen := bgpHeaderOctets + 4 + attrsLen
	frame := make([]byte, totalLen)
	for i := range 16 {
		frame[i] = 0xff
	}
	binary.BigEndian.PutUint16(frame[16:18], uint16(totalLen))
	frame[18] = bgpMsgUpdate
	binary.BigEndian.PutUint16(frame[19:21], 0) // withdrawn routes length
	binary.BigEndian.PutUint16(frame[21:23], uint16(attrsLen))
	off := 23
	off += copy(frame[off:], mpAttr)
	off += copy(frame[off:], originAttr)
	copy(frame[off:], asPathAttr)
	return s.writeFrame(frame)
}

// sendLabelWithdraw withdraws one IPv4 BGP labeled-unicast prefix using the
// RFC 8277 Section 2.4 Compatibility value 0x800000 in MP_UNREACH_NLRI.
func (s *bgpluTestSession) sendLabelWithdraw(prefix netip.Prefix) error {
	p := prefix.Masked()
	prefixBytes := (p.Bits() + 7) / 8
	addr4 := p.Addr().As4()
	mpValLen := 3 + 1 + 3 + prefixBytes
	attrsLen := 3 + mpValLen
	totalLen := bgpHeaderOctets + 4 + attrsLen
	frame := make([]byte, totalLen)
	for i := range 16 {
		frame[i] = 0xff
	}
	binary.BigEndian.PutUint16(frame[16:18], uint16(totalLen))
	frame[18] = bgpMsgUpdate
	binary.BigEndian.PutUint16(frame[19:21], 0)
	binary.BigEndian.PutUint16(frame[21:23], uint16(attrsLen))
	frame[23] = 0x80
	frame[24] = 15 // MP_UNREACH_NLRI
	frame[25] = uint8(mpValLen)
	binary.BigEndian.PutUint16(frame[26:28], bgpAFIIPv4)
	frame[28] = bgpSAFIMPLSLabel
	frame[29] = uint8(24 + p.Bits())
	frame[30] = 0x80
	frame[31] = 0x00
	frame[32] = 0x00
	copy(frame[33:33+prefixBytes], addr4[:prefixBytes])
	return s.writeFrame(frame)
}

// sendLabelEOR sends an RFC 4724 Section 2 End-of-RIB marker for AFI 1 / SAFI 4.
func (s *bgpluTestSession) sendLabelEOR() error {
	const attrsLen = 6 // flags(1) + type(1) + len(1) + AFI(2) + SAFI(1)
	const totalLen = bgpHeaderOctets + 4 + attrsLen
	var frame [totalLen]byte
	for i := range 16 {
		frame[i] = 0xff
	}
	binary.BigEndian.PutUint16(frame[16:18], totalLen)
	frame[18] = bgpMsgUpdate
	binary.BigEndian.PutUint16(frame[21:23], attrsLen)
	frame[23] = 0x80
	frame[24] = 15 // MP_UNREACH_NLRI
	frame[25] = 3
	binary.BigEndian.PutUint16(frame[26:28], bgpAFIIPv4)
	frame[28] = bgpSAFIMPLSLabel
	return s.writeFrame(frame[:])
}

func buildBGPLUOpen() []byte {
	// Capabilities bundled inside one Optional Parameter Type 2:
	// - MP ipv4/mpls-label: 01 04 00 01 00 04
	// - ASN4 65002:         41 04 00 00 fd ea
	// - GR 120s, 1/4 F=1:   40 06 00 78 00 01 04 80
	caps := []byte{
		bgpCapMP, 4, 0x00, 0x01, 0x00, bgpSAFIMPLSLabel,
		bgpCapASN4, 4, 0x00, 0x00, byte(bgpPeerASN >> 8), byte(bgpPeerASN & 0xff),
		bgpCapGR, 6, 0x00, 0x78, 0x00, 0x01, bgpSAFIMPLSLabel, bgpGRForwardingFlag,
	}
	optParamLen := 2 + len(caps)
	bodyLen := 10 + optParamLen
	totalLen := bgpHeaderOctets + bodyLen
	frame := make([]byte, totalLen)
	for i := range 16 {
		frame[i] = 0xff
	}
	binary.BigEndian.PutUint16(frame[16:18], uint16(totalLen))
	frame[18] = bgpMsgOpen
	frame[19] = bgpVersion4
	binary.BigEndian.PutUint16(frame[20:22], bgpPeerASN)
	binary.BigEndian.PutUint16(frame[22:24], bgpHoldTimeSec)
	copy(frame[24:28], ldpNeighborPeerLSR[:])
	frame[28] = uint8(optParamLen)
	frame[29] = 2 // Capabilities Optional Parameter
	frame[30] = uint8(len(caps))
	copy(frame[31:], caps)
	return frame
}

func readBGPMessage(conn net.Conn, deadline time.Time) (uint8, []byte, error) {
	if err := conn.SetReadDeadline(deadline); err != nil {
		return 0, nil, err
	}
	var hdr [bgpHeaderOctets]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		return 0, nil, err
	}
	length := int(binary.BigEndian.Uint16(hdr[16:18]))
	if length < bgpHeaderOctets {
		return 0, nil, fmt.Errorf("invalid BGP message length %d", length)
	}
	if length > 4096 {
		return 0, nil, fmt.Errorf("invalid BGP message length %d", length)
	}
	body := make([]byte, length-bgpHeaderOctets)
	if len(body) > 0 {
		if _, err := io.ReadFull(conn, body); err != nil {
			return 0, nil, err
		}
	}
	return hdr[18], body, nil
}

func parseBGPGRFromOpen(body []byte) bgpluOpenInfo {
	var info bgpluOpenInfo
	if len(body) < 10 {
		return info
	}
	optLen := int(body[9])
	params := body[10:]
	if optLen < len(params) {
		params = params[:optLen]
	}
	for len(params) >= 2 {
		pType := params[0]
		pLen := int(params[1])
		if 2+pLen > len(params) {
			break
		}
		pVal := params[2 : 2+pLen]
		params = params[2+pLen:]
		if pType != 2 {
			continue
		}
		for len(pVal) >= 2 {
			cCode := pVal[0]
			cLen := int(pVal[1])
			if 2+cLen > len(pVal) {
				break
			}
			cVal := pVal[2 : 2+cLen]
			pVal = pVal[2+cLen:]
			if cCode != bgpCapGR {
				continue
			}
			if len(cVal) < 2 {
				continue
			}
			info.grFound = true
			info.grRestartState = cVal[0]&bgpGRRestartFlag != 0
			tuples := cVal[2:]
			for len(tuples) >= 4 {
				afi := binary.BigEndian.Uint16(tuples[0:2])
				safi := tuples[2]
				flags := tuples[3]
				if afi == bgpAFIIPv4 && safi == bgpSAFIMPLSLabel {
					info.grMPLSFwdState = flags&bgpGRForwardingFlag != 0
				}
				tuples = tuples[4:]
			}
		}
	}
	return info
}

func makeOSPFRouteInstallEntries(prefixes []string) []rpc.RouteInstallEntry {
	out := make([]rpc.RouteInstallEntry, 0, len(prefixes))
	for _, pfx := range prefixes {
		out = append(out, rpc.RouteInstallEntry{
			TableID:  networkinstance.DefaultTableID,
			Protocol: protocolOSPF,
			AFI:      1,
			SAFI:     1,
			Prefix:   pfx,
			NextHop:  ldpNeighborPeerAddress,
			Metric:   10,
		})
	}
	return out
}

func runOSPFRouteFeederTrigger(
	ctx context.Context, triggerPath string, entries []rpc.RouteInstallEntry,
	p *sdk.Plugin, done chan<- struct{},
) {
	defer close(done)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	// Bounded by ctx.Done / trigger appearance.
	for {
		if _, err := os.Stat(triggerPath); err == nil {
			if installErr := sysribInstall(ctx, p, entries...); installErr != nil {
				ReportFailure(installErr)
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ldpOSPFRouteFeederDriver is `ldp/ospf-route-feeder <prefix...> [after-file <path> <prefix...>]`.
// It installs the named OSPF unicast routes into Ze's Loc-RIB via route-install
// RPC and stays connected until Ze shuts down (so disconnect cleanup never
// removes them early). When `after-file` is given, one worker polls for the
// trigger file and installs the deferred prefixes once it appears.
func ldpOSPFRouteFeederDriver(ctx context.Context, args []string) error {
	var initial []string
	var triggerPath string
	var deferred []string
	for i := range args {
		if args[i] == "after-file" {
			if i+2 >= len(args) {
				return errors.New("ospf-route-feeder: after-file requires <path> <prefix...>")
			}
			triggerPath = args[i+1]
			deferred = append(deferred, args[i+2:]...)
			break
		}
		initial = append(initial, args[i])
	}

	reg := &sdk.Registration{
		Sends: []sdk.MessageSendDecl{{Message: busMsgSysRIBInst}},
	}
	if declared, err := answerQuery(reg); declared {
		return err
	}

	p, err := newObserver("ospf-feeder")
	if err != nil {
		return fmt.Errorf("connect ospf-feeder: %w", err)
	}
	defer p.Close() //nolint:errcheck // best-effort close at shutdown
	workerCtx, cancelWorker := context.WithCancel(ctx)
	defer cancelWorker()
	var workerDone chan struct{}

	p.OnBye(func(string) error {
		cancelWorker()
		return nil
	})
	p.OnAllPluginsReady(func() error {
		if len(initial) > 0 {
			if err := sysribInstall(ctx, p, makeOSPFRouteInstallEntries(initial)...); err != nil {
				return err
			}
		}
		if triggerPath != "" {
			if len(deferred) > 0 {
				workerDone = make(chan struct{})
				go runOSPFRouteFeederTrigger(workerCtx, triggerPath, makeOSPFRouteInstallEntries(deferred), p, workerDone)
			}
		}
		return nil
	})

	runErr := p.Run(ctx, reg)
	cancelWorker()
	if workerDone != nil {
		<-workerDone
	}
	return runErr
}

func startLDPFixtureDaemon(
	ctx context.Context, dir, config, logName, bgpPort string,
) (*extra1Daemon, string, error) {
	configPath := filepath.Join(dir, "router.conf")
	logPath := filepath.Join(dir, logName)
	readyPath := filepath.Join(dir, logName+".ready")
	_ = os.Remove(readyPath)
	if err := extra1Write(configPath, config); err != nil {
		return nil, "", err
	}
	overrides := map[string]string{
		envConfigDirDotted: "",
		envConfigDir:       "",
		envReadyFile:       readyPath,
		"ze.log.fib":       logLevelInfo,
		"ze.log.ldp":       logLevelInfo,
		"ze.log.bgp.gr":    logLevelInfo,
	}
	if bgpPort != "" {
		overrides[envTestBGPPort] = bgpPort
	}
	daemon, err := extra1StartDaemon(ctx, configPath, logPath, overrides)
	if err != nil {
		return nil, "", err
	}
	if !Poll(ctx, 200, 100*time.Millisecond, func() bool {
		if _, statErr := os.Stat(readyPath); statErr != nil {
			return false
		}
		return true
	}) {
		daemon.stop()
		return nil, "", fmt.Errorf("daemon %s did not finish startup\n%s", logName, daemon.contents())
	}
	sshPort, err := daemon.waitSSH(ctx)
	if err != nil {
		daemon.stop()
		return nil, "", fmt.Errorf("daemon %s SSH not ready: %w\n%s", logName, err, daemon.contents())
	}
	return daemon, sshPort, nil
}

func killLDPFixtureDaemon(d *extra1Daemon) error {
	if d == nil {
		return nil
	}
	if d.command == nil {
		return nil
	}
	if d.command.Process == nil {
		return nil
	}
	if err := syscall.Kill(-d.command.Process.Pid, syscall.SIGKILL); err != nil {
		return err
	}
	_ = d.command.Wait()
	_ = d.log.Sync()
	contents, _ := os.ReadFile(d.logPath)
	d.cached = string(contents)
	_ = d.log.Close()
	d.command = nil
	return nil
}

func inspectZeV4Route(prefix string) ([]netlink.Route, error) {
	_, cidr, err := net.ParseCIDR(prefix)
	if err != nil {
		return nil, err
	}
	listed, err := netlink.RouteListFiltered(
		netlink.FAMILY_V4,
		&netlink.Route{Dst: cidr, Table: unix.RT_TABLE_MAIN},
		netlink.RT_FILTER_DST|netlink.RT_FILTER_TABLE,
	)
	if err != nil {
		return nil, err
	}
	var owned []netlink.Route
	for i := range listed {
		if listed[i].Protocol == netlink.RouteProtocol(rtproto.FIBKernel) {
			owned = append(owned, listed[i])
		}
	}
	return owned, nil
}

func checkZeV4KernelRoute(prefix string, wantPriority int, wantLabels []int) error {
	owned, err := inspectZeV4Route(prefix)
	if err != nil {
		return err
	}
	if len(owned) != 1 {
		return fmt.Errorf("%s: kernel has %d proto-250 route(s), want 1: %+v", prefix, len(owned), owned)
	}
	r := owned[0]
	if r.Priority != wantPriority {
		return fmt.Errorf("%s: priority = %d, want %d", prefix, r.Priority, wantPriority)
	}
	if !r.Gw.Equal(net.ParseIP(ldpNeighborPeerAddress)) {
		return fmt.Errorf("%s: gw = %v, want %s", prefix, r.Gw, ldpNeighborPeerAddress)
	}
	if len(wantLabels) == 0 {
		if r.Encap != nil {
			return fmt.Errorf("%s: encap = %+v, want plain IP (nil encap)", prefix, r.Encap)
		}
		return nil
	}
	enc, ok := r.Encap.(*netlink.MPLSEncap)
	if !ok {
		return fmt.Errorf("%s: encap = %T, want *netlink.MPLSEncap %v", prefix, r.Encap, wantLabels)
	}
	if !slices.Equal(enc.Labels, wantLabels) {
		return fmt.Errorf("%s: encap labels = %v, want %v", prefix, enc.Labels, wantLabels)
	}
	return nil
}

func awaitZeV4KernelRoute(ctx context.Context, prefix string, wantPriority int, wantLabels []int) error {
	var lastErr error
	if Poll(ctx, 150, 100*time.Millisecond, func() bool {
		err := checkZeV4KernelRoute(prefix, wantPriority, wantLabels)
		if err != nil {
			lastErr = err
			return false
		}
		return true
	}) {
		return nil
	}
	return fmt.Errorf("await kernel IPv4 route %s: %w", prefix, lastErr)
}

func awaitZeV4KernelRouteAbsent(ctx context.Context, prefix string) error {
	var lastErr error
	if Poll(ctx, 150, 100*time.Millisecond, func() bool {
		owned, err := inspectZeV4Route(prefix)
		if err != nil {
			lastErr = err
			return false
		}
		if len(owned) != 0 {
			lastErr = fmt.Errorf("%s still present: %+v", prefix, owned)
			return false
		}
		return true
	}) {
		return nil
	}
	return fmt.Errorf("await kernel IPv4 route %s absent: %w", prefix, lastErr)
}

func zeMPLSKernelLabels() (map[int]bool, error) {
	routes, err := netlink.RouteList(nil, unix.AF_MPLS)
	if err != nil {
		return nil, err
	}
	out := make(map[int]bool)
	for i := range routes {
		if routes[i].Protocol != netlink.RouteProtocol(rtproto.FIBKernel) {
			continue
		}
		if routes[i].MPLSDst == nil {
			continue
		}
		out[*routes[i].MPLSDst] = true
	}
	return out, nil
}

func awaitZeMPLSLabels(ctx context.Context, wantPresent, wantAbsent []int) error {
	var lastErr error
	if Poll(ctx, 150, 100*time.Millisecond, func() bool {
		have, err := zeMPLSKernelLabels()
		if err != nil {
			lastErr = err
			return false
		}
		for _, lbl := range wantPresent {
			if !have[lbl] {
				lastErr = fmt.Errorf("missing AF_MPLS label %d; kernel has %v", lbl, have)
				return false
			}
		}
		for _, lbl := range wantAbsent {
			if have[lbl] {
				lastErr = fmt.Errorf("stale AF_MPLS label %d still present; kernel has %v", lbl, have)
				return false
			}
		}
		return true
	}) {
		return nil
	}
	return fmt.Errorf("await kernel AF_MPLS labels: %w", lastErr)
}

func checkDoctorHasNoCodes(sshPort string, forbidden ...string) error {
	var doc struct {
		Diagnostics []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"diagnostics"`
	}
	if err := storageConsumerCLI(sshPort, "show doctor", &doc); err != nil {
		return err
	}
	for _, d := range doc.Diagnostics {
		if slices.Contains(forbidden, d.Code) {
			return fmt.Errorf("show doctor reported forbidden %s: %s", d.Code, d.Message)
		}
	}
	return nil
}

func buildLDPFeederBlock(feederArgs string, withBGP, withGR bool) string {
	var tb textbuf.Buffer
	tb.Str("bus {\n")
	if withBGP {
		if withGR {
			tb.Str("\tendpoint bgp-gr { internal bgp-gr; }\n")
		}
		tb.Str("\tendpoint bgp-rib { internal bgp-rib; }\n")
	}
	tb.Str("\tendpoint rib { internal rib; }\n\tendpoint fib-kernel { internal fib-kernel; }\n")
	if feederArgs != "" {
		tb.Str("\tendpoint ospf-feeder {\n\t\texternal { run \"le test fixture ldp/ospf-route-feeder ").Str(feederArgs).Str("\"; }\n\t\tencoding json;\n\t}\n")
	}
	tb.Str("}\n")
	return tb.String()
}

func buildLDPOwnershipBaseConfig(
	feederArgs string, flushOnStop bool, sweepDelay int, ldpIfaces string, withBGP, withGR bool,
) string {
	var tb textbuf.Buffer
	tb.Str(resolveRIRConfig(""))
	tb.Str(buildLDPFeederBlock(feederArgs, withBGP, withGR))
	tb.Str("fib {\n\tkernel {\n\t\tflush-on-stop ")
	if flushOnStop {
		tb.Str(valueTrue)
	} else {
		tb.Str(valueFalse)
	}
	tb.Str(";\n\t\tsweep-delay ").Int(int64(sweepDelay)).Str(";\n\t}\n}\n")
	tb.Str("ldp {\n\tlsr-id 10.99.0.2;\n\ttransport-address 10.99.0.2;\n\thello-interval 5;\n\thello-hold-time 15;\n\tkeepalive-time 60;\n\tinterfaces ").Str(ldpIfaces).Str(";\n}\n")
	if withBGP {
		tb.Str("bgp {\n")
		if withGR {
			tb.Str("\tupdate-delay { max-delay 30; }\n")
		}
		tb.Str("\tfilter {\n\t\timport { final accept; }\n\t\texport { final accept; }\n\t}\n")
		tb.Str("\tpeer peer1 {\n\t\tconnection {\n\t\t\tremote { ip 127.0.0.1; }\n\t\t\tlocal { ip 127.0.0.1; accept false; }\n\t\t}\n")
		tb.Str("\t\tsession {\n\t\t\tasn { local ").Int(bgpZeASN).Str("; remote ").Int(bgpPeerASN).Str("; }\n")
		tb.Str("\t\t\trouter-id 10.99.0.2;\n")
		tb.Str("\t\t\tfamily { ipv4/mpls-label { prefix { maximum 10000; } } }\n")
		if withGR {
			tb.Str("\t\t\tcapability { graceful-restart { short-lived { restart-time 120; } } }\n")
		} else {
			tb.Str("\t\t\tcapability { graceful-restart disable; }\n")
		}
		tb.Str("\t\t}\n\t\tbehavior { group-updates disable; }\n\t}\n}\n")
	}
	return tb.String()
}

// ldpPushKeepsLabeledSystemRIBRouteDriver proves AC-1 and AC-2 against a real
// Linux kernel: BGP-LU beats OSPF+LDP without clobbering, withdrawing BGP-LU
// falls back to LDP-decorated OSPF, relabeling LDP updates in place, and
// withdrawing LDP leaves plain OSPF intact.
func ldpPushKeepsLabeledSystemRIBRouteDriver(ctx context.Context, args []string) error {
	namespace, err := ldpNeighborNamespace(args)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "ldp-push-keeps-bgplu-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch dir

	neighbor, err := openLDPNeighbor(ctx, namespace)
	if err != nil {
		return err
	}
	defer neighbor.close() //nolint:errcheck // best-effort cleanup

	bgpPeer, err := openBGPLUTestPeer(ctx)
	if err != nil {
		return err
	}
	defer bgpPeer.close() //nolint:errcheck // best-effort cleanup

	cfg := buildLDPOwnershipBaseConfig(
		ldpOwnerPrefixPrimary+" "+ldpOwnerPrefixControl,
		true, 30, ldpNeighborZeLink, true, false,
	)
	daemon, _, err := startLDPFixtureDaemon(ctx, dir, cfg, "ze.log", strconv.Itoa(bgpPeer.port))
	if err != nil {
		return err
	}
	defer daemon.stop()

	neighbor.hellos.setEnabled(true)
	ldpSess, err := neighbor.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return fmt.Errorf("accept LDP session: %w\n%s", err, daemon.contents())
	}
	if err := ldpSess.establish(); err != nil {
		return fmt.Errorf("establish LDP session: %w\n%s", err, daemon.contents())
	}
	if err := ldpSess.sendAddress(ldpNeighborPeerLSR); err != nil {
		return fmt.Errorf("send LDP Address: %w", err)
	}

	bgpSess, err := bgpPeer.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return fmt.Errorf("accept BGP-LU session: %w\n%s", err, daemon.contents())
	}
	primary := netip.MustParsePrefix(ldpOwnerPrefixPrimary)
	control := netip.MustParsePrefix(ldpOwnerPrefixControl)
	if err := bgpSess.sendLabelUpdate(primary, ldpNeighborPeerLSR, 500); err != nil {
		return err
	}
	if err := bgpSess.sendLabelEOR(); err != nil {
		return err
	}

	// 1. BGP-LU wins over OSPF in the Linux kernel.
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPrimary, ldpOwnerEBGPPrio, []int{500}); err != nil {
		return fmt.Errorf("step 1 (BGP-LU initial install): %w\n%s", err, daemon.contents())
	}

	// 2. LDP advertises labels for both primary (16016) and control (16017).
	// Waiting for control to acquire [16017] proves the LDP -> sysrib -> fib-kernel
	// pipeline has processed the LDP peer's label bindings.
	if err := ldpSess.sendLabelMapping(primary, 16016); err != nil {
		return err
	}
	if err := ldpSess.sendLabelMapping(control, 16017); err != nil {
		return err
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixControl, ldpOwnerOSPFPrio, []int{16017}); err != nil {
		return fmt.Errorf("step 2 (LDP positive control): %w\n%s", err, daemon.contents())
	}
	if err := checkZeV4KernelRoute(ldpOwnerPrefixPrimary, ldpOwnerEBGPPrio, []int{500}); err != nil {
		return fmt.Errorf("step 2 (AC-1 BGP-LU clobbered by LDP): %w\n%s", err, daemon.contents())
	}

	// 3. Withdrawing BGP-LU falls back to LDP-decorated OSPF (label 16016).
	if err := bgpSess.sendLabelWithdraw(primary); err != nil {
		return err
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPrimary, ldpOwnerOSPFPrio, []int{16016}); err != nil {
		return fmt.Errorf("step 3 (fallback to LDP-decorated OSPF): %w\n%s", err, daemon.contents())
	}

	// 4. Relabeling LDP (16016 -> 16018) updates the single OSPF route in place.
	if err := ldpSess.sendLabelMapping(primary, 16018); err != nil {
		return err
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPrimary, ldpOwnerOSPFPrio, []int{16018}); err != nil {
		return fmt.Errorf("step 4 (LDP relabel in place): %w\n%s", err, daemon.contents())
	}

	// 5. Withdrawing LDP binding leaves plain OSPF intact (never deletes OSPF).
	if err := ldpSess.sendLabelWithdraw(primary, 16018); err != nil {
		return err
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPrimary, ldpOwnerOSPFPrio, nil); err != nil {
		return fmt.Errorf("step 5 (plain OSPF after LDP withdraw): %w\n%s", err, daemon.contents())
	}

	neighbor.hellos.setEnabled(false)
	daemon.stop()
	netnsSay("OK: BGP-LU kept over OSPF+LDP, fell back to LDP-decorated OSPF (16016 -> 16018), then plain OSPF on LDP withdraw")
	return nil
}

// ldpRestartReclaimsLeftoverLabelsDriver proves AC-12, AC-14, and AC-16 across
// a real Ze daemon restart with flush-on-stop false, disk state store, OSPF,
// and LDP.
func ldpRestartReclaimsLeftoverLabelsDriver(ctx context.Context, args []string) error {
	namespace, err := ldpNeighborNamespace(args)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "ldp-restart-reclaim-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch dir

	// Add an extra dummy interface ldpd0 (10.99.50.1/24) in Ze's netns so
	// run 1 originates three deterministic LDP local egress pops (16, 17, 18),
	// and run 2 drops ldpd0 so labels 16 & 17 are reclaimed while 18 is swept.
	extraLink := &netlink.Dummy{}
	extraLink.Name = ldpOwnerExtraLink
	if err := netlink.LinkAdd(extraLink); err != nil {
		return fmt.Errorf("add %s: %w", ldpOwnerExtraLink, err)
	}
	defer netlink.LinkDel(extraLink) //nolint:errcheck // best-effort cleanup
	extraAddr, err := netlink.ParseAddr(ldpOwnerExtraCIDR)
	if err != nil {
		return err
	}
	if err := netlink.AddrAdd(extraLink, extraAddr); err != nil {
		return fmt.Errorf("addr %s on %s: %w", ldpOwnerExtraCIDR, ldpOwnerExtraLink, err)
	}
	if err := netlink.LinkSetUp(extraLink); err != nil {
		return fmt.Errorf("up %s: %w", ldpOwnerExtraLink, err)
	}

	neighbor, err := openLDPNeighbor(ctx, namespace)
	if err != nil {
		return err
	}
	defer neighbor.close() //nolint:errcheck // best-effort cleanup

	// Run 1: flush-on-stop false, sweep-delay 2, two LDP interfaces (ldpz0 + ldpd0).
	cfg1 := buildLDPOwnershipBaseConfig(
		ldpOwnerPrefixPrimary+" "+ldpOwnerPrefixSwept,
		false, 2, "[ "+ldpNeighborZeLink+" "+ldpOwnerExtraLink+" ]", false, false,
	)
	first, _, err := startLDPFixtureDaemon(ctx, dir, cfg1, "first.log", "")
	if err != nil {
		return err
	}
	defer first.stop()

	neighbor.hellos.setEnabled(true)
	sess1, err := neighbor.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return fmt.Errorf("run 1 accept LDP: %w\n%s", err, first.contents())
	}
	if err := sess1.establish(); err != nil {
		return fmt.Errorf("run 1 establish LDP: %w\n%s", err, first.contents())
	}
	if err := sess1.sendAddress(ldpNeighborPeerLSR); err != nil {
		return err
	}
	primary := netip.MustParsePrefix(ldpOwnerPrefixPrimary)
	swept := netip.MustParsePrefix(ldpOwnerPrefixSwept)
	if err := sess1.sendLabelMapping(primary, 16016); err != nil {
		return err
	}
	if err := sess1.sendLabelMapping(swept, 16022); err != nil {
		return err
	}

	if err := awaitZeMPLSLabels(ctx, []int{16, 17, 18}, nil); err != nil {
		return fmt.Errorf("run 1 AF_MPLS egress pops: %w\n%s", err, first.contents())
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPrimary, ldpOwnerOSPFPrio, []int{16016}); err != nil {
		return fmt.Errorf("run 1 primary route: %w\n%s", err, first.contents())
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixSwept, ldpOwnerOSPFPrio, []int{16022}); err != nil {
		return fmt.Errorf("run 1 swept route: %w\n%s", err, first.contents())
	}
	if _, err := storageConsumerKey(dir, ldpOwnerStoreBucket0); err != nil {
		return fmt.Errorf("run 1 did not persist %s: %w\n%s", ldpOwnerStoreBucket0, err, first.contents())
	}

	// Crash run 1 so protocol-250 AF_MPLS and IPv4 routes remain in the kernel
	// (modeling a non-flushing restart where LDP did not withdraw egress pops).
	neighbor.hellos.setEnabled(false)
	if err := killLDPFixtureDaemon(first); err != nil {
		return fmt.Errorf("kill run 1: %w", err)
	}
	_ = sess1.close()

	// Verify forwarding state survived in Linux kernel before run 2 starts.
	if err := awaitZeMPLSLabels(ctx, []int{16, 17, 18}, nil); err != nil {
		return fmt.Errorf("between runs AF_MPLS lost: %w", err)
	}
	if err := checkZeV4KernelRoute(ldpOwnerPrefixPrimary, ldpOwnerOSPFPrio, []int{16016}); err != nil {
		return fmt.Errorf("between runs IPv4 lost: %w", err)
	}

	// Run 2: drop ldpd0 (label 18 unreclaimed) and drop swept IPv4 prefix.
	cfg2 := buildLDPOwnershipBaseConfig(
		ldpOwnerPrefixPrimary,
		false, 2, ldpNeighborZeLink, false, false,
	)
	second, sshPort2, err := startLDPFixtureDaemon(ctx, dir, cfg2, "second.log", "")
	if err != nil {
		return err
	}
	defer second.stop()

	neighbor.hellos.setEnabled(true)
	sess2, err := neighbor.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return fmt.Errorf("run 2 accept LDP: %w\n%s", err, second.contents())
	}
	if err := sess2.establish(); err != nil {
		return fmt.Errorf("run 2 establish LDP: %w\n%s", err, second.contents())
	}
	if err := sess2.sendAddress(ldpNeighborPeerLSR); err != nil {
		return err
	}
	if err := sess2.sendLabelMapping(primary, 16020); err != nil {
		return err
	}

	// AC-16: primary route reclaimed and relabeled cleanly to 16020; dropped IPv4 swept.
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPrimary, ldpOwnerOSPFPrio, []int{16020}); err != nil {
		return fmt.Errorf("run 2 reclaim primary route: %w\n%s", err, second.contents())
	}
	if err := awaitZeV4KernelRouteAbsent(ctx, ldpOwnerPrefixSwept); err != nil {
		return fmt.Errorf("run 2 sweep dropped IPv4 route: %w\n%s", err, second.contents())
	}

	// AC-12 + AC-14: reclaimed AF_MPLS labels 16 & 17 stay; dropped label 18 is swept.
	if err := awaitZeMPLSLabels(ctx, []int{16, 17}, []int{18}); err != nil {
		return fmt.Errorf("run 2 AF_MPLS reclaim/sweep: %w\n%s", err, second.contents())
	}
	if err := checkDoctorHasNoCodes(sshPort2, "doctor-fib-sweep-incomplete", "doctor-fib-mpls-no-writer", "fib-sync-failure"); err != nil {
		return fmt.Errorf("run 2 doctor: %w\n%s", err, second.contents())
	}
	if strings.Contains(second.contents(), "file exists") {
		return fmt.Errorf("run 2 logged EEXIST during AF_MPLS/IP reclaim:\n%s", second.contents())
	}

	neighbor.hellos.setEnabled(false)
	second.stop()
	netnsSay("OK: restart reclaimed AF_MPLS labels 16 and 17 without EEXIST, updated IPv4 route to 16020, and swept dropped label 18")
	return nil
}

// ldpRestartKeepsBGPRouteAtPushSlotDriver proves AC-16 with BGP-LU (no MED),
// BGP graceful restart, OSPF, LDP, and flush-on-stop false across a real Ze
// daemon restart: BGP-LU stays untouched through GR deferral even while LDP
// advertises a binding for the same FEC, refreshes cleanly on SelectionComplete,
// and sweeps unrefreshed stale BGP-LU routes immediately.
func ldpRestartKeepsBGPRouteAtPushSlotDriver(ctx context.Context, args []string) error {
	namespace, err := ldpNeighborNamespace(args)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "ldp-restart-bgplu-gr-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // fixture scratch dir

	neighbor, err := openLDPNeighbor(ctx, namespace)
	if err != nil {
		return err
	}
	defer neighbor.close() //nolint:errcheck // best-effort cleanup

	bgpPeer, err := openBGPLUTestPeer(ctx)
	if err != nil {
		return err
	}
	defer bgpPeer.close() //nolint:errcheck // best-effort cleanup

	primary := netip.MustParsePrefix(ldpOwnerPrefixPrimary)
	control := netip.MustParsePrefix(ldpOwnerPrefixControl)
	swept := netip.MustParsePrefix(ldpOwnerPrefixSwept)

	// Run 1: BGP-LU (no MED) + OSPF + LDP, flush-on-stop false, sweep-delay 30, BGP GR.
	cfg1 := buildLDPOwnershipBaseConfig(
		ldpOwnerPrefixPrimary+" "+ldpOwnerPrefixControl,
		false, 30, ldpNeighborZeLink, true, true,
	)
	first, _, err := startLDPFixtureDaemon(ctx, dir, cfg1, "first.log", strconv.Itoa(bgpPeer.port))
	if err != nil {
		return err
	}
	defer first.stop()

	neighbor.hellos.setEnabled(true)
	ldpSess1, err := neighbor.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return fmt.Errorf("run 1 accept LDP: %w\n%s", err, first.contents())
	}
	if err := ldpSess1.establish(); err != nil {
		return fmt.Errorf("run 1 establish LDP: %w\n%s", err, first.contents())
	}
	if err := ldpSess1.sendAddress(ldpNeighborPeerLSR); err != nil {
		return err
	}
	if err := ldpSess1.sendLabelMapping(primary, 16016); err != nil {
		return err
	}
	if err := ldpSess1.sendLabelMapping(control, 16017); err != nil {
		return err
	}

	bgpSess1, err := bgpPeer.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return fmt.Errorf("run 1 accept BGP-LU: %w\n%s", err, first.contents())
	}
	if err := bgpSess1.sendLabelUpdate(primary, ldpNeighborPeerLSR, 500); err != nil {
		return err
	}
	if err := bgpSess1.sendLabelUpdate(swept, ldpNeighborPeerLSR, 502); err != nil {
		return err
	}
	if err := bgpSess1.sendLabelEOR(); err != nil {
		return err
	}

	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPrimary, ldpOwnerEBGPPrio, []int{500}); err != nil {
		return fmt.Errorf("run 1 BGP-LU primary: %w\n%s", err, first.contents())
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixSwept, ldpOwnerEBGPPrio, []int{502}); err != nil {
		return fmt.Errorf("run 1 BGP-LU swept: %w\n%s", err, first.contents())
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixControl, ldpOwnerOSPFPrio, []int{16017}); err != nil {
		return fmt.Errorf("run 1 LDP control: %w\n%s", err, first.contents())
	}

	// Stop run 1 cleanly with flush-on-stop false and seed the BGP GR restart marker.
	neighbor.hellos.setEnabled(false)
	first.stop()
	_ = ldpSess1.close()
	_ = bgpSess1.close()

	if err := checkZeV4KernelRoute(ldpOwnerPrefixPrimary, ldpOwnerEBGPPrio, []int{500}); err != nil {
		return fmt.Errorf("after run 1 stop, BGP-LU primary lost: %w", err)
	}
	if err := checkZeV4KernelRoute(ldpOwnerPrefixSwept, ldpOwnerEBGPPrio, []int{502}); err != nil {
		return fmt.Errorf("after run 1 stop, BGP-LU swept lost: %w", err)
	}

	store, err := storage.Open(dir)
	if err != nil {
		return fmt.Errorf("open daemon store for GR marker: %w", err)
	}
	markerOwner, err := storage.RestartMarkerFor(store)
	if err != nil {
		_ = store.Close()
		return err
	}
	if err := markerOwner.ReserveRestartMarker(); err != nil {
		_ = store.Close()
		return err
	}
	routesFailure, err := markerOwner.PrepareRestartMarkerTables(time.Now(),
		map[uint32]uint32{networkinstance.DefaultTableID: 120}, nil, "")
	if err := errors.Join(err, routesFailure); err != nil {
		_ = store.Close()
		return err
	}
	if err := store.Close(); err != nil {
		return err
	}

	// Run 2: OSPF installs control immediately and defers primary + post-control
	// until after BGP SelectionComplete so LDP binding arrival during GR deferral
	// is tested cleanly without OSPF preempting the deferred BGP route first.
	triggerPath := filepath.Join(dir, "install-ospf.trigger")
	cfg2 := buildLDPOwnershipBaseConfig(
		ldpOwnerPrefixControl+" after-file "+triggerPath+" "+ldpOwnerPrefixPrimary+" "+ldpOwnerPrefixPost,
		false, 30, ldpNeighborZeLink, true, true,
	)
	second, sshPort2, err := startLDPFixtureDaemon(ctx, dir, cfg2, "second.log", strconv.Itoa(bgpPeer.port))
	if err != nil {
		return err
	}
	defer second.stop()

	// Accept BGP-LU session on run 2 and verify R=1 and F=1 for AFI 1 / SAFI 4.
	// Hold UPDATE and EOR so GR selection deferral stays active.
	bgpSess2, err := bgpPeer.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return fmt.Errorf("run 2 accept BGP-LU: %w\n%s", err, second.contents())
	}
	if !bgpSess2.open.grFound {
		return fmt.Errorf("run 2 OPEN omitted GR capability: %+v\n%s", bgpSess2.open, second.contents())
	}
	if !bgpSess2.open.grRestartState {
		return fmt.Errorf("run 2 OPEN GR R-bit clear: %+v\n%s", bgpSess2.open, second.contents())
	}
	if !bgpSess2.open.grMPLSFwdState {
		return fmt.Errorf("run 2 OPEN GR F-bit clear for ipv4/mpls-label: %+v\n%s", bgpSess2.open, second.contents())
	}

	// Bring up LDP during BGP GR deferral and advertise 16016 for primary + 16019 for control.
	neighbor.hellos.setEnabled(true)
	ldpSess2, err := neighbor.acceptSession(time.Now().Add(ldpFirstDialWait))
	if err != nil {
		return fmt.Errorf("run 2 accept LDP: %w\n%s", err, second.contents())
	}
	if err := ldpSess2.establish(); err != nil {
		return fmt.Errorf("run 2 establish LDP: %w\n%s", err, second.contents())
	}
	if err := ldpSess2.sendAddress(ldpNeighborPeerLSR); err != nil {
		return err
	}
	if err := ldpSess2.sendLabelMapping(primary, 16016); err != nil {
		return err
	}
	if err := ldpSess2.sendLabelMapping(control, 16019); err != nil {
		return err
	}

	// Wait for positive control (16019) to land in the kernel, proving LDP + sysrib
	// + fib-kernel are live during GR deferral; verify BOTH preserved BGP-LU routes
	// remain untouched in the Linux kernel.
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixControl, ldpOwnerOSPFPrio, []int{16019}); err != nil {
		return fmt.Errorf("run 2 GR-deferral LDP control: %w\n%s", err, second.contents())
	}
	if err := checkZeV4KernelRoute(ldpOwnerPrefixPrimary, ldpOwnerEBGPPrio, []int{500}); err != nil {
		return fmt.Errorf("run 2 GR-deferral primary clobbered: %w\n%s", err, second.contents())
	}
	if err := checkZeV4KernelRoute(ldpOwnerPrefixSwept, ldpOwnerEBGPPrio, []int{502}); err != nil {
		return fmt.Errorf("run 2 GR-deferral swept route prematurely removed: %w\n%s", err, second.contents())
	}

	// Refresh primary BGP-LU route (no MED, label 501) and send EOR -> SelectionComplete.
	if err := bgpSess2.sendLabelUpdate(primary, ldpNeighborPeerLSR, 501); err != nil {
		return err
	}
	if err := bgpSess2.sendLabelEOR(); err != nil {
		return err
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPrimary, ldpOwnerEBGPPrio, []int{501}); err != nil {
		return fmt.Errorf("run 2 post-SelectionComplete primary update: %w\n%s", err, second.contents())
	}
	if err := awaitZeV4KernelRouteAbsent(ctx, ldpOwnerPrefixSwept); err != nil {
		return fmt.Errorf("run 2 post-SelectionComplete sweep of unrefreshed BGP-LU: %w\n%s", err, second.contents())
	}

	// Trigger OSPF installation of primary + post-control after SelectionComplete
	// and confirm OSPF+LDP still never clobbers the refreshed BGP-LU route.
	if err := os.WriteFile(triggerPath, []byte("go\n"), 0o600); err != nil {
		return err
	}
	if err := awaitZeV4KernelRoute(ctx, ldpOwnerPrefixPost, ldpOwnerOSPFPrio, nil); err != nil {
		return fmt.Errorf("run 2 post-SelectionComplete OSPF control: %w\n%s", err, second.contents())
	}
	if err := checkZeV4KernelRoute(ldpOwnerPrefixPrimary, ldpOwnerEBGPPrio, []int{501}); err != nil {
		return fmt.Errorf("run 2 post-SelectionComplete BGP-LU clobbered by OSPF+LDP: %w\n%s", err, second.contents())
	}
	if err := checkDoctorHasNoCodes(sshPort2, "fib-sync-failure", "doctor-fib-sweep-incomplete"); err != nil {
		return fmt.Errorf("run 2 doctor: %w\n%s", err, second.contents())
	}

	neighbor.hellos.setEnabled(false)
	second.stop()
	netnsSay("OK: restart preserved BGP-LU 198.51.100.0/24 through GR deferral (R=1 F=1), updated to label 501, and swept unrefreshed 198.51.102.0/24 on SelectionComplete")
	return nil
}
