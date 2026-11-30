// Design: docs/research/l2tpv2-ze-integration.md -- reactor -> PPP driver dispatch
// Related: reactor.go -- handleKernelSuccess, handlePPPEvent, setPPPDriver
// Related: reactor_kernel_test.go -- collectKernelEventsLocked coverage

package l2tp

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
)

// discardLoggerForTest returns a logger that drops every record.
// Local helper to avoid dragging a production slogutil dependency
// into reactor tests.
func discardLoggerForTest() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// VALIDATES: reactorParams.ReauthInterval flows through to StartSession.
// The YANG range "0 | 5..86400" on reauth-interval rejects values 1-4
// at config parse time (see TestConfig_ReauthIntervalBoundary).
func TestReactorReauthIntervalFromParams(t *testing.T) {
	cases := []struct {
		name string
		val  time.Duration
	}{
		{"disabled", 0},
		{"floor", 5 * time.Second},
		{"ten seconds", 10 * time.Second},
		{"one hour", time.Hour},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ln := newUDPListener(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 0), discardLoggerForTest())
			require.NoError(t, ln.Start(context.Background()))
			defer func() { _ = ln.Stop() }()

			r := newL2TPReactor(ln, discardLoggerForTest(), reactorParams{
				AuthTimeout:    DefaultAuthTimeoutSecs * time.Second,
				ReauthInterval: tc.val,
				EnableIPCP:     true,
				EnableIPv6CP:   true,
				NCPTimeout:     DefaultNCPTimeoutSecs * time.Second,
				Defaults:       TunnelDefaults{HostName: "ze-test", FramingCapabilities: 0x3, RecvWindow: 16},
			})
			fake := newFakePPPDriver()
			r.setPPPDriver(fake)
			mkTunnel(r, 100, 200, netip.MustParseAddrPort("10.0.0.7:1701"))

			deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{
				localTID: 100, localSID: 1001, lnsMode: true,
				fds: pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7},
			}, protocolFixtureIdentity("ppp7", 0x80000007))

			select {
			case start := <-fake.sessionsIn:
				require.Equal(t, tc.val, start.ReauthInterval)
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for ppp.StartSession dispatch")
			}
		})
	}
}

// openPeerSocket binds a UDP socket on loopback ephemeral port. The
// returned addr is the peerAddr to plug into the tunnel so the reactor's
// listener.Send actually delivers to this socket; the returned conn is
// drained by the test. Cleanup closes the socket.
func openPeerSocket(t *testing.T) (*net.UDPConn, netip.AddrPort) {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	laddr, ok := c.LocalAddr().(*net.UDPAddr)
	require.True(t, ok)
	return c, netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(laddr.Port))
}

// fakePPPDriver records StartSession dispatches and lets tests inject
// ppp.Event values that the reactor consumes via its run loop.
type fakePPPDriver struct {
	sessionsIn chan ppp.StartSession
	eventsOut  chan ppp.Event
}

func newFakePPPDriver() *fakePPPDriver {
	return &fakePPPDriver{
		sessionsIn: make(chan ppp.StartSession, 4),
		eventsOut:  make(chan ppp.Event, 4),
	}
}

func (f *fakePPPDriver) SessionsIn() chan<- ppp.StartSession { return f.sessionsIn }
func (f *fakePPPDriver) EventsOut() <-chan ppp.Event         { return f.eventsOut }

// awaitStartSession receives the next ppp.StartSession the reactor dispatched,
// and fails the test after 2 s naming what was awaited, so a dispatch that never
// happens reads as a failure rather than a blocked test binary.
func awaitStartSession(t *testing.T, sessionsIn <-chan ppp.StartSession, what string) ppp.StartSession {
	t.Helper()
	select {
	case start := <-sessionsIn:
		return start
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for the ppp.StartSession dispatch of %s", what)
	}
	return ppp.StartSession{}
}

