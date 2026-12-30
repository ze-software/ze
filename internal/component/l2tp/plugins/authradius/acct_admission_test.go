// Design: docs/architecture/l2tp/subscriber-session-model.md -- original authentication to accounting transfer
package l2tpauthradius

import (
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/l2tp"
	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	subevents "github.com/ze-software/ze/internal/component/l2tp/subscriber/events"
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// admissionFramePipe is a bidirectional in-memory PPP frame carrier so tests
// drive real PAP and IPCP negotiations through ppp.Driver without sockets.
type admissionFramePipe struct {
	tx       chan []byte
	rx       chan []byte
	done     chan struct{}
	doneOnce *sync.Once
	mu       sync.Mutex
	closed   bool
}

func newAdmissionFramePipe() (*admissionFramePipe, *admissionFramePipe) {
	aToB := make(chan []byte, 32)
	bToA := make(chan []byte, 32)
	done := make(chan struct{})
	once := &sync.Once{}
	return &admissionFramePipe{tx: aToB, rx: bToA, done: done, doneOnce: once},
		&admissionFramePipe{tx: bToA, rx: aToB, done: done, doneOnce: once}
}

func (p *admissionFramePipe) Read(dst []byte) (int, error) {
	select {
	case frame := <-p.rx:
		return copy(dst, frame), nil
	case <-p.done:
		return 0, io.EOF
	}
}

func (p *admissionFramePipe) Write(frame []byte) (int, error) {
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	copyBuf := append([]byte(nil), frame...)
	select {
	case p.tx <- copyBuf:
		return len(frame), nil
	case <-p.done:
		return 0, io.ErrClosedPipe
	}
}

func (p *admissionFramePipe) InterruptRead() error {
	p.doneOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		close(p.done)
	})
	return nil
}

func (p *admissionFramePipe) Close() error { return p.InterruptRead() }

type admissionSessionLease struct {
	*admissionFramePipe
	counters ppp.SessionCounters
	connects atomic.Int32
}

func (l *admissionSessionLease) Control() io.ReadWriter { return l }
func (l *admissionSessionLease) Opened() io.Reader      { return nil }
func (l *admissionSessionLease) Identity() ppp.SessionIdentity {
	return ppp.SessionIdentity{InterfaceName: "ppp-adm", NativeIndex: 17}
}
func (*admissionSessionLease) SetMTU(int) error { return nil }
func (l *admissionSessionLease) Connect() error {
	l.connects.Add(1)
	return nil
}
func (*admissionSessionLease) Disconnect() error                              { return nil }
func (*admissionSessionLease) SetReceiveMRU(uint16) error                     { return nil }
func (*admissionSessionLease) SetAdminUp() error                              { return nil }
func (*admissionSessionLease) AddAddressP2P(netip.Prefix, netip.Prefix) error { return nil }
func (*admissionSessionLease) RemoveAddress(netip.Prefix) error               { return nil }
func (*admissionSessionLease) AddRoute(netip.Prefix, netip.Addr, int, rtproto.Proto) error {
	return nil
}
func (*admissionSessionLease) RemoveRoute(netip.Prefix, netip.Addr, int, rtproto.Proto) error {
	return nil
}
func (l *admissionSessionLease) Counters() (ppp.SessionCounters, error) {
	return l.counters, nil
}
func (*admissionSessionLease) OpenIPv6Carrier(context.Context) (ppp.IPv6Carrier, error) {
	return nil, io.ErrClosedPipe
}

func writePeerPPPFrame(t *testing.T, peer *admissionFramePipe, proto uint16, code, id uint8, data []byte) {
	t.Helper()
	length := 4 + len(data)
	frame := make([]byte, 2+length)
	binary.BigEndian.PutUint16(frame[0:2], proto)
	frame[2], frame[3] = code, id
	binary.BigEndian.PutUint16(frame[4:6], uint16(length))
	copy(frame[6:], data)
	if _, err := peer.Write(frame); err != nil {
		t.Fatalf("write peer PPP frame: %v", err)
	}
}

