package fixture

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // L2TP CHAP and RADIUS require MD5 on the wire
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

func tunnelL2TPRadiusAccountingPeer(ctx context.Context, args []string) error {
	port, err := tunnelArgPort(args, 0)
	if err != nil {
		return err
	}
	state, err := tunnelL2TPOpenProxySession(ctx, port, 1500, 1500)
	if err != nil {
		return err
	}
	defer state.conn.Close() //nolint:errcheck // fixture teardown
	if err := state.negotiateIPCP(ctx); err != nil {
		return err
	}
	return state.checkRadius(ctx)
}

// tunnelAccountingPeer is the LAC half of one proxy-LCP call: its tunnel's
// socket and control sequence numbers, ze's session ID, and the PPP state the
// peer negotiated. Not safe for concurrent use: one goroutine owns it.
type tunnelAccountingPeer struct {
	conn           *net.UDPConn
	target         *net.UDPAddr
	localTID       uint16
	zeSID          uint16
	ns             uint16
	nr             uint16
	zeConfReqAcked bool
	ourIPCPID      byte
	ourRequestAddr net.IP
	ourIPCPAcked   bool
	negotiatedAddr net.IP
	// silent stops this peer answering LCP echo probes, and makes ze's own
	// teardown messages expected rather than a failure. It is set once the
	// Interim-Update has been asserted, to drive the Accounting-Stop.
	silent bool
	// startedAt is the wall clock this peer began at. Event-Timestamp is
	// asserted against it, so a zero or a stale stamp cannot pass.
	startedAt int64
	// zeIPCPRequests counts the IPCP Configure-Requests of ze's this peer
	// acked, so a renegotiation can tell ze answered it.
	zeIPCPRequests int
	// ipcpTermAcks counts ze's IPCP Terminate-Acks, and ipcpTermAckID holds
	// the Identifier of the last one.
	ipcpTermAcks  int
	ipcpTermAckID byte
	// rejectIPCP makes this peer one that runs no IPv4, as pppd `noip` is:
	// ze's first IPCP packet is answered with an LCP Protocol-Reject naming
	// 0x8021 (rejectZeIPCP), sent at ipcpRejectedAt, and any IPCP packet ze
	// sends after it is the failure.
	rejectIPCP     bool
	ipcpRejectedAt time.Time
	// lcpID is the Identifier of the last LCP request this peer sent.
	lcpID byte
	// echoReplies counts ze's LCP Echo-Replies, and echoReplyID holds the
	// Identifier of the last one.
	echoReplies int
	echoReplyID byte
	// cdnAwaited makes ze's CDN the expected end of the call: the handler
	// acknowledges it and keeps its AVPs in cdn instead of failing.
	cdnAwaited bool
	cdn        map[uint16][]byte
	// lcpRenegotiating makes this peer answer ze's LCP Configure-Requests:
	// renegotiateLCP sets it when it restarts LCP on the live session. Until
	// then ze's LCP Configure-Request and Configure-Ack are ignored, as every
	// other mode of this peer has always ignored them on a proxy-LCP call.
	lcpRenegotiating bool
	// lcpRequestAcked records ze's Configure-Ack of this peer's LCP
	// Configure-Request whose Identifier is lcpID.
	lcpRequestAcked bool
	// zeLCPRequests counts ze's LCP Configure-Requests this peer acked, and
	// zeLCPAuthOption holds the Authentication-Protocol option Data of the
	// last one: the Protocol octets and any Data after them. It is nil when
	// that request named no Authentication-Protocol, and it is read only
	// once zeLCPRequests says a request arrived.
	zeLCPRequests   int
	zeLCPAuthOption []byte
	// lcpTerminateAwaited makes ze's LCP Terminate-Request an expected end of
	// the call: the handler acknowledges it, counts it in lcpTerminates, and
	// returns no error.
	lcpTerminateAwaited bool
	lcpTerminates       int
	// chapChallenges counts the CHAP Challenges this peer answered.
	chapChallenges int
}

// tunnelProxyCallLACSID is the Assigned Session ID the LAC gives the one call
// of tunnelL2TPOpenProxySession.
const tunnelProxyCallLACSID = 700

// tunnelL2TPOpenProxySession is shared by accounting and transmit-cap proofs:
// one tunnel carrying one proxy-LCP call. The caller owns the returned socket
// and MUST close it. An error closes it here, before ownership can transfer.
// Peer MRU zero omits that option.
func tunnelL2TPOpenProxySession(ctx context.Context, port int, localMRU, peerMRU uint16) (*tunnelAccountingPeer, error) {
	state, err := tunnelL2TPOpenProxyTunnel(ctx, port)
	if err != nil {
		return nil, err
	}
	if err := state.openProxyCall(tunnelProxyCallLACSID); err != nil {
		_ = state.conn.Close() //nolint:errcheck // failed fixture setup
		return nil, err
	}
	var line textbuf.Buffer
	line.Str("OK: ICRP received, ze session id ").Uint16(state.zeSID).
		Str(" on tunnel ").Uint16(state.localTID).Byte('\n')
	_ = line.StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	state.connectProxyCall(localMRU, peerMRU)
	return state, nil
}

