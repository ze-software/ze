//go:build linux

// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- PPPoE accounting, CoA and Disconnect-Request
// Related: register_pppoe_radius_lifecycle_linux.go -- registers the three drivers this file serves
// Related: pppoe_radius_lifecycle_scenarios_linux.go -- the accounting, CoA and Disconnect scenarios
// Related: pppoe_redistribute_subscriber_linux.go -- the PPPoE admission and IPCP peer it reuses
// Related: tunnel_fixture_l2tp_radius.go -- RADIUS answer, attribute and Dynamic Authorization helpers

package fixture

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// RADIUS attribute types (RFC 2865 Section 5, RFC 2866 Section 5, RFC 2869
// Section 5, RFC 5176 Section 3.6) the PPPoE lifecycle drivers read or send.
const (
	pppoeRadiusUserName            = 1
	pppoeRadiusFilterID            = 11
	pppoeRadiusClass               = 25
	pppoeRadiusAcctStatusType      = 40
	pppoeRadiusAcctInputOctets     = 42
	pppoeRadiusAcctOutputOctets    = 43
	pppoeRadiusAcctSessionID       = 44
	pppoeRadiusAcctInputPackets    = 47
	pppoeRadiusAcctOutputPackets   = 48
	pppoeRadiusAcctTerminateCause  = 49
	pppoeRadiusAcctInputGigawords  = 52
	pppoeRadiusAcctOutputGigawords = 53
	pppoeRadiusEventTimestamp      = 55
	pppoeRadiusErrorCause          = 101
)

// Acct-Status-Type values (RFC 2866 Section 5.1).
const (
	pppoeAcctStart   uint32 = 1
	pppoeAcctStop    uint32 = 2
	pppoeAcctInterim uint32 = 3
)

const (
	// pppoeLifecyclePPPIPv4 is the PPP protocol number of an IPv4 datagram
	// (RFC 1332 Section 1).
	pppoeLifecyclePPPIPv4 = 0x0021

	// pppoeLifecycleEchoOctets is the IPv4 length of every Echo-Request the
	// subscriber sends, so its traffic in octets is a multiple of it.
	pppoeLifecycleEchoOctets = 100

	// pppoeLifecycleEchoBudget bounds one Echo round. Each request waits for
	// one received packet or the socket's one-second receive timeout.
	pppoeLifecycleEchoBudget = 30 * time.Second

	// pppoeLifecycleControlSlack bounds what the session's PPP unit may carry
	// besides the subscriber's Echo exchange inside the measured network:
	// IPCP frames that cross the unit after the baseline. A counter above the
	// Echo traffic plus this slack was not measured from this session.
	pppoeLifecycleControlSlack       = 8
	pppoeLifecycleControlSlackOctets = pppoeLifecycleControlSlack * 64
)

// pppoeLifecycleSubscriber is the one subscriber every lifecycle driver
// brings up: RADIUS assigns its address with Framed-IP-Address.
var pppoeLifecycleSubscriber = redistPPPoESubscriber{
	username: "lifecycle",
	ip:       netip.MustParseAddr("10.99.25.10"),
}

// pppoeLifecycleClasses are the Class attributes (RFC 2865 Section 5.25) the
// Access-Accept carries, in order. The first holds octets no text decoder
// passes through unchanged (NUL, DEL, 0x80 and 0xff), so an echo that went
// through a string conversion, a trim or a re-encoding shows up as different
// octets.
var pppoeLifecycleClasses = [...][]byte{
	{0x00, 0x01, 0x7f, 0x80, 0xfe, 0xff},
	[]byte("ze-billing:plan=gold"),
}

// pppoeRadiusRecord is one request the lifecycle RADIUS server received.
type pppoeRadiusRecord struct {
	code       byte
	raw        []byte
	attributes []tunnelRadiusAttribute
}

func (record pppoeRadiusRecord) values(kind byte) [][]byte {
	var values [][]byte
	for _, attribute := range record.attributes {
		if attribute.kind == kind {
			values = append(values, attribute.value)
		}
	}
	return values
}

func (record pppoeRadiusRecord) text(kind byte) string {
	values := record.values(kind)
	if len(values) == 0 {
		return ""
	}
	return string(values[0])
}

