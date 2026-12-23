package reactor

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRefusedSecondOpenReachesNoPlugin sends a second OPEN on one connection and
// counts the OPENs handed to the plugins.
//
// VALIDATES: the OPEN the session negotiated is delivered, and the one it
// refuses in OpenConfirm or Established is not.
// PREVENTS: bgp-gr replacing the peer's Graceful Restart capability with the one
// in a refused OPEN, and using it to retain routes when Ze's NOTIFICATION could
// not be written.
func TestRefusedSecondOpenReachesNoPlugin(t *testing.T) {
	for _, state := range []fsm.State{fsm.StateOpenConfirm, fsm.StateEstablished} {
		t.Run(state.String(), func(t *testing.T) {
			settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01020301)
			settings.Connection = ConnectionPassive
			settings.ReceiveHoldTime = 90 * time.Second
			session := NewSession(settings)
			opens := 0
			session.onMessageReceived = func(_ *Session, _ netip.Addr, kind msgtype.MessageType, _ []byte,
				_ *wireu.WireUpdate, _ bgpctx.ContextID, direction rpc.MessageDirection,
				_ BufHandle, _ map[string]any, _ string, _ uint64) bool {
				if direction == rpc.DirectionReceived && kind == msgtype.TypeOPEN {
					opens++
				}
				return false
			}
			require.NoError(t, session.Start())
			client, server := net.Pipe()
			_ = acceptWithReader(t, session, server, client)
			t.Cleanup(func() {
				closeConnQuietly(client)
				closeConnQuietly(server)
				session.stopSessionTimers()
			})
			sent := drainMessages(t, client)
			receive := func(wire []byte) error {
				written := make(chan error, 1)
				go func() {
					_, err := client.Write(wire)
					written <- err
				}()
				err := session.ReadAndProcess()
				require.NoError(t, <-written)
				return err
			}

			require.NoError(t, receive(wellFormedOpen()))
			if state == fsm.StateEstablished {
				require.NoError(t, receive(message.PackTo(message.NewKeepalive(), nil)))
			}
			require.Equal(t, state, session.State())
			require.Equal(t, 1, opens, "the OPEN the session negotiated is delivered")

			require.ErrorIs(t, receive(wellFormedOpen()), ErrInvalidState)
			require.Equal(t, 1, opens, "a refused OPEN is not delivered")

			var all []byte
			for wire := range sent {
				all = append(all, wire...)
			}
			packets := splitWireMessages(t, all)
			last := packets[len(packets)-1]
			require.Equal(t, byte(msgtype.TypeNOTIFICATION), last[message.HeaderLen-1])
			require.Equal(t, byte(message.NotifyFSMError), last[message.HeaderLen], "the peer still gets an FSM Error")
		})
	}
}
