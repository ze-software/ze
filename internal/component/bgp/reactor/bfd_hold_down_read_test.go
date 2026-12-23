package reactor

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// holdDownInterval is the hold-down every case in this file configures.
const holdDownInterval = 400 * time.Millisecond

// holdDownRun is one strict-mode Session under its real read loop, in
// OpenConfirm after the OPEN exchange, with BFD Up for no time at all.
type holdDownRun struct {
	session   *Session
	client    net.Conn
	clock     *sim.FakeClock
	delivered chan msgtype.MessageType
	sent      <-chan []byte
	ended     chan error
	cancel    context.CancelFunc
}

func startHoldDownRun(t *testing.T) *holdDownRun {
	t.Helper()
	run, _ := startHoldDownRunIn(t, api.StateUp)
	return run
}

// startHoldDownRunIn is startHoldDownRun for a BFD session in state. When BFD is
// not Up, the run stays in OpenSent until the case delivers BFD Up.
func startHoldDownRunIn(t *testing.T, state api.State) (*holdDownRun, *bfdTestState) {
	t.Helper()
	fc := sim.NewFakeClock(time.Now())
	session, client, bfd := newStrictSessionOn(t, 90*time.Second,
		uint32(holdDownInterval/time.Millisecond), state, true, fc)
	run := &holdDownRun{
		session: session, client: client, clock: fc,
		delivered: make(chan msgtype.MessageType, 16), ended: make(chan error, 1),
	}
	session.onMessageReceived = func(_ *Session, _ netip.Addr, kind msgtype.MessageType, _ []byte,
		_ *wireu.WireUpdate, _ bgpctx.ContextID, direction rpc.MessageDirection,
		_ BufHandle, _ map[string]any, _ string, _ uint64) bool {
		if direction == rpc.DirectionReceived {
			run.delivered <- kind
		}
		return false
	}
	run.sent = drainMessages(t, client)
	ctx, cancel := context.WithCancel(t.Context())
	run.cancel = cancel
	t.Cleanup(cancel)
	go func() { run.ended <- session.Run(ctx) }()

	body := openBodyWithBFDStrict(90)
	open := make([]byte, message.HeaderLen, message.HeaderLen+len(body))
	copy(open, message.Marker[:])
	binary.BigEndian.PutUint16(open[message.MarkerLen:], uint16(message.HeaderLen+len(body))) //nolint:gosec // a 33-octet OPEN
	open[message.HeaderLen-1] = byte(msgtype.TypeOPEN)
	run.send(t, append(open, body...))
	delayOpenAwait(t, func() bool {
		if state == api.StateUp {
			return session.State() == fsm.StateOpenConfirm
		}
		return session.fsm.BfdSubState() == fsm.SubStateOpenSentBfdUpPending
	})
	return run, bfd
}

// send writes the messages in one write, so they reach the reader together.
func (r *holdDownRun) send(t *testing.T, wires ...[]byte) {
	t.Helper()
	var all []byte
	for _, wire := range wires {
		all = append(all, wire...)
	}
	require.NoError(t, r.client.SetWriteDeadline(time.Now().Add(5*time.Second)))
	_, err := r.client.Write(all)
	require.NoError(t, err)
}

// awaitHeldReader returns once the read loop waits behind the held KEEPALIVE. It
// stops early when the session left OpenConfirm, which is the defect.
func (r *holdDownRun) awaitHeldReader(t *testing.T) {
	t.Helper()
	delayOpenAwait(t, func() bool {
		if r.session.State() != fsm.StateOpenConfirm {
			return true
		}
		r.session.pauseMu.Lock()
		defer r.session.pauseMu.Unlock()
		return r.session.resumeCh != nil
	})
	require.Equal(t, fsm.StateOpenConfirm, r.session.State(), "the hold-down must keep the session, not end it")
	require.True(t, r.session.bfdHoldDownKeepalive.Load(), "the peer's KEEPALIVE is held")
}

// awaitUpdate reads deliveries up to the first UPDATE.
func (r *holdDownRun) awaitUpdate(t *testing.T) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case kind := <-r.delivered:
			if kind == msgtype.TypeUPDATE {
				return
			}
		case <-deadline:
			t.Fatal("the UPDATE was not delivered after the hold-down interval")
		}
	}
}

// end waits for the read loop, then answers the payload of every NOTIFICATION
// Ze sent, and the error of the loop.
func (r *holdDownRun) end(t *testing.T) ([][]byte, error) {
	t.Helper()
	var ended error
	select {
	case ended = <-r.ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the read loop did not end")
	}
	require.NoError(t, r.client.Close())
	var all []byte
	for wire := range r.sent {
		all = append(all, wire...)
	}
	var notifications [][]byte
	for _, packet := range splitWireMessages(t, all) {
		if packet[message.HeaderLen-1] == byte(msgtype.TypeNOTIFICATION) {
			notifications = append(notifications, packet[message.HeaderLen:])
		}
	}
	return notifications, ended
}