// tunnelL2TPOpenProxyTunnel opens one control connection to ze: SCCRQ, then
// the SCCCN answering the SCCRP's Challenge. Each call dials its own socket,
// so each tunnel has its own source port and ze keys it apart. The caller
// owns the returned socket and MUST close it; an error closes it here.
func tunnelL2TPOpenProxyTunnel(ctx context.Context, port int) (*tunnelAccountingPeer, error) {
	challenge, _ := tunnelHex("0f1e2d3c4b5a69788796a5b4c3d2e1f0")
	conn, target, err := tunnelL2TPDial(port)
	if err != nil {
		return nil, err
	}
	transferred := false
	defer func() {
		if !transferred {
			_ = conn.Close() //nolint:errcheck // failed fixture setup
		}
	}()
	reply, _, err := tunnelL2TPExchange(ctx, conn, target, tunnelL2TPSCCRQ(0x0321, "py-lac", challenge), 40, 250*time.Millisecond)
	if err != nil {
		return nil, errors.New("no SCCRP received")
	}
	avps, err := tunnelL2TPParseAVPs(reply)
	if err != nil || len(avps[9]) != 2 || len(avps[11]) == 0 {
		return nil, errors.New("SCCRP missing Assigned Tunnel ID or Challenge")
	}
	state := &tunnelAccountingPeer{
		conn: conn, target: target, localTID: binary.BigEndian.Uint16(avps[9]),
		ns: 1, nr: 1, startedAt: time.Now().Unix(),
	}
	digest := md5.Sum( //nolint:gosec // RFC 2661 Section 4.4.3 makes the Challenge Response a CHAP value, and RFC 1994 CHAP is MD5
		append(append([]byte{3}, tunnelL2TPTestSecret()...), avps[11]...))
	state.sendControl(append(tunnelL2TPAVP(true, 0, tunnelL2TPU16(3)), tunnelL2TPAVP(true, 13, digest[:])...), 0)
	transferred = true
	return state, nil
}

// openProxyCall places one incoming call on the peer's tunnel: an ICRQ whose
// Assigned Session ID is lacSID, then ze's ICRP, whose Assigned Session ID
// becomes zeSID. Only an ICRP addressed to lacSID counts, so a tunnel that
// places several calls one after another reads each call's own answer. The
// call stays in ze's wait-connect state until connectProxyCall or a CDN; the
// next control message the peer sends acknowledges the ICRP.
func (state *tunnelAccountingPeer) openProxyCall(lacSID uint16) error {
	state.zeSID = 0
	icrq := append(tunnelL2TPAVP(true, 0, tunnelL2TPU16(10)), tunnelL2TPAVP(true, 14, tunnelL2TPU16(lacSID))...)
	icrq = append(icrq, tunnelL2TPAVP(true, 15, tunnelL2TPU32(42))...)
	// RFC 2661 Section 4.4.3 Calling Number (AVP 22): "encodes the originating
	// number for the incoming call ... The M-bit for this AVP MUST be set to
	// 1." parseICRQ stores it, and ze repeats it as Calling-Station-Id
	// (RFC 2865 Section 5.31) in every Accounting-Request of the session.
	icrq = append(icrq, tunnelL2TPAVP(true, 22, []byte(tunnelCallingNumber))...)
	state.sendControl(icrq, 0)
	deadline := time.Now().Add(10 * time.Second)
	for state.zeSID == 0 && time.Now().Before(deadline) {
		packet, readErr := state.readPacket(time.Second)
		if readErr != nil {
			continue
		}
		parsed, parseErr := tunnelL2TPParseAVPs(packet)
		if parseErr == nil && tunnelL2TPMessageType(parsed) == 11 && len(parsed[14]) == 2 {
			// RFC 2661 Section 3.1: "Session ID in each message is that of the
			// intended recipient, not the sender." An ICRP names the LAC's.
			if binary.BigEndian.Uint16(packet[6:8]) == lacSID {
				state.zeSID = binary.BigEndian.Uint16(parsed[14])
			}
		}
		if len(packet) >= 12 && int(binary.BigEndian.Uint16(packet[2:4])) > 12 {
			ns := binary.BigEndian.Uint16(packet[8:10])
			if ns == state.nr {
				state.nr = ns + 1
			}
		}
	}
	if state.zeSID == 0 {
		return errors.New("no ICRP received")
	}
	return nil
}

// connectProxyCall answers the call's ICRP with the ICCN carrying the proxy
// LCP AVPs, which moves the call to ze's established state and starts its
// PPP. Peer MRU zero omits that option.
func (state *tunnelAccountingPeer) connectProxyCall(localMRU, peerMRU uint16) {
	var peerOptions []byte
	if peerMRU != 0 {
		peerOptions = append(peerOptions, 1, 4, byte(peerMRU>>8), byte(peerMRU))
	}
	peerOptions = append(append(peerOptions, 5, 6), tunnelLACMagic[:]...)
	// RFC 2661 Section 4.4.5 carries the LAC's Last-Sent LCP CONFREQ in AVP 27,
	// and EvaluateProxyLCP (internal/component/l2tp/ppp/proxy.go) reads the
	// authentication protocol from that AVP alone: the `l2tp auth-method` leaf
	// is not consulted on the proxy path. The LCP Authentication-Protocol
	// option (type 3) names CHAP (0xc223) with Algorithm 5, which RFC 1994
	// Section 4.1 makes MD5, so ze authenticates the peer over the tunnel and
	// can build an Access-Request that carries a credential. RFC 2865
	// Section 4.1 admits no Access-Request without one.
	lacOptions := append([]byte{1, 4, byte(localMRU >> 8), byte(localMRU)}, []byte{3, 5, 0xc2, 0x23, 0x05}...)
	lacOptions = append(lacOptions, 5, 6, 0x55, 0x66, 0x77, 0x88)
	iccn := append(tunnelL2TPAVP(true, 0, tunnelL2TPU16(12)), tunnelL2TPAVP(true, 24, tunnelL2TPU32(10000000))...)
	iccn = append(iccn, tunnelL2TPAVP(true, 19, tunnelL2TPU32(2))...)
	iccn = append(iccn, tunnelL2TPAVP(false, 26, peerOptions)...)
	iccn = append(iccn, tunnelL2TPAVP(false, 27, lacOptions)...)
	iccn = append(iccn, tunnelL2TPAVP(false, 28, peerOptions)...)
	state.sendControl(iccn, state.zeSID)
	fmt.Println("OK: ICCN sent with proxy LCP AVPs 26, 27 and 28")
}

// tunnelCallingNumber is the originating number this peer puts in the ICRQ.
// It is a UK number from the range Ofcom reserves for drama and testing, and
// it carries no space, because the RADIUS-RX log line is read field by field.
const tunnelCallingNumber = "+441632960123"