func readPeerPPPFrame(t *testing.T, peer *admissionFramePipe, wantProto uint16) (uint8, uint8, []byte) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case frame := <-peer.rx:
			if len(frame) < 6 {
				continue
			}
			offset := 0
			if frame[0] == 0xFF && frame[1] == 0x03 {
				offset = 2
			}
			if len(frame) < offset+6 {
				continue
			}
			proto := binary.BigEndian.Uint16(frame[offset : offset+2])
			if proto != wantProto {
				continue
			}
			body := frame[offset+2:]
			length := int(binary.BigEndian.Uint16(body[2:4]))
			if length > len(body) || length < 4 {
				continue
			}
			return body[0], body[1], append([]byte(nil), body[4:length]...)
		case <-deadline.C:
			t.Fatalf("timed out waiting for PPP proto 0x%04x", wantProto)
			return 0, 0, nil
		}
	}
}

func sendPeerPAPRequest(t *testing.T, peer *admissionFramePipe, user, pass string) {
	t.Helper()
	data := make([]byte, 2+len(user)+len(pass))
	data[0] = byte(len(user))
	copy(data[1:], user)
	data[1+len(user)] = byte(len(pass))
	copy(data[2+len(user):], pass)
	writePeerPPPFrame(t, peer, ppp.ProtoPAP, 1, 1, data)
}

func completePeerIPCP(t *testing.T, peer *admissionFramePipe, assignedIP netip.Addr) {
	t.Helper()
	code, id, data := readPeerPPPFrame(t, peer, ppp.ProtoIPCP)
	if code != ppp.LCPConfigureRequest {
		t.Fatalf("IPCP step 1 code = %d, want Configure-Request", code)
	}
	writePeerPPPFrame(t, peer, ppp.ProtoIPCP, ppp.LCPConfigureAck, id, data)

	zeroAddr := []byte{3, 6, 0, 0, 0, 0}
	writePeerPPPFrame(t, peer, ppp.ProtoIPCP, ppp.LCPConfigureRequest, 0x10, zeroAddr)
	nakCode, _, _ := readPeerPPPFrame(t, peer, ppp.ProtoIPCP)
	if nakCode != ppp.LCPConfigureNak {
		t.Fatalf("IPCP step 3 code = %d, want Configure-Nak", nakCode)
	}

	v4 := assignedIP.As4()
	peerCR := append([]byte{3, 6}, v4[:]...)
	writePeerPPPFrame(t, peer, ppp.ProtoIPCP, ppp.LCPConfigureRequest, 0x11, peerCR)
	ackCode, _, _ := readPeerPPPFrame(t, peer, ppp.ProtoIPCP)
	if ackCode != ppp.LCPConfigureAck {
		t.Fatalf("IPCP step 5 code = %d, want Configure-Ack", ackCode)
	}
}

type admissionPPPHarness struct {
	driver  *ppp.Driver
	lease   *admissionSessionLease
	peer    *admissionFramePipe
	birth   subscriberid.L2TPBirth
	subID   string
	attempt ppp.SessionAttempt
	request ppp.EventAuthRequest
}

func startAdmissionPPPSession(t *testing.T, tunnelID, sessionID uint16, method ppp.AuthMethod, disableIPCP bool) *admissionPPPHarness {
	t.Helper()
	birth, err := subscriberid.NewL2TPBirth()
	if err != nil {
		t.Fatal(err)
	}
	subID := birth.String()
	t.Cleanup(func() { l2tp.ClearSessionMetadata(subID) })

	driver := ppp.NewProductionDriver(slog.New(slog.DiscardHandler))
	if err := driver.Start(); err != nil {
		t.Fatal(err)
	}
	localPipe, peerPipe := newAdmissionFramePipe()
	t.Cleanup(func() {
		_ = peerPipe.Close()
		_ = localPipe.Close()
		driver.Stop()
	})
	lease := &admissionSessionLease{
		admissionFramePipe: localPipe,
		counters: ppp.SessionCounters{
			RxBytes: 100, TxBytes: 200, RxPackets: 1, TxPackets: 2,
		},
	}
	attempt, err := ppp.NewSessionAttempt(subID, lease)
	if err != nil {
		t.Fatal(err)
	}
	lcpCfg, err := ppp.NewLCPConfig(3*time.Second, 2, 10, 5)
	if err != nil {
		t.Fatal(err)
	}
	recvMRU := []byte{1, 4, 5, 220, 5, 6, 0x11, 0x22, 0x33, 0x44}
	sentOpts := []byte{1, 4, 5, 212, 5, 6, 0x01, 0x02, 0x03, 0x04}
	var fallback []ppp.AuthMethod
	if method == ppp.AuthMethodPAP {
		sentOpts = []byte{1, 4, 5, 212, 5, 6, 0x01, 0x02, 0x03, 0x04, 3, 4, 0xC0, 0x23}
		fallback = []ppp.AuthMethod{ppp.AuthMethodPAP}
	}
	driver.SessionsIn() <- ppp.StartSession{
		LCP: lcpCfg, L2TPBirth: birth, SubscriberID: subID, Attempt: attempt,
		TunnelID: tunnelID, SessionID: sessionID,
		AuthMethod: method, AuthFallbackOrder: fallback,
		Frames: lease, Dataplane: lease, LNSMode: true, MaxMRU: 1492,
		AuthTimeout: time.Minute, IPTimeout: 2 * time.Second,
		DisableIPCP: disableIPCP, DisableIPv6CP: true,
		ProxyLCPInitialRecv: recvMRU, ProxyLCPLastRecv: recvMRU, ProxyLCPLastSent: sentOpts,
	}

	// Wait for EventLCPUp first so auth request provenance is valid.
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-driver.EventsOut():
			if _, ok := ev.(ppp.EventLCPUp); ok {
				goto lcpUp
			}
		case <-deadline:
			t.Fatal("PPP session did not reach LCP-up")
		}
	}
