// Design: docs/architecture/api/process-protocol.md -- events that wait for the connection of a plugin.
// Related: delivery.go -- deliverUntilSent, longerDeliveryTimeout, usableDeliveryTimeout

package process

import (
	"context"
	"encoding/json"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// unsentTestBound ends a test whose delivery never comes. No passing test waits for it.
const unsentTestBound = 60 * time.Second

// writeHold stops one Write of a holdingConn. begun closes when that Write starts,
// and closing release lets it go on.
type writeHold struct{ begun, release chan struct{} }

// holdingConn is a connection whose next Write can be held, as by a peer that is slow
// to read. The rpc connection then carries no other message. A close ends the hold.
type holdingConn struct {
	net.Conn
	hold    atomic.Pointer[writeHold]
	closing sync.Once
	closed  chan struct{}
}

func (c *holdingConn) Write(frame []byte) (int, error) {
	if hold := c.hold.Swap(nil); hold != nil {
		close(hold.begun)
		select {
		case <-hold.release:
		case <-c.closed:
			return 0, net.ErrClosed
		}
	}
	return c.Conn.Write(frame)
}

func (c *holdingConn) Close() error {
	c.closing.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// steeredContext is the context of a process whose test decides when the time of a try
// is over, so no result depends on how fast the machine is. Its own deadline is an hour
// away. A context.WithTimeout with a longer timeout therefore takes over this deadline,
// and reads it anew each time. Once expire is set, the next read answers one time that
// the deadline has passed.
//
// asked closes when the deadline is first read, which context.WithTimeout does for the
// first try.
type steeredContext struct {
	context.Context
	far    time.Time
	once   sync.Once
	asked  chan struct{}
	expire atomic.Bool
}

func (c *steeredContext) Deadline() (time.Time, bool) {
	defer c.once.Do(func() { close(c.asked) })
	if c.expire.CompareAndSwap(true, false) {
		return time.Unix(1, 0), true
	}
	return c.far, true
}

// steeredTimeout is a delivery timeout that leaves the time of a try to steeredContext.
const steeredTimeout = 2 * time.Hour

// unsentDelivery is a process whose connection the test can hold, and the plugin end.
type unsentDelivery struct {
	proc    *Process
	conn    *holdingConn
	peer    *rpc.Conn
	steered *steeredContext
	ctx     context.Context // Bounds the reads and answers of the plugin end.
}

func newUnsentDelivery(t *testing.T) *unsentDelivery {
	t.Helper()
	engineEnd, pluginEnd := net.Pipe()
	bound, cancelBound := context.WithTimeout(t.Context(), unsentTestBound)
	processCtx, cancel := context.WithCancel(t.Context())
	d := &unsentDelivery{
		proc:    NewProcess(plugin.PluginConfig{Name: t.Name()}),
		conn:    &holdingConn{Conn: engineEnd, closed: make(chan struct{})},
		peer:    rpc.NewConn(pluginEnd, pluginEnd),
		steered: &steeredContext{Context: processCtx, far: time.Now().Add(steeredTimeout / 2), asked: make(chan struct{})},
		ctx:     bound,
	}
	d.proc.ctx, d.proc.cancel = d.steered, cancel
	d.proc.SetConn(ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(d.conn, d.conn))))
	t.Cleanup(func() {
		d.proc.Stop()
		cancelBound()
		pluginEnd.Close() //nolint:errcheck // test cleanup
	})
	return d
}

// holdConnection sends another message and returns once its write holds the
// connection. written gets the result of that message.
func (d *unsentDelivery) holdConnection() (hold *writeHold, written <-chan error) {
	hold = &writeHold{begun: make(chan struct{}), release: make(chan struct{})}
	d.conn.hold.Store(hold)
	result := make(chan error, 1)
	conn := d.proc.Conn()
	go func() { result <- conn.SendOK(context.Background(), 99) }()
	<-hold.begun
	return hold, result
}

