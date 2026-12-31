// Design: docs/architecture/fleet-config.md -- the slots of the commands a hub sends, and how each ends
// Related: relay_pool.go -- RelayPool
// Related: relay_operation.go -- relayOperation, whose end is claimed once
// Related: relay_panic.go -- the panic boundary of the two workers

package managed

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// relayTestGrace is the stop grace of a test that waits for it. It is longer than
// the 100 ms the dispatcher gives a handler.
const relayTestGrace = 300 * time.Millisecond

// newShortGracePool is newTestRelayPool with relayTestGrace.
func newShortGracePool(t *testing.T) *RelayPool {
	t.Helper()
	pool := newTestRelayPool(t)
	pool.stopGrace = relayTestGrace
	return pool
}

// serve registers a command that reads on the device.
func (d *relayDevice) serve(t *testing.T, path string, handler func(ctx context.Context) (*plugin.Response, error)) {
	t.Helper()
	require.NoError(t, d.dispatcher.RegisterWithOptions(path,
		func(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			return handler(ctx.Context())
		}, "a test command", plugindispatch.RegisterOptions{ReadOnly: true}))
}

func relayAdminGrant(t *testing.T) func() RelayGrant {
	t.Helper()
	grant := grantOf(t, "admin", "admin")
	return func() RelayGrant { return grant }
}

// startRelay asks the device to run line, and answers the channel its answer
// arrives on.
func startRelay(t *testing.T, hub fetchSession, id uint64, line string) <-chan relayed {
	t.Helper()
	answer := make(chan relayed, 1)
	request := relayAsk(id, fleet.RelayClassOperate, line)
	ctx := t.Context()
	go func() { answer <- askRelay(ctx, hub, request) }()
	return answer
}

func cancelRelay(t *testing.T, hub fetchSession, id uint64) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), holdWait)
	defer cancel()
	_, err := hub.CallRPC(ctx, fleet.VerbRelayCancel, fleet.RelayCancelRequest{ID: id})
	return err
}

// awaitReleased waits until pool holds zero slots.
func awaitReleased(t *testing.T, pool *RelayPool) {
	t.Helper()
	require.Eventually(t, func() bool { return pool.Held() == 0 }, holdWait, waitPingInterval,
		"the pool still holds slots")
}

// hungReports answers how many reports name command as hung.
func hungReports(name string) int {
	found := 0
	issues := report.Errors(0)
	for i := range issues {
		if issues[i].Code != plugindispatch.CodeDoctorCommandHandlerHung {
			continue
		}
		if issues[i].Subject == name {
			found++
		}
	}
	return found
}

// waitingPlugin is a plugin process whose command answers when held closes.
type waitingPlugin struct {
	relayPluginProcess
	entered chan struct{}
	held    chan struct{}
}

func (p waitingPlugin) FindSubsystemHandler(line string) plugindispatch.SubsystemTarget {
	if p.MatchCommand(line) == "" {
		return nil
	}
	return p
}

func (p waitingPlugin) Handle(context.Context, string, []rpc.PipeOperation) (*plugin.Response, error) {
	p.entered <- struct{}{}
	<-p.held
	return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
}

