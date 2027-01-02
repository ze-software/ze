// Design: docs/architecture/behavior/fsm-open-sent.md -- strict-mode establishment gate
// Related: peer_run.go -- Peer.runOnce, which starts the FSM of every connection cycle
// Related: draft_ietf_idr_bgp_bfd_strict_mode_initial_fsm_test.go -- the same rule on a Session started by hand

package reactor

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// TestDraftBFDStrictPeerLeavesIdleWhileBFDIsDown runs two connection cycles of a
// strict peer through Peer.runOnce with its BFD session Down from start to end.
// Peer.runOnce opens the BFD client and then starts the FSM of the cycle, so a
// wait for BFD between the two would hold the peer in Idle. The first cycle takes
// the operator's start and the second the damped start that follows a failed cycle.
//
// draft-ietf-idr-bgp-bfd-strict-mode Section 10: "To avoid deadlock when utilizing
// both BFD hold-down and BFD strict-mode, when strict-mode is enabled for a peer,
// the BGP FSM MUST be enabled."
//
// VALIDATES: in each cycle the FSM leaves Idle, the accepted connection carries
// Ze's OPEN, and the peer's OPEN is processed up to the wait for BFD.
// PREVENTS: a peer whose start waits for a BFD session that the peer itself may
// not bring up before BGP is there. A test that starts a Session by hand cannot see
// such a wait.
//
// RFC requirement: DRAFT-IETF-IDR-BGP-BFD-STRICT-MODE-10-1 positive -- with strict mode, a 400 ms
// hold-down and a BFD session that is Down throughout, Peer.runOnce moves the FSM from Idle to
// Active, sends Ze's OPEN on the accepted connection, and processes the peer's OPEN into the
// OpenSent state that waits for BFD, in the first cycle and in the retry after it.
func TestDraftBFDStrictPeerLeavesIdleWhileBFDIsDown(t *testing.T) {
	// The engine gives a new subscriber the current state first, and a session that
	// has not come up is Down.
	svc := &fakeBFDService{ensureFn: func(req api.SessionRequest) (api.SessionHandle, error) {
		handle := &fakeBFDHandle{key: req.Key(), ch: make(chan api.StateChange, 4)}
		handle.ch <- api.StateChange{Key: handle.key, State: api.StateDown, Initial: true, When: time.Now()}
		return handle, nil
	}}
	api.SetService(svc)
	t.Cleanup(func() { api.SetService(nil) })
	settings := lowLiveSettings("192.0.2.1", 65000, 65002)
	settings.BFD = &BFDSettings{Enabled: true, Strict: true, HoldTime: 90, HoldDown: 400}
	settings.Capabilities = append(settings.Capabilities, &capability.BFDStrictMode{})
	p, _, _ := newNegotiatedLifetimePeer(t, settings)
	t.Cleanup(p.stopBFDClient)
	requireBFDDown := func(when string) {
		t.Helper()
		state, _, live := p.bfdSessionState()
		require.True(t, live, "a BFD session is open %s", when)
		require.Equal(t, api.StateDown, state, "BFD state %s", when)
	}

	for _, cycle := range []string{"first start", "start after a failed cycle"} {
		require.Equal(t, fsm.StateIdle, p.SessionState(), "%s: no session runs yet", cycle)
		done := make(chan error, 1)
		go func() { done <- p.runOnce() }()
		lowEventually(t, func() bool { return p.SessionState() == fsm.StateActive },
			cycle+": the FSM to leave Idle while BFD is Down")
		requireBFDDown("when the FSM left Idle")
		session := p.currentSession()

		server, remote := net.Pipe()
		v := &lowLivePeer{peer: p, remote: remote, stopped: make(chan struct{})}
		v.startCapture(t)
		t.Cleanup(func() {
			_ = remote.Close()
			_ = server.Close()
			<-v.stopped
		})
		require.NoError(t, p.acceptConnection(server))
		lowEventually(t, func() bool {
			v.mu.Lock()
			defer v.mu.Unlock()
			return len(v.frames) != 0
		}, cycle+": a message on the accepted connection")
		v.mu.Lock()
		first := v.frames[0]
		v.mu.Unlock()
		require.Equal(t, byte(msgtype.TypeOPEN), first[18], "%s: the first message is Ze's OPEN", cycle)

		// Code 74 in the peer's OPEN negotiates strict mode, so the wait for BFD
		// that the draft does ask for is in force here.
		open := &message.Open{Version: 4, MyAS: 65002, HoldTime: 90, BGPIdentifier: 0x0a000001,
			OptionalParams: []byte{2, 8, 65, 4, 0, 0, 0xfd, 0xea, 74, 0}}
		v.send(t, message.PackTo(open, nil))
		lowEventually(t, func() bool {
			return session.fsm.BfdSubState() == fsm.SubStateOpenSentBfdUpPending
		}, cycle+": the peer's OPEN to be processed up to the wait for BFD")
		requireBFDDown("when the peer's OPEN was processed")

		require.NoError(t, remote.Close())
		select {
		case <-done: //nolint:errcheck // Closing the remote socket ends the cycle with a read error, which is how this test fails it.
		case <-time.After(5 * time.Second):
			t.Fatal("the cycle did not end with its connection")
		}
	}
}