// endTheTry lets the time of the try that waits for the connection run out: the write
// that it waits to make is refused. The test holds the connection meanwhile.
func (d *unsentDelivery) endTheTry() {
	<-d.steered.asked
	d.steered.expire.Store(true)
}

// nextBatch reads the next batch of events. Its caller answers it with d.peer.SendOK.
func (d *unsentDelivery) nextBatch(t *testing.T) (id uint64, events []string) {
	t.Helper()
	for {
		request, err := d.peer.ReadRequest(d.ctx)
		require.NoError(t, err, "the connection ended, or the events never came")
		if request.Method != "ze-plugin-callback:deliver-batch" {
			continue // The message that held the connection.
		}
		var input struct {
			Events []string `json:"events"`
		}
		require.NoError(t, json.Unmarshal(request.Params, &input))
		return request.ID, input.Events
	}
}

// warningsOf returns the attributes of each warning about the plugin name whose message
// starts with message, the newest first.
func warningsOf(t *testing.T, name, message string) []map[string]any {
	t.Helper()
	entries, err := slogutil.GlobalLogRing().Snapshot(0, "WARN", "plugin")
	require.NoError(t, err)
	var found []map[string]any
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Message, message) {
			continue
		}
		attributes, err := entry.Attributes()
		require.NoError(t, err)
		if attributes["plugin"] == name {
			found = append(found, attributes)
		}
	}
	return found
}

// waitWarnings returns the elapsed time that each warning names that events wait for the
// connection of name, the newest first.
func waitWarnings(t *testing.T, name string) []time.Duration {
	t.Helper()
	var elapsed []time.Duration
	for _, attributes := range warningsOf(t, name, "events wait for the connection of the plugin") {
		number, isNumber := attributes["elapsed"].(json.Number)
		require.True(t, isNumber, "the warning does not say how long the events waited")
		waited, err := number.Int64()
		require.NoError(t, err)
		elapsed = append(elapsed, time.Duration(waited))
	}
	return elapsed
}

// secondFailure starts the warning that another part of a batch failed as well.
const secondFailure = "a second part of a large batch of events failed"

// TestUnsentEventsAreSentAgain holds the connection until the time of a batch has run
// out, releases it, and delivers a second batch behind the first.
//
// VALIDATES: the plugin gets each event once and in order, both batches succeed, and
// one warning says that events waited.
// PREVENTS: a plugin that goes on without the withdrawals of a batch that was never
// written, because other messages held a connection that works.
//
// MUTATION: return err for a NotSentError in deliverUntilSent: only "third" comes.
func TestUnsentEventsAreSentAgain(t *testing.T) {
	t.Parallel()
	d := newUnsentDelivery(t)
	warned := len(waitWarnings(t, t.Name()))
	hold, written := d.holdConnection()

	results := make(chan EventResult, 2)
	go func() {
		buf := d.proc.deliverBatch([]EventDelivery{{Output: "first"}, {Output: "second", Result: results}}, nil, steeredTimeout)
		d.proc.deliverBatch([]EventDelivery{{Output: "third", Result: results}}, buf, steeredTimeout)
	}()
	d.endTheTry()
	close(hold.release)

	var got []string
	for len(got) < 3 {
		id, events := d.nextBatch(t)
		got = append(got, events...)
		require.NoError(t, d.peer.SendOK(d.ctx, id))
	}
	require.Equal(t, []string{"first", "second", "third"}, got)
	require.NoError(t, <-written)
	for range 2 {
		require.NoError(t, (<-results).Err)
	}
	require.Len(t, waitWarnings(t, t.Name()), warned+1)
}

// splitBatch is a batch of two events that is too large for one frame, so each event
// gets its own. Only the second event has a caller that waits for the result.
func splitBatch(results chan<- EventResult) []EventDelivery {
	return []EventDelivery{
		{Output: strings.Repeat("a", 9<<20)},
		{Output: strings.Repeat("b", 9<<20), Result: results},
	}
}

