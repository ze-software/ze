// Design: docs/architecture/wire/l2tp.md -- L2TP control plane
// Related: setup_limits.go -- what an unfinished setup may hold

package l2tp

import (
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newSetupLimitReactor(clk *testClock, maxTunnels uint16) *l2tpReactor {
	return &l2tpReactor{
		logger:           slog.New(slog.DiscardHandler),
		params:           reactorParams{MaxTunnels: maxTunnels, MaxSessions: 10, Clock: clk.now},
		tunnelsByLocalID: make(map[uint16]*L2TPTunnel),
		tunnelsByPeer:    make(map[peerKey]*L2TPTunnel),
	}
}

// openFrom sends the SCCRQ of a peer at host through the whole receive path, and
// answers the tunnel it made, or nil.
func openFrom(t *testing.T, r *l2tpReactor, host byte, peerTID uint16) *L2TPTunnel {
	t.Helper()
	from := netip.AddrPortFrom(netip.AddrFrom4([4]byte{192, 0, 2, host}), 1701)
	r.handle(rxPacket{from: from, bytes: buildSCCRQ(t, peerTID, "peer"), release: func() {}})
	// This rig runs no timer, which would read the deadline that handle sends.
	select {
	case <-r.updateCh:
	default:
	}
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	return r.tunnelsByPeer[peerKey{addr: from, tid: peerTID}]
}

// VALIDATES: at max-tunnels, the oldest tunnel that never came up makes way for a
// new one, and a tunnel that came up or closed does not.
// PREVENTS: SCCRQs that nobody follows up keeping the real peers out.
func TestAnUnfinishedTunnelMakesWayAtTheLimit(t *testing.T) {
	clk := newTestClock(time.Unix(1_000_000, 0))
	_, r, _, stop := buildLogReactorWithClock(t, clk, 0, "")
	defer stop()
	r.tunnelsMu.Lock()
	r.params.MaxTunnels = 4
	r.tunnelsMu.Unlock()

	up, closed := openFrom(t, r, 1, 11), openFrom(t, r, 2, 12)
	require.NotNil(t, up)
	require.NotNil(t, closed)
	r.tunnelsMu.Lock()
	up.state = L2TPTunnelEstablished
	r.untrackHalfOpenLocked(up)
	closed.state = L2TPTunnelClosed
	r.tunnelsMu.Unlock()
	oldest, newer := openFrom(t, r, 3, 13), openFrom(t, r, 4, 14)
	require.NotNil(t, oldest)
	require.NotNil(t, newer)

	require.Nil(t, openFrom(t, r, 5, 15), "a setup that only just began keeps its place")

	clk.add(halfOpenGrace)
	require.NotNil(t, openFrom(t, r, 5, 15), "an unfinished setup did not make way")
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	require.True(t, oldest.discarded, "the oldest unfinished tunnel stays")
	require.False(t, newer.discarded)
	require.False(t, up.discarded, "a tunnel that is up was discarded")
	require.False(t, closed.discarded, "a closed tunnel lost its retention")
	require.Len(t, r.tunnelsByLocalID, 4)
}

// fillSource opens tunnels from host until its address holds halfOpenPerSource.
func fillSource(t *testing.T, r *l2tpReactor, host byte) []*L2TPTunnel {
	t.Helper()
	tunnels := make([]*L2TPTunnel, 0, halfOpenPerSource)
	for i := range uint16(halfOpenPerSource) {
		tunnel := openFrom(t, r, host, i+1)
		require.NotNil(t, tunnel)
		tunnels = append(tunnels, tunnel)
	}
	return tunnels
}

// tickAtDeadline runs the tunnel's tick at its deadline, and answers that deadline.
func tickAtDeadline(t *testing.T, r *l2tpReactor, clk *testClock, tunnel *L2TPTunnel) time.Time {
	t.Helper()
	r.tunnelsMu.Lock()
	deadline := r.tunnelDeadlineLocked(tunnel, clk.now())
	r.tunnelsMu.Unlock()
	require.False(t, deadline.IsZero(), "no tick is due for a tunnel in state %s", tunnel.state)
	clk.add(deadline.Sub(clk.now()))
	r.handleTick(tickReq{tunnelID: tunnel.localTID})
	select {
	case <-r.updateCh:
	default:
	}
	return deadline
}

// VALIDATES: one address holds at most halfOpenPerSource tunnels that never came up,
// another one is not affected, and at the bound its oldest setup makes way.
// PREVENTS: one host filling max-tunnels, and SCCRQs with the address of a real peer
// locking that peer out.
func TestOneAddressHoldsFewUnfinishedTunnels(t *testing.T) {
	clk := newTestClock(time.Unix(1_000_000, 0))
	ln, r, logs, stop := buildLogReactorWithClock(t, clk, 0, "")
	defer stop()
	r.tunnelsMu.Lock()
	r.params.MaxTunnels = 1000
	r.tunnelsMu.Unlock()
	tunnels := fillSource(t, r, 1)
	require.Nil(t, openFrom(t, r, 1, 999), "one address passed its bound")
	require.NotNil(t, openFrom(t, r, 2, 999), "another address is refused")
	clk.add(halfOpenGrace)
	require.NotNil(t, openFrom(t, r, 1, 999), "the address of a real peer stays locked out")
	require.True(t, tunnels[0].discarded)
	require.False(t, tunnels[1].discarded)

	client, _ := driveToEstablished(t, ln, "")
	defer client.Close()
	waitForLog(t, logs, "tunnel now established")
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	require.NotContains(t, r.halfOpenBySource, netip.MustParseAddr("127.0.0.1"), "a tunnel that is up still counts")
}

// VALIDATES: a tunnel whose setup stalls with nothing to retransmit is cleared after
// tunnelSetupMax, and a closed one leaves at the end of its retention, each by its own
// tick.
// PREVENTS: an address locked out for ever by tunnels that no tick removes.
func TestUnfinishedTunnelsLeaveByThemselves(t *testing.T) {
	clk := newTestClock(time.Unix(1_000_000, 0))
	_, r, _, stop := buildLogReactorWithClock(t, clk, 0, "")
	defer stop()
	tunnel := openFrom(t, r, 1, 7)
	require.NotNil(t, tunnel)
	r.tunnelsMu.Lock()
	// The peer acknowledges the SCCRP and says no more.
	tunnel.engine.rtmsQueue = nil
	tunnel.engine.deadline = time.Time{}
	r.tunnelsMu.Unlock()

	opened := clk.now()
	require.Equal(t, tunnelSetupMax, tickAtDeadline(t, r, clk, tunnel).Sub(opened))
	require.Equal(t, L2TPTunnelClosed, tunnel.state)
	for range DefaultMaxRetransmit + 2 {
		if tunnel.discarded {
			break
		}
		tickAtDeadline(t, r, clk, tunnel)
	}
	require.True(t, tunnel.discarded, "a closed tunnel stays after its retention")
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	require.Empty(t, r.halfOpenBySource)
	require.Zero(t, r.halfOpen.Len())
}

// VALIDATES: an SCCRQ with a Challenge that Ze has no secret for gets a StopCCN with
// Result Code 4 and the peer's tunnel ID, and makes no tunnel.
// PREVENTS: such SCCRQs, from invented addresses, each holding a slot for a whole
// retention.
func TestAChallengeWithoutASecretMakesNoTunnel(t *testing.T) {
	ln, r, _, stop := buildLogReactorSecret(t, "")
	defer stop()
	client := newClient(t, ln)
	defer client.Close()
	client.Send(t, buildSCCRQWithChallenge(t, 77, "peer", []byte("0123456789abcdef")))
	answer := readDatagram(t, client)
	require.Equal(t, []byte{0, 4}, extractAVP(t, answer, AVPMessageType))
	require.Equal(t, []byte{0, 4}, extractAVP(t, answer, AVPResultCode)[:2])
	header, err := ParseMessageHeader(answer)
	require.NoError(t, err)
	require.Equal(t, uint16(77), header.TunnelID)
	require.Zero(t, r.TunnelCount())
}

// VALIDATES: while the SCCRP is unacknowledged, max-retransmit alone decides when a
// setup ends, past tunnelSetupMax too, and the spent budget leaves no tick in the past.
// PREVENTS: a configured count that the setup limit overrides, and a timer that fires
// without a pause.
func TestASetupSendsEachConfiguredRetransmission(t *testing.T) {
	clk := newTestClock(time.Unix(1_000_000, 0))
	_, r, _, stop := buildLogReactorWithClock(t, clk, 0, "")
	defer stop()
	const budget = 8
	r.setMaxRetransmit(budget)
	opened := clk.now()
	tunnel := openFrom(t, r, 1, 7)
	require.NotNil(t, tunnel)
	for sent := range budget {
		tickAtDeadline(t, r, clk, tunnel)
		require.Equal(t, L2TPTunnelWaitCtlConn, tunnel.state, "cleared after %d of %d retransmissions", sent, budget)
	}
	require.Greater(t, clk.now().Sub(opened), tunnelSetupMax, "the budget does not reach past the setup limit")
	tickAtDeadline(t, r, clk, tunnel)
	require.Equal(t, L2TPTunnelClosed, tunnel.state)
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	require.True(t, r.tunnelDeadlineLocked(tunnel, clk.now()).After(clk.now()), "the next tick is due at once")
}

// VALIDATES: a duplicate of the SCCRQ that opened a tunnel is acknowledged after a
// reload removed the secret.
// PREVENTS: a peer told that it is not authorized about a tunnel that Ze keeps.
func TestADuplicateChallengeKeepsItsTunnel(t *testing.T) {
	ln, r, _, stop := buildLogReactorSecret(t, "topsecret")
	defer stop()
	client := newClient(t, ln)
	defer client.Close()
	request := buildSCCRQWithChallenge(t, 77, "peer", []byte("0123456789abcdef"))
	client.Send(t, request)
	require.Equal(t, []byte{0, 2}, extractAVP(t, readDatagram(t, client), AVPMessageType))
	r.setSharedSecret("")
	client.Send(t, request)
	header, err := ParseMessageHeader(readDatagram(t, client))
	require.NoError(t, err)
	require.Equal(t, uint16(ControlHeaderLen), header.Length, "the duplicate drew a message and not an acknowledgment")
	require.Equal(t, 1, r.TunnelCount())
}

// VALIDATES: a call that gets no ICCN ends after sessionSetupMax with a CDN, and a
// connected one stays.
// PREVENTS: a peer that opens calls and never connects them holding every session.
func TestACallThatNeverConnectsEnds(t *testing.T) {
	clk := newTestClock(time.Unix(1_000_000, 0))
	r := newSetupLimitReactor(clk, 3)
	tunnel := newEstablishedTunnel(t, 0)
	add := func(sid uint16, state L2TPSessionState) {
		tunnel.addSession(&L2TPSession{localSID: sid, remoteSID: sid + 100, state: state, createdAt: clk.now(), fsmHistory: newFSMHistoryRing()})
	}
	add(1, L2TPSessionWaitConnect)
	add(2, L2TPSessionEstablished)
	clk.add(time.Minute)
	add(3, L2TPSessionWaitConnect)

	require.Empty(t, r.endStalledSetupsLocked(tunnel, clk.now()))
	require.False(t, r.tunnelDeadlineLocked(tunnel, clk.now()).IsZero(), "no tick is due with HELLO off")

	clk.add(time.Minute)
	require.Len(t, r.endStalledSetupsLocked(tunnel, clk.now()), 1, "the stalled call got no CDN")
	require.Nil(t, tunnel.sessions[1])
	require.NotNil(t, tunnel.sessions[2])
	require.NotNil(t, tunnel.sessions[3])

	clk.add(time.Minute)
	r.endStalledSetupsLocked(tunnel, clk.now())
	require.Nil(t, tunnel.sessions[3], "the check was not armed again for the next call")
	require.NotNil(t, tunnel.sessions[2])
}

// VALIDATES: L2TPv3 messages log one line in each interval.
// PREVENTS: a stream of them filling the log.
func TestL2TPv3LogsOneLineInEachInterval(t *testing.T) {
	clk := newTestClock(time.Unix(1_000_000, 0))
	r := newSetupLimitReactor(clk, 3)
	require.True(t, r.warnL2TPv3Due())
	require.False(t, r.warnL2TPv3Due())
	clk.add(l2tpV3WarnInterval)
	require.True(t, r.warnL2TPv3Due())
}
