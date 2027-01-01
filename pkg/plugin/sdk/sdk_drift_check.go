// Design: docs/architecture/api/process-protocol.md -- a drift check beside the other callbacks
// Related: sdk_async_callback.go -- registered off-loop callback dispatch
// Related: sdk_callbacks.go -- OnDriftCheck, the registration that runs on the event loop

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DriftCheckHandler answers one drift check of subsystem. It only reads. It
// SHOULD return soon after ctx ends, because the stop of the plugin waits for it.
type DriftCheckHandler func(ctx context.Context, subsystem string) (rpc.DriftCheckOutput, error)

// OnConcurrentDriftCheck sets a drift check that runs beside the other callbacks
// of the plugin, for a check so long that a commit cannot wait for it. It takes
// the place of OnDriftCheck, and a nil fn removes it.
//
// A config callback can run, and a commit can be half applied, while fn reads. fn
// MUST be safe beside every other callback, and MUST report no drift for what such
// a callback changes meanwhile. A plugin that cannot promise that uses
// OnDriftCheck, which never runs beside another ordinary callback.
//
// fn runs for one request at a time. In a plugin that runs inside the daemon, it
// does not run for a request whose caller stopped waiting before its turn came.
// Run cancels ctx and waits for fn before it returns. The output of a check that
// outlasts ctx is discarded, and its caller gets an error.
// It MUST be called before Run. Safe for concurrent use.
func (p *Plugin) OnConcurrentDriftCheck(fn DriftCheckHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callbacks[callbackDriftCheck] = defaultDriftCheck
	if fn == nil {
		p.setAsyncCallback(callbackDriftCheck, nil)
		return
	}
	p.setAsyncCallback(callbackDriftCheck, func(ctx context.Context, abort func(error)) asyncCallbackWorker {
		worker := newDriftCheckWorker(p.name, fn, abort)
		workerCtx, cancel := context.WithCancel(ctx)
		go worker.run(workerCtx)
		return asyncCallbackWorker{admit: worker.admit, failure: worker.failure, stop: func() {
			cancel()
			<-worker.done
			worker.refuseQueued(errDriftCheckStopped)
		}}
	})
}

// driftCheckQueueDepth bounds the checks that wait. Each of the few callers in the
// daemon asks for one at a time, so a full queue means that a check hangs.
const driftCheckQueueDepth = 16

var errDriftCheckStopped = errors.New("the plugin stopped before the drift check ended")

type driftCheckRequest struct {
	params     json.RawMessage
	callerGone <-chan struct{} // nil when the transport cannot tell
	answer     asyncCallbackAnswer
}

// driftCheckWorker owns one bounded queue and one long-lived goroutine, so two
// checks never run together. Its factory MUST start run, and its stop adapter
// MUST cancel it and join done. Safe for concurrent use.
type driftCheckWorker struct {
	plugin   string
	handler  DriftCheckHandler
	abort    func(error)
	requests chan driftCheckRequest
	done     chan struct{}
	failed   chan error
}

func newDriftCheckWorker(plugin string, handler DriftCheckHandler, abort func(error)) *driftCheckWorker {
	return &driftCheckWorker{plugin: plugin, handler: handler, abort: abort,
		requests: make(chan driftCheckRequest, driftCheckQueueDepth),
		done:     make(chan struct{}), failed: make(chan error, 1)}
}

// admit queues one check, or refuses it when the queue is full. It never blocks
// the event loop.
func (w *driftCheckWorker) admit(params json.RawMessage, callerGone <-chan struct{}, answer asyncCallbackAnswer) error {
	select {
	case w.requests <- driftCheckRequest{params: params, callerGone: callerGone, answer: answer}:
		return nil
	default:
		return fmt.Errorf("plugin %s already has %d drift checks that wait; ask again when the running one ended",
			w.plugin, driftCheckQueueDepth)
	}
}

func (w *driftCheckWorker) failure() error {
	select {
	case err := <-w.failed:
		return err
	default:
		return nil
	}
}

// run serves checks until ctx ends or the handler panics, answers every queued
// one, and closes done.
func (w *driftCheckWorker) run(ctx context.Context) {
	defer close(w.done)
	for {
		select {
		case <-ctx.Done():
			w.refuseQueued(errDriftCheckStopped)
			return
		case request := <-w.requests:
			if panicked := w.serve(ctx, request); panicked != nil {
				w.refuseQueued(panicked)
				w.failed <- panicked
				w.abort(panicked)
				return
			}
		}
	}
}

// serve runs one check, unless the plugin stops or nobody waits for the answer.
// It returns the panic of the handler.
func (w *driftCheckWorker) serve(ctx context.Context, request driftCheckRequest) error {
	// A zero time leaves the bound on the write of the answer to the transport.
	var writeDeadline time.Time
	select {
	case <-ctx.Done():
		request.answer(writeDeadline, nil, errDriftCheckStopped)
		return nil
	default: // The plugin still runs.
	}
	select {
	case <-request.callerGone:
		request.answer(writeDeadline, nil, errCallerGone)
		return nil
	default: // The caller still waits, or the transport cannot tell.
	}
	result, err, panicked := w.call(ctx, request.params)
	if panicked != nil {
		request.answer(writeDeadline, nil, panicked)
		return panicked
	}
	select {
	case <-ctx.Done():
		// The plugin stops, so what it wants in the dataplane is no longer settled.
		request.answer(writeDeadline, nil, errDriftCheckStopped)
	default:
		request.answer(writeDeadline, result, err)
	}
	return nil
}

// call runs the handler, and turns a panic into panicked after it logged the
// stack and wrote a crash record.
func (w *driftCheckWorker) call(ctx context.Context, params json.RawMessage) (result json.RawMessage, err, panicked error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			stack := debug.Stack()
			origin := "plugin-sdk drift-check"
			if w.plugin != "" {
				origin += ", plugin " + w.plugin
			}
			crashAttr := recordRecoveredCrashAttr(origin, recovered, stack)
			slogutil.Logger("plugin.sdk").Error("drift-check handler panicked",
				"plugin", w.plugin,
				"panic", recovered,
				"stack", string(stack),
				"code", report.CodeInternalDefect,
				crashAttr,
			)
			panicked = fmt.Errorf("plugin %s: drift-check handler panic: %v", w.plugin, recovered)
		}
	}()
	result, err = runDriftCheck(params, func(subsystem string) (rpc.DriftCheckOutput, error) {
		return w.handler(ctx, subsystem)
	})
	return result, err, nil
}

// refuseQueued answers every queued check with cause. The stop adapter calls it
// again after the join, for a check admitted while run ended.
func (w *driftCheckWorker) refuseQueued(cause error) {
	for {
		select {
		case request := <-w.requests:
			request.answer(time.Time{}, nil, cause)
		default:
			return
		}
	}
}

// runDriftCheck decodes one request, runs check, and fills in what a handler may
// leave out: the name of the subsystem, and an empty list for no finding.
func runDriftCheck(params json.RawMessage, check func(subsystem string) (rpc.DriftCheckOutput, error)) (json.RawMessage, error) {
	var input rpc.DriftCheckInput
	if err := json.Unmarshal(params, &input); err != nil {
		return nil, fmt.Errorf("unmarshal drift-check: %w", err)
	}
	out, err := check(input.Subsystem)
	if err != nil {
		return nil, err
	}
	if out.Subsystem == "" {
		out.Subsystem = input.Subsystem
	}
	if out.Findings == nil {
		out.Findings = []rpc.DriftFinding{}
	}
	return json.Marshal(&out)
}