// tunnelTerminateCauseLostCarrier is RFC 2866 Section 5.10 value 2, "DCD was
// dropped on the port". Ze reports it when its LCP echo probes stop being
// answered, which is how this peer ends the session: it goes silent, and ze
// tears the session down on its own timer.
const tunnelTerminateCauseLostCarrier = "2"

func (peer *tunnelAccountingPeer) sendControl(body []byte, sid uint16) {
	_, _ = peer.conn.WriteToUDP(tunnelL2TPControl(peer.localTID, sid, peer.ns, peer.nr, body), peer.target)
	peer.ns++
}

func (peer *tunnelAccountingPeer) readPacket(timeout time.Duration) ([]byte, error) {
	buffer := make([]byte, 2048)
	_ = peer.conn.SetReadDeadline(time.Now().Add(timeout))
	n, _, err := peer.conn.ReadFromUDP(buffer)
	return append([]byte(nil), buffer[:n]...), err
}

// sendPPP sends one PPP frame to ze as an L2TP data message:
//
//	0               1               2               3
//	+-------+-------+-------+-------+-------+-------+-------+-------+
//	| flags/ver 0x0002 (0-1)| Tunnel ID (2-3)       | Session ID (4-5)
//	+-------+-------+-------+-------+-------+-------+-------+-------+
//	| 0xff (6)      | 0x03 (7)      | Protocol (8-9)| Information (10-)
//	+-------+-------+-------+-------+-------+-------+-------+-------+
//
// RFC 1661 Section 6.6: "By default, all implementations MUST transmit frames
// with Address and Control fields appropriate to the link framing." A real
// LAC sends them, and so does the interop relay (avprelay pppFrameBehind).
// They also keep a short frame on the kernel path: Linux l2tp_udp_recv_core
// hands a UDP payload shorter than L2TP_HDR_SIZE_MAX (14 octets) to the
// tunnel socket instead of PPPoL2TP, where ze's control reader drops it. A
// bare IPCP Terminate-Request without these two octets is 12 octets long.
func (peer *tunnelAccountingPeer) sendPPP(protocol uint16, payload []byte) {
	packet := make([]byte, 10+len(payload))
	binary.BigEndian.PutUint16(packet[0:2], 2)
	binary.BigEndian.PutUint16(packet[2:4], peer.localTID)
	binary.BigEndian.PutUint16(packet[4:6], peer.zeSID)
	packet[6], packet[7] = 0xff, 0x03
	binary.BigEndian.PutUint16(packet[8:10], protocol)
	copy(packet[10:], payload)
	_, _ = peer.conn.WriteToUDP(packet, peer.target)
}

func tunnelPPPControl(code, identifier byte, body []byte) []byte {
	packet := make([]byte, 4+len(body))
	packet[0], packet[1] = code, identifier
	binary.BigEndian.PutUint16(packet[2:4], uint16(len(packet)))
	copy(packet[4:], body)
	return packet
}

func (peer *tunnelAccountingPeer) negotiateIPCP(ctx context.Context) error {
	peer.ourRequestAddr = net.IPv4zero.To4()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if peer.zeConfReqAcked && peer.ourIPCPAcked {
			fmt.Printf("OK: IPCP opened, ze assigned %s\n", peer.negotiatedAddr)
			return nil
		}
		packet, err := peer.readPacket(250 * time.Millisecond)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		if err := peer.handleAccountingPacket(packet); err != nil {
			return err
		}
	}
	return errors.New("IPCP did not open within 30s")
}

func (peer *tunnelAccountingPeer) handleAccountingPacket(packet []byte) error {
	if len(packet) < 6 {
		return nil
	}
	flags := binary.BigEndian.Uint16(packet[:2])
	if flags&0x8000 != 0 {
		if len(packet) >= 12 {
			length := int(binary.BigEndian.Uint16(packet[2:4]))
			if length > 12 && length <= len(packet) {
				ns := binary.BigEndian.Uint16(packet[8:10])
				if ns == peer.nr {
					peer.nr = ns + 1
				}
				avps, _ := tunnelL2TPParseAVPs(packet)
				switch tunnelL2TPMessageType(avps) {
				case 4:
					if peer.silent {
						return nil
					}
					return errors.New("ze tore the tunnel down")
				case 14:
					if peer.cdnAwaited {
						// The CDN is the end this peer waits for: keep it,
						// and acknowledge it so ze stops retransmitting.
						peer.cdn = avps
						_, _ = peer.conn.WriteToUDP(tunnelL2TPControl(peer.localTID, 0, peer.ns, peer.nr, nil), peer.target)
						return nil
					}
					// A CDN is what ze owes a session it has torn down, so it
					// is the expected end of the silent phase, not a failure.
					if peer.silent {
						return nil
					}
					return errors.New("ze disconnected the call")
				default:
					_, _ = peer.conn.WriteToUDP(tunnelL2TPControl(peer.localTID, 0, peer.ns, peer.nr, nil), peer.target)
				}
			}
		}
		return nil
	}
	// A silent peer has stopped answering: no echo reply, no CHAP, no IPCP.
	// That is the state ze reports as Lost Carrier once its echo probes go
	// unanswered past the limit.
	if peer.silent {
		return nil
	}
	protocol, payload, ok := tunnelL2TPPPPData(packet)
	if !ok || len(payload) < 4 {
		return nil
	}
	code, identifier := payload[0], payload[1]
	length := int(binary.BigEndian.Uint16(payload[2:4]))
	if length < 4 || length > len(payload) {
		return nil
	}
	body := payload[4:length]
	if protocol == 0xc223 {
		return peer.answerCHAP(code, identifier, body)
	}
	if protocol == 0xc021 {
		switch code {
		case 9:
			peer.sendPPP(0xc021, tunnelPPPControl(10, identifier, tunnelLACMagic[:]))
		case 10:
			peer.echoReplies++
			peer.echoReplyID = identifier
		case 5:
			peer.sendPPP(0xc021, tunnelPPPControl(6, identifier, nil))
			if peer.lcpTerminateAwaited {
				peer.lcpTerminates++
				return nil
			}
			return errors.New("ze terminated LCP")
		case 1, 2, 3, 4:
			if peer.lcpRenegotiating {
				return peer.answerLCPConfigure(code, identifier, body)
			}
		}
		return nil
	}
	if protocol != 0x8021 {
		return nil
	}
	if peer.rejectIPCP {
		return peer.rejectZeIPCP(code, identifier, payload[:length])
	}
	switch code {
	case 1:
		peer.zeIPCPRequests++
		peer.sendPPP(0x8021, tunnelPPPControl(2, identifier, body))
		if !peer.zeConfReqAcked {
			peer.zeConfReqAcked = true
			peer.sendIPCPRequest()
		}
	case 3:
		address := tunnelIPCPAddress(body)
		if address == nil {
			return errors.New("IPCP Configure-Nak without IP-Address option")
		}
		if address.Equal(peer.ourRequestAddr) {
			return fmt.Errorf("ze re-Naked suggested address %s", address)
		}
		peer.ourRequestAddr = address
		peer.sendIPCPRequest()
	case 2:
		if identifier == peer.ourIPCPID && !peer.ourIPCPAcked {
			peer.ourIPCPAcked = true
			peer.negotiatedAddr = append(net.IP(nil), peer.ourRequestAddr...)
		}
	case 4:
		return errors.New("ze rejected IPCP IP-Address option")
	case 6:
		peer.ipcpTermAcks++
		peer.ipcpTermAckID = identifier
	}
	return nil
}

