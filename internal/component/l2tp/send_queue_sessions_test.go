package l2tp

import (
	"errors"
	"log/slog"
	"testing"
	"time"
)

// VALIDATES: every call of a reconnect burst gets its ICRP although the peer
// acknowledges nothing yet. PREVENTS: a call that is neither accepted nor
// refused, which its LAC holds until its own timeout.
func TestReconnectBurstAnswersEveryCall(t *testing.T) {
	const calls = 1000
	tun := newEstablishedTunnel(t, 0)
	now := time.Now()
	logger := slog.New(slog.DiscardHandler)
	for sid := uint16(1); sid <= calls; sid++ {
		tun.handleICRQ(buildICRQ(sid, uint32(sid)), now, logger)
	}
	if got := tun.sessionCount(); got != calls {
		t.Errorf("%d of %d calls were kept", got, calls)
	}
	if got := tun.engine.Outstanding() + len(tun.engine.sendQueue); got != calls {
		t.Errorf("%d replies wait for the peer, want %d", got, calls)
	}
}

// VALIDATES: a clear of every session leaves one CDN for each on the queue, so
// no peer keeps a session Ze ended.
func TestClearOfEverySessionQueuesEveryCDN(t *testing.T) {
	const calls = 1000
	tun := newEstablishedTunnel(t, 0)
	now := time.Now()
	logger := slog.New(slog.DiscardHandler)
	for sid := uint16(1); sid <= calls; sid++ {
		tun.handleICRQ(buildICRQ(sid, uint32(sid)), now, logger)
	}
	before := len(tun.engine.sendQueue)
	sessions := make([]*L2TPSession, 0, calls)
	for _, sess := range tun.sessions {
		sessions = append(sessions, sess)
	}
	for _, sess := range sessions {
		tun.teardownSession(sess, cdnResultAdministrative, 0, now, logger)
	}
	if got := len(tun.engine.sendQueue) - before; got != calls {
		t.Errorf("%d CDNs were queued, want %d", got, calls)
	}
}

// VALIDATES: the limit follows the most sessions held at once, not the number
// of calls. PREVENTS: unbounded memory for a peer that places and ends calls
// while it acknowledges nothing.
func TestCallChurnDoesNotRaiseTheSendQueueLimit(t *testing.T) {
	e := newTestEngine()
	now := time.Unix(0, 0)
	mustEnqueue(t, e, 0, messageTypeAVP(1), now)
	limit := MaxSendQueueDepth + sessionSendQueueShare
	refused := 0
	for range 4 * MaxSendQueueDepth {
		e.noteSessions(1)
		if _, err := e.Enqueue(1, messageTypeAVP(1), now, false); err != nil {
			if !errors.Is(err, ErrSendQueueFull) {
				t.Fatal(err)
			}
			refused++
		}
		e.noteSessions(0)
	}
	if len(e.sendQueue) != limit {
		t.Errorf("send queue holds %d messages, want %d", len(e.sendQueue), limit)
	}
	if want := 4*MaxSendQueueDepth - limit; refused != want {
		t.Errorf("%d messages were refused, want %d", refused, want)
	}
	// Once the peer acknowledges everything, the peak is the current count.
	for range 2 * limit {
		if e.Outstanding() == 0 {
			break
		}
		e.OnReceive(MessageHeader{IsControl: true, Nr: e.nextSendSeq}, nil, now)
	}
	if got := e.sendQueueLimit(); got != MaxSendQueueDepth {
		t.Errorf("limit after the queue drained = %d, want %d", got, MaxSendQueueDepth)
	}
}