// deliverOwnedKernelSuccess models the worker's registered descriptor lease
// for an admitted session: the row carries a fresh Birth and the canonical
// subscriber ID derived from it, as session_fsm.go mints them at admission.
// handleKernelSuccess refuses a row without that identity before it reaches
// ppp.StartSession, so a bare row would never dispatch.
func deliverOwnedKernelSuccess(t *testing.T, r *l2tpReactor, event kernelSetupSucceeded, identity ppp.SessionIdentity) {
	t.Helper()
	if _, recorded := r.pppDriver.(*fakePPPDriver); recorded {
		r.newPPPSession = func(cfg pppkernel.SessionConfig) (ppp.FrameChannel, ppp.SessionHandle, error) {
			return dispatchProtocolSessionFixture(cfg, identity)
		}
	}
	tunnel := r.tunnelsByLocalID[event.localTID]
	session := newFixtureL2TPSession(t, &L2TPSession{localSID: event.localSID})
	tunnel.addSession(session)
	event.session = session
	event.fds.session = session
	event.owner = &event.fds
	r.kernelWorker = &kernelWorker{
		sessions: map[sessionKey]*pppSessionFDs{
			{event.localTID, event.localSID}: event.owner,
		},
		ops: kernelOps{pppConfig: logicalPPPConfigForTest(event.owner)},
	}
	r.handleKernelSuccess(event)
}

// attachReactor adds r to s, built by newStartedSubsystem, and publishes s's
// PPP and proxy LCP policy to r through the setters Reload uses, so r starts
// with the policy Start would have given it. A reload that leaves those fields
// unchanged does not push them, so a bare reactor would otherwise run its
// sessions with no MRU and no permitted auth method.
func attachReactor(s *Subsystem, r *l2tpReactor) {
	s.reactors = append(s.reactors, r)
	r.setPPPPolicy(s.params.MRU, s.params.AuthAllow, s.params.AuthMethod, !s.params.AllowNoAuth)
	r.setProxyLCPPolicy(s.params.ProxyLCP)
}

// TestReactorPPPPolicyReloadIsolation observes the real kernel-success dispatch
// consumer, proving new sessions change policy without mutating an earlier one.
func TestReactorPPPPolicyReloadIsolation(t *testing.T) {
	_, r, stop := newUnstartedReactor(t)
	defer stop()
	fake := newFakePPPDriver()
	r.setPPPDriver(fake)
	mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	r.setPPPPolicy(1492, []ppp.AuthMethod{ppp.AuthMethodCHAPMD5}, ppp.AuthMethodCHAPMD5, true)
	deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{
		localTID: 100, localSID: 1001,
		fds: pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7},
	}, protocolFixtureIdentity("ppp7", 0x80000007))
	first := awaitStartSession(t, fake.sessionsIn, "session 1001 before the reload")
	s := newStartedSubsystem(t, &Parameters{
		Enabled: true, MRU: 1492, AuthMethod: ppp.AuthMethodCHAPMD5,
		AuthAllow: []ppp.AuthMethod{ppp.AuthMethodCHAPMD5},
	})
	s.reactors = []*l2tpReactor{r}
	cfg := &fakeConfigProvider{trees: map[string]map[string]any{"l2tp": {
		"mru": "68", "ncp": map[string]any{"enable-ipv6cp": "false"}, "authentication": map[string]any{"allow": []string{"chap-md5", "pap"}},
	}}}
	if err := s.Reload(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{
		localTID: 100, localSID: 1002,
		fds: pppSessionFDs{pppoxFD: 40, chanFD: 41, unitFD: 42, unitNum: 8},
	}, protocolFixtureIdentity("ppp8", 0x80000008))
	second := awaitStartSession(t, fake.sessionsIn, "session 1002 after the PPP policy reload")
	if first.MaxMRU != 1492 || len(first.AuthFallbackOrder) != 1 {
		t.Fatalf("earlier session policy changed: %+v", first)
	}
	if second.MaxMRU != 68 || len(second.AuthFallbackOrder) != 2 ||
		second.AuthFallbackOrder[1] != ppp.AuthMethodPAP {
		t.Fatalf("new session did not receive policy: %+v", second)
	}
}