func (record pppoeRadiusRecord) number(kind byte) (uint32, bool) {
	return tunnelRadiusFirstUint32(record.attributes, kind)
}

// String renders the record as the RADIUS-RX line the accounting tests print.
func (record pppoeRadiusRecord) String() string {
	return tunnelRadiusDescribe(record.raw)
}

// pppoeRadiusServer is the RADIUS authentication and accounting server of one
// lifecycle run. It answers every Access-Request for pppoeLifecycleSubscriber
// with an Access-Accept carrying accept, answers every Accounting-Request, and
// keeps every request it received. Safe for concurrent use.
//
// startPPPoERadiusServer starts its one worker; the caller MUST call stop,
// which closes the socket and waits for the worker to return.
type pppoeRadiusServer struct {
	conn     *net.UDPConn
	secret   []byte
	accept   []byte
	done     chan struct{}
	mu       sync.Mutex
	received []pppoeRadiusRecord
	failure  error
}

func startPPPoERadiusServer(port int, secret, accept []byte) (*pppoeRadiusServer, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return nil, fmt.Errorf("listen for RADIUS on 127.0.0.1:%d: %w", port, err)
	}
	server := &pppoeRadiusServer{conn: conn, secret: secret, accept: accept, done: make(chan struct{})}
	go server.serve()
	return server, nil
}

// stop closes the socket, waits for the worker, and answers the first defect
// the worker met. It MUST be called once after startPPPoERadiusServer.
func (server *pppoeRadiusServer) stop() error {
	closeErr := server.conn.Close()
	<-server.done
	return errors.Join(server.failed(), closeErr)
}

// serve is the worker: it reads requests until stop closes the socket, and
// stops at the first request it cannot answer, recording why.
func (server *pppoeRadiusServer) serve() {
	defer close(server.done)
	var buffer [4096]byte
	for {
		n, remote, err := server.conn.ReadFromUDP(buffer[:])
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				server.fail(fmt.Errorf("read RADIUS request: %w", err))
			}
			return
		}
		if err := server.answer(buffer[:n], remote); err != nil {
			server.fail(err)
			return
		}
	}
}

func (server *pppoeRadiusServer) answer(request []byte, remote *net.UDPAddr) error {
	if len(request) < 20 {
		return fmt.Errorf("RADIUS request of %d octets is shorter than its header", len(request))
	}
	attributes, err := tunnelRadiusAttributes(request)
	if err != nil {
		return err
	}
	record := pppoeRadiusRecord{code: request[0], raw: append([]byte(nil), request...), attributes: attributes}
	var code byte
	var answer []byte
	switch record.code {
	case 1:
		if user := record.text(pppoeRadiusUserName); user != pppoeLifecycleSubscriber.username {
			return fmt.Errorf("Access-Request for user %q, want %q", user, pppoeLifecycleSubscriber.username)
		}
		code, answer = 2, server.accept
	case 4:
		code = 5
	default:
		return fmt.Errorf("unexpected RADIUS code %d on the authentication and accounting port", record.code)
	}
	server.mu.Lock()
	server.received = append(server.received, record)
	server.mu.Unlock()
	if _, err := server.conn.WriteToUDP(tunnelRadiusAnswer(code, request, answer, server.secret), remote); err != nil {
		return fmt.Errorf("answer RADIUS code %d: %w", record.code, err)
	}
	return nil
}

func (server *pppoeRadiusServer) fail(err error) {
	server.mu.Lock()
	defer server.mu.Unlock()
	if server.failure == nil {
		server.failure = err
	}
}

func (server *pppoeRadiusServer) failed() error {
	server.mu.Lock()
	defer server.mu.Unlock()
	return server.failure
}

// accounting answers the Accounting-Requests of one Acct-Status-Type, in the
// order they arrived.
func (server *pppoeRadiusServer) accounting(status uint32) []pppoeRadiusRecord {
	server.mu.Lock()
	defer server.mu.Unlock()
	var records []pppoeRadiusRecord
	for _, record := range server.received {
		if record.code != 4 {
			continue
		}
		if value, ok := record.number(pppoeRadiusAcctStatusType); ok && value == status {
			records = append(records, record)
		}
	}
	return records
}

