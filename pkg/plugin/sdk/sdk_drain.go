// Design: docs/architecture/api/process-protocol.md — the stop drain RPC
// Overview: sdk_dispatch.go — event loop and callback dispatch
// Related: sdk_callbacks.go — the other engine-to-plugin callbacks

package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// DrainHandler drains the plugin's protocol before the daemon stops or before
// named network instances are removed: it makes the protocol unattractive to its
// neighbors, waits its configured time, and returns. It runs on the
// connection's drain worker, never on the event loop, so the plugin keeps
// answering commands while it waits. It MUST return when ctx ends, which
// happens when the connection closes or when a whole-daemon stop preempts an
// active instance-scoped drain, and SHOULD return by input.Deadline, after
// which the engine no longer reads the answer. A returned error is the drain's
// failure, logged by the engine by plugin name.
type DrainHandler func(ctx context.Context, input rpc.DrainInput) error

// OnDrain sets the handler for the drain callback (rpc.MethodDrain). Registering
// it makes Run declare DrainHandler at Stage 1; the plugin MUST also declare a
// DrainBudget in its Registration, or the engine refuses the plugin.
func (p *Plugin) OnDrain(fn DrainHandler) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.onDrain = fn
	if fn == nil {
		p.setAsyncCallback(rpc.MethodDrain, nil)
		return
	}
	p.setAsyncCallback(rpc.MethodDrain, p.drainCallbackWorker)
}

// drainCallbackWorker adapts the drain worker to the generic callback
// registration. It preserves the drain's distinct input and receipt.
func (p *Plugin) drainCallbackWorker(ctx context.Context, _ func(error)) asyncCallbackWorker {
	worker, stop := p.startDrainWorker(ctx)
	return asyncCallbackWorker{stop: stop, failure: func() error { return nil },
		admit: func(params json.RawMessage, _ <-chan struct{}, answer asyncCallbackAnswer) error {
			var input rpc.DrainInput
			if err := json.Unmarshal(params, &input); err != nil {
				return fmt.Errorf("plugin %s: unmarshal drain: %w", p.name, err)
			}
			return worker.admit(params, func(handlerErr error) {
				if handlerErr != nil {
					answer(input.Deadline, nil, handlerErr)
					return
				}
				receipt, err := json.Marshal(rpc.DrainOutput{})
				answer(input.Deadline, receipt, err)
			})
		}}
}

// drainQueueDepth is the drain worker's scoped request channel capacity. One
// suffices for serialized live instance reloads while keeping admission
// bounded and non-blocking on unexpected concurrency. Whole-daemon stop/restart
// uses stopReq (capacity 1) so a queued scoped drain never blocks daemon stop.
const drainQueueDepth = 1

// drainRequest is one admitted drain: its decoded input and the answer the
// worker sends for the request's own ID once the handler returns.
type drainRequest struct {
	input  rpc.DrainInput
	answer func(err error)
}

// drainWorker runs the plugin's drain handler off the event loop. It is one
// long-lived goroutine per connection: newDrainWorker builds it, the event
// loop starts run once, queues admitted requests with admit, and when the
// connection's loop ends it cancels run's context and waits for done. run
// serves requests one at a time.
//
// Scoped instance drains (len(NetworkInstances) > 0) run sequentially without
// latching stopping, so repeated live reloads drain cleanly over one
// connection's lifetime. The first whole-daemon stop/restart drain
// (len(NetworkInstances) == 0) latches stopping to true, cancels any active
// scoped drain handler context immediately, drains queued scoped requests,
// and refuses every later drain with errDrainAlreadyStopping. Safe for
// concurrent use.
type drainWorker struct {
	plugin   string
	handler  DrainHandler
	requests chan drainRequest
	stopReq  chan drainRequest
	stopping atomic.Bool
	done     chan struct{}

	mu           sync.Mutex
	activeCancel context.CancelFunc
}

