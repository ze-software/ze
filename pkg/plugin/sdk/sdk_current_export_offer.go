// Design: docs/architecture/api/process-protocol.md -- independent current export-offer callback.
// Related: sdk.go -- Run owns this worker's connection lifetime.
// Related: sdk_current_selection.go -- CurrentSelection remains separate and read-only.
package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// CurrentExportOfferHandler evaluates current owner authority for one native
// key after a destination cut gap. It runs on its own bounded independent
// worker, separate from both ordinary callbacks and CurrentSelection. It MUST
// honor ctx and MUST NOT await a physical write. Output ownership passes to the
// SDK; keep no mutable alias to its bytes.
type CurrentExportOfferHandler = rpc.CurrentExportOfferHandler

// OnCurrentExportOffer registers the current export-offer callback before Run.
// Stage 1 derives current-export-offer support from this registration. It
// grants no peer send permission on its own.
func (p *Plugin) OnCurrentExportOffer(handler CurrentExportOfferHandler) {
	p.mu.Lock()
	p.onCurrentExportOffer = handler
	p.mu.Unlock()
}

// Sixteen maximum-size callback frames may wait behind the single active
// request, matching existing independent callback queue bounds. Saturation
// explicitly fails admission without blocking the Mux reader.
const currentExportOfferQueueDepth = 16

var errCurrentExportOfferStopped = errors.New("current-export-offer connection stopped; retry on the live exporting connection")
var errCurrentExportOfferFull = errors.New("current-export-offer queue is full; wait for an earlier offer request before retrying")

// currentExportOfferQuery owns the validated raw input, including its native
// key bytes. Its zero is not a query; only newCurrentExportOfferQuery builds it.
type currentExportOfferQuery struct{ input rpc.CurrentExportOfferInput }

func newCurrentExportOfferQuery(input rpc.CurrentExportOfferInput) (currentExportOfferQuery, error) {
	if err := input.Validate(time.Now()); err != nil {
		return currentExportOfferQuery{}, err
	}
	input.KeyNLRI = slices.Clone(input.KeyNLRI)
	return currentExportOfferQuery{input: input}, nil
}

type currentExportOfferAnswer struct {
	output *rpc.CurrentExportOfferOutput
	err    error
}

type currentExportOfferJob struct {
	wire  *rpc.Request
	query *currentExportOfferQuery
	reply chan currentExportOfferAnswer
}

// currentExportOfferWorker is one long-lived connection worker. Independent Mux
// ingress and the typed DirectBridge slot enqueue directly, separate from
// ordinary callbacks and CurrentSelection.
type currentExportOfferWorker struct {
	plugin    *Plugin
	handler   CurrentExportOfferHandler
	requests  chan currentExportOfferJob
	done      chan struct{}
	failure   atomic.Pointer[error]
	admission sync.Mutex
	stopped   bool
}

func (w *currentExportOfferWorker) admitWire(request *rpc.Request) error {
	w.admission.Lock()
	defer w.admission.Unlock()
	if w.stopped {
		return errCurrentExportOfferStopped
	}
	select {
	case w.requests <- currentExportOfferJob{wire: request}:
		return nil
	default:
		w.failure.CompareAndSwap(nil, &errCurrentExportOfferFull)
		return errCurrentExportOfferFull
	}
}

func (w *currentExportOfferWorker) lookup(ctx context.Context, input rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
	query, err := newCurrentExportOfferQuery(input)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reply := make(chan currentExportOfferAnswer, 1)
	w.admission.Lock()
	if w.stopped {
		w.admission.Unlock()
		return nil, errCurrentExportOfferStopped
	}
	select {
	case w.requests <- currentExportOfferJob{query: &query, reply: reply}:
		w.admission.Unlock()
	default:
		w.admission.Unlock()
		return nil, errCurrentExportOfferFull
	}
	select {
	case answer := <-reply:
		return answer.output, answer.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-w.done:
		select {
		case answer := <-reply:
			return answer.output, answer.err
		default:
			return nil, errCurrentExportOfferStopped
		}
	}
}

func (w *currentExportOfferWorker) run(ctx context.Context, transportDone <-chan struct{}) {
	runReadSnapshotWorker[currentExportOfferJob, currentExportOfferQuery, rpc.CurrentExportOfferOutput](ctx, transportDone, w.requests, w.done, w, func(err error) {
		failReadSnapshotWorker(w.plugin, &w.failure, err)
	})
}

func (w *currentExportOfferWorker) decode(job currentExportOfferJob) (currentExportOfferQuery, error) {
	if job.query != nil {
		return *job.query, nil
	}
	var input rpc.CurrentExportOfferInput
	if err := json.Unmarshal(job.wire.Params, &input); err != nil {
		return currentExportOfferQuery{}, fmt.Errorf("current-export-offer input: %w", err)
	}
	return newCurrentExportOfferQuery(input)
}

func (w *currentExportOfferWorker) serve(ctx context.Context, query currentExportOfferQuery) (*rpc.CurrentExportOfferOutput, error, bool) {
	return serveReadSnapshot(ctx, query.input, query.input.DeadlineMS, w.handler,
		(*rpc.CurrentExportOfferOutput).Validate, func(value any) error {
			return fmt.Errorf("plugin %s current-export-offer handler panicked: %v; restart the exporting plugin", w.plugin.name, value)
		})
}

func (w *currentExportOfferWorker) answer(ctx context.Context, job currentExportOfferJob, output *rpc.CurrentExportOfferOutput, answerErr error) {
	if job.reply != nil {
		job.reply <- currentExportOfferAnswer{output: output, err: answerErr}
		return
	}
	sendIndependentWireReply(ctx, w.plugin.engineMux, &w.failure, job.wire, output, answerErr)
}

func (w *currentExportOfferWorker) refuse(job currentExportOfferJob) {
	if job.reply != nil {
		job.reply <- currentExportOfferAnswer{err: errCurrentExportOfferStopped}
	}
	if job.wire != nil {
		w.plugin.engineMux.Close() //nolint:errcheck // queued wire requests must observe stop
	}
}

func (w *currentExportOfferWorker) stopAdmission() {
	w.admission.Lock()
	w.stopped = true
	w.admission.Unlock()
}

func (w *currentExportOfferWorker) refuseQueued() {
	for {
		select {
		case job := <-w.requests:
			w.refuse(job)
		default:
			return
		}
	}
}

// startCurrentExportOfferWorker installs independent ingress before ready and
// OnStarted. The returned stop MUST run; it fences admission, cancels and joins
// the one worker, then reports any transport or handler failure.
func (p *Plugin) startCurrentExportOfferWorker(ctx context.Context) (func() error, error) {
	p.mu.Lock()
	handler := p.onCurrentExportOffer
	p.mu.Unlock()
	// refuse-by-default: guards Run -- plugins without OnCurrentExportOffer do not start an export-offer worker
	if handler == nil {
		return func() error { return nil }, nil
	}
	w := &currentExportOfferWorker{
		plugin:   p,
		handler:  handler,
		requests: make(chan currentExportOfferJob, currentExportOfferQueueDepth),
		done:     make(chan struct{}),
	}
	return p.startReadSnapshotWorker(ctx, rpc.MethodCurrentExportOffer, w, w.done, &w.failure,
		func() { p.bridge.SetCurrentExportOffer(w.lookup) })
}