// summary counts what the server received, for a failure message, or names
// the defect that stopped it.
func (server *pppoeRadiusServer) summary() string {
	if failure := server.failed(); failure != nil {
		return "the RADIUS server failed: " + failure.Error()
	}
	server.mu.Lock()
	access := 0
	for _, record := range server.received {
		if record.code == 1 {
			access++
		}
	}
	server.mu.Unlock()
	var line textbuf.Buffer
	return line.Str("the RADIUS server decoded ").Int(int64(access)).
		Str(" Access-Request(s), ").Int(int64(len(server.accounting(pppoeAcctStart)))).
		Str(" Accounting-Start(s), ").Int(int64(len(server.accounting(pppoeAcctInterim)))).
		Str(" Interim-Update(s) and ").Int(int64(len(server.accounting(pppoeAcctStop)))).
		Str(" Accounting-Stop(s)").String()
}

// pppoeLifecycleAccept builds the Access-Accept attributes: the subscriber's
// Framed-IP-Address, a framed PPP service, each Class in order, and the
// Filter-Id when one is given.
func pppoeLifecycleAccept(filterID string) []byte {
	accept := tunnelRadiusAttr(8, pppoeLifecycleSubscriber.ip.AsSlice())
	accept = append(accept, tunnelRadiusUint32Attr(6, 2)...)
	accept = append(accept, tunnelRadiusUint32Attr(7, 1)...)
	for _, class := range pppoeLifecycleClasses {
		accept = append(accept, tunnelRadiusAttr(pppoeRadiusClass, class)...)
	}
	if filterID != "" {
		accept = append(accept, tunnelRadiusAttr(pppoeRadiusFilterID, []byte(filterID))...)
	}
	return accept
}

// pppoeLifecycleSession is the subscriber half of one live PPPoE session and
// the tally of the Echo exchange it ran over it. Not safe for concurrent use.
type pppoeLifecycleSession struct {
	discovery    *tunnelPPPoEWire
	wire         *tunnelPPPoEWire
	peer         *tunnelRealmPeer
	radius       *pppoeRadiusServer
	gateway      netip.Addr
	pppInterface string
	echo         pppoeEchoTally
	// terminated is set once ze sent an LCP Terminate-Request, which this
	// peer acknowledged.
	terminated bool
	// ending is set once the driver itself started the session's end (a PADT
	// or a Disconnect-Request), after which ze may terminate LCP.
	ending bool
}

// pppoeEchoTally counts the subscriber's Echo exchange: the Echo-Requests it
// sent and the Echo-Replies ze's PPP unit returned.
type pppoeEchoTally struct {
	requests int
	replies  int
}

// openPPPoELifecycleSession admits the subscriber, authenticates it by PAP,
// negotiates IPCP for the RADIUS-assigned address, and waits until
// `show pppoe sessions` lists it with its PPP interface and the kernel holds
// the point-to-point address. The caller MUST call close.
func openPPPoELifecycleSession(ctx context.Context, plugin *sdk.Plugin, access string, radius *pppoeRadiusServer) (*pppoeLifecycleSession, error) {
	discovery, err := tunnelPPPoEOpen(access)
	if err != nil {
		return nil, err
	}
	wire, err := tunnelPPPoEOpenEtherType(access, tunnelPPPoESessionEtherType)
	if err != nil {
		discovery.close()
		return nil, err
	}
	session := &pppoeLifecycleSession{discovery: discovery, wire: wire, radius: radius}
	if err := session.open(ctx, plugin); err != nil {
		session.close()
		return nil, err
	}
	return session, nil
}

