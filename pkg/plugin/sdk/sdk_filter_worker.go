// Design: docs/architecture/api/process-protocol.md -- the filter worker of a plugin in its own process.
// Overview: sdk.go -- Run starts the worker before ready and joins it before it returns.
// Related: sdk_callbacks.go -- OnFilter registers the evaluator, answerFilterBatch runs it on one batch.
// Related: sdk_read_snapshot.go -- the lifecycle shared by the independent workers.

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// filterQueueDepth is the number of filter-update exchanges that may wait
	// behind the one the worker answers. The engine has one exchange in flight
	// per connection, so a second one waits only after an earlier one passed
	// rpc.FilterUpdateTimeout.
	filterQueueDepth = 16

	// codeFilterFailing is the doctor code of a filter whose on-error setting
	// decides a route, which is what a dropped question comes to.
	codeFilterFailing = "doctor-bgp-filter-failing"
)

// filterWorker answers the filter questions of a plugin in its own process,
// beside the event loop: a handler that waits for Ze to send a route would
// otherwise wait for the answer of its own filter. The connection's reader
// queues each filter-update exchange here, and run answers one at a time, in
// the order they came. An event that the engine waited for has therefore been
// handled before any question sent after that wait.
//
// It is one long-lived goroutine per connection. Safe for concurrent use.
type filterWorker struct {
	plugin    *Plugin
	eval      FilterEvaluator
	requests  chan *rpc.Request
	done      chan struct{}
	failure   atomic.Pointer[error]
	admission sync.Mutex // guards stopped, and orders it with the queue
	stopped   bool
}

// admitWire queues one filter-update exchange. It never blocks on the worker,
// and it always returns nil, because an error closes the connection: a
// question that finds no room is dropped with a warning, and the engine applies
// the filter's on-error when rpc.FilterUpdateTimeout ends. The warning is
// written on the reader's goroutine. The engine's own time limit bounds it to
// one for each rpc.FilterUpdateTimeout.
func (w *filterWorker) admitWire(request *rpc.Request) error {
	w.admission.Lock()
	defer w.admission.Unlock()
	if w.stopped {
		return nil
	}
	select {
	case w.requests <- request:
	default:
		slogutil.Logger("plugin.sdk").Warn("filter question dropped: the plugin's filter has not returned and no more questions fit behind it, "+
			"so the on-error setting of the filter decides these routes; find what the filter waits for, and restart the plugin if it never returns",
			"plugin", w.plugin.name, "waiting", filterQueueDepth, "request-id", request.ID,
			"code", codeFilterFailing, "fix", "ze show system goroutines | limit plugin "+w.plugin.name)
	}
	return nil
}

// run answers the queued exchanges until ctx or the connection ends, or the
// filter panics.
func (w *filterWorker) run(ctx context.Context, transportDone <-chan struct{}) {
	runReadSnapshotWorker[*rpc.Request, json.RawMessage, json.RawMessage](
		ctx, transportDone, w.requests, w.done, w, w.fail,
	)
}

// fail records why the plugin must end and closes its connection. Run returns
// the recorded error.
func (w *filterWorker) fail(err error) { failReadSnapshotWorker(w.plugin, &w.failure, err) }

// decode passes the batch on as it came: answerFilterBatch reads it.
func (w *filterWorker) decode(request *rpc.Request) (json.RawMessage, error) {
	return request.Params, nil
}

// serve asks the evaluator about each route of one batch. A panic in the
// evaluator ends the plugin, because what the filter left behind is unknown.
func (w *filterWorker) serve(_ context.Context, batch json.RawMessage) (output *json.RawMessage, err error, panicked bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			output, err, panicked = nil, w.panicError(recovered, debug.Stack()), true
		}
	}()
	verdicts, err := answerFilterBatch(w.eval, batch)
	if err != nil {
		return nil, err, false
	}
	return &verdicts, nil, false
}

