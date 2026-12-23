package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
)

// TestRFC7607IncomingCandidateZeroASIsRefused sends an OPEN that claims AS 0 on
// a second inbound connection, through the listener, while the peer's first
// connection waits in OpenConfirm.
//
// The peer has no configured remote AS, so every nonzero AS is acceptable and
// only the AS 0 rule can refuse the OPEN. The last case shows that: the same
// OPEN with an AS the peer never used before is answered with a KEEPALIVE.
//
// VALIDATES: AS 0 on an inbound candidate ends that candidate with OPEN Message
// Error / Bad Peer AS and leaves the first connection alone.
// PREVENTS: a candidate that skips the AS check and wins the collision.
// RFC requirement: RFC7607-2-4 positive -- an OPEN whose My Autonomous System or Four-octet AS capability is zero, received on a second inbound connection, is answered with exactly one NOTIFICATION 2/2 with no Data, then TCP EOF.
// MUTATION: skip the `advertised == 0` branch of validateOpenPeerAS -> the OPEN is accepted and the answer is not a NOTIFICATION.
func TestRFC7607IncomingCandidateZeroASIsRefused(t *testing.T) {
	acceptAnyAS := func(peer *Peer) { peer.settings.PeerAS = 0 }

	for _, tc := range []struct {
		name   string
		change func(*message.Open)
	}{
		{name: "My Autonomous System", change: func(open *message.Open) { open.MyAS = 0 }},
		{name: "Four-octet AS capability", change: func(open *message.Open) {
			open.OptionalParams = []byte{2, 6, 65, 4, 0, 0, 0, 0}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, peer, original, _ := incomingIngressPeer(t, 0, fsm.StateOpenConfirm, acceptAnyAS)
			incoming := incomingListenerDial(t, r)
			delayOpenReadType(t, incoming, 1)

			open := delayOpenRemote(0x03030303)
			tc.change(open)
			delayOpenWrite(t, incoming, open)

			reply := delayOpenReadType(t, incoming, 3)
			require.Equal(t, []byte{2, 2}, reply[message.HeaderLen:], "OPEN Message Error / Bad Peer AS, no Data")
			incomingIngressEOF(t, incoming)
			require.Same(t, original, peer.currentSession(), "the first connection keeps its Session")
			require.Equal(t, fsm.StateOpenConfirm, original.State())
		})
	}

	t.Run("nonzero AS is accepted", func(t *testing.T) {
		r, _, _, _ := incomingIngressPeer(t, 0, fsm.StateOpenConfirm, acceptAnyAS)
		incoming := incomingListenerDial(t, r)
		delayOpenReadType(t, incoming, 1)

		open := delayOpenRemote(0x03030303)
		open.MyAS = 65002
		delayOpenWrite(t, incoming, open)
		delayOpenReadType(t, incoming, 4)
	})
}