func TestL2TPReactorDispatchesToPPPDriver(t *testing.T) {
	// VALIDATES: AC-2 -- reactor receives kernelSetupSucceeded and writes
	// a ppp.StartSession onto the driver's SessionsIn channel, carrying
	// the claimed fds into its session factory, then the resulting owner,
	// IDs, lnsMode, and proxy LCP bytes into the driver verbatim.
	// PREVENTS: silently-dropped success events that leave PPP unaware
	// of a newly established kernel session.
	_, r, stop := newUnstartedReactor(t)
	defer stop()

	fake := newFakePPPDriver()
	r.setPPPDriver(fake)

	peer := netip.MustParseAddrPort("10.0.0.7:1701")
	mkTunnel(r, 100, 200, peer)

	identity := protocolFixtureIdentity("ppp7", 0x80000007)
	deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{
		localTID:                   100,
		localSID:                   1001,
		lnsMode:                    true,
		sequencing:                 false,
		fds:                        pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7},
		proxyInitialRecvLCPConfReq: []byte{0x01, 0x02},
		proxyLastSentLCPConfReq:    []byte{0x03},
		proxyLastRecvLCPConfReq:    []byte{0x04},
	}, identity)

	select {
	case start := <-fake.sessionsIn:
		require.Equal(t, uint16(100), start.TunnelID)
		require.Equal(t, uint16(1001), start.SessionID)
		owner, ok := start.Dataplane.(*protocolSessionFixture)
		require.True(t, ok, "reactor must dispatch its factory-created owner")
		require.Equal(t, 31, owner.config.ChanFD)
		require.Equal(t, 32, owner.config.UnitFD)
		require.Equal(t, 7, owner.config.UnitNum)
		require.Same(t, owner, start.Frames, "frames and data plane must share the factory owner")
		require.Equal(t, identity, start.Dataplane.Identity())
		require.True(t, start.LNSMode)
		require.Equal(t, peer, start.PeerAddr)
		require.Equal(t, []byte{0x01, 0x02}, start.ProxyLCPInitialRecv)
		require.Equal(t, []byte{0x03}, start.ProxyLCPLastSent)
		require.Equal(t, []byte{0x04}, start.ProxyLCPLastRecv)
		require.Equal(t, 30*time.Second, start.AuthTimeout,
			"default auth timeout (30s) should flow into StartSession.AuthTimeout")
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ppp.StartSession dispatch")
	}
}

func TestL2TPReactorAuthTimeoutFromParams(t *testing.T) {
	// VALIDATES: reactorParams.AuthTimeout is plumbed onto every new
	// StartSession. YANG leaf l2tp/authentication/timeout controls this.
	ln := newUDPListener(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 0), discardLoggerForTest())
	require.NoError(t, ln.Start(context.Background()))
	defer func() { _ = ln.Stop() }()

	r := newL2TPReactor(ln, discardLoggerForTest(), reactorParams{
		AuthTimeout:  45 * time.Second,
		EnableIPCP:   true,
		EnableIPv6CP: true,
		NCPTimeout:   DefaultNCPTimeoutSecs * time.Second,
		Defaults:     TunnelDefaults{HostName: "ze-test", FramingCapabilities: 0x3, RecvWindow: 16},
	})
	fake := newFakePPPDriver()
	r.setPPPDriver(fake)

	mkTunnel(r, 100, 200, netip.MustParseAddrPort("10.0.0.7:1701"))

	deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{
		localTID: 100, localSID: 1001, lnsMode: true,
		fds: pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7},
	}, protocolFixtureIdentity("ppp7", 0x80000007))

	select {
	case start := <-fake.sessionsIn:
		require.Equal(t, 45*time.Second, start.AuthTimeout)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ppp.StartSession dispatch")
	}
}

func TestL2TPReactorNCPToggleFromParams(t *testing.T) {
	// VALIDATES: reactorParams.EnableIPCP/EnableIPv6CP are negated
	// and plumbed as DisableIPCP/DisableIPv6CP on StartSession.
	ln := newUDPListener(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 0), discardLoggerForTest())
	require.NoError(t, ln.Start(context.Background()))
	defer func() { _ = ln.Stop() }()

	r := newL2TPReactor(ln, discardLoggerForTest(), reactorParams{
		AuthTimeout:  DefaultAuthTimeoutSecs * time.Second,
		EnableIPCP:   false,
		EnableIPv6CP: true,
		NCPTimeout:   DefaultNCPTimeoutSecs * time.Second,
		Defaults:     TunnelDefaults{HostName: "ze-test", FramingCapabilities: 0x3, RecvWindow: 16},
	})
	fake := newFakePPPDriver()
	r.setPPPDriver(fake)

	mkTunnel(r, 100, 200, netip.MustParseAddrPort("10.0.0.7:1701"))

	deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{
		localTID: 100, localSID: 1001, lnsMode: true,
		fds: pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7},
	}, protocolFixtureIdentity("ppp7", 0x80000007))

	select {
	case start := <-fake.sessionsIn:
		require.True(t, start.DisableIPCP, "EnableIPCP=false must map to DisableIPCP=true")
		require.False(t, start.DisableIPv6CP, "EnableIPv6CP=true must map to DisableIPv6CP=false")
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ppp.StartSession dispatch")
	}
}

