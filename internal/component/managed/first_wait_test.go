// VALIDATES: spec-fleet-2 AC-28, the session of a first start that waits. A
// device with nothing to run stays connected to a hub that has no
// configuration for it, sends its heartbeat, fetches at each config-changed,
// says each reason once, connects again when the session ends, and ends only
// on another answer of the hub or on a stop.
// PREVENTS: a first start that gives up, that asks again and again without a
// notice, or that acknowledges a configuration it never got.

package managed

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const firstWaitServer = "192.0.2.1:1791"

// lostSession is one call of FirstWait.Lost.
type lostSession struct {
	cause error
	delay time.Duration
}

// firstWaitRun is a FirstWait that runs in a worker, and what it told the
// operator.
type firstWaitRun struct {
	said     chan *opererr.Error
	lost     chan lostSession
	returned chan error
	answer   fleet.ConfigFetchResponse // Read after returned gave its value.
}

// firstWaitPipe is the two ends of one session, the device's and the hub's.
func firstWaitPipe(t *testing.T) (FirstSession, fetchSession) {
	t.Helper()
	deviceEnd, hubEnd := net.Pipe()
	device := rpc.NewMuxConn(rpc.NewConn(deviceEnd, deviceEnd))
	hub := fetchSession{MuxConn: rpc.NewMuxConn(rpc.NewConn(hubEnd, hubEnd)), conn: hubEnd}
	closeDevice := func() {
		_ = device.Close()
		_ = deviceEnd.Close()
	}
	t.Cleanup(func() {
		closeDevice()
		hub.drop()
	})
	return FirstSession{Conn: device, Close: closeDevice}, hub
}