// TestSplitBatchGoesOnWhereItStopped holds the connection between the two frames of a
// batch that is too large for one, until the time of the batch has run out.
//
// VALIDATES: the plugin gets the second event, does not get the first one again, and
// the batch succeeds.
// PREVENTS: an event that the plugin applies twice, or never.
//
// MUTATION: drop the BatchCutError branch of deliverUntilSent: the batch fails, and the
// second event never comes. Keep events as it is there: the first event comes twice.
func TestSplitBatchGoesOnWhereItStopped(t *testing.T) {
	t.Parallel()
	d := newUnsentDelivery(t)
	results := make(chan EventResult, 1)
	go d.proc.deliverBatch(splitBatch(results), nil, steeredTimeout)

	id, events := d.nextBatch(t)
	require.Len(t, events, 1, "the batch was not split")
	require.Equal(t, "a", events[0][:1])
	hold, written := d.holdConnection()
	d.endTheTry()
	require.NoError(t, d.peer.SendOK(d.ctx, id))
	close(hold.release)

	id, events = d.nextBatch(t)
	require.Len(t, events, 1)
	require.Equal(t, "b", events[0][:1])
	require.NoError(t, d.peer.SendOK(d.ctx, id))
	require.NoError(t, <-written)
	require.NoError(t, (<-results).Err)
}

// TestSplitBatchGoesOnAfterAFailedPart answers the first frame of a batch that is too
// large for one after the delivery timeout, or refuses it.
//
// VALIDATES: the plugin still gets the second event, once. The result of the batch is the
// failure of the first part, also when the second part fails in another way, which one
// warning then says, and DrainEventsApplied fails.
// METHOD: the clock of the test moves only when every goroutine waits, so the size of
// the events costs none of the timeout.
// PREVENTS: a plugin that goes on without the events behind a late or refused answer, and
// a drain that claims that such a batch was applied.
//
// MUTATION: drop the BatchCutError return of an open connection in MuxConn.CallBatchRPC:
// the second event never comes. Return next in place of first in firstFailure: the drain of
// "refused" names the second part. Return err in place of the first failure at the end of
// deliverUntilSent: the drain of "late" succeeds.
func TestSplitBatchGoesOnAfterAFailedPart(t *testing.T) {
	t.Parallel()
	const timeout = 5 * time.Second
	for _, tc := range []struct {
		name          string
		first, second func(d *unsentDelivery, id uint64) error
		warnings      int // How many warnings name a second failure.
		check         func(t *testing.T, err error)
	}{
		{
			name: "late",
			first: func(d *unsentDelivery, id uint64) error {
				// sleep(load-model): stall the first batch reply past the 5s timeout to exercise the delivery cut path
				time.Sleep(timeout + time.Second)
				return d.peer.SendOK(d.ctx, id)
			},
			second: func(d *unsentDelivery, id uint64) error { return d.peer.SendOK(d.ctx, id) },
			check: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, context.DeadlineExceeded)
			},
		},
		{
			name:     "refused",
			first:    func(d *unsentDelivery, id uint64) error { return d.peer.SendError(d.ctx, id, "part one") },
			second:   func(d *unsentDelivery, id uint64) error { return d.peer.SendError(d.ctx, id, "part two") },
			warnings: 1,
			check: func(t *testing.T, err error) {
				t.Helper()
				var refusal *rpc.RPCCallError
				require.ErrorAs(t, err, &refusal)
				require.Equal(t, "part one", refusal.Message)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				d := newUnsentDelivery(t)
				warned := len(warningsOf(t, t.Name(), secondFailure))
				results := make(chan EventResult, 1)
				go d.proc.deliverBatch(splitBatch(results), nil, timeout)

				id, events := d.nextBatch(t)
				require.Len(t, events, 1, "the batch was not split")
				require.Equal(t, "a", events[0][:1])
				require.NoError(t, tc.first(d, id))
				id, events = d.nextBatch(t)
				require.Len(t, events, 1)
				require.Equal(t, "b", events[0][:1])
				require.NoError(t, tc.second(d, id))
				tc.check(t, (<-results).Err)
				synctest.Wait() // The caller heard before the batch ended.
				require.Len(t, warningsOf(t, t.Name(), secondFailure), warned+tc.warnings)

				d.proc.StartDelivery(d.ctx)
				err := d.proc.DrainEventsApplied(d.ctx)
				require.ErrorIs(t, err, ErrEventApplicationFailed)
				tc.check(t, err)
				d.proc.Stop()
				_, err = d.peer.ReadRequest(d.ctx)
				require.Error(t, err, "an event came twice")
			})
		})
	}
}