// TestRelayHungHandler covers a command that does not stop when it is told to, and
// one that panics.
//
// VALIDATES: spec-fleet-9 AC-20 and AC-24 -- the hub gets the end of a canceled
// command whatever its handler does, the slot stays taken until the handler
// returned, over reconnects too, and the operator is told. A panic in the work of
// a command ends that command only.
// PREVENTS: a hub that gets more than relaySlots handlers by running and
// canceling, a hung handler nobody hears of, and a daemon that a command ends.
func TestRelayHungHandler(t *testing.T) {
	// MUTATION: drop p.hold from awaitReturn and from run. Release the slot when the
	// answer was written. Drop p.reportHeld from awaitReturn. Answer relayBusy(0).
	t.Run("a handler that ignores its cancel, over reconnects", func(t *testing.T) {
		device := newSlowDevice(t)
		pool := newShortGracePool(t)
		before := hungReports(relayTestSlow)
		for id := range uint64(relaySlots) {
			hub, stop := relayHubSession(t, relayAdminGrant(t), device.daemon(), pool)
			answer := startRelay(t, hub, id+1, relayTestSlow)
			device.awaitSlowCommands(t, 1)
			require.NoError(t, cancelRelay(t, hub, id+1))
			assert.Equal(t, relayed{message: errRelayCanceled.refusal(true).Error()}, <-answer)
			assert.Equal(t, int(id)+1, pool.Held())
			stop()
		}

		hub, _ := relayHubSession(t, relayAdminGrant(t), device.daemon(), pool)
		message := relayMessage(t, hub, relayAsk(9, fleet.RelayClassRead, relayTestSlow))
		assert.Equal(t, relayBusy(relaySlots).Error(), message)
		assert.Contains(t, message, "4 of them were ended and have not stopped")
		assert.Contains(t, message, "ze show system goroutines '|' limit mode blocked")
		for _, text := range []string{message, errRelayCanceled.refusal(true).Error()} {
			assert.Contains(t, text, "a restart of ze on the device ends it")
		}
		assert.Empty(t, device.entered, "a fifth handler runs")
		requireConfigPush(t, hub)
		require.Eventually(t, func() bool { return hungReports(relayTestSlow) == before+relaySlots }, holdWait, waitPingInterval)

		device.release()
		awaitReleased(t, pool)
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(10, fleet.RelayClassRead, relayTestRead)))
	})

	// MUTATION: drop the grace timer of control. Answer resp.TransportComplete
	// before the claim of the end. Drop the check of over in takes: the late rows
	// follow the end.
	for name, rows := range map[string]int{"no row was sent": 1, "rows were sent": rpc.AnswerBufferThreshold + 1} {
		t.Run("rows that ignore the cancel, "+name, func(t *testing.T) {
			device := newRelayDevice(t)
			pool := newShortGracePool(t)
			entered, held := make(chan struct{}), make(chan struct{})
			device.serve(t, "show relayrows", func(context.Context) (*plugin.Response, error) {
				return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{Key: "rows", Rows: func(yield func(rpc.RowRecord) bool) {
					for range rows {
						if !yield(rpc.RowRecord{Item: rpc.RawRow(`{"n":1}`)}) {
							return
						}
					}
					close(entered)
					<-held
					yield(rpc.RowRecord{Item: rpc.RawRow(`{"n":2}`)})
				}}}, nil
			})
			hub, _ := relayHubSession(t, relayAdminGrant(t), device.daemon(), pool)
			answer := startRelay(t, hub, 1, "show relayrows")
			<-entered
			require.NoError(t, cancelRelay(t, hub, 1))

			got := <-answer
			assert.Equal(t, errRelayCanceled.refusal(true).Error(), got.message)
			if rows == 1 {
				assert.Zero(t, got.records)
			} else {
				assert.Equal(t, rows, got.records)
			}
			assert.Equal(t, 1, pool.Held())
			close(held)
			awaitReleased(t, pool)
			assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(2, fleet.RelayClassRead, relayTestRead)), "the session goes on")
		})
	}

	// MUTATION: dispatch under op.ctx without the watch in execute.
	t.Run("a plugin command", func(t *testing.T) {
		device := newRelayDevice(t)
		waiting := waitingPlugin{relayPluginProcess{device}, make(chan struct{}, 1), make(chan struct{})}
		device.dispatcher.SetSubsystems(waiting)
		pool := newShortGracePool(t)
		hub, _ := relayHubSession(t, relayAdminGrant(t), device.daemon(), pool)
		answer := startRelay(t, hub, 1, relayTestPlugin)
		<-waiting.entered
		require.NoError(t, cancelRelay(t, hub, 1))
		assert.Equal(t, errRelayCanceled.refusal(true).Error(), (<-answer).message)
		assert.Equal(t, 1, pool.Held())
		close(waiting.held)
		awaitReleased(t, pool)
	})

	// MUTATION: drop the Contain of RelayPool.run: the test process ends. Put
	// p.Value in the text of relayPanicked.
	t.Run("a panic ends its command only", func(t *testing.T) {
		t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
		const secret = "the text of the panic"
		device := newSlowDevice(t)
		device.serve(t, "show relaypanic handler", func(context.Context) (*plugin.Response, error) { panic(secret) })
		device.serve(t, "show relaypanic rows", func(context.Context) (*plugin.Response, error) {
			return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Records{Key: "rows", Rows: func(func(rpc.RowRecord) bool) { panic(secret) }}}, nil
		})
		device.serve(t, "show relaypanic after", func(context.Context) (*plugin.Response, error) {
			resp := plugin.NewResponse(plugin.StatusDone, plugin.Map{})
			resp.OnTransportComplete(func() { panic(secret) })
			return resp, nil
		})
		daemon := device.daemon()
		judging := make(chan struct{}, 1)
		daemon.LocalAuthorizer = func() aaa.Authorizer {
			select {
			case <-judging:
				panic(secret)
			default:
				return relayAdmin
			}
		}
		contained := func() uint64 {
			count, declared := relayPanics().guard.Panics(taskRelayCommand)
			require.True(t, declared)
			return count
		}
		pool := newTestRelayPool(t)
		hub, _ := relayHubSession(t, relayAdminGrant(t), daemon, pool)
		other := startRelay(t, hub, 100, relayTestSlow)
		device.awaitSlowCommands(t, 1)

		message := relayMessage(t, hub, relayAsk(1, fleet.RelayClassRead, "show relaypanic handler"))
		assert.NotContains(t, message, secret)

		before := contained()
		message = relayMessage(t, hub, relayAsk(2, fleet.RelayClassRead, "show relaypanic rows"))
		assert.Contains(t, message, "the command failed inside Ze on this device")
		assert.Contains(t, message, "show crashes '|' limit name crash-")
		assert.NotContains(t, message, secret)

		judging <- struct{}{}
		message = relayMessage(t, hub, relayAsk(3, fleet.RelayClassRead, relayTestRead))
		assert.Contains(t, message, "the command failed inside Ze on this device")
		assert.NotContains(t, message, secret)

		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(4, fleet.RelayClassRead, "show relaypanic after")))
		require.Eventually(t, func() bool { return contained() == before+3 }, holdWait, waitPingInterval)

		device.release()
		assert.Equal(t, relayed{records: 1}, <-other, "the panic ended another command")
		assert.Zero(t, pool.Held())
	})

	// MUTATION: wait for streaming handler return before sending terminal
	// RelayEndCanceled, or drop pool slot hold across reconnect for streaming.
	t.Run("a streaming handler that ignores its context keeps its slot", func(t *testing.T) {
		const prefix = "monitor test relay hung"
		entered := make(chan struct{}, relaySlots)
		release := make(chan struct{})
		releaseOnce := sync.OnceFunc(func() { close(release) })
		lateErr := make(chan error, relaySlots)
		t.Cleanup(releaseOnce)

		registerTestMonitor(t, prefix, func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
			if _, err := io.WriteString(w, "first\n"); err != nil {
				return err
			}
			entered <- struct{}{}
			<-release
			_, err := io.WriteString(w, "late\n")
			lateErr <- err
			return nil
		})

		memAudit, err := audit.NewMemory(audit.DefaultMaxEntries)
		require.NoError(t, err)
		device := newRelayDevice(t)
		daemon := device.daemon()
		daemon.Stream = testStreamDispatcher(device.dispatcher)
		daemon.Audit = func() audit.Recorder { return memAudit }
		pool := newShortGracePool(t)
		hub, stop := relayHubSession(t, relayAdminGrant(t), daemon, pool)
		eventsCh, _ := startRelayEventCollector(t, hub, nil)

		answerDone := make(chan relayed, 1)
		go func() {
			answerDone <- askRelay(t.Context(), hub, monitorRelayAsk(1, prefix))
		}()
		require.NoError(t, (<-answerDone).err)
		<-entered

		// Cancel while streaming handler stays blocked.
		require.NoError(t, cancelRelay(t, hub, 1))
		var gotFirst, gotCanceled bool
		for !gotCanceled {
			select {
			case ev := <-eventsCh:
				if ev.Text == "first\n" {
					gotFirst = true
				}
				if ev.End == fleet.RelayEndCanceled {
					gotCanceled = true
					assert.Contains(t, ev.Detail, "has not stopped")
				}
				assert.NotEqual(t, "late\n", ev.Text)
			case <-time.After(holdWait):
				t.Fatal("timed out waiting for RelayEndCanceled from hung streaming handler")
			}
		}
		assert.True(t, gotFirst)
		assert.Equal(t, 1, pool.Held())

		// Held slot persists across disconnect and reconnect.
		stop()
		hub2, _ := relayHubSession(t, relayAdminGrant(t), daemon, pool)
		assert.Equal(t, 1, pool.Held())
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub2, relayAsk(2, fleet.RelayClassRead, relayTestRead)))

		// Fill remaining slots with 3 more hung monitors; a 5th request is refused as busy.
		events2, _ := startRelayEventCollector(t, hub2, nil)
		for i := range uint64(3) {
			id := i + 10
			require.NoError(t, askRelay(t.Context(), hub2, monitorRelayAsk(id, prefix)).err)
			<-entered
			require.NoError(t, cancelRelay(t, hub2, id))
		}
		canceledCount := 0
		for canceledCount < 3 {
			select {
			case ev := <-events2:
				if ev.End == fleet.RelayEndCanceled {
					canceledCount++
				}
			case <-time.After(holdWait):
				t.Fatal("timed out waiting for canceled monitors")
			}
		}
		require.Equal(t, relaySlots, pool.Held())
		busy := relayMessage(t, hub2, relayAsk(20, fleet.RelayClassRead, relayTestRead))
		assert.Contains(t, busy, "4 of them were ended and have not stopped")

		releaseOnce()
		for range relaySlots {
			assert.ErrorIs(t, <-lateErr, errRelayOperationOver)
		}
		awaitReleased(t, pool)
		// 4 hung monitors (ops 1, 10, 11, 12) + 1 read (op 2) + 1 busy refusal (op 20) = 6 entries.
		assert.Len(t, memAudit.Query(audit.Filter{Action: audit.ActionCommandRelay}), relaySlots+2)
	})

	// MUTATION: drop panic containment around runMonitor, or send unredacted panic text.
	t.Run("a streaming handler that panics ends its monitor and frees its slot", func(t *testing.T) {
		t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
		const (
			prefix = "monitor test relay panic"
			secret = "secret-stream-panic-payload"
		)
		registerTestMonitor(t, prefix, func(_ context.Context, _ plugindispatch.Runtime, w io.Writer, _ string, _ command.ValidatedArgs) error {
			if _, err := io.WriteString(w, "before-panic\n"); err != nil {
				return err
			}
			panic(secret)
		})

		device := newRelayDevice(t)
		daemon := device.daemon()
		daemon.Stream = testStreamDispatcher(device.dispatcher)
		pool := newShortGracePool(t)
		hub, _ := relayHubSession(t, relayAdminGrant(t), daemon, pool)
		eventsCh, _ := startRelayEventCollector(t, hub, nil)

		contained := func() uint64 {
			count, declared := relayPanics().guard.Panics(taskRelayCommand)
			require.True(t, declared)
			return count
		}
		before := contained()
		got := askRelay(t.Context(), hub, monitorRelayAsk(1, prefix))
		require.NoError(t, got.err)

		var sawBefore bool
		var terminal fleet.RelayEvent
		for {
			select {
			case ev := <-eventsCh:
				if ev.Text == "before-panic\n" {
					sawBefore = true
				}
				if ev.End != fleet.RelayEndUnspecified {
					terminal = ev
					goto panickedDone
				}
			case <-time.After(holdWait):
				t.Fatal("timed out waiting for panic terminal monitor event")
			}
		}
	panickedDone:
		assert.True(t, sawBefore)
		assert.Equal(t, fleet.RelayEndFailed, terminal.End)
		assert.Contains(t, terminal.Detail, "the command failed inside Ze on this device")
		assert.NotContains(t, terminal.Detail, secret)
		require.Eventually(t, func() bool { return contained() == before+1 }, holdWait, waitPingInterval)
		awaitReleased(t, pool)
		assert.Equal(t, relayed{records: 1}, askRelay(t.Context(), hub, relayAsk(2, fleet.RelayClassRead, relayTestRead)))
	})

	// MUTATION: drop the Contain of control, or its Close: nothing ends the reader.
	t.Run("a panic of the control worker closes the connection", func(t *testing.T) {
		t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
		deviceEnd, hubEnd := net.Pipe()
		mc := rpc.NewMuxConn(rpc.NewConn(deviceEnd, deviceEnd))
		s := &relaySession{mc: mc, lineBound: holdWait, replies: make(chan relayReply, 1), done: make(chan struct{})}
		s.ctx, s.cancel = context.WithCancel(t.Context())
		defer s.cancel()
		s.replies <- relayReply{requestID: 1, stopped: &relayOperation{}} // it has no session, so its end panics
		go s.control()
		_, err := io.Copy(io.Discard, hubEnd)
		require.NoError(t, err, "the connection stayed open")
		<-s.done
	})
}