// TestBFDHoldDownKeepsEstablishedPeerMessages sends what a peer that is already
// Established may send, right behind the KEEPALIVE that Ze holds.
//
// VALIDATES: an UPDATE and a ROUTE-REFRESH that arrive in the hold-down interval
// neither end the session nor reach a plugin early; the UPDATE is delivered once
// when Ze is Established.
// PREVENTS: NOTIFICATION FSM Error 5/2 to a peer that did nothing wrong, and
// failed attempts until BFD had been Up for the whole interval.
func TestBFDHoldDownKeepsEstablishedPeerMessages(t *testing.T) {
	keepalive := message.PackTo(message.NewKeepalive(), nil)
	refresh := message.PackTo(&message.RouteRefresh{AFI: 1, SAFI: 1}, nil)
	for _, tc := range []struct {
		name  string
		wires [][]byte
	}{
		{name: "UPDATE", wires: [][]byte{keepalive, emptyUpdate()}},
		{name: "ROUTE-REFRESH then UPDATE", wires: [][]byte{keepalive, refresh, emptyUpdate()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := startHoldDownRun(t)
			run.send(t, tc.wires...)
			run.awaitHeldReader(t)
			require.Equal(t, msgtype.TypeOPEN, <-run.delivered)
			require.Equal(t, msgtype.TypeKEEPALIVE, <-run.delivered)
			require.Empty(t, run.delivered, "nothing else is read before the interval ends")

			run.clock.Add(holdDownInterval)
			run.awaitUpdate(t)
			require.Equal(t, fsm.StateEstablished, run.session.State())

			run.cancel()
			notifications, ended := run.end(t)
			require.ErrorIs(t, ended, context.Canceled)
			require.Empty(t, notifications, "the peer broke no rule")
			require.Empty(t, run.delivered, "the UPDATE is delivered once")
		})
	}
}

// TestBFDUpAfterKeepaliveKeepsTheUpdateUnread is the other order. The peer's
// KEEPALIVE arrives before BFD is Up, so the read loop already waits for the
// next message when BFD Up starts the hold-down. The peer establishes on the
// KEEPALIVE that Ze then sends, and its UPDATE follows.
//
// VALIDATES: that UPDATE stays unread for the interval and is delivered once
// when Ze is Established, with no NOTIFICATION.
// PREVENTS: a hold that is checked only before the read loop starts to wait,
// which lets this UPDATE through and answers it with FSM Error 5/2.
func TestBFDUpAfterKeepaliveKeepsTheUpdateUnread(t *testing.T) {
	run, bfd := startHoldDownRunIn(t, api.StateDown)
	run.send(t, message.PackTo(message.NewKeepalive(), nil))
	delayOpenAwait(t, func() bool {
		return run.session.fsm.BfdSubState() == fsm.SubStateOpenSentConfirmedBfdUpPending
	})
	// The pipe has no buffer, so this write returns once the read loop took the
	// octets. They end before the type octet: the read loop now waits for it, and
	// the hold-down starts behind its back.
	update := emptyUpdate()
	run.send(t, update[:message.HeaderLen-1])
	bfd.enteredAt(run.clock.Now())
	bfd.Store(int32(api.StateUp))
	require.NoError(t, run.session.handleBFDEvent(fsm.EventBfdUp))
	require.Equal(t, fsm.StateOpenConfirm, run.session.State())

	run.send(t, update[message.HeaderLen-1:])
	run.awaitHeldReader(t)
	require.Equal(t, msgtype.TypeOPEN, <-run.delivered)
	require.Equal(t, msgtype.TypeKEEPALIVE, <-run.delivered)
	require.Empty(t, run.delivered, "the UPDATE is not read before the interval ends")

	run.clock.Add(holdDownInterval)
	run.awaitUpdate(t)
	require.Equal(t, fsm.StateEstablished, run.session.State())

	run.cancel()
	notifications, ended := run.end(t)
	require.ErrorIs(t, ended, context.Canceled)
	require.Empty(t, notifications, "the peer broke no rule")
	require.Empty(t, run.delivered, "the UPDATE is delivered once")
}

// TestBFDHoldDownKeepsTheFSMRule sends the messages the wait must not cover.
//
// VALIDATES: an UPDATE before the peer's KEEPALIVE, and an OPEN during the
// interval, still end the session with FSM Error 5/2 and the message type.
// PREVENTS: a hold-down that excuses every message in OpenConfirm.
func TestBFDHoldDownKeepsTheFSMRule(t *testing.T) {
	keepalive := message.PackTo(message.NewKeepalive(), nil)
	for _, tc := range []struct {
		name  string
		wires [][]byte
		want  []byte
	}{
		{name: "UPDATE before the KEEPALIVE", wires: [][]byte{emptyUpdate()}, want: []byte{5, 2, 2}},
		{name: "OPEN during the interval", wires: [][]byte{keepalive, wellFormedOpen()}, want: []byte{5, 2, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := startHoldDownRun(t)
			run.send(t, tc.wires...)
			notifications, ended := run.end(t)
			require.Error(t, ended)
			require.Equal(t, [][]byte{tc.want}, notifications)
		})
	}
}

// TestBFDHoldDownWaitEndsWithTheSession closes a session whose reader waits.
//
// VALIDATES: a BFD Down and a canceled run both end the wait, and the BFD Down
// still reaches the peer as Cease 6/10.
// PREVENTS: a read loop parked for good behind an interval that will not end.
func TestBFDHoldDownWaitEndsWithTheSession(t *testing.T) {
	keepalive := message.PackTo(message.NewKeepalive(), nil)
	t.Run("BFD Down", func(t *testing.T) {
		run := startHoldDownRun(t)
		run.send(t, keepalive, emptyUpdate())
		run.awaitHeldReader(t)
		require.NoError(t, run.session.handleBFDEvent(fsm.EventBfdDown))
		notifications, ended := run.end(t)
		require.Error(t, ended)
		require.Len(t, notifications, 1)
		require.Equal(t, []byte{6, 10}, notifications[0][:2])
	})
	t.Run("canceled run", func(t *testing.T) {
		run := startHoldDownRun(t)
		run.send(t, keepalive, emptyUpdate())
		run.awaitHeldReader(t)
		run.cancel()
		notifications, ended := run.end(t)
		require.ErrorIs(t, ended, context.Canceled)
		require.Empty(t, notifications)
	})
}