// notSent returns the error of a message that was refused before its write.
func notSent(t *testing.T) error {
	t.Helper()
	near, far := net.Pipe()
	defer near.Close() //nolint:errcheck // test cleanup
	defer far.Close()  //nolint:errcheck // test cleanup
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	err := rpc.NewConn(near, near).SendOK(ended, 1)
	var unsent *rpc.NotSentError
	require.ErrorAs(t, err, &unsent)
	return err
}

// TestRepeatsOfUnsentEventsGetMoreTime refuses the events of a batch six times, each
// time after the whole timeout of the try, and then takes them.
//
// VALIDATES: every repeat gets twice the time of the one before, up to the ceiling. A
// warning comes after the first refusal, and later ones at least unsentWarnInterval
// apart, each with the time since the first try.
// METHOD: a try that only waits, on the clock of the test.
// PREVENTS: events that starve behind a busy connection, because each repeat waits for
// the same short time, and an operator who hears of it once and never again.
//
// MUTATION: drop the longerDeliveryTimeout call in deliverUntilSent: every try gets 5
// seconds. Warn only while warned is zero: one warning comes.
func TestRepeatsOfUnsentEventsGetMoreTime(t *testing.T) {
	t.Parallel()
	refusal := notSent(t)
	name := t.Name()
	synctest.Test(t, func(t *testing.T) {
		proc := NewProcess(plugin.PluginConfig{Name: name})
		proc.ctx = t.Context()
		before := len(waitWarnings(t, name))
		var seconds []int
		err := deliverFirst(proc, 5*time.Second, func(events []string, timeout time.Duration) error {
			require.Equal(t, []string{"first"}, events)
			seconds = append(seconds, int(timeout/time.Second))
			if len(seconds) == 7 {
				return nil
			}
			time.Sleep(timeout)
			return refusal
		})
		require.NoError(t, err)
		require.Equal(t, []int{5, 10, 20, 40, 60, 60, 60}, seconds)

		// The tries ended after 5, 15, 35, 75, 135 and 195 seconds.
		warnings := waitWarnings(t, name)
		var waited []int
		for _, elapsed := range warnings[:len(warnings)-before] {
			waited = append(waited, int(elapsed/time.Second))
		}
		require.Equal(t, []int{195, 135, 75, 35, 5}, waited, "newest first")
	})
}

// TestStopEndsTheRepeats stops the process during a try that its events lose.
//
// VALIDATES: nothing is tried again, and the caller gets the error of that try.
// PREVENTS: repeats that go on for a process that has stopped.
//
// MUTATION: drop the p.ctx.Err check of deliverUntilSent: a second try comes.
func TestStopEndsTheRepeats(t *testing.T) {
	t.Parallel()
	refusal := notSent(t)
	proc := NewProcess(plugin.PluginConfig{Name: t.Name()})
	proc.ctx, proc.cancel = context.WithCancel(t.Context())
	tries := 0
	err := deliverFirst(proc, time.Second, func([]string, time.Duration) error {
		proc.cancel()
		tries++
		if tries > 1 {
			return nil
		}
		return refusal
	})
	require.ErrorIs(t, err, refusal)
	require.Equal(t, 1, tries)
}