// panicError logs a recovered evaluator panic, writes its crash record, and
// answers the error Run returns.
func (w *filterWorker) panicError(recovered any, stack []byte) error {
	origin := "plugin-sdk filter"
	if w.plugin.name != "" {
		origin += ", plugin " + w.plugin.name
	}
	crashAttr := recordRecoveredCrashAttr(origin, recovered, stack)
	slogutil.Logger("plugin.sdk").Error("filter panicked, so the plugin stops",
		"plugin", w.plugin.name,
		"panic", recovered,
		"stack", string(stack),
		"code", report.CodeInternalDefect,
		crashAttr,
	)
	return fmt.Errorf("plugin %s: filter panic: %v", w.plugin.name, recovered)
}

// answer writes the verdicts of one exchange, or the error that failed it. The
// write ends with ctx, so a stop never waits for an engine that does not read,
// and with rpc.FilterUpdateTimeout, after which the engine takes no answer. An
// answer that was still waiting for the connection then is dropped with a warning,
// because the connection is good. A write that fails on a live connection ends the
// plugin, as a failed reply of the event loop does.
func (w *filterWorker) answer(ctx context.Context, request *rpc.Request, output *json.RawMessage, answerErr error) {
	writeCtx, cancel := context.WithTimeout(ctx, rpc.FilterUpdateTimeout)
	defer cancel()
	var err error
	if answerErr != nil {
		err = w.plugin.sendCallbackError(writeCtx, request.ID, answerErr.Error())
	} else {
		err = w.plugin.sendCallbackResult(writeCtx, request.ID, output)
	}
	if err == nil {
		return
	}
	if ctx.Err() != nil {
		return // The plugin stops: the question fails with the connection.
	}
	if _, unsent := errors.AsType[*rpc.NotSentError](err); unsent {
		slogutil.Logger("plugin.sdk").Warn("filter answer dropped: other messages held the connection until Ze stopped waiting for this answer, "+
			"so the on-error setting of the filter decides these routes; the plugin goes on",
			"plugin", w.plugin.name, "request-id", request.ID, "error", err,
			"code", codeFilterFailing, "fix", "ze show system goroutines | limit plugin "+w.plugin.name)
		return
	}
	if isConnectionClosed(err) {
		return // The event loop reads the same end and returns.
	}
	if errors.Is(err, rpc.ErrMuxConnClosed) {
		return // The same end, as MuxConn names it.
	}
	w.fail(fmt.Errorf("send filter-update answer: %w", err))
}

// refuse leaves the question unanswered: it fails with the connection.
func (w *filterWorker) refuse(*rpc.Request) {}

func (w *filterWorker) stopAdmission() {
	w.admission.Lock()
	w.stopped = true
	w.admission.Unlock()
}

func (w *filterWorker) refuseQueued() {
	for {
		select {
		case request := <-w.requests:
			w.refuse(request)
		default:
			return
		}
	}
}

// startFilterWorker starts the filter worker of a plugin that runs in its own
// process and registered a filter. Any other plugin starts none: Ze calls the
// evaluator of an internal plugin through its DirectBridge slot
// (activateBridge). The caller MUST run the returned stop: it ends admission,
// then cancels and joins the worker.
func (p *Plugin) startFilterWorker(ctx context.Context) (func() error, error) {
	p.mu.Lock()
	eval := p.onFilter
	p.mu.Unlock()
	noWorker := func() error { return nil }
	// refuse-by-default: guards FilterEvaluator -- a plugin that registered no filter is asked nothing, and answerFilterBatch is never reached
	if eval == nil {
		return noWorker, nil
	}
	if p.bridge != nil {
		return noWorker, nil
	}
	w := &filterWorker{
		plugin:   p,
		eval:     eval,
		requests: make(chan *rpc.Request, filterQueueDepth),
		done:     make(chan struct{}),
	}
	return p.startReadSnapshotWorker(ctx, callbackFilterUpdate, w, w.done, &w.failure, func() {})
}