// pipeSession is a relay session over a connection that holds nothing: a line the
// hub does not read stays in the write of the device.
type pipeSession struct {
	mc     *rpc.MuxConn
	hub    net.Conn
	cancel context.CancelFunc // ends the context of the client
	stop   func()             // ends the session, and MUST be called once
}

func newPipeSession(t *testing.T, daemon RelayDaemon, pool *RelayPool, lineBound time.Duration) *pipeSession {
	t.Helper()
	deviceEnd, hubEnd := net.Pipe()
	t.Cleanup(func() { hubEnd.Close() }) //nolint:errcheck // the test is over
	require.NoError(t, hubEnd.SetDeadline(time.Now().Add(holdWait)))
	s := &pipeSession{mc: rpc.NewMuxConn(rpc.NewConn(deviceEnd, deviceEnd)), hub: hubEnd}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	s.cancel = cancel
	stop, err := startRelaySession(ctx, s.mc, &ClientConfig{
		Name: relayTestDevice, RelayGrant: relayAdminGrant(t), Relay: daemon, RelayPool: pool, pingTimeout: lineBound,
	}, "192.0.2.60:1791")
	require.NoError(t, err)
	s.stop = stop
	return s
}

// send writes one request and reads nothing.
func (s *pipeSession) send(t *testing.T, requestID uint64, verb string, payload any) error {
	t.Helper()
	params, err := json.Marshal(payload)
	require.NoError(t, err)
	_, err = s.hub.Write(append(rpc.FormatRequest(requestID, verb, params), '\n'))
	return err
}