// TestLongerDeliveryTimeoutStaysInItsBounds gives longerDeliveryTimeout values around its
// ceiling, and the longest duration there is.
//
// VALIDATES: the result is never shorter than its argument, a configured timeout above
// the ceiling stands, and nothing overflows.
// PREVENTS: a negative timeout, which refuses every try at once.
//
// MUTATION: return 2 * timeout in every case.
func TestLongerDeliveryTimeoutStaysInItsBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ timeout, want time.Duration }{
		{time.Millisecond, 2 * time.Millisecond},
		{deliveryTimeoutMax/2 - 1, deliveryTimeoutMax - 2},
		{deliveryTimeoutMax / 2, deliveryTimeoutMax},
		{deliveryTimeoutMax - 1, deliveryTimeoutMax},
		{deliveryTimeoutMax, deliveryTimeoutMax},
		{10 * time.Minute, 10 * time.Minute},
		{math.MaxInt64, math.MaxInt64},
	} {
		require.Equal(t, tc.want, longerDeliveryTimeout(tc.timeout), tc.timeout.String())
	}
}

// TestStopEndsTheWaitForTheConnection stops a process while its events wait for the
// connection.
//
// VALIDATES: the caller that waits for the result gets an error at once, long before
// the delivery timeout.
// PREVENTS: a stop that waits for the message that holds the connection.
//
// MUTATION: drop the closeConns call of Process.Stop: the write that holds the
// connection never ends, and no result comes.
func TestStopEndsTheWaitForTheConnection(t *testing.T) {
	t.Parallel()
	d := newUnsentDelivery(t)
	_, written := d.holdConnection()
	results := make(chan EventResult, 1)
	go d.proc.deliverBatch([]EventDelivery{{Output: "first", Result: results}}, nil, steeredTimeout)
	<-d.steered.asked
	d.proc.Stop()
	select {
	case result := <-results:
		require.Error(t, result.Err)
	case <-d.ctx.Done():
		t.Fatal("the stop did not end the wait for the connection")
	}
	require.Error(t, <-written)
}

// deliverFirst delivers the one event "first" through try, for nobody who waits.
func deliverFirst(proc *Process, timeout time.Duration, try func([]string, time.Duration) error) error {
	return proc.deliverUntilSent([]EventDelivery{{Output: "first"}}, []string{"first"}, timeout, try)
}

// TestFailedPartGivesBackTheConfiguredTimeout refuses a batch twice, then fails its first
// part, and then takes the rest.
//
// VALIDATES: the try after the failed part has the configured timeout, not the one that
// the refusals had grown to. The caller hears the failure once, before that try.
// PREVENTS: a plugin that does not answer, and costs a minute for each part.
//
// MUTATION: drop "timeout = configured" in deliverUntilSent: the last try gets 20
// seconds. Drop the answerWaiters call in deliverUntilSent: the caller hears nothing.
func TestFailedPartGivesBackTheConfiguredTimeout(t *testing.T) {
	t.Parallel()
	refusal := notSent(t)
	late := &rpc.BatchCutError{Sent: 1, Failure: context.DeadlineExceeded}
	proc := NewProcess(plugin.PluginConfig{Name: t.Name()})
	proc.ctx = t.Context()
	results := make(chan EventResult, 2)
	batch := []EventDelivery{{Output: "first"}, {Output: "second", Result: results}}
	var seconds []int
	err := proc.deliverUntilSent(batch, []string{"first", "second"}, 5*time.Second,
		func(events []string, timeout time.Duration) error {
			seconds = append(seconds, int(timeout/time.Second))
			switch len(seconds) {
			case 1, 2:
				return refusal
			case 3:
				require.Empty(t, results, "nothing failed yet")
				return late
			default:
				require.Equal(t, []string{"second"}, events)
				require.Len(t, results, 1, "the caller did not hear before this try")
				return nil
			}
		})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, []int{5, 10, 20, 5}, seconds)
	require.Len(t, results, 1)
	require.ErrorIs(t, (<-results).Err, context.DeadlineExceeded)
}