func TestL2TPReactorNCPTimeoutFromParams(t *testing.T) {
	// VALIDATES: reactorParams.NCPTimeout is plumbed onto
	// StartSession.IPTimeout. YANG leaf l2tp/ncp/timeout controls this.
	ln := newUDPListener(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 0), discardLoggerForTest())
	require.NoError(t, ln.Start(context.Background()))
	defer func() { _ = ln.Stop() }()

	r := newL2TPReactor(ln, discardLoggerForTest(), reactorParams{
		AuthTimeout:  DefaultAuthTimeoutSecs * time.Second,
		EnableIPCP:   true,
		EnableIPv6CP: true,
		NCPTimeout:   60 * time.Second,
		Defaults:     TunnelDefaults{HostName: "ze-test", FramingCapabilities: 0x3, RecvWindow: 16},
	})
	fake := newFakePPPDriver()
	r.setPPPDriver(fake)

	mkTunnel(r, 100, 200, netip.MustParseAddrPort("10.0.0.7:1701"))

	deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{
		localTID: 100, localSID: 1001, lnsMode: true,
		fds: pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7},
	}, protocolFixtureIdentity("ppp7", 0x80000007))

	select {
	case start := <-fake.sessionsIn:
		require.Equal(t, 60*time.Second, start.IPTimeout)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ppp.StartSession dispatch")
	}
}

func TestL2TPReactorWithoutPPPDriverLogsAndDrops(t *testing.T) {
	// VALIDATES: when no PPP driver has been wired (non-Linux, test
	// paths, or iface backend absent), handleKernelSuccess does not
	// panic; the event is logged and dropped.
	// PREVENTS: nil-deref crash when kernel integration runs ahead of
	// iface backend availability.
	_, r, stop := newUnstartedReactor(t)
	defer stop()

	// r.pppDriver is nil by construction.
	r.handleKernelSuccess(kernelSetupSucceeded{
		localTID: 100,
		localSID: 1001,
		fds:      pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7},
	})
}

func TestL2TPReactorPPPEventSessionDownSendsCDN(t *testing.T) {
	// VALIDATES: when the PPP driver emits EventSessionDown for an
	// established L2TP session, the reactor (a) removes the session
	// entry and (b) emits a CDN on the wire to the peer. Both assertions
	// are required -- "session removed" alone could pass on a broken
	// implementation that forgot to call listener.Send.
	// PREVENTS: sessions stuck at L2TPSessionEstablished in ze's view
	// while PPP has already torn them down; also silent regressions that
	// drop the CDN while still cleaning up local state.
	_, r, stop := newUnstartedReactor(t)
	defer stop()

	peerConn, peerAddr := openPeerSocket(t)
	tun := mkTunnel(r, 100, 200, peerAddr)
	sess := addEstablishedSession(t, tun, 1001, 2001, true)

	wire := newCurrentCoreWire(t, r, &currentCoreSessionIDs{tunnelID: 100, sessionID: 1001})
	r.handlePPPEvent(wire.peerDown(t))

	r.tunnelsMu.Lock()
	_, stillThere := tun.sessions[sess.localSID]
	r.tunnelsMu.Unlock()
	require.False(t, stillThere, "session must be removed after PPP SessionDown")

	// Read the CDN the reactor should have sent to peerAddr and verify
	// its header parses as an L2TP control packet whose first AVP is
	// Message-Type = CDN.
	require.NoError(t, peerConn.SetReadDeadline(time.Now().Add(2*time.Second)))
	buf := make([]byte, 4096)
	n, _, err := peerConn.ReadFromUDP(buf)
	require.NoError(t, err, "timed out waiting for CDN on peer socket")
	hdr, err := ParseMessageHeader(buf[:n])
	require.NoError(t, err)
	require.True(t, hdr.IsControl, "control bit must be set on CDN")
	body := buf[hdr.PayloadOff:int(hdr.Length)]
	it := NewAVPIterator(body)
	vendorID, attrType, _, value, ok := it.Next()
	require.True(t, ok, "payload must contain at least one AVP")
	require.NoError(t, it.Err())
	require.Equal(t, uint16(0), vendorID, "Message-Type AVP is vendor 0")
	require.Equal(t, AVPMessageType, attrType, "first AVP must be Message-Type (RFC 2661 S4.4.1)")
	mt, rerr := readAVPUint16(value)
	require.NoError(t, rerr)
	require.Equal(t, MsgCDN, MessageType(mt), "peer should receive a CDN message")
}