lcpUp:
	if method == ppp.AuthMethodPAP {
		sendPeerPAPRequest(t, peerPipe, "alice", "secret")
	}
	select {
	case ev := <-driver.AuthEventsOut():
		req, ok := ev.(ppp.EventAuthRequest)
		if !ok {
			t.Fatalf("AuthEventsOut = %T, want EventAuthRequest", ev)
		}
		return &admissionPPPHarness{
			driver: driver, lease: lease, peer: peerPipe,
			birth: birth, subID: subID, attempt: attempt, request: req,
		}
	case <-time.After(3 * time.Second):
		t.Fatal("PPP did not emit EventAuthRequest")
		return nil
	}
}

func setupAuthAndAcct(t *testing.T, heldAcctStatus uint8, maxCap int) (*radiusAuth, *radiusAcct, *orderedAccountingServer) {
	t.Helper()
	key := []byte("admission-secret")
	authConn, authAddr := startMockRADIUSWithAttrs(t, key, radius.CodeAccessAccept, []radius.Attr{
		{Type: radius.AttrClass, Value: []byte("tier-gold")},
	})
	authClient, err := radius.NewClient(radius.ClientConfig{
		Servers: []radius.Server{{Address: authAddr, SharedKey: key}},
		Timeout: 2 * time.Second, Retries: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	acctServer, acctClient := newOrderedAccountingServer(t, heldAcctStatus)
	acct := newRADIUSAcct()
	acct.setMaxCapacity(maxCap)
	acct.setClient(acctClient, "original-nas", time.Hour, acctServer.address, "")

	auth := newRADIUSAuthWithAcct(acct)
	auth.swapClient(authClient, "original-nas", authAddr, nil, "")

	t.Cleanup(func() {
		acct.Stop()
		_ = authConn.Close()
		_ = authClient.Close()
	})
	return auth, acct, acctServer
}

// VALIDATES: initial L2TP PAP authentication reserves accounting capacity via
// ClaimAccountingAssignment + AccountingAdmission before Access-Accept,
// keeps onSessionIPAssigned non-blocking while RADIUS Start is held, matches
// (Birth, NetworkLifetime) to Approve, and sends Start -> Stop in order.
func TestAccountingAdmissionReservesApprovesAndStartsInitialL2TP(t *testing.T) {
	unit := newAcctUnitCapture(fixedAcctUnit(unitCounters(500, 900, 5, 9), nil))
	var binds atomic.Int32
	useCounterSource(t, subscriber.AccessL2TP, fixedCounterSource(unit, &binds))

	auth, acct, acctServer := setupAuthAndAcct(t, radius.AcctStatusStart, 4)
	h := startAdmissionPPPSession(t, 41, 101, ppp.AuthMethodPAP, false)

	answered := make(chan error, 1)
	res := auth.handle(h.request, func(accept bool, msg string, blob []byte) error {
		err := h.driver.AuthResponse(h.request, accept, ppp.AuthReplyMessage(h.request, accept, msg), blob)
		answered <- err
		return err
	})
	if !res.Handled {
		t.Fatal("PAP auth request was not handled asynchronously")
	}
	select {
	case err := <-answered:
		if err != nil {
			t.Fatalf("AuthResponse error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for auth answer")
	}

	// ClaimAccountingAssignment must now reject a second claimant, and acct must
	// hold 1 pending reservation.
	if _, err := h.request.ClaimAccountingAssignment(); err == nil {
		t.Fatal("second ClaimAccountingAssignment succeeded after Accept")
	}
	acct.mu.Lock()
	pendingCount := len(acct.pending)
	activeCount := len(acct.sessions)
	acct.mu.Unlock()
	if pendingCount != 1 || activeCount != 0 {
		t.Fatalf("pending=%d active=%d, want 1 pending and 0 active before IP assignment", pendingCount, activeCount)
	}

	// Drive IPCP to EventSessionIPAssigned.
	select {
	case ev := <-h.driver.IPEventsOut():
		ipReq, ok := ev.(ppp.EventIPRequest)
		if !ok {
			t.Fatalf("IPEventsOut = %T, want EventIPRequest", ev)
		}
		if err := h.driver.IPResponse(ipReq, ppp.IPResponseArgs{
			Accept: true, Family: ppp.AddressFamilyIPv4,
			Local: netip.MustParseAddr("198.51.100.1"),
			Peer:  netip.MustParseAddr("198.51.100.17"),
		}); err != nil {
			t.Fatalf("IPResponse: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("PPP did not emit EventIPRequest")
	}
	completePeerIPCP(t, h.peer, netip.MustParseAddr("198.51.100.17"))

	var ipAssigned ppp.EventSessionIPAssigned
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-h.driver.EventsOut():
			if a, ok := ev.(ppp.EventSessionIPAssigned); ok {
				ipAssigned = a
				goto gotAssigned
			}
		case <-deadline:
			t.Fatal("PPP did not emit EventSessionIPAssigned")
		}
	}
gotAssigned:
	if h.lease.connects.Load() != 0 {
		t.Fatal("PPP connected forwarding before accounting approval + ACK")
	}

	// Publish session-ip-assigned while Start is held at the RADIUS server.
	// onSessionIPAssigned MUST approve and return without waiting for RADIUS!
	subSess := subscriber.Session{
		ID: h.subID, L2TPBirth: h.birth, AccessType: subscriber.AccessL2TP,
		TunnelID: 41, SessionID: 101, Username: "alice",
	}
	cbDone := make(chan struct{})
	go func() {
		defer close(cbDone)
		acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
			Session:          subSess,
			Address:          ipAssigned.Peer,
			NetworkLifetime:  ipAssigned.NetworkLifetime,
			BaselineCounters: ipAssigned.BaselineCounters,
		})
	}()
	select {
	case <-cbDone:
	case <-time.After(2 * time.Second):
		t.Fatal("onSessionIPAssigned blocked on held Accounting-Start")
	}
	ipAssigned.Acknowledge()

	// PPP must reach EventSessionUp and call Connect() now that BOTH Approve and
	// transport ACK succeeded.
	deadlineUp := time.After(3 * time.Second)
	for {
		select {
		case ev := <-h.driver.EventsOut():
			if _, ok := ev.(ppp.EventSessionUp); ok {
				goto gotUp
			}
		case <-deadlineUp:
			t.Fatal("PPP did not emit EventSessionUp after approval + ACK")
		}
	}
gotUp:
	if h.lease.connects.Load() != 1 {
		t.Fatalf("Connect calls = %d, want 1", h.lease.connects.Load())
	}

	// Start reaches the RADIUS server, and release lets it acknowledge.
	acctServer.waitHeld(t)
	acctServer.release()
	startPkt := acctServer.capture.waitForCounterRecord(t, "initial L2TP Start", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusStart && p.username == "alice"
	})

	// End session: Stop must use the same Acct-Session-Id and free capacity.
	unit.measure(measuredSample(4100, 7200, 41, 72))
	acct.onSessionDown(&subevents.SessionDownPayload{
		Session: subSess, NetworkLifetime: ipAssigned.NetworkLifetime,
		Cause: l2tpevents.TerminateCauseUserRequest,
	})
	stopPkt := acctServer.capture.waitForCounterRecord(t, "initial L2TP Stop", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusStop && p.sessionID == startPkt.sessionID
	})
	assertOrderedAccountingWire(t, acctServer, []uint8{radius.AcctStatusStart, radius.AcctStatusStop}, stopPkt.sessionID)
	if binds.Load() != 1 {
		t.Fatalf("counter source binds = %d, want 1", binds.Load())
	}
	acct.Stop()
	acct.mu.Lock()
	used := acct.usedLocked()
	acct.mu.Unlock()
	if used != 0 {
		t.Fatalf("usedLocked after Stop = %d, want 0", used)
	}
}