// TestWaiterHearsTheFirstFailureAtOnce sends a batch of two frames, whose events both have
// a caller that waits, and a barrier behind them to a plugin that reads and never answers.
//
// VALIDATES: both callers hear the failure after one timeout. The barrier has no result
// before the batch ended. A stop then ends the batch with no further wait, the barrier
// fails, no caller hears twice, and no warning blames the plugin for the part that the
// stop ended.
// METHOD: the clock of the test moves only when every goroutine waits.
// PREVENTS: a hung plugin that is stopped after one timeout for each frame, while the
// plugins behind it wait for the state of a peer.
//
// MUTATION: drop the answerWaiters call in deliverUntilSent: the callers hear after ten
// seconds. Drop the req.answered case in deliverBatch: a caller hears twice. Drop the
// p.ctx.Err check of firstFailure: a warning comes.
func TestWaiterHearsTheFirstFailureAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const timeout = 5 * time.Second
		d := newUnsentDelivery(t)
		warned := len(warningsOf(t, t.Name(), secondFailure))
		waiters, barrier := make(chan EventResult, 4), make(chan EventResult, 1)
		batch := splitBatch(waiters)
		batch[0].Result = waiters
		batch = append(batch, EventDelivery{Barrier: true, Result: barrier})
		start := time.Now()
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			d.proc.deliverBatch(batch, nil, timeout)
		}()
		_, events := d.nextBatch(t)
		require.Len(t, events, 1, "the batch was not split")

		for range 2 {
			require.ErrorIs(t, (<-waiters).Err, context.DeadlineExceeded)
		}
		require.Equal(t, timeout, time.Since(start))
		synctest.Wait()
		require.Empty(t, barrier, "the batch has not ended")

		d.proc.Stop()
		<-ended
		require.Equal(t, timeout, time.Since(start))
		require.Error(t, (<-barrier).Err)
		require.Empty(t, waiters, "a caller heard twice")
		require.Len(t, warningsOf(t, t.Name(), secondFailure), warned, "the plugin did not fail, ze stopped it")
	})
}

