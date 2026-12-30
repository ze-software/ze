// Design: docs/architecture/api/process-protocol.md -- the engine records that every process handled a session's end
// Related: events.go -- deliverPeerState, which calls the recorder

package server

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPeerDownRecorderNeedsEveryHandler delivers the end of a session to a plugin in
// the daemon that does not finish with it, after one that does.
//
// VALIDATES: AC-27 (w): a process that refuses the event, a handler that returns an
// error and one that panics each keep the recorder from being called.
// PREVENTS: a route elected although a plugin did not finish its marks.
func TestPeerDownRecorderNeedsEveryHandler(t *testing.T) {
	for _, tt := range []struct {
		name   string
		handle func([]any) error
		refuse bool
		want   int
	}{
		{name: "handled", handle: func([]any) error { return nil }, want: 1},
		{name: "error", handle: func([]any) error { return errors.New("the marks were not set") }},
		{name: "panic", handle: func([]any) error { panic("the handler failed") }},
		{name: "refused", handle: func([]any) error { return nil }, refuse: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := newTestServer(t)
			first := selectedStateBridgeProcess(t, "down-recorder-first-"+tt.name, make(chan selectedStateObservation, 1))
			last := selectedStateBridgeProcess(t, "down-recorder-last-"+tt.name, make(chan selectedStateObservation, 1))
			last.Bridge().SetDeliverStructured(tt.handle)
			if tt.refuse {
				last.Stop()
			}
			peer := testPeerInfo()
			probe := &peerDownProbe{}
			peer.PeerDownReceipt = probe
			onPeerStateChangeTo(srv, peer, rpc.SessionStateDown, "", []*process.Process{first, last}, nil)
			require.Equal(t, tt.want, probe.handled)
		})
	}
}

// TestPeerDownRecorderStaysInEngine reads the event that a forked plugin is sent.
//
// VALIDATES: AC-27 (w): the event is the same with a recorder and without one.
// PREVENTS: the engine's own record on the plugin protocol.
func TestPeerDownRecorderStaysInEngine(t *testing.T) {
	srv := newTestServer(t)
	lines := make(chan string, 2)
	proc := newTestFramedProcForInstance(t, "down-recorder-reader", "", plugin.EncodingJSON, lines)
	peer := testPeerInfo()
	onPeerStateChangeTo(srv, peer, rpc.SessionStateDown, "", []*process.Process{proc}, nil)
	without := <-lines
	probe := &peerDownProbe{}
	peer.PeerDownReceipt = probe
	onPeerStateChangeTo(srv, peer, rpc.SessionStateDown, "", []*process.Process{proc}, nil)
	require.Equal(t, without, <-lines)
	require.Equal(t, 1, probe.handled)
}

// peerDownProbe counts the calls of the recorder a down event carries.
type peerDownProbe struct{ handled int }

func (p *peerDownProbe) PeerDownHandled() { p.handled++ }

// TestPeerDownCompletionReachesRecorder delivers the end of a session to two
// forked processes.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (w): the recorder is
// called once, before onPeerStateChange returns, when every process handled the
// event. It is not called when one of them did not.
// PREVENTS: an election that sends a retained route whose marks a process did
// not finish.
func TestPeerDownCompletionReachesRecorder(t *testing.T) {
	first, second := registerBarrierTestPlugins(t)
	for _, tt := range []struct {
		name  string
		state rpc.SessionState
		fail  bool
		want  int
	}{
		{name: "every process handled it", state: rpc.SessionStateDown, want: 1},
		{name: "one delivery failed", state: rpc.SessionStateDown, fail: true},
		{name: "the start of a session", state: rpc.SessionStateUp},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := newBarrierTestServer(t)
			peer := testPeerInfo()
			probe := &peerDownProbe{}
			peer.PeerDownReceipt = probe
			for _, name := range []string{first, second} {
				proc, conn := newTestProcWithConn(t, name)
				subscribeState(srv, proc)
				if name == first && tt.fail {
					require.NoError(t, conn.Close())
				} else {
					go mockPluginResponder(t.Context(), conn, 0)
				}
			}
			attachForDelivery(t, srv, peer, first, second)
			onPeerStateChange(srv, peer, tt.state, "")
			require.Equal(t, tt.want, probe.handled)
			require.Same(t, probe, peer.PeerDownReceipt, "the engine keeps its recorder")
		})
	}
}