func (session *pppoeLifecycleSession) open(ctx context.Context, plugin *sdk.Plugin) error {
	peer, _, err := redistPPPoEAdmit(ctx, session.discovery, session.wire, 1, nil)
	if err != nil {
		return fmt.Errorf("discover the PPPoE subscriber: %w", err)
	}
	session.peer = peer
	if err := redistPPPoEIPCPExchange(ctx, peer, pppoeLifecycleSubscriber, 1); err != nil {
		return fmt.Errorf("bring up the PPPoE subscriber (%s): %w", session.radius.summary(), err)
	}
	if err := redistPPPoEWaitSessions(ctx, plugin, peer.sid); err != nil {
		return err
	}
	if err := session.serveUntil(ctx, 15*time.Second, func() error {
		var err error
		session.pppInterface, err = pppoeLifecycleInterface(ctx, plugin, peer.sid)
		if err != nil {
			return err
		}
		session.gateway, err = pppoeLifecycleGateway(session.pppInterface)
		return err
	}); err != nil {
		return fmt.Errorf("PPPoE session %d has no programmed PPP interface: %w", peer.sid, err)
	}
	return nil
}

func (session *pppoeLifecycleSession) close() {
	session.wire.close()
	session.discovery.close()
}

// serveUntil answers ze's LCP packets and counts Echo-Replies until pending
// answers nil; until then pending answers why the wait is not over. It fails
// with that last reason when budget elapses first, and at once when the
// RADIUS server met a defect or ze terminated LCP before the driver started
// the session's end.
func (session *pppoeLifecycleSession) serveUntil(ctx context.Context, budget time.Duration, pending func() error) error {
	deadline := time.Now().Add(budget)
	for {
		reason := pending()
		if reason == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("not reached within %s: %w", budget, reason)
		}
		if err := session.step(ctx); err != nil {
			return err
		}
	}
}

// step handles one PPP packet, or one receive timeout, after checking that
// the run may go on: the context is live, the RADIUS server met no defect,
// and ze did not terminate LCP before the driver started the session's end.
func (session *pppoeLifecycleSession) step(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := session.radius.failed(); err != nil {
		return fmt.Errorf("the RADIUS server failed: %w", err)
	}
	if session.terminated && !session.ending {
		return fmt.Errorf("ze sent an LCP Terminate-Request on PPPoE session %d", session.peer.sid)
	}
	return session.readOne()
}

// readOne handles the next PPP packet ze sent on the session, or returns after
// the socket's one-second receive timeout.
func (session *pppoeLifecycleSession) readOne() error {
	protocol, packet, err := session.peer.wire.readSession(session.peer.sid)
	if err != nil {
		if errors.Is(err, unix.EAGAIN) {
			return nil
		}
		return err
	}
	switch protocol {
	case tunnelPPPProtocolLCP:
		code, identifier, body, ok := tunnelPPPControlParse(packet)
		if !ok {
			return fmt.Errorf("ze sent an LCP packet shorter than its own header on PPPoE session %d: %x", session.peer.sid, packet)
		}
		if code == 5 {
			// RFC 1661 Section 5.5: "Upon reception of a Terminate-Request, a
			// Terminate-Ack MUST be transmitted."
			session.terminated = true
			return session.peer.sendPPP(tunnelPPPProtocolLCP, tunnelPPPControl(6, identifier, nil))
		}
		return session.peer.handleLCP(code, identifier, body)
	case pppoeLifecyclePPPIPv4:
		if session.isEchoReply(packet) {
			session.echo.replies++
		}
	}
	return nil
}

// isEchoReply answers whether datagram is an ICMP Echo-Reply (RFC 792) from
// ze's end of the link to the subscriber.
func (session *pppoeLifecycleSession) isEchoReply(datagram []byte) bool {
	if len(datagram) < 20 {
		return false
	}
	header := int(datagram[0]&0x0f) * 4
	if header < 20 {
		return false
	}
	if len(datagram) < header+8 {
		return false
	}
	if datagram[9] != 1 {
		return false
	}
	if datagram[header] != 0 {
		return false
	}
	source, _ := netip.AddrFromSlice(datagram[12:16])
	if source != session.gateway {
		return false
	}
	target, _ := netip.AddrFromSlice(datagram[16:20])
	return target == pppoeLifecycleSubscriber.ip
}

