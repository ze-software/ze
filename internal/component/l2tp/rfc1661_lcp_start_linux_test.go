// Design: docs/research/l2tpv2-ze-integration.md -- LCP settings from the subsystem's start to a session
// Related: subsystem.go -- Start hands the parsed settings to each reactor it builds
// Related: rfc1661_lcp_config_test.go -- the parsers, the reload, and the session a prepared reactor starts

package l2tp

import (
	"context"
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
)

// TestRFC1661L2TPStartCarriesConfiguredLCPLimits proves that the LCP limits an
// operator writes reach the PPP sessions of an L2TP server that starts with them.
//
// VALIDATES: the four limits cross the parser, Subsystem.Start and the reactor
// that Start builds, and arrive in the ppp.StartSession that reactor dispatches.
// Method: parse a configuration whose four values all differ from their defaults
// (3000, 2, 10, 5), run the real Start, then report one kernel session on the
// channel Start gave its kernel worker constructor, so the reactor's own run loop
// builds the StartSession. Only the PPP driver and the kernel descriptors are
// recorders, because the real ones need the Linux L2TP modules and CAP_NET_ADMIN.
// No step of the test hands the parsed limits to the reactor.
// PREVENTS: a start that drops the configured limits. The reactor would then hold an
// invalid LCP configuration, and the PPP driver would refuse every session until a
// reload changes the limits.
//
// RFC requirement: RFC1661-4.6-1 positive -- an L2TP server that starts with "l2tp lcp restart-timer 500" gives the PPP session it starts a 500 ms Restart timer.
// RFC requirement: RFC1661-4.6-2 positive -- an L2TP server that starts with "l2tp lcp max-terminate 3" gives the PPP session it starts a Max-Terminate of three.
// RFC requirement: RFC1661-4.6-3 positive -- an L2TP server that starts with "l2tp lcp max-configure 4" gives the PPP session it starts a Max-Configure of four.
// RFC requirement: RFC1661-4.6-4 positive -- an L2TP server that starts with "l2tp lcp max-failure 6" gives the PPP session it starts a Max-Failure of six.
func TestRFC1661L2TPStartCarriesConfiguredLCPLimits(t *testing.T) {
	tree, err := zeconfig.ParseTreeForValidation("set l2tp lcp restart-timer 500\nset l2tp lcp max-terminate 3\nset l2tp lcp max-configure 4\nset l2tp lcp max-failure 6\n")
	require.NoError(t, err)
	params, err := ExtractParameters(tree)
	require.NoError(t, err)
	// The configuration refuses port 0. The kernel picks the port here, so no other
	// listener on the host can collide with the test.
	params.ListenAddrs = []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:0")}

	// Start builds no kernel worker, and the test keeps the channel on which a
	// worker reports a kernel session to the reactor.
	var kernelSuccess chan<- kernelSetupSucceeded
	original := newSubsystemKernelWorkerFn
	t.Cleanup(func() { newSubsystemKernelWorkerFn = original })
	newSubsystemKernelWorkerFn = func(_ chan<- kernelSetupFailed, successCh chan<- kernelSetupSucceeded, _ *slog.Logger, _ kernelBackendPreparation) (*kernelWorker, error) {
		kernelSuccess = successCh
		return nil, errNoWorkerInTest
	}

	ctx := context.Background()
	s := NewSubsystem(&params)
	require.NoError(t, s.Start(ctx, nil, nil))
	t.Cleanup(func() {
		// The recorder never releases the session it was given, and Stop would wait
		// for that release. The run loop ends first, then the recorded session goes.
		for _, r := range s.reactors {
			r.Stop()
			r.tunnelsMu.Lock()
			clear(r.tunnelsByLocalID)
			clear(r.tunnelsByPeer)
			r.tunnelsMu.Unlock()
			r.kernelWorker = nil
		}
		require.NoError(t, s.Stop(ctx))
	})
	require.Len(t, s.reactors, 1, "one listener starts one reactor")
	require.NotNil(t, kernelSuccess, "Start never asked for a kernel worker")

	// The run loop reads these fields only after it receives a kernel report, so the
	// send on kernelSuccess below publishes them. setPPPDriver is not used: it also
	// writes pppEventsOut, which the running loop already reads.
	r := s.reactors[0]
	driver := newFakePPPDriver()
	r.pppDriver = driver
	r.newPPPSession = func(cfg pppkernel.SessionConfig) (ppp.FrameChannel, ppp.SessionHandle, error) {
		return dispatchProtocolSessionFixture(cfg, protocolFixtureIdentity("ppp7", 0x80000007))
	}
	tunnel := mkTunnel(r, 100, 200, netip.MustParseAddrPort("192.0.2.1:1701"))
	session := newFixtureL2TPSession(t, &L2TPSession{localSID: 1001})
	r.tunnelsMu.Lock()
	tunnel.addSession(session)
	r.tunnelsMu.Unlock()
	owner := &pppSessionFDs{session: session, pppoxFD: 30, chanFD: 31, unitFD: 32, unitNum: 7}
	r.kernelWorker = &kernelWorker{
		sessions: map[sessionKey]*pppSessionFDs{{100, 1001}: owner},
		ops:      kernelOps{pppConfig: logicalPPPConfigForTest(owner)},
	}
	kernelSuccess <- kernelSetupSucceeded{localTID: 100, localSID: 1001, fds: *owner, owner: owner, session: session}

	start := awaitStartSession(t, driver.sessionsIn, "the first session after the start")
	if got := start.LCP.RestartTimer(); got != 500*time.Millisecond {
		t.Errorf("the first session after the start has a Restart timer of %s, want the configured 500ms", got)
	}
	if got := start.LCP.MaxTerminate(); got != 3 {
		t.Errorf("the first session after the start has a Max-Terminate of %d, want the configured 3", got)
	}
	if got := start.LCP.MaxConfigure(); got != 4 {
		t.Errorf("the first session after the start has a Max-Configure of %d, want the configured 4", got)
	}
	if got := start.LCP.MaxFailure(); got != 6 {
		t.Errorf("the first session after the start has a Max-Failure of %d, want the configured 6", got)
	}
}
