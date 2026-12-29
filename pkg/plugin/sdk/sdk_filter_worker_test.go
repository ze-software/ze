// Design: docs/architecture/api/process-protocol.md -- the filter worker of a plugin in its own process.
// Related: sdk_filter_worker.go -- filterWorker, startFilterWorker
// Related: sdk_runtime_inspect_test.go -- the same held event loop, for runtime-inspect

package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// filterTestTimeout bounds a whole test. It is above rpc.FilterUpdateTimeout,
// so a question that nobody answers fails with its own error.
const filterTestTimeout = 4 * rpc.FilterUpdateTimeout

// sentQuestionConn reports each filter question the plugin's reader has taken
// off the pipe. net.Pipe returns from Write once the other end read every byte,
// and one goroutine reads there, so questions reported in turn arrive in turn.
type sentQuestionConn struct {
	net.Conn
	sent chan struct{}
}

func (c *sentQuestionConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	if err == nil && bytes.Contains(b, []byte(callbackFilterUpdate)) {
		c.sent <- struct{}{}
	}
	return n, err
}

// filterAnswer is what one question came to.
type filterAnswer struct {
	action rpc.FilterAction
	err    error
}

// filterEngine is the engine's end of a plugin that runs its real Run.
type filterEngine struct {
	mux    *rpc.MuxConn
	conn   *ipc.PluginConn
	sent   chan struct{}
	runErr chan error
}

// startFilterPlugin runs a plugin named name on a connection with no
// DirectBridge, as a plugin in its own process has, through all five stages.
// The caller MUST have a filter that returns once ctx ends.
func startFilterPlugin(t *testing.T, ctx context.Context, name string, install func(*Plugin)) *filterEngine {
	t.Helper()
	pluginEnd, engineEnd := net.Pipe()
	sent := make(chan struct{}, 4*filterQueueDepth)
	engineConn := &sentQuestionConn{Conn: engineEnd, sent: sent}
	mux := rpc.NewMuxConn(rpc.NewConn(engineConn, engineConn))
	t.Cleanup(func() {
		mux.Close()       //nolint:errcheck // test cleanup
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})

	p := NewWithConn(name, pluginEnd)
	install(p)
	engine := &filterEngine{mux: mux, conn: ipc.NewMuxPluginConn(mux), sent: sent, runErr: make(chan error, 1)}
	go func() {
		engine.runErr <- p.Run(ctx, &Registration{Filters: []FilterDecl{
			{Name: "held", Direction: FilterExport, OnError: rpc.OnErrorReject},
		}})
	}()
	completeStartup(t, ctx, &engineSide{mux: mux})
	return engine
}

// ask sends one question for filter and returns once the plugin's reader took
// it. The answer comes on the channel, or the error of a question that got none.
func (e *filterEngine) ask(t *testing.T, ctx context.Context, filter string) <-chan filterAnswer {
	t.Helper()
	answered := make(chan filterAnswer, 1)
	go func() {
		raw, err := e.mux.CallRPC(ctx, callbackFilterUpdate, rpc.FilterUpdateBatchInput{Routes: []rpc.FilterUpdateInput{
			{Filter: filter, Direction: "export", Peer: "192.0.2.1", PeerAS: 65001},
		}})
		if err != nil {
			answered <- filterAnswer{err: err}
			return
		}
		var output rpc.FilterUpdateBatchOutput
		if err := json.Unmarshal(raw, &output); err != nil {
			answered <- filterAnswer{err: err}
			return
		}
		if len(output.Verdicts) != 1 {
			answered <- filterAnswer{err: fmt.Errorf("%d verdicts for one route", len(output.Verdicts))}
			return
		}
		answered <- filterAnswer{action: output.Verdicts[0].Action}
	}()
	select {
	case <-e.sent:
	case <-ctx.Done():
		t.Fatalf("the plugin's reader never took the question %q", filter)
	}
	return answered
}

func awaitAccept(t *testing.T, ctx context.Context, what string, answered <-chan filterAnswer) {
	t.Helper()
	select {
	case got := <-answered:
		require.NoError(t, got.err, what)
		require.Equal(t, rpc.FilterAccept, got.action, what)
	case <-ctx.Done():
		t.Fatalf("%s: no answer", what)
	}
}

func awaitSignal(t *testing.T, ctx context.Context, what string, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for %s", what)
	}
}