// exchangeEcho sends Echo-Requests to ze's end of the link, one per received
// packet or receive timeout, until replies more Echo-Replies came back.
func (session *pppoeLifecycleSession) exchangeEcho(ctx context.Context, replies int) error {
	want := session.echo.replies + replies
	request := tunnelProxyICMPPacket(net.IP(pppoeLifecycleSubscriber.ip.AsSlice()), net.IP(session.gateway.AsSlice()), pppoeLifecycleEchoOctets)
	deadline := time.Now().Add(pppoeLifecycleEchoBudget)
	for session.echo.replies < want {
		if time.Now().After(deadline) {
			return fmt.Errorf("the Echo exchange over PPPoE session %d reached %d of %d replies after %d requests within %s",
				session.peer.sid, session.echo.replies, want, session.echo.requests, pppoeLifecycleEchoBudget)
		}
		if err := session.peer.sendPPP(pppoeLifecyclePPPIPv4, request); err != nil {
			return fmt.Errorf("send an Echo-Request on PPPoE session %d: %w", session.peer.sid, err)
		}
		session.echo.requests++
		if err := session.step(ctx); err != nil {
			return err
		}
	}
	return nil
}

// waitAccounting waits until the server holds at least one record of status, and
// answers them all.
func (session *pppoeLifecycleSession) waitAccounting(ctx context.Context, status uint32, budget time.Duration, name string) ([]pppoeRadiusRecord, error) {
	if err := session.serveUntil(ctx, budget, func() error {
		held := len(session.radius.accounting(status))
		if held >= 1 {
			return nil
		}
		var reason textbuf.Buffer
		return errors.New(reason.Str("the server holds ").Int(int64(held)).Str(" of 1").String())
	}); err != nil {
		return nil, fmt.Errorf("no %s reached the RADIUS server for PPPoE session %d: %w (%s)", name, session.peer.sid, err, session.radius.summary())
	}
	return session.radius.accounting(status), nil
}

// sendPADT sends the subscriber's PADT for its session (RFC 2516 Section 5.5:
// the PADT carries the exact admitted session ID).
func (session *pppoeLifecycleSession) sendPADT() error {
	session.ending = true
	packet := []byte{0x11, 0xa7, 0, 0, 0, 0}
	binary.BigEndian.PutUint16(packet[2:4], session.peer.sid)
	return session.discovery.send(session.peer.server, packet)
}

// pppoeLifecycleInterface answers the PPP interface `show pppoe sessions`
// reports for sid.
func pppoeLifecycleInterface(ctx context.Context, plugin *sdk.Plugin, sid uint16) (string, error) {
	var envelope struct {
		Sessions []struct {
			SID          uint16 `json:"sid"`
			PPPInterface string `json:"ppp-interface"`
		} `json:"sessions"`
	}
	status, err := Dispatch(ctx, plugin, "show pppoe sessions", &envelope)
	if err != nil {
		return "", err
	}
	if status != statusDone {
		return "", fmt.Errorf("show pppoe sessions returned %s", status)
	}
	for _, row := range envelope.Sessions {
		if row.SID != sid {
			continue
		}
		if row.PPPInterface == "" {
			return "", fmt.Errorf("show pppoe sessions lists session %d with no ppp-interface", sid)
		}
		return row.PPPInterface, nil
	}
	return "", fmt.Errorf("show pppoe sessions does not list session %d", sid)
}

// pppoeLifecycleGateway answers ze's own address on the PPP interface: the
// local end of the point-to-point address whose peer is the subscriber.
func pppoeLifecycleGateway(pppInterface string) (netip.Addr, error) {
	link, err := netlink.LinkByName(pppInterface)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("look up %s: %w", pppInterface, err)
	}
	addresses, err := netlink.AddrList(link, netlink.FAMILY_V4)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("list the IPv4 addresses of %s: %w", pppInterface, err)
	}
	for _, address := range addresses {
		if address.Peer == nil {
			continue
		}
		peer, ok := netip.AddrFromSlice(address.Peer.IP.To4())
		if !ok {
			continue
		}
		if peer != pppoeLifecycleSubscriber.ip {
			continue
		}
		local, ok := netip.AddrFromSlice(address.IP.To4())
		if !ok {
			return netip.Addr{}, fmt.Errorf("%s holds a point-to-point address with no IPv4 local end", pppInterface)
		}
		return local, nil
	}
	return netip.Addr{}, fmt.Errorf("%s holds no point-to-point address toward %s", pppInterface, pppoeLifecycleSubscriber.ip)
}

