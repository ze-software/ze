// Design: docs/guide/graceful-restart.md -- how long Ze tells a peer that it restarted
// RFC: standards/rfc/short/rfc4724.md -- Sections 4.1 and 4.2, the Restart State bit in the OPEN
// Related: restart_start.go -- owesRestartState, endRestartState
// Related: dynamic_peer_as_test.go -- asChangeLab, a running reactor and its neighbor

package reactor

import (
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
)

// restartedStart answers the start that follows a run of BGP with graceful
// restart, and no planned restart: it owes the Restart State bit, with no window.
func restartedStart(t *testing.T) *retainedroutes.Start {
	t.Helper()
	store := storage.CreateMemory()
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	owner, err := storage.RestartMarkerFor(store)
	require.NoError(t, err)
	require.NoError(t, owner.ReserveRestartMarker())
	start := retainedroutes.WithoutHook(owner)
	require.True(t, start.RanBefore())
	require.Empty(t, start.Deadlines())
	return start
}

func declareGracefulRestart(...string) []plugin.InjectedCapability {
	return []plugin.InjectedCapability{{Code: 64, Value: []byte{0x00, 0x78, 0x00, 0x01, 0x01, 0x00}, Plugin: "bgp-gr"}}
}

// restartStateIn answers the Restart State bit of the one Graceful Restart
// Capability in open.
func restartStateIn(t *testing.T, open *message.Open) bool {
	t.Helper()
	caps, err := capability.ParseFromOptionalParams(open.OptionalParams, open.ExtendedParams)
	require.NoError(t, err)
	var states []bool
	for _, c := range caps {
		if gr, ok := c.(*capability.GracefulRestart); ok {
			states = append(states, gr.RestartState)
		}
	}
	require.Len(t, states, 1)
	return states[0]
}

// openTo builds the OPEN of the next session of peer.
func openTo(t *testing.T, peer *Peer) *message.Open {
	t.Helper()
	session := NewSession(peer.Settings())
	session.setPluginCapabilityGetter(peer.getPluginCapabilities)
	open, err := session.buildOpen(peer.Settings(), peer.Settings().Capabilities)
	require.NoError(t, err)
	return open
}

// readOpenOf connects as the neighbor, sends its OPEN and answers the one Ze sent.
func (lab *asChangeLab) readOpenOf(t *testing.T, as uint16) (net.Conn, *message.Open) {
	t.Helper()
	conn := dialStartWindow(t, lab.endpoint)
	delayOpenWrite(t, conn, &message.Open{Version: 4, MyAS: as, HoldTime: 90, BGPIdentifier: 0x0a000001})
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(startWindowBound)))
	header := make([]byte, message.HeaderLen)
	_, err := io.ReadFull(conn, header)
	require.NoError(t, err)
	require.Equal(t, byte(msgtype.TypeOPEN), header[18])
	body := make([]byte, int(header[16])<<8+int(header[17])-message.HeaderLen)
	_, err = io.ReadFull(conn, body)
	require.NoError(t, err)
	open, err := message.UnpackOpen(body)
	require.NoError(t, err)
	return conn, open
}

// peersWithoutSession reports whether no peer of the reactor has a session.
func peersWithoutSession(r *Reactor) bool {
	r.mu.RLock()
	peers := make([]*Peer, 0, len(r.peers))
	for _, peer := range r.peers {
		peers = append(peers, peer)
	}
	r.mu.RUnlock()
	for _, peer := range peers {
		if peer.currentSession() != nil {
			return false
		}
	}
	return true
}

// VALIDATES: spec-bgp-graceful-restart-rfc-defects-1 AC-13. RFC 4724 Section 4.1:
// after a restart every OPEN carries the Restart State bit until the session is
// back, also after an attempt that failed and with every window closed. Section
// 4.2: once the session was Established, a later OPEN to the same peer does not
// carry it. A peer whose session never came back still gets it.
// PREVENTS: a bit that ends with a window, that ends for every peer with the
// first one, or that comes back when a reload builds the peer again.
//
// Method: a running reactor accepts a neighbor over TCP, so the bit ends through
// the transition the session makes and not through a call of the test.
func TestRestartStateBitEndsAtFirstEstablished(t *testing.T) {
	start := restartedStart(t)
	lab := newASChangeLab(t, func(r *Reactor, listenPort uint16) {
		r.pluginCapabilitySeam = declareGracefulRestart
		r.SetRestartStart(start)
		r.SetRestartUntil(time.Now().Add(-time.Second))
		r.SetDynamicGroups([]*DynamicGroupConfig{asChangeGroup(t, listenPort, "in")})
	})
	require.True(t, lab.r.RestartingStart())

	failed, open := lab.readOpenOf(t, departingAS)
	assert.True(t, restartStateIn(t, open), "the first OPEN after the restart")
	require.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, failed), "the attempt reached OpenConfirm")
	require.NoError(t, failed.Close())
	lowEventually(t, func() bool { return peersWithoutSession(lab.r) }, "end of the failed attempt")

	conn, open := lab.readOpenOf(t, departingAS)
	assert.True(t, restartStateIn(t, open), "the attempt that failed did not end the bit")
	require.Equal(t, msgtype.TypeKEEPALIVE, readBGPFrame(t, conn))
	delayOpenWrite(t, conn, &message.Keepalive{})
	// A restarting start holds the peer-up notification back with the initial
	// routing update, for the whole bound when it has only a dynamic group. So
	// the state of the peer says that the session is back, and lab.up does not.
	peer := peerAt(t, lab.r, asChangeAddr.String())
	lowEventually(t, func() bool { return peer.State() == PeerStateEstablished }, "the session to be Established")
	lab.end(t, conn, peer, peer.currentSession())

	conn, open = lab.readOpenOf(t, departingAS)
	assert.False(t, restartStateIn(t, open), "the session was back, so Ze did not restart since")
	require.True(t, lab.r.updateDelay.running(), "the bit ended with the session, not with the hold")
	require.NoError(t, conn.Close())

	rebuilt := NewPeer(peer.settingsSnapshot())
	rebuilt.SetReactor(lab.r)
	assert.False(t, restartStateIn(t, openTo(t, rebuilt)), "a reload that builds the peer again is no restart")

	other := NewPeer(NewPeerSettings(netip.MustParseAddr("192.0.2.9"), 65000, 65009, 0x01010101))
	other.SetReactor(lab.r)
	assert.True(t, restartStateIn(t, openTo(t, other)), "the session of this peer is not back")
}