func TestL2TPReactorPPPEventInformationalIgnored(t *testing.T) {
	// VALIDATES: EventLCPUp / EventLCPDown / EventSessionUp do not tear
	// the session down; they are informational in 6a.
	// PREVENTS: LCP-reached-Opened being interpreted as a teardown
	// signal, which would immediately send a CDN after every session
	// came up.
	_, r, stop := newUnstartedReactor(t)
	defer stop()

	peer := netip.MustParseAddrPort("192.0.2.1:1701")
	tun := mkTunnel(r, 100, 200, peer)
	sess := addEstablishedSession(t, tun, 1001, 2001, true)

	wire := newCurrentCoreWire(t, r, &currentCoreSessionIDs{tunnelID: 100, sessionID: 1001})
	opened := wire.opened
	opened.NegotiatedMRU = 1460 // historical consumer metadata matrix, not producer output
	opened.NegotiatedAuthMethod = ppp.AuthMethodNone
	opened.ProxyLCP = ppp.ProxyLCPOutcomeUnknown
	r.handlePPPEvent(opened)
	r.handlePPPEvent(wire.up(t))
	withdrawal := wire.beginTerminate(t)
	withdrawal.NetworkPhase = false // preserve this informational-only consumer input
	withdrawal.Reason = "echo-timeout"
	r.handlePPPEvent(withdrawal)

	r.tunnelsMu.Lock()
	_, stillThere := tun.sessions[sess.localSID]
	r.tunnelsMu.Unlock()
	// LCPDown is informational per spec wording; actual teardown happens
	// only on SessionDown / SessionRejected. If this changes in 6b, the
	// test flips with the code.
	require.True(t, stillThere, "informational events must NOT remove the session")
}

// newUnstartedReactorWithLogs is like newUnstartedReactor but returns
// the lockedBuffer so callers can assert on log output.
func newUnstartedReactorWithLogs(t *testing.T) (*l2tpReactor, *lockedBuffer, func()) {
	t.Helper()
	buf := &lockedBuffer{}
	logger := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ln := newUDPListener(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 0), logger)
	require.NoError(t, ln.Start(context.Background()))
	r := newL2TPReactor(ln, logger, reactorParams{
		AuthTimeout:  DefaultAuthTimeoutSecs * time.Second,
		EnableIPCP:   true,
		EnableIPv6CP: true,
		NCPTimeout:   DefaultNCPTimeoutSecs * time.Second,
		Defaults:     TunnelDefaults{HostName: "ze-test", FramingCapabilities: 0x3, RecvWindow: 16},
	})
	stop := func() {
		_ = ln.Stop()
	}
	return r, buf, stop
}

func TestL2TPReactorSessionIPAssignedLogsValidIPv4(t *testing.T) {
	// VALIDATES: handleSessionIPAssigned emits an Info log containing
	// the tunnel-id, session-id, username, and address when the event
	// carries a valid IPv4 peer address.
	// PREVENTS: silent session IP assignment with no operator-visible
	// evidence in the log stream.
	r, logs, stop := newUnstartedReactorWithLogs(t)
	defer stop()

	tun := mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	sess := addEstablishedSession(t, tun, 1001, 2001, true)
	sess.username = "alice"

	wire := newCurrentCoreWire(t, r, &currentCoreSessionIDs{tunnelID: 100, sessionID: 1001})
	assigned := wire.assignment
	// Preserve the historical consumer payload. This does not assert that
	// the Driver emitted a different address or omitted its PAP principal.
	assigned.Peer = netip.MustParseAddr("10.100.0.2")
	assigned.Local = netip.Addr{}
	assigned.Username = ""
	r.handleSessionIPAssigned(assigned)

	got := logs.String()
	require.Contains(t, got, "l2tp: session IP assigned")
	require.Contains(t, got, "10.100.0.2")
	require.Contains(t, got, "alice")
}

func TestL2TPReactorSessionIPAssignedNoLogOnInvalidAddr(t *testing.T) {
	// VALIDATES: handleSessionIPAssigned does NOT emit the Info log
	// when neither Peer nor Local+InterfaceID resolve to a valid addr.
	// PREVENTS: spurious "session IP assigned" log noise on events
	// where no NCP address was actually negotiated.
	r, logs, stop := newUnstartedReactorWithLogs(t)
	defer stop()

	tun := mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	addEstablishedSession(t, tun, 1001, 2001, true)

	wire := newCurrentCoreWire(t, r, &currentCoreSessionIDs{tunnelID: 100, sessionID: 1001})
	assigned := wire.assignment
	assigned.Family = ppp.AddressFamilyIPv4
	assigned.Peer = netip.Addr{} // deliberately malformed consumer metadata
	assigned.Local = netip.Addr{}
	assigned.Username = ""
	r.handleSessionIPAssigned(assigned)

	require.False(t, strings.Contains(logs.String(), "l2tp: session IP assigned"),
		"no log expected when addr is invalid")
}