// pppoeLifecycleTBFRate answers the rate, in bits per second, of the TBF qdisc
// at the root of pppInterface.
func pppoeLifecycleTBFRate(pppInterface string) (uint64, error) {
	link, err := netlink.LinkByName(pppInterface)
	if err != nil {
		return 0, fmt.Errorf("look up %s: %w", pppInterface, err)
	}
	qdiscs, err := netlink.QdiscList(link)
	if err != nil {
		return 0, fmt.Errorf("list the qdiscs of %s: %w", pppInterface, err)
	}
	for _, qdisc := range qdiscs {
		if qdisc.Attrs().Parent != netlink.HANDLE_ROOT {
			continue
		}
		tbf, ok := qdisc.(*netlink.Tbf)
		if !ok {
			return 0, fmt.Errorf("the root qdisc of %s is %s, want tbf", pppInterface, qdisc.Type())
		}
		// TCA_TBF_PARMS carries the rate in bytes per second.
		return tbf.Rate * 8, nil
	}
	return 0, fmt.Errorf("%s carries no root qdisc", pppInterface)
}

// checkPPPoEClasses fails unless record carries every Class of
// pppoeLifecycleClasses, octets unmodified and in order, and no other.
func checkPPPoEClasses(record pppoeRadiusRecord, name string) error {
	got := record.values(pppoeRadiusClass)
	if len(got) != len(pppoeLifecycleClasses) {
		return fmt.Errorf("the %s carries %d Class attribute(s), want the Access-Accept's %d: %s", name, len(got), len(pppoeLifecycleClasses), record)
	}
	for i, class := range pppoeLifecycleClasses {
		if !bytes.Equal(got[i], class) {
			return fmt.Errorf("class attribute %d of the %s is %x, want the Access-Accept's %x", i+1, name, got[i], class)
		}
	}
	return nil
}

// checkPPPoENoCounters fails when record carries any traffic counter: ze sends
// them only in an Interim-Update or a Stop (buildAcctPacket), and RFC 2869
// Sections 5.1 and 5.2 allow the Gigawords only there.
func checkPPPoENoCounters(record pppoeRadiusRecord, name string) error {
	for _, kind := range [...]byte{
		pppoeRadiusAcctInputOctets, pppoeRadiusAcctOutputOctets,
		pppoeRadiusAcctInputPackets, pppoeRadiusAcctOutputPackets,
		pppoeRadiusAcctInputGigawords, pppoeRadiusAcctOutputGigawords,
	} {
		if len(record.values(kind)) != 0 {
			return fmt.Errorf("the %s carries counter attribute %d: %s", name, kind, record)
		}
	}
	return nil
}

// checkPPPoECounters fails unless record carries the four octet and packet
// counters, each bounded by the Echo exchange tally counted: at least what
// the subscriber saw cross the link, at most what it sent plus the control
// slack. The Gigawords must be absent: no count here reaches 2^32, and ze
// sends them only for a count that wrapped (RFC 2869 Sections 5.1 and 5.2).
func checkPPPoECounters(record pppoeRadiusRecord, name string, tally pppoeEchoTally) error {
	packetsLow, packetsHigh := uint32(tally.replies), uint32(tally.requests+pppoeLifecycleControlSlack)
	octetsLow := uint32(tally.replies * pppoeLifecycleEchoOctets)
	octetsHigh := uint32(tally.requests*pppoeLifecycleEchoOctets + pppoeLifecycleControlSlackOctets)
	for _, counter := range [...]struct {
		kind      byte
		label     string
		low, high uint32
	}{
		{pppoeRadiusAcctInputPackets, "Acct-Input-Packets", packetsLow, packetsHigh},
		{pppoeRadiusAcctOutputPackets, "Acct-Output-Packets", packetsLow, packetsHigh},
		{pppoeRadiusAcctInputOctets, "Acct-Input-Octets", octetsLow, octetsHigh},
		{pppoeRadiusAcctOutputOctets, "Acct-Output-Octets", octetsLow, octetsHigh},
	} {
		value, ok := record.number(counter.kind)
		if !ok {
			return fmt.Errorf("the %s carries no %s: %s", name, counter.label, record)
		}
		if value < counter.low {
			return fmt.Errorf("the %s reports %s %d, below the %d the subscriber's %d Echo-Replies prove crossed the link", name, counter.label, value, counter.low, tally.replies)
		}
		if value > counter.high {
			return fmt.Errorf("the %s reports %s %d, above the %d the subscriber's %d Echo-Requests and the control slack allow", name, counter.label, value, counter.high, tally.requests)
		}
	}
	for _, kind := range [...]byte{pppoeRadiusAcctInputGigawords, pppoeRadiusAcctOutputGigawords} {
		if len(record.values(kind)) != 0 {
			return fmt.Errorf("the %s carries Gigawords attribute %d for a count below 2^32: %s", name, kind, record)
		}
	}
	return nil
}