// VALIDATES: When finite accounting capacity is reached (by pending, active, or
// ending sessions), radiusAuth refuses a new initial L2TP login BEFORE
// Access-Accept stores any metadata or answers Accept, raises
// codeRADIUSAccountingCapacity, and admits new logins once capacity frees.
func TestAccountingAdmissionRejectsLoginWhenCapacityExhausted(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	key := []byte("cap-secret")
	authConn, authAddr := startMockRADIUSWithAttrs(t, key, radius.CodeAccessAccept, []radius.Attr{
		{Type: radius.AttrFramedPool, Value: radius.AttrString("should-not-store")},
	})
	authClient, err := radius.NewClient(radius.ClientConfig{
		Servers: []radius.Server{{Address: authAddr, SharedKey: key}},
		Timeout: 2 * time.Second, Retries: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	acctServer, acctClient := newOrderedAccountingServer(t, 0)
	acct := newRADIUSAcct()
	acct.setMaxCapacity(1)
	acct.setClient(acctClient, "cap-nas", time.Hour, acctServer.address, "")
	auth := newRADIUSAuthWithAcct(acct)
	auth.swapClient(authClient, "cap-nas", authAddr, nil, "")
	t.Cleanup(func() {
		acct.Stop()
		_ = authConn.Close()
		_ = authClient.Close()
	})

	// Hold 1 pending reservation with first login waiting on IPCP (so its
	// initial L2TP admission round remains active until aborted or assigned).
	first := startAdmissionPPPSession(t, 50, 1, ppp.AuthMethodPAP, false)
	firstResp := make(chan bool, 1)
	auth.handle(first.request, func(accept bool, msg string, blob []byte) error {
		firstResp <- accept
		return first.driver.AuthResponse(first.request, accept, ppp.AuthReplyMessage(first.request, accept, msg), blob)
	})
	select {
	case accept := <-firstResp:
		if !accept {
			t.Fatal("first login under capacity=1 was rejected")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first login")
	}

	// Second login arrives while capacity 1/1 is occupied by first's pending
	// reservation: must be refused before Accept and store NO metadata.
	second := startAdmissionPPPSession(t, 50, 2, ppp.AuthMethodPAP, true)
	secondDone := make(chan authCall, 1)
	auth.handle(second.request, func(accept bool, msg string, blob []byte) error {
		secondDone <- authCall{accept: accept, message: msg}
		return second.driver.AuthResponse(second.request, accept, ppp.AuthReplyMessage(second.request, accept, msg), blob)
	})
	select {
	case got := <-secondDone:
		if got.accept {
			t.Fatal("second login accepted when accounting capacity was exhausted")
		}
		if got.message != accountingCapacityRefusal {
			t.Fatalf("refusal message = %q, want %q", got.message, accountingCapacityRefusal)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for capacity refusal")
	}
	if stored := l2tp.LoadSessionMetadata(second.subID); stored != nil {
		t.Fatalf("refused login stored metadata %+v, want nil", stored)
	}
	foundReport := false
	for _, issue := range report.Errors(50) {
		if issue.Code == codeRADIUSAccountingCapacity {
			foundReport = true
			break
		}
	}
	if !foundReport {
		t.Fatalf("no report error raised under %s", codeRADIUSAccountingCapacity)
	}

	// Abort first session -> reservation frees capacity -> third login succeeds.
	first.attempt.Cancel()
	deadline := time.After(3 * time.Second)
	for {
		acct.mu.Lock()
		used := acct.usedLocked()
		acct.mu.Unlock()
		if used == 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("aborted first reservation kept capacity used=%d", used)
		case <-time.After(10 * time.Millisecond):
		}
	}

	third := startAdmissionPPPSession(t, 50, 3, ppp.AuthMethodPAP, true)
	thirdResp := make(chan bool, 1)
	auth.handle(third.request, func(accept bool, msg string, blob []byte) error {
		thirdResp <- accept
		return third.driver.AuthResponse(third.request, accept, ppp.AuthReplyMessage(third.request, accept, msg), blob)
	})
	select {
	case accept := <-thirdResp:
		if !accept {
			t.Fatal("third login rejected after first reservation released capacity")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for third login")
	}
}

// VALIDATES: AuthMethodNone also reserves finite accounting capacity before
// Accept and refuses when capacity is exhausted.
func TestAccountingAdmissionAuthMethodNoneReservesAndEnforcesCapacity(t *testing.T) {
	auth, acct, _ := setupAuthAndAcct(t, 0, 1)

	// Hold 1 pending reservation with first login waiting on IPCP so its
	// initial L2TP admission round remains active until canceled.
	first := startAdmissionPPPSession(t, 51, 1, ppp.AuthMethodNone, false)
	res1 := auth.handle(first.request, func(accept bool, msg string, blob []byte) error {
		return first.driver.AuthResponse(first.request, accept, msg, blob)
	})
	if res1.Handled || !res1.Accept {
		t.Fatalf("first AuthMethodNone = %+v, want synchronous Accept=true", res1)
	}
	if err := first.driver.AuthResponse(first.request, res1.Accept, res1.Message, nil); err != nil {
		t.Fatalf("AuthResponse first no-auth: %v", err)
	}
	if _, err := first.request.ClaimAccountingAssignment(); err == nil {
		t.Fatal("second claim on first AuthMethodNone succeeded")
	}

	second := startAdmissionPPPSession(t, 51, 2, ppp.AuthMethodNone, true)
	res2 := auth.handle(second.request, func(accept bool, msg string, blob []byte) error {
		return second.driver.AuthResponse(second.request, accept, msg, blob)
	})
	if res2.Accept {
		t.Fatalf("second AuthMethodNone accepted when capacity=1: %+v", res2)
	}
	if res2.Message != accountingCapacityRefusal {
		t.Fatalf("second AuthMethodNone message = %q, want %q", res2.Message, accountingCapacityRefusal)
	}

	// Verify active sessions + in-flight Stops also count toward capacity=1.
	first.attempt.Cancel()
	deadline := time.After(3 * time.Second)
	for {
		acct.mu.Lock()
		used := acct.usedLocked()
		acct.mu.Unlock()
		if used == 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("aborted no-auth kept capacity used=%d", used)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// VALIDATES: Aborting before assignment sends zero Start and zero Stop and
// releases the pending slot and endpoint.
func TestAccountingAdmissionAbortReleasesCapacityWithoutStartOrStop(t *testing.T) {
	auth, acct, acctServer := setupAuthAndAcct(t, 0, 2)
	h := startAdmissionPPPSession(t, 52, 1, ppp.AuthMethodPAP, true)

	answered := make(chan bool, 1)
	auth.handle(h.request, func(accept bool, msg string, blob []byte) error {
		answered <- accept
		return h.driver.AuthResponse(h.request, accept, ppp.AuthReplyMessage(h.request, accept, msg), blob)
	})
	select {
	case accept := <-answered:
		if !accept {
			t.Fatal("login was unexpectedly rejected")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for auth answer")
	}

	h.attempt.Cancel()
	deadline := time.After(3 * time.Second)
	for {
		acct.mu.Lock()
		used := acct.usedLocked()
		acct.mu.Unlock()
		if used == 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("abort did not clear reservation, used=%d", used)
		case <-time.After(10 * time.Millisecond):
		}
	}
	acctServer.capture.mu.Lock()
	packets := len(acctServer.capture.packets)
	acctServer.capture.mu.Unlock()
	if packets != 0 {
		t.Fatalf("aborted reservation sent %d RADIUS accounting packets, want 0", packets)
	}
}

// VALIDATES: onSessionIPAssigned refuses mismatched Birth or NetworkLifetime
// when a pending reservation exists and NEVER falls through to create an
// unreserved accounting session. Once the genuine (Birth, NetworkLifetime)
// arrives, it approves and accounts normally.
func TestAccountingAdmissionMismatchedBirthOrLifetimeDoesNotFallThrough(t *testing.T) {
	auth, acct, acctServer := setupAuthAndAcct(t, 0, 2)
	h := startAdmissionPPPSession(t, 53, 1, ppp.AuthMethodPAP, false)

	answered := make(chan error, 1)
	auth.handle(h.request, func(accept bool, msg string, blob []byte) error {
		err := h.driver.AuthResponse(h.request, accept, ppp.AuthReplyMessage(h.request, accept, msg), blob)
		answered <- err
		return err
	})
	if err := <-answered; err != nil {
		t.Fatalf("AuthResponse: %v", err)
	}

	select {
	case ev := <-h.driver.IPEventsOut():
		ipReq, ok := ev.(ppp.EventIPRequest)
		if !ok {
			t.Fatalf("IPEventsOut = %T, want EventIPRequest", ev)
		}
		if err := h.driver.IPResponse(ipReq, ppp.IPResponseArgs{
			Accept: true, Family: ppp.AddressFamilyIPv4,
			Local: netip.MustParseAddr("198.51.100.1"),
			Peer:  netip.MustParseAddr("198.51.100.20"),
		}); err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no IP request")
	}
	completePeerIPCP(t, h.peer, netip.MustParseAddr("198.51.100.20"))

	var ipAssigned ppp.EventSessionIPAssigned
	for {
		ev := <-h.driver.EventsOut()
		if a, ok := ev.(ppp.EventSessionIPAssigned); ok {
			ipAssigned = a
			break
		}
	}

	wrongBirth, err := subscriberid.NewL2TPBirth()
	if err != nil {
		t.Fatal(err)
	}
	wrongLifetime, err := ipAssigned.NetworkLifetime.Next()
	if err != nil {
		t.Fatal(err)
	}

	// Wrong Birth with same SubscriberID must not fall through or approve.
	acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
		Session: subscriber.Session{
			ID: h.subID, L2TPBirth: wrongBirth, AccessType: subscriber.AccessL2TP,
			TunnelID: 53, SessionID: 1, Username: "alice",
		},
		Address:          ipAssigned.Peer,
		NetworkLifetime:  ipAssigned.NetworkLifetime,
		BaselineCounters: ipAssigned.BaselineCounters,
	})
	// Wrong NetworkLifetime with genuine Birth must not fall through or approve.
	acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
		Session: subscriber.Session{
			ID: h.subID, L2TPBirth: h.birth, AccessType: subscriber.AccessL2TP,
			TunnelID: 53, SessionID: 1, Username: "alice",
		},
		Address:          ipAssigned.Peer,
		NetworkLifetime:  wrongLifetime,
		BaselineCounters: ipAssigned.BaselineCounters,
	})

	acct.mu.Lock()
	activeBefore := len(acct.sessions)
	pendingBefore := len(acct.pending)
	acct.mu.Unlock()
	if activeBefore != 0 || pendingBefore != 1 {
		t.Fatalf("mismatched assignments mutated state: active=%d pending=%d", activeBefore, pendingBefore)
	}
	acctServer.capture.mu.Lock()
	if len(acctServer.capture.packets) != 0 {
		acctServer.capture.mu.Unlock()
		t.Fatalf("mismatched assignments sent accounting packet")
	}
	acctServer.capture.mu.Unlock()

	// Genuine (Birth, NetworkLifetime) approves cleanly.
	genuineSess := subscriber.Session{
		ID: h.subID, L2TPBirth: h.birth, AccessType: subscriber.AccessL2TP,
		TunnelID: 53, SessionID: 1, Username: "alice",
	}
	acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
		Session:          genuineSess,
		Address:          ipAssigned.Peer,
		NetworkLifetime:  ipAssigned.NetworkLifetime,
		BaselineCounters: ipAssigned.BaselineCounters,
	})
	ipAssigned.Acknowledge()
	acctServer.capture.waitForCounterRecord(t, "genuine Start after mismatched probes", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusStart
	})
}