// TestFilterAnsweredWhileEventHandlerIsHeld holds a plugin's event handler
// until its own filter is asked, as bgp-gr's session DOWN handler is held until
// Ze has sent the stale routes through bgp-gr's own export filter. Only the
// question releases the handler, so a filter that waits for the event loop is
// never asked and the exchange reaches rpc.FilterUpdateTimeout.
//
// VALIDATES: D26 -- a plugin in its own process answers a filter question
// beside its event handlers.
// PREVENTS: a handler that waits for Ze to send a route waiting for its own filter.
func TestFilterAnsweredWhileEventHandlerIsHeld(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), filterTestTimeout)
	defer cancel()

	entered, asked := make(chan struct{}), make(chan struct{})
	var returned, heldWhenAsked atomic.Bool
	engine := startFilterPlugin(t, ctx, "filter-held", func(p *Plugin) {
		p.OnEvent(func(string) error {
			defer returned.Store(true)
			close(entered)
			select {
			case <-asked:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		p.OnFilter(func(*FilterRoute) (*FilterUpdateOutput, error) {
			heldWhenAsked.Store(!returned.Load())
			close(asked)
			return &FilterUpdateOutput{Action: rpc.FilterAccept}, nil
		})
	})

	eventAck := make(chan error, 1)
	go func() { eventAck <- engine.conn.SendDeliverEvent(ctx, `{"type":"bgp"}`) }()
	awaitSignal(t, ctx, "the event handler to start", entered)

	verdict, err := engine.conn.SendFilterUpdate(ctx, &rpc.FilterUpdateInput{
		Filter: "held", Direction: "export", Peer: "192.0.2.1", PeerAS: 65001,
	})
	require.NoError(t, err, "the filter must answer while the event handler is held")
	require.Equal(t, rpc.FilterAccept, verdict.Action)
	require.True(t, heldWhenAsked.Load(), "the event handler had returned before the filter was asked")
	require.NoError(t, <-eventAck, "the event is acknowledged once its handler returned")

	shutdownPlugin(t, ctx, &engineSide{mux: engine.mux}, engine.runErr)
}

// TestFilterWorkerKeepsQuestionOrder asks questions in turn and reads what each
// one saw.
//
// VALIDATES: AC-32 (f) -- questions are answered one at a time in the order Ze
// sent them, and each sees the configuration and the OPEN that Ze had
// acknowledged before it.
// PREVENTS: a verdict taken from a session state the engine already replaced.
func TestFilterWorkerKeepsQuestionOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), filterTestTimeout)
	defer cancel()

	var (
		configured, opens, running atomic.Int64
		mu                         sync.Mutex
		order                      []string
		seen                       = map[string]int64{}
		overlap, unconfigured      bool
	)
	gate, entered := make(chan struct{}), make(chan struct{})
	engine := startFilterPlugin(t, ctx, "filter-order", func(p *Plugin) {
		p.OnConfigure(func([]ConfigSection) error {
			configured.Add(1)
			return nil
		})
		p.OnValidateOpen(func(*ValidateOpenInput) *ValidateOpenOutput {
			opens.Add(1)
			return &ValidateOpenOutput{Accept: true}
		})
		p.OnFilter(func(route *FilterRoute) (*FilterUpdateOutput, error) {
			first := running.Add(1) == 1
			defer running.Add(-1)
			mu.Lock()
			overlap = overlap || !first
			unconfigured = unconfigured || configured.Load() == 0
			order = append(order, route.Filter())
			seen[route.Filter()] = opens.Load()
			mu.Unlock()
			if route.Filter() == "gate" {
				close(entered)
				select {
				case <-gate:
				case <-ctx.Done():
				}
			}
			return &FilterUpdateOutput{Action: rpc.FilterAccept}, nil
		})
	})

	var want []string
	open := func() {
		out, err := engine.conn.SendValidateOpen(ctx, &rpc.ValidateOpenInput{Peer: "192.0.2.1"})
		require.NoError(t, err)
		require.True(t, out.Accept)
	}
	for i := int64(1); i <= 5; i++ {
		open()
		name := fmt.Sprintf("after-open-%d", i)
		want = append(want, name)
		awaitAccept(t, ctx, name, engine.ask(t, ctx, name))
		mu.Lock()
		got := seen[name]
		mu.Unlock()
		require.Equal(t, i, got, "%s must see every OPEN acknowledged before it", name)
	}

	// Fill the queue behind one held question: the order must be the order Ze
	// sent them in, and none may start beside another.
	want = append(want, "gate")
	answers := []<-chan filterAnswer{engine.ask(t, ctx, "gate")}
	awaitSignal(t, ctx, "the held question", entered)
	open()
	for i := range filterQueueDepth {
		name := fmt.Sprintf("queued-%d", i)
		want = append(want, name)
		answers = append(answers, engine.ask(t, ctx, name))
	}
	close(gate)
	for i, answered := range answers {
		awaitAccept(t, ctx, want[5+i], answered)
	}

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, want, order)
	require.False(t, overlap, "two questions were judged at once")
	require.False(t, unconfigured, "a question was judged before the configuration")
	require.Equal(t, int64(6), seen["queued-0"], "a queued question must see the OPEN acknowledged before it was sent")
	shutdownPlugin(t, ctx, &engineSide{mux: engine.mux}, engine.runErr)
}