// TestOversizedEventIsDroppedAlone puts an event that fits in no frame at each place of a
// batch, with a barrier before and after every event. Each event has a caller that waits,
// but for the last subtest, where none has.
//
// VALIDATES: the plugin gets the other events, once and in order, and their callers get
// no error. The caller of the large event gets the refusal, or OnFailure when nobody
// waits, and only then does the doctor count a failure. The barriers get the refusal too,
// so no drain claims that all was applied. One warning names each large event and its size.
// PREVENTS: one event that takes up to 511 others with it, withdrawals included, on a
// connection that goes on, and a healthy plugin that is stopped because the caller of a
// small event heard that the event was too large.
//
// MUTATION: return the error in place of the EventsTooLargeError branch of
// deliverUntilSent: no event comes. Drop the Barrier check, or next++, in dropOversized: it
// panics.
func TestOversizedEventIsDroppedAlone(t *testing.T) {
	t.Parallel()
	large := "large" + strings.Repeat("x", rpc.MaxMessageSize)
	larger := large + "x" // The log joins two equal lines to one.
	for _, tc := range []struct {
		name         string
		events, want []string
		unwaited     bool
	}{
		{name: "first", events: []string{large, "a", "b"}, want: []string{"a", "b"}},
		{name: "middle", events: []string{"a", large, "b"}, want: []string{"a", "b"}},
		{name: "last", events: []string{"a", "b", large}, want: []string{"a", "b"}},
		{name: "only", events: []string{large}},
		{name: "two", events: []string{large, "a", larger, "b"}, want: []string{"a", "b"}},
		{name: "unwaited", events: []string{"a", large, "b"}, want: []string{"a", "b"}, unwaited: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := newUnsentDelivery(t)
			before := droppedSizes(t, t.Name())
			barriers := make(chan EventResult, len(tc.events)+1)
			batch := []EventDelivery{{Barrier: true, Result: barriers}}
			results := make([]chan EventResult, len(tc.events))
			failed := make([]bool, len(tc.events))
			for i, event := range tc.events {
				item := EventDelivery{Output: event, OnFailure: func() { failed[i] = true }}
				if !tc.unwaited {
					results[i] = make(chan EventResult, 1)
					item.Result = results[i]
				}
				batch = append(batch, item, EventDelivery{Barrier: true, Result: barriers})
			}
			ended := make(chan struct{})
			go func() {
				defer close(ended)
				d.proc.deliverBatch(batch, nil, steeredTimeout)
			}()
			if tc.want != nil {
				id, events := d.nextBatch(t)
				require.Equal(t, tc.want, events)
				require.NoError(t, d.peer.SendOK(d.ctx, id))
			}
			<-ended
			for i, event := range tc.events {
				if tc.unwaited {
					require.Equal(t, len(event) > 1, failed[i], "event %d", i)
					continue
				}
				err := (<-results[i]).Err
				if len(event) > 1 {
					require.ErrorIs(t, err, rpc.ErrMessageTooLong)
				} else {
					require.NoError(t, err, "the plugin got event %d", i)
				}
			}
			for range len(tc.events) + 1 {
				require.ErrorIs(t, (<-barriers).Err, rpc.ErrMessageTooLong)
			}
			after := droppedSizes(t, t.Name())
			var dropped []json.Number // The size of each with its quotes, the newest first.
			for _, event := range slices.Backward(tc.events) {
				if len(event) > 1 {
					dropped = append(dropped, json.Number(strconv.Itoa(len(event)+2)))
				}
			}
			require.Len(t, after, len(before)+len(dropped))
			require.Equal(t, dropped, after[:len(dropped)])
			unheard := 0 // A slow machine can add a problem that is no failure.
			for _, problem := range d.proc.doctor.problems {
				if problem.Failed {
					unheard++
				}
			}
			require.Equal(t, tc.unwaited, unheard == 1, "the doctor counts a failure that no caller heard, and no other")
			d.proc.Stop()
			_, err := d.peer.ReadRequest(d.ctx)
			require.Error(t, err, "an event came twice")
		})
	}
}

// droppedSizes returns the size that each warning about a dropped event of name gives, the
// newest first. It requires that the warning names the event "large...".
func droppedSizes(t *testing.T, name string) []json.Number {
	t.Helper()
	var sizes []json.Number
	for _, attributes := range warningsOf(t, name, "an event was dropped") {
		require.Contains(t, attributes["event"], "largexxx")
		size, isNumber := attributes["event-bytes"].(json.Number)
		require.True(t, isNumber, "the warning does not give the size")
		sizes = append(sizes, size)
	}
	return sizes
}

// TestDeliveryTimeoutLeavesTime gives usableDeliveryTimeout values with and without
// time for a delivery.
//
// VALIDATES: zero and a negative value become the default, and any other value stands.
// PREVENTS: a delivery loop that repeats with no pause, because each try ends at once.
//
// MUTATION: return configured in every case.
func TestDeliveryTimeoutLeavesTime(t *testing.T) {
	t.Parallel()
	require.Equal(t, defaultDeliveryTimeout, usableDeliveryTimeout(0))
	require.Equal(t, defaultDeliveryTimeout, usableDeliveryTimeout(-time.Second))
	require.Equal(t, time.Millisecond, usableDeliveryTimeout(time.Millisecond))
}