// requireStop ends the session, and fails when that takes as long as holdWait.
func (s *pipeSession) requireStop(t *testing.T) {
	t.Helper()
	stopped := make(chan struct{})
	go func() { s.stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(holdWait):
		t.Fatal("the session waits for a hub that reads nothing, or for a command that does not stop")
	}
}

// answerFromEveryWriter makes each writer of a session answer at once: a command in
// every slot, with the request numbers from 1, and a cancel, whose request has the
// next number.
func (s *pipeSession) answerFromEveryWriter(t *testing.T, device *slowDevice) {
	t.Helper()
	for id := range uint64(relaySlots) {
		require.NoError(t, s.send(t, id+1, fleet.VerbRelayCommand, relayAsk(id+1, fleet.RelayClassRead, relayTestSlow)))
	}
	device.awaitSlowCommands(t, relaySlots)
	device.release()
	require.NoError(t, s.send(t, relaySlots+1, fleet.VerbRelayCancel, fleet.RelayCancelRequest{ID: 77}))
}

// TestRelaySlowHub covers a hub that takes the lines of several commands slowly.
//
// VALIDATES: spec-fleet-9 AC-20 -- the bound of a line is for the hub to take that
// line, and not for the lines before it.
// PREVENTS: a slow link that works and loses its connection, because the last of
// several answers waited for the others.
func TestRelaySlowHub(t *testing.T) {
	// The hub takes a line in a quarter of the bound, so a loaded machine has the
	// other three quarters. Five writers wait for more than one bound together.
	const bound = 1600 * time.Millisecond

	// MUTATION: take relaySession.line after the bound starts in send, or drop it.
	t.Run("every line arrives and the connection stays open", func(t *testing.T) {
		device := newSlowDevice(t)
		s := newPipeSession(t, device.daemon(), newTestRelayPool(t), bound)
		require.NoError(t, s.hub.SetDeadline(time.Now().Add(6*holdWait)))
		s.answerFromEveryWriter(t, device)

		lines := bufio.NewReader(s.hub)
		got := make(map[string]int)
		for line := range 3*relaySlots + 1 { // a command answers a head, a record and an end
			if line <= relaySlots {
				time.Sleep(bound / 4) // sleep(load-model): pace the slow hub reader at one quarter of the write bound
			}
			text, err := lines.ReadString('\n')
			require.NoError(t, err, "the connection closed after %d lines", line)
			number, _, _ := strings.Cut(text, " ")
			got[number]++
		}
		assert.Equal(t, map[string]int{"#1": 3, "#2": 3, "#3": 3, "#4": 3, "#5": 1}, got)

		require.NoError(t, s.send(t, 6, fleet.VerbRelayCancel, fleet.RelayCancelRequest{ID: 77}))
		text, err := lines.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "#6 ok\n", text, "the session goes on")
		s.requireStop(t)
	})

	// MUTATION: take relaySession.line in stop before the Close of the connection.
	t.Run("the session ends while lines wait", func(t *testing.T) {
		device := newSlowDevice(t)
		pool := newShortGracePool(t)
		s := newPipeSession(t, device.daemon(), pool, time.Minute)
		s.answerFromEveryWriter(t, device)
		_, err := io.ReadFull(s.hub, make([]byte, 1)) // a write is under way
		require.NoError(t, err)
		s.requireStop(t)
		go pool.Close()
		select {
		case <-pool.drained:
		case <-time.After(holdWait):
			t.Fatal("a line still waits after the session ended")
		}
	})
}