// droppedQuestionWarnings answers the warnings the SDK logged for questions
// that plugin's filter worker dropped.
func droppedQuestionWarnings(t *testing.T, plugin string) []map[string]any {
	t.Helper()
	entries, err := slogutil.GlobalLogRing().Snapshot(0, testLogLevelWarn, "plugin.sdk")
	require.NoError(t, err)
	var dropped []map[string]any
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Message, "filter question dropped") {
			continue
		}
		attributes, err := entry.Attributes()
		require.NoError(t, err)
		if attributes["plugin"] == plugin {
			dropped = append(dropped, attributes)
		}
	}
	return dropped
}

// TestFilterWorkerFullQueueKeepsConnection holds the filter, fills the queue
// behind it and sends one question more.
//
// VALIDATES: AC-32 (d) -- the question past the 16 that wait is dropped with a
// warning, the connection stays open, and the plugin goes on answering events
// and questions.
// PREVENTS: a filter that returns late costing the plugin its connection.
func TestFilterWorkerFullQueueKeepsConnection(t *testing.T) {
	const name = "filter-full-queue"
	ctx, cancel := context.WithTimeout(t.Context(), filterTestTimeout)
	defer cancel()

	gate, entered := make(chan struct{}), make(chan struct{})
	var judged sync.Map
	engine := startFilterPlugin(t, ctx, name, func(p *Plugin) {
		p.OnEvent(func(string) error { return nil })
		p.OnFilter(func(route *FilterRoute) (*FilterUpdateOutput, error) {
			judged.Store(route.Filter(), true)
			if route.Filter() == "gate" {
				close(entered)
				select {
				case <-gate:
				case <-ctx.Done():
				}
			}
			return &FilterUpdateOutput{Action: rpc.FilterAccept}, nil
		})
	})

	answers := []<-chan filterAnswer{engine.ask(t, ctx, "gate")}
	awaitSignal(t, ctx, "the held question", entered)
	for i := range filterQueueDepth {
		answers = append(answers, engine.ask(t, ctx, fmt.Sprintf("queued-%d", i)))
	}
	// The reader admits a question before it reads the next line, so an
	// answered event proves that every question before it was dealt with.
	require.NoError(t, engine.conn.SendDeliverEvent(ctx, `{"type":"bgp"}`))
	require.Empty(t, droppedQuestionWarnings(t, name), "sixteen questions fit behind the one being judged")

	dropped := engine.ask(t, ctx, "dropped")
	require.NoError(t, engine.conn.SendDeliverEvent(ctx, `{"type":"bgp"}`), "the connection must survive a dropped question")
	warnings := droppedQuestionWarnings(t, name)
	require.Len(t, warnings, 1)
	require.Equal(t, codeFilterFailing, warnings[0]["code"])
	require.Contains(t, warnings[0]["fix"], name)

	close(gate)
	for i, answered := range answers {
		awaitAccept(t, ctx, fmt.Sprintf("question %d", i), answered)
	}
	awaitAccept(t, ctx, "a question after the drop", engine.ask(t, ctx, "after"))
	_, asked := judged.Load("dropped")
	require.False(t, asked, "the dropped question was judged")
	select {
	case got := <-dropped:
		t.Fatalf("the dropped question was answered: action %v, error %v", got.action, got.err)
	default: // No answer: the engine's own time limit ends this question.
	}
	shutdownPlugin(t, ctx, &engineSide{mux: engine.mux}, engine.runErr)
}