// rejectZeIPCP answers ze's IPCP as a peer that runs no IPv4 does. The first
// IPCP packet gets an LCP Protocol-Reject naming 0x8021, carrying that packet
// as its Rejected-Information. Any IPCP packet after it is an error naming
// its Code and Identifier.
//
// RFC 1661 Section 5.7: "Upon reception of a Protocol-Reject, the
// implementation MUST stop sending packets of the indicated protocol at the
// earliest opportunity."
func (peer *tunnelAccountingPeer) rejectZeIPCP(code, identifier byte, packet []byte) error {
	var tb textbuf.Buffer
	if !peer.ipcpRejectedAt.IsZero() {
		since := time.Since(peer.ipcpRejectedAt).Truncate(time.Millisecond)
		return errors.New(tb.Str("ze sent an IPCP packet (Code ").Uint8(code).Str(", Identifier ").Uint8(identifier).
			Str(") ").Str(since.String()).Str(" after the LCP Protocol-Reject naming 0x8021").String())
	}
	peer.lcpID++
	peer.sendPPP(0xc021, tunnelLCPProtocolReject(peer.lcpID, 0x8021, packet))
	peer.ipcpRejectedAt = time.Now()
	_ = tb.Str("OK: LCP Protocol-Reject naming 0x8021 sent for ze's IPCP Code ").Uint8(code).
		Str(", Identifier ").Uint8(identifier).Byte('\n').StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	return nil
}

// tunnelLCPProtocolReject builds the LCP Protocol-Reject of one received
// packet. information is that packet's Information field: the NCP packet from
// its Code on, without the PPP Protocol field.
//
// RFC 1661 Section 5.7, the Protocol-Reject packet:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   Code = 8    |  Identifier   |            Length             |  octets 0-3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|       Rejected-Protocol       |      Rejected-Information ...    octets 4-5, 6-
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// RFC 1661 Section 5.7: "The Rejected-Information field contains a copy of
// the packet which is being rejected.  It begins with the Information field,
// and does not include any Data Link Layer headers nor an FCS."
//
// The packets ze sends this peer are far below the 1500 MRU the call
// negotiates, so no truncation is owed.
func tunnelLCPProtocolReject(identifier byte, protocol uint16, information []byte) []byte {
	body := make([]byte, 2+len(information))
	binary.BigEndian.PutUint16(body[:2], protocol)
	copy(body[2:], information)
	return tunnelPPPControl(8, identifier, body)
}

// sendIPCPTerminateRequest closes this peer's IPCP after it opened, as a
// subscriber dropping IPv4 does. It carries no Data.
//
// RFC 1661 Section 5.5: "On reception, the Identifier field of the
// Terminate-Request is copied into the Identifier field of the Terminate-Ack
// packet."
func (peer *tunnelAccountingPeer) sendIPCPTerminateRequest(identifier byte) {
	peer.sendPPP(0x8021, tunnelPPPControl(5, identifier, nil))
}

// sendLCPEchoRequest sends one LCP Echo-Request carrying this peer's Magic
// Number and answers its Identifier.
//
// RFC 1661 Section 5.8: "Upon reception of an Echo-Request in the LCP Opened
// state, an Echo-Reply MUST be transmitted."
func (peer *tunnelAccountingPeer) sendLCPEchoRequest() byte {
	peer.lcpID++
	peer.sendPPP(0xc021, tunnelPPPControl(9, peer.lcpID, tunnelLACMagic[:]))
	return peer.lcpID
}

// tunnelLACMagic is this peer's LCP Magic-Number: the proxy LCP AVPs announce
// it, its Echo packets carry it, and its renegotiated Configure-Request asks
// for it again, so ze's check of received Magic-Numbers holds on both sides of
// a renegotiation.
//
// RFC 1661 Section 6.4: "All received Magic-Number fields MUST be equal to
// either zero or the peer's unique Magic-Number, depending on whether or not
// the peer negotiated a Magic-Number."
var tunnelLACMagic = [4]byte{0x11, 0x22, 0x33, 0x44}