// runFirstWait runs wait in session until it returns. Its cleanup stops and
// joins the worker.
func runFirstWait(t *testing.T, wait *FirstWait, session FirstSession, answer fleet.ConfigFetchResponse) (*firstWaitRun, context.CancelFunc) {
	t.Helper()
	run := &firstWaitRun{
		said:     make(chan *opererr.Error, 16),
		lost:     make(chan lostSession, 16),
		returned: make(chan error, 1),
	}
	wait.Name = "edge-01"
	wait.Server = firstWaitServer
	wait.Say = func(notice *opererr.Error) { run.said <- notice }
	wait.Lost = func(cause error, delay time.Duration) { run.lost <- lostSession{cause: cause, delay: delay} }
	if wait.Connect == nil {
		wait.Connect = func(context.Context) (FirstSession, error) {
			return FirstSession{}, errors.New("this test expects no second connection")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { // The wait worker: it ends when Run returns.
		defer close(done)
		var err error
		run.answer, err = wait.Run(ctx, session, answer)
		run.returned <- err
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return run, cancel
}

// ended waits for Run to return, and answers its error.
func (r *firstWaitRun) ended(t *testing.T) error {
	t.Helper()
	select {
	case err := <-r.returned:
		return err
	case <-time.After(holdWait):
		t.Fatal("the wait did not end")
		return nil
	}
}

// notice waits for the next notice to the operator.
func (r *firstWaitRun) notice(t *testing.T) *opererr.Error {
	t.Helper()
	select {
	case notice := <-r.said:
		return notice
	case <-time.After(holdWait):
		t.Fatal("the device did not say why it waits")
		return nil
	}
}

// requireSessionClosed waits until the device closed its end of the session,
// and fails when it sent anything but a heartbeat before that.
func requireSessionClosed(t *testing.T, hub fetchSession) {
	t.Helper()
	select {
	case <-hub.Done():
	case <-time.After(holdWait):
		t.Fatal("the device did not close its session")
	}
	for {
		select {
		case req, open := <-hub.Requests():
			if !open {
				return
			}
			assert.Equal(t, fleet.VerbPing, req.Method, "the device sent a request nobody asked for")
		default:
			return
		}
	}
}

// TestFirstWaitStaysInSession drives one session through heartbeats, a repeated
// reason, another reason and then a configuration.
//
// VALIDATES: AC-28. The device pings its hub and answers its pings, takes a
// chain hash of the hub as no reason to fetch, fetches with no version at each
// config-changed, says each reason once with the hub command that shows it, and
// returns the configuration unchanged with no config-ack.
// PREVENTS: a session the hub drops because nobody sends its heartbeat, and a
// console that repeats one reason at every notice.
//
// MUTATION: drop startSessionHeartbeat in waitIn: no ping arrives. Make
// startWait answer true every time: the repeated reason is said twice. Return
// the no-config answer from waitIn: the wait ends with no configuration.
func TestFirstWaitStaysInSession(t *testing.T) {
	session, hub := firstWaitPipe(t)
	refused := noConfig(t, fleet.NoConfigTemplateNotRendered, "site")
	run, _ := runFirstWait(t, &FirstWait{pingInterval: waitPingInterval}, session, refused)

	notice := run.notice(t)
	assert.Contains(t, notice.Problem(), refused.Reason)
	assert.Contains(t, notice.Problem(), refused.Text)
	assert.Contains(t, notice.Problem(), "The label that is not set is site")
	assert.Equal(t, "ze show fleet assignment on the hub at "+firstWaitServer, notice.Fix())

	// Two pings, the first answered with a chain hash the device does not have:
	// a fetch between them fails waitedRequest.
	for range 2 {
		ping := waitedRequest(t, hub, fleet.VerbPing, "")
		require.NoError(t, hub.SendResult(t.Context(), ping.ID, fleet.ManagedReply{ChainHash: strings.Repeat("a", fleet.ChainHashLen)}))
	}
	_, err := hub.CallRPC(t.Context(), fleet.VerbPing, fleet.PingRequest{})
	require.NoError(t, err, "the device did not answer the ping of its hub")

	// The device answers a config-changed only once it settled the answer
	// before it, so each push below is the proof that it did.
	require.NoError(t, pushChanged(t, hub))
	fetch := waitedRequest(t, hub, fleet.VerbConfigFetch, "")
	var asked fleet.ConfigFetchRequest
	require.NoError(t, json.Unmarshal(fetch.Params, &asked))
	assert.Equal(t, fleet.ConfigFetchRequest{}, asked, "a device with nothing to run has no version to name")
	require.NoError(t, hub.SendResult(t.Context(), fetch.ID, refused))
	require.NoError(t, pushChanged(t, hub))
	assert.Empty(t, run.said, "the same reason was said twice")

	unassigned := noConfig(t, fleet.NoConfigNothingAssigned, "")
	answerNextFetch(t, hub, unassigned)
	require.NoError(t, pushChanged(t, hub))
	require.Len(t, run.said, 1, "another reason is news")
	notice = run.notice(t)
	assert.Contains(t, notice.Problem(), unassigned.Reason)
	assert.NotContains(t, notice.Problem(), "label")

	answerNextFetch(t, hub, hubServing())
	require.NoError(t, run.ended(t))
	assert.Equal(t, hubServing(), run.answer)
	assert.Empty(t, run.lost, "the wait left its session")
	requireSessionClosed(t, hub)
}

// TestFirstWaitRefusesAnUnknownVerb sends a device that waits a verb it does not
// serve, and then a config-changed on the same session.
//
// VALIDATES: spec-fleet-9 AC-9 -- the device refuses the verb with the error of
// a running client, and goes on waiting in the session.
// PREVENTS: a hub that waits out its bound on a device that has no
// configuration yet.
//
// MUTATION: drop refuseUnknownMethod in answerWhileWaiting: the call ends at its
// deadline.
func TestFirstWaitRefusesAnUnknownVerb(t *testing.T) {
	session, hub := firstWaitPipe(t)
	run, _ := runFirstWait(t, &FirstWait{}, session, noConfig(t, fleet.NoConfigNothingAssigned, ""))

	ctx, cancel := context.WithTimeout(t.Context(), holdWait)
	defer cancel()
	_, err := hub.CallRPC(ctx, fleet.VerbRelayCommand, fleet.RelayCancelRequest{ID: 1})
	refusal, ok := errors.AsType[*rpc.RPCCallError](err)
	require.True(t, ok, "%v", err)
	assert.Equal(t, "unknown method: relay-command", refusal.Message)

	require.NoError(t, pushChanged(t, hub))
	answerNextFetch(t, hub, hubServing())
	require.NoError(t, run.ended(t))
	assert.Equal(t, hubServing(), run.answer)
	assert.Empty(t, run.lost, "the wait left its session")
}

// TestFirstWaitConnectsAgain ends a session, refuses two connections, ends the
// next session with an unanswered fetch, and then offers a configuration at the
// first fetch of a third session.
//
// VALIDATES: AC-28. The device connects again after each cause, with a delay
// that doubles and starts again once the hub answered a fetch, says in each new
// session why it waits, and ends on a configuration at a first fetch.
// PREVENTS: a first start that ends because its hub restarted, and a hub that
// admits and then fails dialed every second.
//
// MUTATION: drop fetchAnswered in reconnect: the last delay is 8ms. Return the
// error of Connect from reconnect: the wait ends at the first refusal. Return
// no error for a failed fetch in answerWhileWaiting: the second session stays.
func TestFirstWaitConnectsAgain(t *testing.T) {
	session, hub := firstWaitPipe(t)
	refusal := errors.New("the hub refused the connection")
	connected := make(chan fetchSession, 2)
	attempts := 0 // Written by the wait worker only.
	wait := &FirstWait{
		backoff: newBackoff(time.Millisecond, 8*time.Millisecond, 0),
		Connect: func(context.Context) (FirstSession, error) {
			attempts++
			if attempts <= 2 {
				return FirstSession{}, refusal
			}
			next, hubEnd := firstWaitPipe(t)
			connected <- hubEnd
			return next, nil
		},
	}
	unassigned := noConfig(t, fleet.NoConfigNothingAssigned, "")
	run, _ := runFirstWait(t, wait, session, unassigned)
	first := run.notice(t)
	hub.drop()

	second := nextSession(t, connected)
	answerNextFetch(t, second, unassigned)
	assert.Equal(t, first.Error(), run.notice(t).Error(), "a new session says again why the device waits")
	require.NoError(t, pushChanged(t, second))
	fetch := waitedRequest(t, second, fleet.VerbConfigFetch, "")
	require.NoError(t, second.SendError(t.Context(), fetch.ID, "the hub could not read the configuration"))

	third := nextSession(t, connected)
	answerNextFetch(t, third, hubServing())
	require.NoError(t, run.ended(t))
	assert.Equal(t, hubServing(), run.answer)
	assert.Empty(t, run.said, "a configuration at a first fetch leaves nothing to say")
	requireSessionClosed(t, second)
	requireSessionClosed(t, third)

	close(run.lost)
	var causes []error
	var delays []time.Duration
	for lost := range run.lost {
		causes = append(causes, lost.cause)
		delays = append(delays, lost.delay)
	}
	assert.Equal(t, []time.Duration{time.Millisecond, 2 * time.Millisecond, 4 * time.Millisecond, time.Millisecond}, delays)
	require.Len(t, causes, 4)
	require.ErrorIs(t, causes[0], errConnectionClosed)
	require.ErrorIs(t, causes[1], refusal)
	require.ErrorIs(t, causes[2], refusal)
	require.ErrorIs(t, causes[3], errNoticeUnanswered)
}

// TestFirstWaitStops ends the context of a wait in its session, during a fetch,
// and between two sessions.
//
// VALIDATES: AC-28, the stop. Run returns the context's error at once, with no
// configuration, and closes the session it is in.
// PREVENTS: a device its operator cannot stop while it waits.
//
// MUTATION: drop the ctx.Done case in waitIn: the first case hangs. Wait the
// delay with time.Sleep in reconnect: the last case hangs.
func TestFirstWaitStops(t *testing.T) {
	unassigned := noConfig(t, fleet.NoConfigNothingAssigned, "")

	t.Run("in its session", func(t *testing.T) {
		session, hub := firstWaitPipe(t)
		run, stop := runFirstWait(t, &FirstWait{}, session, unassigned)
		require.Error(t, run.notice(t), "the device says why it waits")
		stop()
		require.ErrorIs(t, run.ended(t), context.Canceled)
		assert.Equal(t, fleet.ConfigFetchResponse{}, run.answer)
		requireSessionClosed(t, hub)
	})

	t.Run("during a fetch", func(t *testing.T) {
		session, hub := firstWaitPipe(t)
		run, stop := runFirstWait(t, &FirstWait{}, session, unassigned)
		require.NoError(t, pushChanged(t, hub))
		waitedRequest(t, hub, fleet.VerbConfigFetch, "")
		stop()
		require.ErrorIs(t, run.ended(t), context.Canceled)
		assert.Empty(t, run.lost, "a stop is no lost session")
		requireSessionClosed(t, hub)
	})

	t.Run("between two sessions", func(t *testing.T) {
		session, hub := firstWaitPipe(t)
		run, stop := runFirstWait(t, &FirstWait{backoff: newBackoff(time.Hour, time.Hour, 0)}, session, unassigned)
		require.Error(t, run.notice(t), "the device says why it waits")
		hub.drop()
		select {
		case <-run.lost:
		case <-time.After(holdWait):
			t.Fatal("the device did not notice that its session ended")
		}
		stop()
		require.ErrorIs(t, run.ended(t), context.Canceled)
	})
}

// TestFetchRefusalTextIsSafeToPrint answers a fetch with a refusal that holds an
// escape sequence and is longer than a refusal can be.
//
// VALIDATES: the words of the hub reach the caller with no control character and
// within the bound, and the refusal is still found by its type and its code.
// PREVENTS: a hub that rewrites the lines on the console of a first start.
// MUTATION: drop the refusal branch in fetchConfigWithin.
func TestFetchRefusalTextIsSafeToPrint(t *testing.T) {
	mc, _ := heldPipe(t, func(*rpc.Request) any {
		return heldAnswer{code: "refused", message: "no\x1b[2J\nfix: " + strings.Repeat("a", 2*fleet.AckErrorMax)}
	})

	_, err := fetchConfigWithin(t.Context(), mc, fleet.ConfigFetchRequest{}, holdWait)

	refusal, ok := errors.AsType[*rpc.RPCCallError](err)
	require.True(t, ok, "%v", err)
	require.Equal(t, "refused", refusal.Code)
	require.True(t, strings.HasPrefix(refusal.Message, "no [2J fix: aaa"), "%q", refusal.Message)
	require.LessOrEqual(t, len(refusal.Message), fleet.AckErrorMax)
	require.NotContains(t, err.Error(), "\x1b")
	require.NotContains(t, err.Error(), "\n")
}
