// Design: docs/architecture/behavior/fsm-open-confirm.md -- the KeepaliveTimer in OpenConfirm.
// Related: session_bfd_strict.go -- advanceAfterOpen and handleBFDEventLocked send the first KEEPALIVE
// Related: openconfirm_keepalive_test.go -- openConfirmFixture, a Session on a fake clock
// RFC: standards/rfc/short/rfc4271.md -- Section 4.4, at most one KEEPALIVE per second

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/test/sim"
)

// keepaliveAnswerWrite is how long the write of the first KEEPALIVE takes on the
// fake clock. A KeepaliveTimer armed before that write fires this much too early.
const keepaliveAnswerWrite = 400 * time.Millisecond

// timedKeepaliveConn records when each KEEPALIVE reached the wire. NOT safe for
// concurrent use: every write in these tests runs on the test's goroutine.
type timedKeepaliveConn struct {
	*recordingConn
	clock    *sim.FakeClock
	onAnswer func() // runs inside the write of the first KEEPALIVE, before it completes
	sent     []time.Time
}

// Write lets onAnswer pass the time of the first KEEPALIVE's write, then records
// the message and the time at which it was complete.
func (c *timedKeepaliveConn) Write(b []byte) (int, error) {
	keepalive := len(b) == message.HeaderLen && msgtype.MessageType(b[message.HeaderLen-1]) == msgtype.TypeKEEPALIVE
	if keepalive && len(c.sent) == 0 {
		c.onAnswer()
	}
	n, err := c.recordingConn.Write(b)
	if keepalive {
		c.sent = append(c.sent, c.clock.Now())
	}
	return n, err
}

// keepalivePath is one way a session comes to send its first KEEPALIVE.
type keepalivePath struct {
	name      string
	delayOpen bool // the peer's OPEN arrives while the DelayOpenTimer runs (Event 20)
	bfd       bool // BFD strict mode withholds the KEEPALIVE until BFD is up
	early     bool // the peer's KEEPALIVE arrives before BFD is up
}

// keepalivePaths are the sends of Session.advanceAfterOpen and
// Session.handleBFDEventLocked.
var keepalivePaths = []keepalivePath{
	{name: "ordinary-open"},
	{name: "delay-open", delayOpen: true},
	{name: "bfd-release", bfd: true},
	{name: "bfd-release-after-peer-keepalive", bfd: true, early: true},
	{name: "delay-open-bfd-release", delayOpen: true, bfd: true},
}

// keepaliveSpacingFixture is an openConfirmFixture whose connection times its
// KEEPALIVEs.
type keepaliveSpacingFixture struct {
	*openConfirmFixture
	wire *timedKeepaliveConn
}

// newKeepaliveSpacingFixture accepts the connection of a session that offers a
// hold time of 3 s, the shortest nonzero one, on path p. A third of it is 1 s,
// and StartKeepaliveTimer raises every jittered value below that back to 1 s, so
// each interval is exactly one second.
func newKeepaliveSpacingFixture(t *testing.T, p keepalivePath) *keepaliveSpacingFixture {
	t.Helper()
	start := time.Now()
	clock := sim.NewFakeClock(start)
	wire := &timedKeepaliveConn{recordingConn: &recordingConn{}, clock: clock}
	wire.onAnswer = func() { clock.Add(keepaliveAnswerWrite) }
	f := &keepaliveSpacingFixture{
		openConfirmFixture: &openConfirmFixture{conn: wire.recordingConn, clock: clock, bfd: api.StateDown, since: start},
		wire:               wire,
	}

	settings := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65001, 65002, 0x01020301)
	settings.Connection = ConnectionPassive
	settings.ReceiveHoldTime = 3 * time.Second
	if p.delayOpen {
		settings.DelayOpen = time.Minute
	}
	if p.bfd {
		settings.BFD = &BFDSettings{Enabled: true, Strict: true, HoldTime: 5}
		settings.Capabilities = []capability.Capability{&capability.BFDStrictMode{}}
	}
	f.session = NewSession(settings)
	f.session.SetClock(clock)
	f.session.setBFDStateReader(func() (api.State, time.Time, bool) { return f.bfd, f.since, p.bfd })
	t.Cleanup(func() {
		f.session.timers.StopAll()
		f.session.stopSendHoldTimer()
		f.session.closeConn()
	})
	require.NoError(t, f.session.Start())
	require.NoError(t, f.session.Accept(wire))
	require.Equal(t, p.delayOpen, f.session.timers.IsDelayOpenTimerRunning())
	return f
}