// tunnelLCPRenegotiationMRU is the MRU this peer's renegotiated LCP
// Configure-Request asks for: the one its proxy LCP AVPs announced when the
// call opened through tunnelL2TPOpenProxySession(ctx, port, 1500, 1500), so
// the renegotiation changes no LCP parameter and every difference ze shows
// after it comes from the renegotiation alone.
const tunnelLCPRenegotiationMRU = 1500

// sendLCPConfigureRequest sends this peer's LCP Configure-Request on the live
// session, MRU and Magic-Number, under a fresh Identifier.
//
// RFC 1661 Section 5.1, the Configure-Request packet:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|   Code = 1    |  Identifier   |            Length             |  octets 0-3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	| Type=1 MRU    | Length=4      |   Maximum-Receive-Unit        |  octets 4-7
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	| Type=5 Magic  | Length=6      |   Magic-Number ...                octets 8-13
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// RFC 1661 Section 5.1: "On transmission, the Identifier field MUST be
// changed whenever the contents of the Options field changes, and whenever a
// valid reply has been received for a previous request."
func (peer *tunnelAccountingPeer) sendLCPConfigureRequest() {
	peer.lcpID++
	options := make([]byte, 0, 6+len(tunnelLACMagic))
	options = append(options, 1, 4, byte(tunnelLCPRenegotiationMRU>>8), byte(tunnelLCPRenegotiationMRU&0xff), 5, 6)
	options = append(options, tunnelLACMagic[:]...)
	peer.sendPPP(0xc021, tunnelPPPControl(1, peer.lcpID, options))
}

// answerLCPConfigure plays this peer's half of an LCP renegotiation: it acks
// every Configure-Request of ze's with its own Options, recording the
// Authentication-Protocol that request named, and records ze's Ack of its own
// request. A Configure-Nak or Configure-Reject of its request is the failure,
// because the request repeats what ze already agreed to when the call opened.
//
// RFC 1661 Section 5.2: "If every Configuration Option received in a
// Configure-Request is recognizable and all values are acceptable, then the
// implementation MUST transmit a Configure-Ack. The acknowledged Configuration
// Options MUST NOT be reordered or modified in any way."
func (peer *tunnelAccountingPeer) answerLCPConfigure(code, identifier byte, options []byte) error {
	switch code {
	case 1:
		peer.sendPPP(0xc021, tunnelPPPControl(2, identifier, options))
		peer.zeLCPRequests++
		peer.zeLCPAuthOption = tunnelLCPOptionData(options, 3)
		var tb textbuf.Buffer
		_ = tb.Str("OK: LCP Configure-Ack sent for ze's Configure-Request Identifier ").Uint8(identifier).Byte('\n').StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
	case 2:
		if identifier == peer.lcpID {
			peer.lcpRequestAcked = true
		}
	case 3, 4:
		var tb textbuf.Buffer
		return errors.New(tb.Str("ze answered this peer's LCP Configure-Request (Identifier ").Uint8(identifier).
			Str(") with Code ").Uint8(code).Str(", though it repeats the MRU and Magic-Number of the proxy LCP AVPs").String())
	}
	return nil
}

// tunnelLCPOptionData answers the Data of the first LCP option of kind in
// options, or nil when no well-formed option of that kind is there. A
// malformed option list ends the walk, as ze's own parser refuses it.
func tunnelLCPOptionData(options []byte, kind byte) []byte {
	for offset := 0; offset+2 <= len(options); {
		length := int(options[offset+1])
		if length < 2 {
			return nil
		}
		if offset+length > len(options) {
			return nil
		}
		if options[offset] == kind {
			return append([]byte(nil), options[offset+2:offset+length]...)
		}
		offset += length
	}
	return nil
}

// tunnelLCPRetransmit is how long this peer waits for ze's Configure-Ack of
// its LCP or IPCP Configure-Request during a renegotiation before it sends the
// request again, as its own Restart timer. It is RFC 1661 Section 4.6's
// default, "The default value SHOULD be three seconds", rather than
// tunnelIPCPRetransmit's one second, because ze sends its Ack only after the
// transport acknowledged the end of the old network phase: a request repeated
// while that Ack is on its way can reach a layer that already reached Opened
// and start a second renegotiation.
const tunnelLCPRetransmit = 3 * time.Second