func TestL2TPReactorSessionUpLogsWithNilEventBus(t *testing.T) {
	// VALIDATES: handleSessionUp emits the Info log even when the
	// reactor has no eventBus wired (nil). Before the fix, the method
	// returned early on nil eventBus, producing no log.
	// PREVENTS: regression to the old early-return that silenced the
	// PPP session-up log in standalone (no event-bus subscriber)
	// deployments.
	r, logs, stop := newUnstartedReactorWithLogs(t)
	defer stop()

	require.Nil(t, r.eventBus, "precondition: eventBus must be nil for this test")

	tun := mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	sess := addEstablishedSession(t, tun, 1001, 2001, true)
	sess.pppInterface = "ppp0"

	wire := newCurrentCoreWire(t, r, &currentCoreSessionIDs{tunnelID: 100, sessionID: 1001})
	r.handleSessionUp(wire.up(t))

	got := logs.String()
	require.Contains(t, got, "l2tp: PPP session up")
	require.Contains(t, got, "ppp0")
}

func TestL2TPReactorSessionUpNoLogOnEmptyInterface(t *testing.T) {
	// VALIDATES: handleSessionUp returns early (no log, no event)
	// when the session has no pppInterface name set. This happens if
	// the kernel session setup didn't populate the interface name.
	// PREVENTS: empty-interface log spam or panics on zero-value
	// session fields.
	r, logs, stop := newUnstartedReactorWithLogs(t)
	defer stop()

	tun := mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	addEstablishedSession(t, tun, 1001, 2001, true)
	// pppInterface left as zero value ""

	wire := newCurrentCoreWire(t, r, &currentCoreSessionIDs{tunnelID: 100, sessionID: 1001})
	r.handleSessionUp(wire.up(t))

	require.False(t, strings.Contains(logs.String(), "l2tp: PPP session up"),
		"no log expected when pppInterface is empty")
}

// proxyLCPStreamForTest is a complete proxy LCP CONFREQ stream a LAC relays in
// ICCN AVPs 26 to 28: MRU 1500, Auth-Protocol CHAP-MD5, Magic-Number
// 0xCAFEBABE. Under `proxy-lcp accept` it passes the default policy, so LCP
// would short-circuit.
var proxyLCPStreamForTest = []byte{
	0x01, 0x04, 0x05, 0xDC,
	0x03, 0x05, 0xC2, 0x23, 0x05,
	0x05, 0x06, 0xCA, 0xFE, 0xBA, 0xBE,
}