// answer delivers the peer's OPEN, and on a BFD path the Up that releases the
// session 300 ms later. It returns when the first KEEPALIVE is on the wire.
func (f *keepaliveSpacingFixture) answer(t *testing.T, p keepalivePath) {
	t.Helper()
	open := validOpenBody()
	open[3], open[4] = 0, 3 // Hold Time 3.
	if p.bfd {
		open = openBodyWithBFDStrict(3)
	}
	require.NoError(t, f.session.handleOpen(open))
	require.Equal(t, 3*time.Second, f.session.timers.HoldTime(), "the negotiated hold time")

	if p.bfd {
		require.Empty(t, f.wire.sent, "the KEEPALIVE is withheld until BFD is up")
		if p.early {
			require.NoError(t, f.session.handleKeepalive())
		}
		f.clock.Add(300 * time.Millisecond)
		require.Empty(t, f.wire.sent, "the KEEPALIVE is withheld until BFD is up")
		f.bfd = api.StateUp
		require.NoError(t, f.session.handleBFDEvent(fsm.EventBfdUp))
	}

	want := fsm.StateOpenConfirm
	if p.early {
		want = fsm.StateEstablished
	}
	require.Equal(t, want, f.session.State())
	f.requireSent(t)
}

// requireSent asserts that the first KEEPALIVE went out, and that the ones after
// it followed at exactly these times, counted from the first.
func (f *keepaliveSpacingFixture) requireSent(t *testing.T, after ...time.Duration) {
	t.Helper()
	require.NotEmpty(t, f.wire.sent, "the KEEPALIVE that answers the peer's OPEN")
	require.Len(t, f.wire.sent, f.keepalives(t), "every KEEPALIVE on the wire is timed")
	var got []time.Duration
	for _, at := range f.wire.sent[1:] {
		got = append(got, at.Sub(f.wire.sent[0]))
	}
	require.Equal(t, after, got, "times of the KEEPALIVEs after the first")
}

// TestRFC4271SessionKeepalivesAreOneSecondApart times every KEEPALIVE a session
// writes at a negotiated hold time of 3 s. The write of the first one takes
// 400 ms. The peer's KEEPALIVE arrives halfway through an interval.
//
// VALIDATES: After an ordinary OPEN, an OPEN received while DelayOpen runs and
// each BFD strict-mode release, no KEEPALIVE leaves 1 ns before a full second
// and one leaves at it, up to Established and in it.
// PREVENTS: A KeepaliveTimer armed before the first KEEPALIVE is written, and a
// second KEEPALIVE on the way into OpenConfirm or Established.
//
// MUTATION: in the DelayOpen arm of advanceAfterOpen, replace the lines after the
// event with "return s.sendKeepalive(conn)".
//
// RFC requirement: RFC4271-4.4-1 positive -- at a negotiated hold time of 3 s, a Session writes the KEEPALIVE that answers the peer's OPEN and then one exactly 1, 2, 3 and 4 s after it, although that first write takes 400 ms, and is Established from 1.5 s at the latest; this holds after an ordinary OPEN, after an OPEN received while the DelayOpenTimer runs, and after a BFD strict-mode release in OpenSent (with and without the peer's KEEPALIVE already received) or during DelayOpen.
func TestRFC4271SessionKeepalivesAreOneSecondApart(t *testing.T) {
	for _, p := range keepalivePaths {
		t.Run(p.name, func(t *testing.T) {
			f := newKeepaliveSpacingFixture(t, p)
			f.answer(t, p)

			f.clock.Add(time.Second - time.Nanosecond)
			f.requireSent(t)
			f.clock.Add(time.Nanosecond)
			f.requireSent(t, time.Second)

			f.clock.Add(500 * time.Millisecond)
			require.NoError(t, f.session.handleKeepalive())
			require.Equal(t, fsm.StateEstablished, f.session.State())
			f.requireSent(t, time.Second)
			f.clock.Add(500*time.Millisecond - time.Nanosecond)
			f.requireSent(t, time.Second)
			f.clock.Add(time.Nanosecond)
			f.requireSent(t, time.Second, 2*time.Second)

			f.clock.Add(500 * time.Millisecond)
			require.NoError(t, f.session.handleKeepalive())
			f.clock.Add(1500 * time.Millisecond)
			f.requireSent(t, time.Second, 2*time.Second, 3*time.Second, 4*time.Second)
			require.Equal(t, fsm.StateEstablished, f.session.State())
		})
	}
}