// TestRelayHubReadsNothing covers a hub that sends and does not read.
//
// VALIDATES: spec-fleet-9 AC-20 -- the end of a session, and a daemon that stops,
// wait a bounded time. A line the hub does not take ends the connection. While the
// client ends, only a line that was cut does that, so the acknowledgement of a
// configuration arrives, and it never follows a part of another line.
// PREVENTS: a hub that holds the connection, and with it the configuration and the
// ping, by reading nothing.
func TestRelayHubReadsNothing(t *testing.T) {
	unreadable := relayAsk(0, fleet.RelayClassRead, relayTestRead) // no number, so the device refuses it
	minute := time.Minute                                          // a bound that no test waits for

	// MUTATION: join control before the Close of the connection in stop. Wait for
	// running without the grace in awaitOperations.
	t.Run("the session ends", func(t *testing.T) {
		device := newSlowDevice(t)
		pool := newShortGracePool(t)
		s := newPipeSession(t, device.daemon(), pool, minute)
		require.NoError(t, s.send(t, 1, fleet.VerbRelayCommand, relayAsk(1, fleet.RelayClassRead, relayTestSlow)))
		device.awaitSlowCommands(t, 1)
		require.NoError(t, s.send(t, 2, fleet.VerbRelayCommand, unreadable))
		s.requireStop(t)
		assert.Equal(t, 1, pool.Held())
	})

	// MUTATION: block in queue instead of the error: the reader waits, and so does
	// the write of the hub.
	t.Run("too many refusals wait", func(t *testing.T) {
		s := newPipeSession(t, newRelayDevice(t).daemon(), newTestRelayPool(t), minute)
		sent := 0
		var err error
		for err == nil {
			require.LessOrEqual(t, sent, 2*relayReplyQueue, "the device takes refusals without a limit")
			if err = s.send(t, uint64(sent)+1, fleet.VerbRelayCommand, unreadable); err == nil {
				sent++
			}
		}
		require.ErrorIs(t, err, io.ErrClosedPipe)
		assert.Greater(t, sent, relayReplyQueue, "the connection ended before the queue was full")
		s.requireStop(t)
	})

	// MUTATION: write under s.ctx with no lineBound in send: the write then has the 30
	// seconds of rpc.Conn. The Close of notSent has its own case below, because
	// rpc.Conn closes after this write too.
	t.Run("a line the hub does not take ends the connection", func(t *testing.T) {
		s := newPipeSession(t, newRelayDevice(t).daemon(), newTestRelayPool(t), relayTestGrace)
		require.NoError(t, s.send(t, 1, fleet.VerbRelayCommand, unreadable))
		select {
		case _, open := <-s.mc.Requests():
			assert.False(t, open)
		case <-time.After(holdWait):
			t.Fatal("the connection stays open")
		}
		s.requireStop(t)
	})

	// MUTATION: drop the writeInterruptGrace floor in armWriteCancellation (pkg/plugin/rpc):
	// the refusal is cut at its bound, and the connection closes.
	t.Run("the end of the client does not cut an acknowledgement", func(t *testing.T) {
		s := newPipeSession(t, newRelayDevice(t).daemon(), newTestRelayPool(t), relayTestGrace/2)
		require.NoError(t, s.send(t, 1, fleet.VerbRelayCommand, unreadable))
		first := make([]byte, 1)
		_, err := io.ReadFull(s.hub, first) // the write of the refusal is under way
		require.NoError(t, err)
		s.cancel()
		acknowledged := make(chan error, 1)
		go func() { acknowledged <- s.mc.SendOK(context.Background(), 99) }()
		time.Sleep(relayTestGrace) // sleep(timeout-under-test): exceed the line write bound while staying within writeInterruptGrace

		lines := bufio.NewReader(s.hub)
		rest, err := lines.ReadString('\n')
		require.NoError(t, err)
		head := string(rpc.AppendAnswerHead(nil, 1, rpc.AnswerTypeDocument, "", nil)) + "\n"
		assert.Equal(t, head, string(first)+rest, "the line that was under way arrives whole")
		line, err := lines.ReadString('\n')
		require.NoError(t, err)
		assert.Equal(t, "#99 ok\n", line)
		require.NoError(t, <-acknowledged)
		s.requireStop(t)
	})

	// MUTATION: drop the abortRequestStream call of finishWrite (pkg/plugin/rpc): the
	// connection stays open after the cut, because notSent closes nothing for a session
	// that ended.
	t.Run("nothing follows a line that was cut", func(t *testing.T) {
		s := newPipeSession(t, newRelayDevice(t).daemon(), newTestRelayPool(t), relayTestGrace)
		require.NoError(t, s.send(t, 1, fleet.VerbRelayCommand, unreadable))
		_, err := io.ReadFull(s.hub, make([]byte, 1)) // the hub takes this much of the refusal
		require.NoError(t, err)
		s.cancel()
		select {
		case <-s.mc.Done():
		case <-time.After(holdWait):
			t.Fatal("the connection stays open after a line that was cut")
		}
		require.ErrorIs(t, s.mc.SendOK(context.Background(), 99), io.ErrClosedPipe)
		after, err := io.ReadAll(s.hub)
		require.NoError(t, err)
		assert.Empty(t, string(after))
		s.requireStop(t)
	})

	// MUTATION: drop the check of s.ctx in notSent: "the client ends" finds a closed
	// connection. Drop the Close of notSent: "the client goes on" stays open.
	for name, ends := range map[string]bool{"the client ends": true, "the client goes on": false} {
		t.Run("a refusal waits past its bound behind another write, "+name, func(t *testing.T) {
			judged := make(chan struct{}, 2)
			daemon := newRelayDevice(t).daemon()
			daemon.Audit = func() audit.Recorder { judged <- struct{}{}; return nil } // called just before each refusal is written
			s := newPipeSession(t, daemon, newTestRelayPool(t), relayTestGrace)
			sent := make(chan error, 1)
			go func() { sent <- s.mc.SendOK(context.Background(), 98) }()
			first := make([]byte, 1)
			_, err := io.ReadFull(s.hub, first) // the write of 98 is under way
			require.NoError(t, err)
			require.NoError(t, s.send(t, 1, fleet.VerbRelayCommand, unreadable))
			require.NoError(t, s.send(t, 2, fleet.VerbRelayCommand, unreadable))
			<-judged
			time.Sleep(4 * relayTestGrace) // sleep(timeout-under-test): let the first refusal write bound expire while blocked behind message 98
			if ends {
				s.cancel()
			}

			lines := bufio.NewReader(s.hub)
			rest, err := lines.ReadString('\n')
			require.NoError(t, err)
			assert.Equal(t, "#98 ok\n", string(first)+rest)
			require.NoError(t, <-sent)
			if !ends {
				after, err := io.ReadAll(lines)
				require.NoError(t, err, "the connection stays open")
				assert.Empty(t, string(after))
				s.requireStop(t)
				return
			}
			<-judged // the control worker is done with the first refusal
			acknowledged := make(chan error, 1)
			go func() { acknowledged <- s.mc.SendOK(context.Background(), 99) }()
			line, err := lines.ReadString('\n')
			require.NoError(t, err)
			assert.Equal(t, "#99 ok\n", line)
			require.NoError(t, <-acknowledged)
			s.requireStop(t)
		})
	}

	// MUTATION: wait for drained with no grace in Close. Answer nil from Close
	// before the wait: Close returns while a command that stops still runs.
	t.Run("the daemon stops and returns its store", func(t *testing.T) {
		store, err := storage.Create(t.TempDir())
		require.NoError(t, err)
		device := newRelayDevice(t)
		entered, held, late := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		device.serve(t, "show relaystore", func(context.Context) (*plugin.Response, error) {
			close(entered)
			<-held
			late <- store.WriteFile("late.conf", nil, 0)
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{}), nil
		})
		pool := newShortGracePool(t)
		s := newPipeSession(t, device.daemon(), pool, minute)
		require.NoError(t, s.send(t, 1, fleet.VerbRelayCommand, relayAsk(1, fleet.RelayClassRead, "show relaystore")))
		<-entered
		s.requireStop(t)
		closed := make(chan struct{})
		go func() { pool.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(holdWait):
			t.Fatal("the daemon waits for a command that does not stop")
		}
		accepted, _ := pool.submit(&relayOperation{})
		assert.False(t, accepted, "a stopped daemon takes a command")
		require.NoError(t, store.Close())
		close(held)
		require.ErrorIs(t, <-late, fs.ErrClosed)
	})

	// MUTATION: skip hold/reportHeld in abandon when waitsForHub() was true and
	// the worker hangs after writeLine returns.
	t.Run("a worker hanging after writeLine unblocks is still held and reported", func(t *testing.T) {
		device := newRelayDevice(t)
		entered, releaseComplete := make(chan struct{}), make(chan struct{})
		device.serve(t, "show relayposthang", func(context.Context) (*plugin.Response, error) {
			resp := plugin.NewResponse(plugin.StatusDone, plugin.Map{})
			resp.OnTransportComplete(func() {
				close(entered)
				<-releaseComplete
			})
			return resp, nil
		})
		pool := newShortGracePool(t)
		s := newPipeSession(t, device.daemon(), pool, minute)
		require.NoError(t, s.send(t, 1, fleet.VerbRelayCommand, relayAsk(1, fleet.RelayClassRead, "show relayposthang")))
		// Reading 1 byte proves writeLine started on the pipe before stop runs.
		_, err := io.ReadFull(s.hub, make([]byte, 1))
		require.NoError(t, err)
		s.requireStop(t)
		<-entered
		assert.Equal(t, 1, pool.Held())
		close(releaseComplete)
		awaitReleased(t, pool)
	})

	// MUTATION: skip hold/reportHeld in abandon when waitsForHub() was true.
	t.Run("abandon holds when waitsForHub was true and worker has not left", func(t *testing.T) {
		pool := newTestRelayPool(t)
		s := &relaySession{pool: pool}
		s.ctx, s.cancel = context.WithCancel(t.Context())
		defer s.cancel()
		op := &relayOperation{session: s, named: "show relaywaits"}
		op.ctx, op.cancel = context.WithCancelCause(s.ctx)
		op.cancel(errRelayCanceled)
		op.mu.Lock()
		op.writing = true
		op.mu.Unlock()
		// Cancel session ctx so abandon does not write to nil mc, exercising the
		// post-abandon hold/report fallback when left == false.
		s.cancel()
		op.abandon()
		assert.Equal(t, 1, pool.Held())
		pool.release(op)
		assert.Zero(t, pool.Held())
	})
}

// VALIDATES: RelayPool.reportHeld checks HungReported rather than ExpiredLimit so
// a builtin that returns within the dispatcher's grace and hangs afterward is
// still reported.
func TestRelayPoolReportsPostReturnHungBuiltin(t *testing.T) {
	pool := newTestRelayPool(t)
	op := &relayOperation{named: "show postreturn"}
	before := hungReports("show postreturn")
	pool.reportHeld(op)
	assert.Equal(t, before+1, hungReports("show postreturn"))
}