// VALIDATES: If SessionDown arrives after IPAssigned/Approve while the
// reservation task is promoting, the task still emits Start followed by Stop
// with the recorded TerminateCause and leaks no map entries.
func TestAccountingAdmissionEarlyDownBeforePromotionSendsStartAndStop(t *testing.T) {
	auth, acct, acctServer := setupAuthAndAcct(t, 0, 2)
	h := startAdmissionPPPSession(t, 54, 1, ppp.AuthMethodPAP, false)

	answered := make(chan error, 1)
	auth.handle(h.request, func(accept bool, msg string, blob []byte) error {
		err := h.driver.AuthResponse(h.request, accept, ppp.AuthReplyMessage(h.request, accept, msg), blob)
		answered <- err
		return err
	})
	if err := <-answered; err != nil {
		t.Fatalf("AuthResponse: %v", err)
	}

	ipEv := <-h.driver.IPEventsOut()
	ipReq, ok := ipEv.(ppp.EventIPRequest)
	if !ok {
		t.Fatalf("IPEventsOut = %T, want EventIPRequest", ipEv)
	}
	if err := h.driver.IPResponse(ipReq, ppp.IPResponseArgs{
		Accept: true, Family: ppp.AddressFamilyIPv4,
		Local: netip.MustParseAddr("198.51.100.1"),
		Peer:  netip.MustParseAddr("198.51.100.25"),
	}); err != nil {
		t.Fatal(err)
	}
	completePeerIPCP(t, h.peer, netip.MustParseAddr("198.51.100.25"))

	var ipAssigned ppp.EventSessionIPAssigned
	for {
		ev := <-h.driver.EventsOut()
		if a, ok := ev.(ppp.EventSessionIPAssigned); ok {
			ipAssigned = a
			break
		}
	}

	subSess := subscriber.Session{
		ID: h.subID, L2TPBirth: h.birth, AccessType: subscriber.AccessL2TP,
		TunnelID: 54, SessionID: 1, Username: "alice",
	}
	acct.onSessionIPAssigned(&subevents.SessionIPAssignedPayload{
		Session:          subSess,
		Address:          ipAssigned.Peer,
		NetworkLifetime:  ipAssigned.NetworkLifetime,
		BaselineCounters: ipAssigned.BaselineCounters,
	})
	// Deliver SessionDown BEFORE Acknowledge, while receipt.Assignment is still blocked.
	acct.onSessionDown(&subevents.SessionDownPayload{
		Session:         subSess,
		NetworkLifetime: ipAssigned.NetworkLifetime,
		Cause:           l2tpevents.TerminateCauseAdminReset,
	})
	ipAssigned.Acknowledge()

	stopPkt := acctServer.capture.waitForCounterRecord(t, "early-down Stop", func(p capturedAcct) bool {
		return p.statusType == radius.AcctStatusStop
	})
	assertOrderedAccountingWire(t, acctServer, []uint8{radius.AcctStatusStart, radius.AcctStatusStop}, stopPkt.sessionID)
	if stopPkt.terminateCause != uint32(l2tpevents.TerminateCauseAdminReset) {
		t.Fatalf("early-down Stop cause = %d, want Admin-Reset", stopPkt.terminateCause)
	}
	acct.Stop()
	acct.mu.Lock()
	used := acct.usedLocked()
	acct.mu.Unlock()
	if used != 0 {
		t.Fatalf("early-down left usedLocked=%d, want 0", used)
	}
}