// TestRFC4271PeerKeepaliveBurstDrawsNoKeepalive sends ten KEEPALIVEs a second to
// a session at a negotiated hold time of 3 s. The first one moves a session that
// is in OpenConfirm to Established.
//
// VALIDATES: The burst changes nothing in what Ze sends.
// PREVENTS: A KEEPALIVE sent in answer to a received one, which lets the peer
// drive Ze above one per second.
//
// MUTATION: in confirmKeepaliveLocked, a sendKeepalive beside startSendHoldTimer.
//
// RFC requirement: RFC4271-4.4-1 negative -- at a negotiated hold time of 3 s, a Session that receives 30 KEEPALIVEs in 3 s, one every 100 ms, answers none of them: after the KEEPALIVE that answered the peer's OPEN it writes exactly three, 1, 2 and 3 s after it; this holds after an ordinary OPEN, after an OPEN received while the DelayOpenTimer runs, and after a BFD strict-mode release in OpenSent (with and without the peer's KEEPALIVE already received) or during DelayOpen.
func TestRFC4271PeerKeepaliveBurstDrawsNoKeepalive(t *testing.T) {
	for _, p := range keepalivePaths {
		t.Run(p.name, func(t *testing.T) {
			f := newKeepaliveSpacingFixture(t, p)
			f.answer(t, p)

			for range 30 {
				f.clock.Add(100 * time.Millisecond)
				require.NoError(t, f.session.handleKeepalive())
				require.Equal(t, fsm.StateEstablished, f.session.State())
			}
			f.requireSent(t, time.Second, 2*time.Second, 3*time.Second)
		})
	}
}

// TestDelayOpenSlowNegotiationSendsNoEarlyKeepalive lets the state callback of
// the move to OpenConfirm take 1.2 s. In production it publishes the negotiation
// to the plugins, and it runs before the KEEPALIVE that answers the OPEN.
//
// VALIDATES: No periodic KEEPALIVE leaves during the callback, and the first one
// follows the answer by one second.
// PREVENTS: A KeepaliveTimer armed before the callback, which expires in it and
// puts a KEEPALIVE on the wire just ahead of the answer.
//
// MUTATION: in FSM.handleDelayOpen, StartKeepaliveTimer before change.
func TestDelayOpenSlowNegotiationSendsNoEarlyKeepalive(t *testing.T) {
	p := keepalivePath{name: "delay-open", delayOpen: true}
	f := newKeepaliveSpacingFixture(t, p)
	called := false
	f.session.fsm.SetCallback(func(_, to fsm.State, _ fsm.Event) {
		if to == fsm.StateOpenConfirm {
			called = true
			f.clock.Add(1200 * time.Millisecond)
		}
	})
	f.answer(t, p)
	require.True(t, called, "the callback ran before the answer")

	f.clock.Add(time.Second - time.Nanosecond)
	f.requireSent(t)
	f.clock.Add(time.Nanosecond)
	f.requireSent(t, time.Second)
}

// TestKeepaliveTimerIsStoppedDuringTheAnswer looks at the KeepaliveTimer from
// inside the write of the first KEEPALIVE.
//
// VALIDATES: The timer does not run during that write, on any path, and runs
// after it.
// PREVENTS: An expiry during a write that takes longer than the interval. Its
// KEEPALIVE would wait for the write path and leave right behind the first one.
//
// MUTATION: in the DelayOpen arm of advanceAfterOpen, no StopKeepaliveTimer.
func TestKeepaliveTimerIsStoppedDuringTheAnswer(t *testing.T) {
	for _, p := range keepalivePaths {
		t.Run(p.name, func(t *testing.T) {
			f := newKeepaliveSpacingFixture(t, p)
			observed, running := false, false
			f.wire.onAnswer = func() {
				observed, running = true, f.session.timers.IsKeepaliveTimerRunning()
			}
			f.answer(t, p)
			require.True(t, observed, "the first KEEPALIVE was written")
			require.False(t, running, "the KeepaliveTimer runs during the write")
			require.True(t, f.session.timers.IsKeepaliveTimerRunning())
		})
	}
}