// pppoeDynamicRequest builds an RFC 5176 request naming the session by the
// Acct-Session-Id of its Accounting-Start, with the extra attributes given
// and a current Event-Timestamp.
func pppoeDynamicRequest(code, identifier byte, acctSessionID string, extra, secret []byte) []byte {
	attrs := tunnelRadiusAttr(pppoeRadiusAcctSessionID, []byte(acctSessionID))
	attrs = append(attrs, extra...)
	attrs = append(attrs, tunnelRadiusUint32Attr(pppoeRadiusEventTimestamp, uint32(time.Now().Unix()))...)
	return tunnelRadiusDynamicRequest(code, identifier, attrs, secret)
}

// pppoeRadiusArgs are the arguments every lifecycle driver takes: the veth
// end the subscriber uses, the RADIUS port and shared key, and, for the
// Dynamic Authorization drivers, ze's coa-port.
type pppoeRadiusArgs struct {
	access     string
	radiusPort int
	secret     []byte
	coaPort    int
}

func parsePPPoERadiusArgs(args []string, wantCoA bool) (pppoeRadiusArgs, error) {
	want := 3
	usage := "<veth> <radius-port> <shared-key>"
	if wantCoA {
		want = 4
		usage += " <coa-port>"
	}
	if len(args) != want {
		return pppoeRadiusArgs{}, fmt.Errorf("the PPPoE RADIUS lifecycle fixture takes %s, got %d argument(s)", usage, len(args))
	}
	port, err := tunnelArgPort(args, 1)
	if err != nil {
		return pppoeRadiusArgs{}, err
	}
	parsed := pppoeRadiusArgs{access: args[0], radiusPort: port, secret: []byte(args[2])}
	if wantCoA {
		parsed.coaPort, err = tunnelArgPort(args, 3)
		if err != nil {
			return pppoeRadiusArgs{}, err
		}
	}
	return parsed, nil
}

// pppoeRadiusScenario is one lifecycle driver run against a live session.
type pppoeRadiusScenario func(context.Context, *sdk.Plugin, *pppoeLifecycleSession, pppoeRadiusArgs) error

// pppoeRadiusDriver runs scenario inside the daemon as the bus endpoint named
// endpoint, with the lifecycle RADIUS server answering on the RADIUS port and
// its Access-Accept carrying filterID when one is given.
func pppoeRadiusDriver(endpoint, filterID string, wantCoA bool, scenario pppoeRadiusScenario) Driver {
	return func(ctx context.Context, args []string) error {
		parsed, err := parsePPPoERadiusArgs(args, wantCoA)
		if err != nil {
			return err
		}
		return Observe(ctx, endpoint, &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
			radius, err := startPPPoERadiusServer(parsed.radiusPort, parsed.secret, pppoeLifecycleAccept(filterID))
			if err != nil {
				return err
			}
			runErr := pppoeRadiusRun(ctx, plugin, radius, parsed, scenario)
			return errors.Join(runErr, radius.stop())
		})
	}
}

func pppoeRadiusRun(ctx context.Context, plugin *sdk.Plugin, radius *pppoeRadiusServer, parsed pppoeRadiusArgs, scenario pppoeRadiusScenario) error {
	session, err := openPPPoELifecycleSession(ctx, plugin, parsed.access, radius)
	if err != nil {
		return err
	}
	defer session.close()
	return scenario(ctx, plugin, session, parsed)
}