// TestFilterWorkerStopsBeforeRunReturns covers the ends of the worker, and the
// plugins that never start one.
//
// VALIDATES: AC-32 (e) -- a plugin that stops while a question is judged ends
// its worker before Run returns; a filter that panics ends the plugin with that
// panic as its error; a plugin without a filter, and an internal one, start no
// worker.
// PREVENTS: a filter running in a plugin whose Run has returned.
func TestFilterWorkerStopsBeforeRunReturns(t *testing.T) {
	t.Run("stop-during-a-question", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), filterTestTimeout)
		defer cancel()

		entered, release := make(chan struct{}), make(chan struct{})
		var finished atomic.Bool
		engine := startFilterPlugin(t, ctx, "filter-stop", func(p *Plugin) {
			p.OnFilter(func(*FilterRoute) (*FilterUpdateOutput, error) {
				defer finished.Store(true)
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
				}
				return &FilterUpdateOutput{Action: rpc.FilterAccept}, nil
			})
		})
		engine.ask(t, ctx, "held")
		awaitSignal(t, ctx, "the held question", entered)
		require.NoError(t, callAndExpectOK(ctx, engine.mux, "ze-plugin-callback:bye", map[string]string{"reason": "done"}))

		// A Run that joins its worker cannot return here, however long the
		// wait. The wait only gives a Run that does not join time to show it.
		select {
		case err := <-engine.runErr:
			t.Fatalf("Run returned (%v) while the filter was judging a route", err)
		case <-time.After(100 * time.Millisecond):
		}
		close(release)
		select {
		case err := <-engine.runErr:
			require.NoError(t, err)
		case <-ctx.Done():
			t.Fatal("Run did not return after the filter did")
		}
		require.True(t, finished.Load())
	})

	t.Run("filter-panic", func(t *testing.T) {
		const panicValue = "filter-worker-sentinel-value"
		t.Cleanup(crashlog.SetCrashDirForTest(t.TempDir()))
		ctx, cancel := context.WithTimeout(t.Context(), filterTestTimeout)
		defer cancel()

		engine := startFilterPlugin(t, ctx, "filter-panic", func(p *Plugin) {
			p.OnFilter(func(*FilterRoute) (*FilterUpdateOutput, error) { panic(panicValue) })
		})
		answered := engine.ask(t, ctx, "held")
		select {
		case err := <-engine.runErr:
			require.ErrorContains(t, err, panicValue)
		case <-ctx.Done():
			t.Fatal("the plugin outlived the panic of its filter")
		}
		select {
		case got := <-answered:
			require.Error(t, got.err, "a filter that panicked has no verdict")
		case <-ctx.Done():
			t.Fatal("the question outlived the connection")
		}
		crashes := crashlog.ListCrashes()
		require.Len(t, crashes, 1)
		require.Equal(t, crashlog.KindRecovered, crashes[0].Kind)
		require.Contains(t, crashlog.ReadCrash(crashes[0].Name), panicValue)
	})

	// The connection takes one independent handler for each method, so a second
	// registration is refused exactly when a worker holds the first.
	unused := func(*rpc.Request) error { return errors.New("no question is sent here") }
	accept := func(*FilterRoute) (*FilterUpdateOutput, error) {
		return &FilterUpdateOutput{Action: rpc.FilterAccept}, nil
	}
	for _, tc := range []struct {
		name             string
		internal, filter bool
		worker           bool
	}{
		{name: "own-process-with-filter", filter: true, worker: true},
		{name: "own-process-without-filter"},
		{name: "internal-with-filter", internal: true, filter: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p *Plugin
			if tc.internal {
				p, _, _ = newBridgedTestPair(t)
			} else {
				p, _ = newTestPair(t)
			}
			if tc.filter {
				p.OnFilter(accept)
			}
			stop, err := p.startFilterWorker(t.Context())
			require.NoError(t, err)
			remove, err := p.engineMux.RegisterIndependentRequestHandler(callbackFilterUpdate, unused)
			if tc.worker {
				require.Error(t, err, "a filter in its own process must have a worker")
			} else {
				require.NoError(t, err, "this plugin must start no worker")
				remove()
			}
			require.NoError(t, stop())
			remove, err = p.engineMux.RegisterIndependentRequestHandler(callbackFilterUpdate, unused)
			require.NoError(t, err, "a stopped worker must take no more questions")
			remove()
		})
	}
}