// TestL2TPProxyLCPRenegotiateReachesDriver is the wiring test of
// `l2tp proxy-lcp renegotiate`: the leaf goes through config extraction and
// reload into the reactor, the reactor's StartSession carries it with the
// LAC's proxy LCP, and the production PPP driver then puts its own LCP
// Configure-Request, with its own Magic-Number, on the channel instead of
// short-circuiting LCP.
//
// Method: the reactor holds the subsystem's PPP policy (CHAP-MD5, MRU 1500,
// allow CHAP-MD5) through attachReactor, under which the LAC's proxy LCP
// passes the driver's proxy policy. The accept subtest is the positive
// control: the same delivery under `proxy-lcp accept` short-circuits LCP and
// the first frame is a CHAP Challenge. Only `proxy-lcp renegotiate` then
// turns that first frame into an LCP Configure-Request, so the renegotiate
// subtest cannot pass on a policy refusal.
//
// MUTATION: in reactor_kernel.go, handleKernelSuccess, change
// `RenegotiateProxyLCP: policy.ProxyLCP == ProxyLCPRenegotiate` to
// `RenegotiateProxyLCP: policy.ProxyLCP == ProxyLCPRenegotiate && false`.
// The renegotiate subtest goes red (its first frame is a CHAP Challenge),
// and the accept subtest stays green.
//
// VALIDATES: spec-home-cpe-15 wiring row (config -> reactor -> session_run.go
// non-proxy branch), AC-2.
// PREVENTS: a leaf that parses but never reaches the driver.
func TestL2TPProxyLCPRenegotiateReachesDriver(t *testing.T) {
	_, r, stop := newUnstartedReactor(t)
	defer stop()
	driver := ppp.NewProductionDriver(discardLoggerForTest())
	require.NoError(t, driver.Start())
	t.Cleanup(driver.Stop)
	r.setPPPDriver(driver)
	mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))

	s := newStartedSubsystem(t, &Parameters{
		Enabled: true, MRU: 1500, AuthMethod: ppp.AuthMethodCHAPMD5,
		AuthAllow: []ppp.AuthMethod{ppp.AuthMethodCHAPMD5}, ProxyLCP: ProxyLCPAccept,
	})
	attachReactor(s, r)
	// Production Start supplies a validated immutable LCP snapshot. This
	// fixture wires its reactor directly, so supply that prerequisite too.
	r.setLCPConfig(testLCPConfig())

	t.Run("accept", func(t *testing.T) {
		proto, payload := firstProxyLCPSessionFrame(t, r, 1001, 7, protocolFixtureIdentity("ppp7", 0x80000007))
		require.Equal(t, ppp.ProtoCHAP, proto,
			"under proxy-lcp accept the proxy must short-circuit LCP and authentication start")
		require.NotEmpty(t, payload)
		require.Equal(t, ppp.CHAPCodeChallenge, payload[0], "first CHAP packet must be a Challenge")
	})

	t.Run("renegotiate", func(t *testing.T) {
		cfg := &fakeConfigProvider{trees: map[string]map[string]any{"l2tp": {"proxy-lcp": "renegotiate"}}}
		require.NoError(t, s.Reload(context.Background(), cfg))

		proto, payload := firstProxyLCPSessionFrame(t, r, 1002, 8, protocolFixtureIdentity("ppp8", 0x80000008))
		require.Equal(t, ppp.ProtoLCP, proto, "first frame must be LCP, not an auth challenge")
		req, err := ppp.ParseLCPPacket(payload)
		require.NoError(t, err)
		require.Equal(t, ppp.LCPConfigureRequest, req.Code)
		opts, err := ppp.ParseLCPOptions(req.Data)
		require.NoError(t, err)
		var magic []byte
		for _, o := range opts {
			if o.Type == ppp.LCPOptMagic {
				require.NotEqual(t, []byte{0xCA, 0xFE, 0xBA, 0xBE}, o.Data, "Magic-Number inherited from the LAC")
				magic = o.Data
			}
		}
		// The renegotiation is the LNS's own LCP: it MUST carry a Magic-Number
		// of its own, so a request with none would pass the loop above unchecked.
		require.Len(t, magic, 4, "renegotiated Configure-Request carries no 4-octet Magic-Number option")
		require.NotEqual(t, []byte{0, 0, 0, 0}, magic, "renegotiated Magic-Number is zero")
		require.NotEqual(t, []byte{0xCA, 0xFE, 0xBA, 0xBE}, magic, "Magic-Number inherited from the LAC")
	})
}

// firstProxyLCPSessionFrame delivers a kernel-setup success for session sid on
// tunnel 100, carrying proxyLCPStreamForTest as all three proxy LCP AVPs, over
// a fresh socketpair whose far end stands for the PPP channel. It returns the
// protocol and payload of the first frame the PPP driver writes there.
func firstProxyLCPSessionFrame(t *testing.T, r *l2tpReactor, sid uint16, unitNum int, identity ppp.SessionIdentity) (uint16, []byte) {
	t.Helper()
	r.newPPPSession = func(cfg pppkernel.SessionConfig) (ppp.FrameChannel, ppp.SessionHandle, error) {
		return ownedProtocolSessionFixture(cfg, identity)
	}
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	require.NoError(t, err)
	// Closing the peer releases the driver's blocking reader before
	// Driver.Stop waits for the session goroutine during cleanup.
	t.Cleanup(func() { _ = unix.Close(fds[1]) })
	unit, err := unix.Dup(fds[0])
	require.NoError(t, err)
	require.NoError(t, unix.SetsockoptTimeval(fds[1], unix.SOL_SOCKET, unix.SO_RCVTIMEO,
		&unix.Timeval{Sec: 5}))

	deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{
		localTID: 100, localSID: sid, lnsMode: true,
		fds:                        pppSessionFDs{pppoxFD: -1, chanFD: fds[0], unitFD: unit, unitNum: unitNum},
		proxyInitialRecvLCPConfReq: proxyLCPStreamForTest,
		proxyLastSentLCPConfReq:    proxyLCPStreamForTest,
		proxyLastRecvLCPConfReq:    proxyLCPStreamForTest,
	}, identity)

	buf := make([]byte, ppp.MaxFrameLen)
	n, err := unix.Read(fds[1], buf)
	require.NoError(t, err, "no frame from the PPP driver: the session failed or wrote nothing")
	proto, payload, _, err := ppp.ParseFrame(buf[:n])
	require.NoError(t, err)
	return proto, payload
}