// renegotiateLCP restarts LCP on the established session the way a peer that
// renegotiates does: it sends an LCP Configure-Request while ze's LCP is
// Opened, acks ze's own new Configure-Request, answers any CHAP Challenge ze
// sends, and renegotiates IPCP from Initial asking for the address it held.
// It returns once LCP is open in both directions and IPCP is open again in
// both, or fails at the end of budget naming what never happened.
//
// RFC 1661 Section 3.4: "The receipt of the LCP Configure-Request causes a
// return to the Link Establishment phase from the Network-Layer Protocol phase
// or Authentication phase." RFC 1661 Section 3.6: "Once PPP has finished the
// previous phases, each network-layer protocol (such as IP, IPX, or
// AppleTalk) MUST be separately configured by the appropriate Network Control
// Protocol (NCP)." So IPCP is configured again after LCP reopens, and this
// peer clears both IPCP directions before it starts.
func (peer *tunnelAccountingPeer) renegotiateLCP(ctx context.Context, budget time.Duration) error {
	peer.lcpRenegotiating = true
	peer.lcpRequestAcked = false
	answered := peer.zeLCPRequests
	peer.ourRequestAddr = append(net.IP(nil), peer.negotiatedAddr...)
	peer.ourIPCPAcked = false
	peer.zeConfReqAcked = false
	peer.sendLCPConfigureRequest()
	lcpSent, ipcpSent := time.Now(), time.Time{}
	ipcpRequests := peer.ourIPCPID
	deadline := lcpSent.Add(budget)
	for time.Now().Before(deadline) {
		lcpOpen := peer.lcpRequestAcked && peer.zeLCPRequests > answered
		if lcpOpen && peer.zeConfReqAcked && peer.ourIPCPAcked {
			var tb textbuf.Buffer
			_ = tb.Str("OK: LCP renegotiated and IPCP opened again, ze assigned ").Str(peer.negotiatedAddr.String()).Byte('\n').StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
			return nil
		}
		if !peer.lcpRequestAcked && time.Since(lcpSent) >= tunnelLCPRetransmit {
			peer.sendLCPConfigureRequest()
			lcpSent = time.Now()
		}
		// The IPCP handler sends this peer's first IPCP Configure-Request when
		// it acks ze's; a request ze dropped is sent again on this peer's own
		// Restart timer until ze acks one.
		if peer.ourIPCPID != ipcpRequests {
			ipcpRequests, ipcpSent = peer.ourIPCPID, time.Now()
		}
		if peer.zeConfReqAcked && !peer.ourIPCPAcked && !ipcpSent.IsZero() && time.Since(ipcpSent) >= tunnelLCPRetransmit {
			peer.sendIPCPRequest()
		}
		packet, err := peer.readPacket(250 * time.Millisecond)
		if err == nil {
			if err := peer.handleAccountingPacket(packet); err != nil {
				return err
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	var tb textbuf.Buffer
	return errors.New(tb.Str("the LCP renegotiation did not complete within ").Str(budget.String()).
		Str(": ze acked this peer's LCP Configure-Request ").Bool(peer.lcpRequestAcked).
		Str(", ze sent ").Int(int64(peer.zeLCPRequests - answered)).Str(" LCP Configure-Request(s)").
		Str(", this peer acked ze's IPCP Configure-Request ").Bool(peer.zeConfReqAcked).
		Str(", ze acked this peer's IPCP Configure-Request ").Bool(peer.ourIPCPAcked).String())
}

// tunnelIPCPRetransmit is how long this peer waits for ze to answer its IPCP
// Configure-Request before it sends another, as its own Restart timer. Ze
// drops a Configure-Request while its IPCP is Stopping, so the first one
// after a Terminate-Ack is often lost by design.
const tunnelIPCPRetransmit = time.Second

// renegotiateIPCP opens this peer's IPCP again after it closed it, asking
// for the address it held. It retransmits its Configure-Request every
// tunnelIPCPRetransmit until ze answers with a Configure-Request of its own,
// and never after: a request that reached an Opened IPCP would start another
// renegotiation. It returns once both directions are acked, or fails at the
// end of budget. The handler acks ze's request and sends none of its own,
// because zeConfReqAcked stays set.
func (peer *tunnelAccountingPeer) renegotiateIPCP(ctx context.Context, budget time.Duration) error {
	peer.ourRequestAddr = append(net.IP(nil), peer.negotiatedAddr...)
	peer.ourIPCPAcked = false
	peer.zeConfReqAcked = true
	answered := peer.zeIPCPRequests
	peer.sendIPCPRequest()
	sent := time.Now()
	deadline := sent.Add(budget)
	var tb textbuf.Buffer
	for time.Now().Before(deadline) {
		if peer.ourIPCPAcked && peer.zeIPCPRequests > answered {
			_ = tb.Str("OK: IPCP opened again, ze assigned ").Str(peer.negotiatedAddr.String()).Byte('\n').StdOut() //nolint:errcheck // progress line; the assertions are the returned errors
			return nil
		}
		if peer.zeIPCPRequests == answered && time.Since(sent) >= tunnelIPCPRetransmit {
			peer.sendIPCPRequest()
			sent = time.Now()
		}
		packet, err := peer.readPacket(250 * time.Millisecond)
		if err == nil {
			if err := peer.handleAccountingPacket(packet); err != nil {
				return err
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return errors.New(tb.Str("IPCP did not open again within ").Str(budget.String()).
		Str(": ze acked this peer's request ").Bool(peer.ourIPCPAcked).
		Str(", ze sent ").Int(int64(peer.zeIPCPRequests - answered)).Str(" Configure-Request(s) since").String())
}

// serveFor answers the link for span: LCP echo, CHAP, IPCP, and the control
// messages the handler acknowledges. The first error the handler returns
// ends it, so a CDN, a StopCCN or an LCP Terminate-Request inside span is a
// failure unless the peer's flags expect it.
func (peer *tunnelAccountingPeer) serveFor(ctx context.Context, span time.Duration) error {
	deadline := time.Now().Add(span)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil
		}
		packet, err := peer.readPacket(min(remaining, 250*time.Millisecond))
		if err == nil {
			if err := peer.handleAccountingPacket(packet); err != nil {
				return err
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// serveUntil answers the link until held reports true, and fails naming what
// once budget passes without it.
func (peer *tunnelAccountingPeer) serveUntil(ctx context.Context, what string, budget time.Duration, held func() bool) error {
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		if held() {
			return nil
		}
		if err := peer.serveFor(ctx, 250*time.Millisecond); err != nil {
			return err
		}
	}
	if held() {
		return nil
	}
	var tb textbuf.Buffer
	return errors.New(tb.Str(what).Str(" did not happen within ").Str(budget.String()).String())
}

// tunnelL2TPPPPData decodes the fixture's received L2TP data carrier. The
// returned Information field excludes both PPP framing and Protocol octets.
func tunnelL2TPPPPData(packet []byte) (uint16, []byte, bool) {
	if len(packet) < 6 {
		return 0, nil, false
	}
	flags := binary.BigEndian.Uint16(packet[:2])
	if flags&0x8000 != 0 {
		return 0, nil, false
	}
	offset := 2
	if flags&0x4000 != 0 {
		if len(packet) < 4 {
			return 0, nil, false
		}
		declared := int(binary.BigEndian.Uint16(packet[2:4]))
		if declared < 4 || declared > len(packet) {
			return 0, nil, false
		}
		packet = packet[:declared]
		offset += 2
	}
	offset += 4
	if flags&0x0800 != 0 {
		offset += 4
	}
	if flags&0x0200 != 0 {
		if len(packet) < offset+2 {
			return 0, nil, false
		}
		offset += 2 + int(binary.BigEndian.Uint16(packet[offset:offset+2]))
	}
	if len(packet) <= offset {
		return 0, nil, false
	}
	payload := packet[offset:]
	if bytes.HasPrefix(payload, []byte{0xff, 0x03}) {
		payload = payload[2:]
	}
	if len(payload) == 0 {
		return 0, nil, false
	}
	if payload[0]&1 != 0 {
		return uint16(payload[0]), payload[1:], true
	}
	if len(payload) < 2 {
		return 0, nil, false
	}
	return binary.BigEndian.Uint16(payload[:2]), payload[2:], true
}

// tunnelCHAPPeerName is the subscriber identity the peer puts in the Name
// field of its CHAP Response. ze copies that name into User-Name, and RFC 2865
// Section 5 says "Text of length zero (0) MUST NOT be sent", so the name must
// not be empty.
const tunnelCHAPPeerName = "subscriber@ze"

// tunnelCHAPPeerSecret is the CHAP secret this peer shares with the
// authenticator. The accounting carrier's RADIUS mock accepts every request;
// its assertion concerns the credential on the wire. The proxy MTU carrier
// configures a local user with this secret and requires CHAP to succeed.
const tunnelCHAPPeerSecret = "chapsecret"

// answerCHAP plays the peer half of the RFC 1994 three-way handshake that ze
// drives as authenticator (runCHAPAuthPhase,
// internal/component/l2tp/ppp/chap.go). Code 1 is Challenge, code 3 Success
// and code 4 Failure; body is the CHAP packet after its 4-byte header, which
// for a Challenge is Value-Size, Value and Name.
func (peer *tunnelAccountingPeer) answerCHAP(code, identifier byte, body []byte) error {
	switch code {
	case 1:
		if len(body) < 1 {
			return errors.New("CHAP Challenge carried no Value-Size")
		}
		size := int(body[0])
		if 1+size > len(body) {
			return errors.New("CHAP Challenge Value-Size overruns the packet")
		}
		// RFC 1994 Section 4.1: the Response Value is "the one-way hash
		// calculated over a stream of octets consisting of the Identifier,
		// followed by (concatenated with) the "secret", followed by
		// (concatenated with) the Challenge Value". Algorithm 5 makes that
		// hash MD5.
		digest := md5.Sum( //nolint:gosec // RFC 1994 CHAP Algorithm 5 is MD5
			append(append([]byte{identifier}, tunnelCHAPPeerSecret...), body[1:1+size]...))
		response := append([]byte{byte(len(digest))}, digest[:]...)
		peer.sendPPP(0xc223, tunnelPPPControl(2, identifier, append(response, tunnelCHAPPeerName...)))
		peer.chapChallenges++
		fmt.Printf("OK: CHAP Response sent for challenge identifier %d as %s\n", identifier, tunnelCHAPPeerName)
	case 3:
		fmt.Println("OK: CHAP Success received")
	case 4:
		return fmt.Errorf("ze refused the CHAP Response: %s", body)
	}
	return nil
}

func (peer *tunnelAccountingPeer) sendIPCPRequest() {
	peer.ourIPCPID++
	option := append([]byte{3, 6}, peer.ourRequestAddr.To4()...)
	peer.sendPPP(0x8021, tunnelPPPControl(1, peer.ourIPCPID, option))
}

func tunnelIPCPAddress(options []byte) net.IP {
	for offset := 0; offset+2 <= len(options); {
		length := int(options[offset+1])
		if length < 2 {
			return nil
		}
		if offset+length > len(options) {
			return nil
		}
		if options[offset] == 3 && length == 6 {
			return net.IP(append([]byte(nil), options[offset+2:offset+6]...))
		}
		offset += length
	}
	return nil
}

func (peer *tunnelAccountingPeer) checkRadius(ctx context.Context) error {
	access, err := peer.waitRadius(ctx, "Access-Request", 30*time.Second, func(line string) bool {
		return strings.HasPrefix(line, "RADIUS-RX Access-Request ")
	})
	if err != nil {
		return err
	}
	nasID := os.Getenv("TEST_NAS_ID")
	if nasID == "" {
		nasID = "lns1"
	}
	portPattern := regexp.MustCompile(`NAS-Port-Id=(\S+)`)
	match := portPattern.FindStringSubmatch(access)
	if len(match) != 2 {
		return fmt.Errorf("Access-Request carried no NAS-Port-Id: %s", access)
	}
	authPortID := match[1]
	validPortID := regexp.MustCompile(`^` + regexp.QuoteMeta(nasID) + `:\d+\.\d+$`)
	if !validPortID.MatchString(authPortID) {
		return fmt.Errorf("Access-Request NAS-Port-Id %q does not match template", authPortID)
	}
	fmt.Printf("OK: Access-Request NAS-Port-Id resolved from the template as %s\n", authPortID)
	accounting, err := peer.waitRadius(ctx, "Accounting-Start", 30*time.Second, func(line string) bool {
		return strings.HasPrefix(line, "RADIUS-RX Accounting-Request ") && strings.Contains(line, "Acct-Status-Type=Start")
	})
	if err != nil {
		return err
	}
	addressPattern := regexp.MustCompile(`Framed-IP-Address=(\S+)`)
	address := addressPattern.FindStringSubmatch(accounting)
	if len(address) != 2 || address[1] != peer.negotiatedAddr.String() {
		return fmt.Errorf("Accounting-Start address does not match IPCP: %s", accounting)
	}
	fmt.Printf("OK: Accounting-Start Framed-IP-Address matches the IPCP-negotiated address %s\n", address[1])
	accountingPort := portPattern.FindStringSubmatch(accounting)
	if len(accountingPort) != 2 || accountingPort[1] != authPortID {
		return fmt.Errorf("NAS-Port-Id is not stable across auth and accounting: %s", accounting)
	}
	fmt.Printf("OK: Accounting-Start carries the same NAS-Port-Id %s\n", authPortID)
	if err := peer.checkRecordAttributes("Accounting-Start", accounting, ""); err != nil {
		return err
	}
	// The Interim-Update is the second record ze sends, one acct-interval
	// after the session came up. The config sets that leaf to 60 seconds,
	// which is the floor its YANG range allows, so this wait is the slowest
	// part of the test and the deadline is sized well past it.
	interim, err := peer.waitRadius(ctx, "Accounting Interim-Update", 100*time.Second, func(line string) bool {
		return strings.HasPrefix(line, "RADIUS-RX Accounting-Request ") && strings.Contains(line, "Acct-Status-Type=Interim-Update")
	})
	if err != nil {
		return err
	}
	if err := peer.checkRecordAttributes("Accounting-Interim-Update", interim, ""); err != nil {
		return err
	}
	// Going silent ends the session the way a subscriber whose link died ends
	// it: ze's LCP echo probes stop being answered and ze tears the session
	// down itself, reporting Lost Carrier. The config runs those probes at one
	// second, so the teardown follows within a few seconds.
	peer.silent = true
	fmt.Println("OK: peer stopped answering LCP echo probes")
	stop, err := peer.waitRadius(ctx, "Accounting-Stop", 60*time.Second, func(line string) bool {
		return strings.HasPrefix(line, "RADIUS-RX Accounting-Request ") && strings.Contains(line, "Acct-Status-Type=Stop")
	})
	if err != nil {
		return err
	}
	return peer.checkRecordAttributes("Accounting-Stop", stop, tunnelTerminateCauseLostCarrier)
}

// checkRecordAttributes asserts, on one decoded RADIUS-RX line, the four
// attributes every subscriber Accounting-Request carries: Event-Timestamp
// (RFC 2869 Section 5.3), Calling-Station-Id (RFC 2865 Section 5.31),
// Acct-Delay-Time (RFC 2866 Section 5.2) and Acct-Terminate-Cause (RFC 2866
// Section 5.10).
//
// cause is the Section 5.10 value the record must report. An EMPTY cause means
// the attribute MUST be absent, because Section 5.10 says it "can only be
// present in Accounting-Request records where the Acct-Status-Type is set to
// Stop". That absence is the assertion an append in the wrong place fails.
func (peer *tunnelAccountingPeer) checkRecordAttributes(record, line, cause string) error {
	stamp, found := tunnelRadiusValue(line, "Event-Timestamp")
	if !found {
		return fmt.Errorf("%s carries no Event-Timestamp: %s", record, line)
	}
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return fmt.Errorf("%s Event-Timestamp %q is not an integer: %s", record, stamp, line)
	}
	if seconds < peer.startedAt {
		return fmt.Errorf("%s Event-Timestamp %d predates the run, which began at %d", record, seconds, peer.startedAt)
	}
	if seconds > time.Now().Unix()+1 {
		return fmt.Errorf("%s Event-Timestamp %d is in the future of this peer's clock", record, seconds)
	}
	station, found := tunnelRadiusValue(line, "Calling-Station-Id")
	if !found {
		return fmt.Errorf("%s carries no Calling-Station-Id: %s", record, line)
	}
	if station != tunnelCallingNumber {
		return fmt.Errorf("%s Calling-Station-Id is %q, not the ICRQ Calling Number %q", record, station, tunnelCallingNumber)
	}
	delay, found := tunnelRadiusValue(line, "Acct-Delay-Time")
	if !found {
		return fmt.Errorf("%s carries no Acct-Delay-Time: %s", record, line)
	}
	if _, err := strconv.ParseUint(delay, 10, 32); err != nil {
		return fmt.Errorf("%s Acct-Delay-Time %q is not an unsigned integer: %s", record, delay, line)
	}
	reported, found := tunnelRadiusValue(line, "Acct-Terminate-Cause")
	if cause == "" {
		if found {
			return fmt.Errorf("%s carries Acct-Terminate-Cause=%s, which RFC 2866 Section 5.10 allows on a Stop record alone: %s", record, reported, line)
		}
		fmt.Printf("OK: %s carries Event-Timestamp %s, Calling-Station-Id %s, Acct-Delay-Time %s and no Acct-Terminate-Cause\n",
			record, stamp, station, delay)
		return nil
	}
	if !found {
		return fmt.Errorf("%s carries no Acct-Terminate-Cause: %s", record, line)
	}
	if reported != cause {
		return fmt.Errorf("%s reports Acct-Terminate-Cause %s, not %s", record, reported, cause)
	}
	fmt.Printf("OK: %s carries Event-Timestamp %s, Calling-Station-Id %s, Acct-Delay-Time %s and Acct-Terminate-Cause %s\n",
		record, stamp, station, delay, reported)
	return nil
}

// tunnelRadiusValue reads one NAME=VALUE field out of a decoded RADIUS-RX
// line. The second return says whether the attribute was there at all, which
// is what an absence assertion needs.
func tunnelRadiusValue(line, name string) (string, bool) {
	prefix := name + "="
	for field := range strings.FieldsSeq(line) {
		if value, found := strings.CutPrefix(field, prefix); found {
			return value, true
		}
	}
	return "", false
}

// waitRadius reads radius-rx.log until one line satisfies predicate, and keeps
// answering ze in the meantime so the session stays up while it waits. The
// description names what the caller waited for, so a timeout says which record
// never arrived.
func (peer *tunnelAccountingPeer) waitRadius(ctx context.Context, description string, timeout time.Duration, predicate func(string) bool) (string, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		contents, _ := os.ReadFile(tunnelRadiusRXLog)
		for line := range strings.SplitSeq(string(contents), "\n") {
			if predicate(line) {
				return line, nil
			}
		}
		packet, err := peer.readPacket(250 * time.Millisecond)
		if err == nil {
			if err := peer.handleAccountingPacket(packet); err != nil {
				return "", err
			}
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", fmt.Errorf("%s did not arrive within %s", description, timeout)
}