func newDrainWorker(plugin string, handler DrainHandler) *drainWorker {
	return &drainWorker{
		plugin:   plugin,
		handler:  handler,
		requests: make(chan drainRequest, drainQueueDepth),
		stopReq:  make(chan drainRequest, 1),
		done:     make(chan struct{}),
	}
}

// errDrainAlreadyStopping refuses a drain after a stop-kind drain was admitted.
var errDrainAlreadyStopping = errors.New("a stop drain was already received")

// admit decodes a drain request and queues it for the worker, or returns the
// refusal the event loop answers at once. It runs on the event loop and never
// blocks.
func (w *drainWorker) admit(params json.RawMessage, answer func(err error)) error {
	var input rpc.DrainInput
	if err := json.Unmarshal(params, &input); err != nil {
		return fmt.Errorf("plugin %s: unmarshal drain: %w", w.plugin, err)
	}

	w.mu.Lock()
	if w.stopping.Load() {
		w.mu.Unlock()
		return fmt.Errorf("plugin %s: drain %s refused: %w", w.plugin, input.Kind, errDrainAlreadyStopping)
	}

	req := drainRequest{input: input, answer: answer}
	if input.IsInstanceScoped() {
		select {
		case w.requests <- req:
			w.mu.Unlock()
			return nil
		default:
			w.mu.Unlock()
			return fmt.Errorf("plugin %s: drain %s refused: drain queue full", w.plugin, input.Kind)
		}
	}

	w.stopping.Store(true)
	cancel := w.activeCancel
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	select {
	case w.stopReq <- req:
		return nil
	default:
		// Unreachable while admission lets one stop drain through, kept so a
		// full queue answers rather than blocking the event loop.
		return fmt.Errorf("plugin %s: drain %s refused: drain queue full", w.plugin, input.Kind)
	}
}

// run serves admitted drains until ctx ends. It MUST be started once per
// connection, and the event loop MUST cancel ctx and wait for done before it
// returns.
func (w *drainWorker) run(ctx context.Context) {
	defer close(w.done)
	for {
		// Prioritize whole-daemon stop over any queued scoped drain.
		select {
		case request := <-w.stopReq:
			w.drainQueuedScoped(context.Canceled)
			request.answer(w.handler(ctx, request.input))
			continue
		default:
		}

		select {
		case request := <-w.stopReq:
			w.drainQueuedScoped(context.Canceled)
			request.answer(w.handler(ctx, request.input))
		case request := <-w.requests:
			w.runScoped(ctx, request)
		case <-ctx.Done():
			return
		}
	}
}

func (w *drainWorker) runScoped(ctx context.Context, request drainRequest) {
	w.mu.Lock()
	if w.stopping.Load() {
		w.mu.Unlock()
		request.answer(context.Canceled)
		return
	}
	reqCtx, cancel := context.WithCancel(ctx)
	w.activeCancel = cancel
	w.mu.Unlock()

	err := w.handler(reqCtx, request.input)

	w.mu.Lock()
	w.activeCancel = nil
	w.mu.Unlock()
	cancel()
	request.answer(err)
}

func (w *drainWorker) drainQueuedScoped(err error) {
	for {
		select {
		case request := <-w.requests:
			request.answer(err)
		default:
			return
		}
	}
}

// startDrainWorker starts the connection's drain worker when the plugin
// registered OnDrain, and returns it with the stop function the event loop
// MUST defer. With no handler it returns a nil worker and a no-op stop, and
// a drain request is then answered as an unknown method.
func (p *Plugin) startDrainWorker(ctx context.Context) (*drainWorker, func()) {
	p.mu.Lock()
	handler := p.onDrain
	p.mu.Unlock()
	if handler == nil {
		return nil, func() {}
	}

	worker := newDrainWorker(p.name, handler)
	workerCtx, cancel := context.WithCancel(ctx)
	go worker.run(workerCtx)

	return worker, func() {
		cancel()
		<-worker.done
	}
}