// TestReloadAppliesProxyLCPToNewSessions proves a reload that changes
// `proxy-lcp` reaches the StartSession of the next session and leaves the
// policy an earlier session started with untouched.
//
// VALIDATES: spec-home-cpe-15 AC-5.
func TestReloadAppliesProxyLCPToNewSessions(t *testing.T) {
	_, r, stop := newUnstartedReactor(t)
	defer stop()
	fake := newFakePPPDriver()
	r.setPPPDriver(fake)
	mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	s := newStartedSubsystem(t, &Parameters{
		Enabled: true, MRU: 1500, AuthMethod: ppp.AuthMethodCHAPMD5,
		AuthAllow: []ppp.AuthMethod{ppp.AuthMethodCHAPMD5}, ProxyLCP: ProxyLCPAccept,
	})
	attachReactor(s, r)

	deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{localTID: 100, localSID: 1001,
		fds: pppSessionFDs{pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7}}, protocolFixtureIdentity("ppp7", 0x80000007))
	first := awaitStartSession(t, fake.sessionsIn, "session 1001 before the proxy-lcp reload")

	for i, step := range []struct {
		leaf     string
		want     bool
		identity ppp.SessionIdentity
	}{
		{"renegotiate", true, protocolFixtureIdentity("ppp8", 0x80000008)},
		{"accept", false, protocolFixtureIdentity("ppp9", 0x80000009)},
	} {
		cfg := &fakeConfigProvider{trees: map[string]map[string]any{"l2tp": {"proxy-lcp": step.leaf}}}
		require.NoError(t, s.Reload(context.Background(), cfg))
		base := 40 + 10*i
		deliverOwnedKernelSuccess(t, r, kernelSetupSucceeded{localTID: 100, localSID: uint16(1002 + i),
			fds: pppSessionFDs{pppoxFD: base, chanFD: base + 1, unitFD: base + 2, unitNum: 8 + i}}, step.identity)
		next := awaitStartSession(t, fake.sessionsIn, "the session after proxy-lcp "+step.leaf)
		require.Equal(t, step.want, next.RenegotiateProxyLCP, "proxy-lcp %s", step.leaf)
	}
	require.False(t, first.RenegotiateProxyLCP, "an earlier session's policy changed")
}

// TestHandleLCPUpRecordsProxyLCPOutcome proves the reactor keeps the driver's
// proxy LCP outcome and the session snapshot names it, across an LCP down.
//
// VALIDATES: spec-home-cpe-15 AC-6 (producer side).
func TestHandleLCPUpRecordsProxyLCPOutcome(t *testing.T) {
	_, r, stop := newUnstartedReactor(t)
	defer stop()
	tun := mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	for i, tc := range []struct {
		outcome ppp.ProxyLCPOutcome
		want    string
	}{
		{ppp.ProxyLCPOutcomeAccepted, "accepted"},
		{ppp.ProxyLCPOutcomeRenegotiated, "renegotiated"},
		{ppp.ProxyLCPOutcomeNone, "none"},
	} {
		sid := uint16(2001 + i)
		sess := newFixtureL2TPSession(t, &L2TPSession{localSID: sid})
		tun.addSession(sess)
		require.Empty(t, r.sessionSnapshot(100, sess).ProxyLCP, "outcome before LCP opened")
		wire := newCurrentCoreAdmission(t, r, &currentCoreAdmissionConfig{ids: currentCoreSessionIDs{tunnelID: 100, sessionID: sid}, ipv6: false, subscriberID: ""})
		event := wire.opened
		// This consumer matrix varies public negotiated metadata; the real
		// original worker/Attempt is unchanged. It is not a proxy producer test.
		event.NegotiatedMRU = 1500
		event.NegotiatedAuthMethod = ppp.AuthMethodCHAPMD5
		event.ProxyLCP = tc.outcome
		r.handleLCPUp(event)
		require.Equal(t, tc.want, r.sessionSnapshot(100, sess).ProxyLCP)
	}
}