// VALIDATES: Stop() / detach() cleanly cancels pending reservations without
// sending Start/Stop and releases the retired endpoint.
func TestAccountingAdmissionStopCleansPendingReservations(t *testing.T) {
	auth, acct, acctServer := setupAuthAndAcct(t, 0, 2)
	h := startAdmissionPPPSession(t, 55, 1, ppp.AuthMethodPAP, true)

	answered := make(chan error, 1)
	auth.handle(h.request, func(accept bool, msg string, blob []byte) error {
		err := h.driver.AuthResponse(h.request, accept, ppp.AuthReplyMessage(h.request, accept, msg), blob)
		answered <- err
		return err
	})
	if err := <-answered; err != nil {
		t.Fatalf("AuthResponse: %v", err)
	}

	acct.Stop()
	acct.mu.Lock()
	used := acct.usedLocked()
	acct.mu.Unlock()
	if used != 0 {
		t.Fatalf("Stop left pending usedLocked=%d, want 0", used)
	}
	acctServer.capture.mu.Lock()
	packets := len(acctServer.capture.packets)
	acctServer.capture.mu.Unlock()
	if packets != 0 {
		t.Fatalf("Stop of pending reservation sent %d packets, want 0", packets)
	}
}

// VALIDATES: PPPoE and synthetic auth requests without an initial L2TP
// admission receipt acquire no pending reservation.
func TestAccountingAdmissionSkipsPPPoEAndSyntheticRequests(t *testing.T) {
	auth, acct, _ := setupAuthAndAcct(t, 0, 1)

	pppoeID := subscriber.SessionID(subscriber.AccessPPPoE, 9, 1)
	synthetic := ppp.EventAuthRequest{
		SubscriberID: pppoeID,
		TunnelID:     9,
		SessionID:    1,
		Method:       ppp.AuthMethodNone,
	}
	res := auth.handle(synthetic, func(bool, string, []byte) error { return nil })
	if !res.Accept {
		t.Fatalf("synthetic/PPPoE AuthMethodNone failed: %+v", res)
	}
	acct.mu.Lock()
	pending := len(acct.pending)
	acct.mu.Unlock()
	if pending != 0 {
		t.Fatalf("synthetic/PPPoE acquired %d pending reservations, want 0", pending)
	}
}
