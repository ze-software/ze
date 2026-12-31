// Design: docs/architecture/api/process-protocol.md — event delivery pipeline
// Overview: process.go — Process struct and lifecycle
// Detail: event_queue.go — bounded growable lossless FIFO event delivery queue
// Related: manager.go — multi-process coordination and respawn

package process

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Env var registration for delivery timeout.
var _ = env.MustRegister(env.EnvEntry{Key: "ze.plugin.delivery.timeout", Type: "duration", Default: "5s", Description: "Timeout for event delivery to plugins"})

// ErrConnectionClosed is returned when the plugin connection is closed during event delivery.
var ErrConnectionClosed = errors.New("connection closed")

// ErrEventApplicationFailed marks the DrainEventsApplied error of a process that
// failed to apply an event, the one the drain follows or any before it. It lasts
// until the process is replaced.
var ErrEventApplicationFailed = errors.New("event application failed")

// recordRecoveredCrashAttr writes a recovered-panic crash record and returns
// the log attribute naming either the written report or the write error.
func recordRecoveredCrashAttr(origin string, value any, stack []byte) slog.Attr {
	reportName, err := crashlog.RecordRecoveredPanic(origin, value, stack)
	if err != nil {
		return slog.String("crash-record-error", err.Error())
	}
	return slog.String("crash-report", reportName)
}

// safeBridgeCall calls fn with panic recovery. If the plugin handler panics,
// the panic is caught, logged with its stack, recorded as a recovered-panic
// crash file, and returned as an error instead of crashing the engine's
// delivery loop.
func safeBridgeCall(fn func() error) error {
	return safeBridgeCallFor("", fn)
}

// safeBridgeCallFor runs fn with panic recovery and tags the recovered-panic
// crash record with pluginName when provided.
func safeBridgeCallFor(pluginName string, fn func() error) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			stack := debug.Stack()
			origin := "plugin process direct-bridge"
			if pluginName != "" {
				origin += ", plugin " + pluginName
			}
			crashAttr := recordRecoveredCrashAttr(origin, rec, stack)
			err = fmt.Errorf("plugin panic: %v", rec)
			logger().Error("DirectBridge panic",
				"plugin", pluginName,
				"panic", rec,
				"stack", string(stack),
				"code", diagnostic.CodeDoctorPluginPanic,
				crashAttr,
			)
		}
	}()
	return fn()
}

// EventDelivery represents a work item for the per-process delivery goroutine.
// The long-lived goroutine drains these from Process.eventQueue and delivers them
// via DirectBridge or SendDeliverBatch.
// For DirectBridge consumers, Event is set (structured delivery, no text formatting).
// For text/JSON consumers, Output is set (pre-formatted at observation time).
type EventDelivery struct {
	Output    string             // Pre-formatted event payload (text/JSON consumers)
	Event     any                // Structured event for DirectBridge consumers (nil for text/JSON)
	Result    chan<- EventResult // Caller-provided result channel (nil if fire-and-forget)
	OnFailure func()             // Called on fire-and-forget delivery failure (e.g. cache count release)
	// Barrier carries no event and reaches no plugin. Its FIFO receipt reports
	// the first application failure in this Process lifetime, if any.
	// DrainEvents ignores that error for soft quiesce; DrainEventsApplied
	// requires successful application for recovery.
	Barrier bool
	// answered says that Result already got its one result (answerWaiters). Only the
	// delivery goroutine reads and writes it.
	answered bool
	// refusal is why this event alone was dropped (dropOversized), nil for any other.
	// Only the delivery goroutine reads and writes it.
	refusal error
}

// failure returns why this event did not reach the plugin or was not confirmed, or nil.
// batchErr is the failure of the batch that carried it.
func (d *EventDelivery) failure(batchErr error) error {
	return cmp.Or(d.refusal, batchErr)
}

// EventResult is sent back to the caller after delivery completes.
type EventResult struct {
	ProcName      string // Process name (for logging)
	Err           error  // nil on success
	CacheConsumer bool   // true if delivery succeeded AND process is a cache consumer
}

// Deliver enqueues an event for the long-lived delivery goroutine.
// Returns true if the event was enqueued, false if the process is stopping.
// Thread-safe: uses RLock only to snapshot eventQueue before lossless admission.
func (p *Process) Deliver(d EventDelivery) bool {
	return p.DeliverContext(context.Background(), d)
}

// onDeliveryBackpressure records a producer wait at the eventQueue ceiling in
// both Prometheus metrics and the per-process doctor delivery window.
func (p *Process) onDeliveryBackpressure() {
	p.noteDeliveryBackpressure()
	p.noteBackpressureWait()
}

// DeliverContext preserves the existing FIFO delivery rail while allowing a
// bounded cold caller to cancel queue admission. A refused structured delivery
// remains owned by its caller; an admitted delivery belongs to the worker.
func (p *Process) DeliverContext(ctx context.Context, d EventDelivery) bool {
	p.eventMu.RLock()
	closed := p.eventClosed
	q := p.eventQueue
	p.eventMu.RUnlock()

	if closed {
		return false
	}
	if q == nil {
		return false
	}

	switch q.enqueue(ctx, p.ctx, nil, d, p.onDeliveryBackpressure, p.noteDeliveryQueueDepth) {
	case enqueueAdmitted:
		p.noteDelivered()
		return true
	case enqueueCallerCanceled, enqueueProcessClosed:
		return false
	case enqueueOutcomeUnspecified:
		panic("BUG: plugin/process: unspecified enqueue outcome")
	default:
		panic("BUG: plugin/process: unknown enqueue outcome")
	}
}

// defaultDeliveryTimeout is the per-event timeout for SendDeliverEvent RPCs.
const defaultDeliveryTimeout = 5 * time.Second

// deliveryTimeout caches the result of deliveryTimeoutFromEnv (read once).
var (
	deliveryTimeout     time.Duration
	deliveryTimeoutOnce sync.Once
)

// deliveryTimeoutFromEnv reads ze.plugin.delivery.timeout (dot or underscore notation)
// and returns the parsed duration. Falls back to defaultDeliveryTimeout on missing
// or invalid values. Result is cached via sync.Once.
func deliveryTimeoutFromEnv() time.Duration {
	deliveryTimeoutOnce.Do(func() {
		deliveryTimeout = usableDeliveryTimeout(env.GetDuration("ze.plugin.delivery.timeout", defaultDeliveryTimeout))
	})
	return deliveryTimeout
}

// usableDeliveryTimeout returns configured, or the default when configured leaves no
// time to deliver anything: deliverViaConn would then repeat with no pause.
func usableDeliveryTimeout(configured time.Duration) time.Duration {
	if configured > 0 {
		return configured
	}
	logger().Warn("ze.plugin.delivery.timeout is not above zero, so no event could reach an external plugin; ze uses the default",
		"value", configured, "used", defaultDeliveryTimeout,
		"code", diagnostic.CodeDoctorEnvInvalidValue, "fix", "export ZE_PLUGIN_DELIVERY_TIMEOUT=5s")
	return defaultDeliveryTimeout
}

// deliveryLoop is the long-lived goroutine that processes event deliveries.
// Drains up to eventDeliveryBatchMax available events from eventQueue into a
// batch and delivers them in a single RPC call, reducing syscalls and goroutine
// churn. Exits once eventQueue is closed (by stopEventChan during Stop) and
// drained empty.
func (p *Process) deliveryLoop() {
	timeout := deliveryTimeoutFromEnv()

	var batchBuf []EventDelivery
	var eventsBuf []string

	// Capture the lifecycle queue once so DrainEvents and test gates observe
	// the same queue instance for this worker's lifetime.
	p.eventMu.RLock()
	queue := p.eventQueue
	p.eventMu.RUnlock()
	if queue == nil {
		return
	}
	defer queue.cleanupRemaining(p.config.Name, p.noteDeliveryQueueDepth)

	for {
		var ok bool
		batchBuf, ok = queue.drainBatch(batchBuf, eventDeliveryBatchMax, p.noteDeliveryQueueDepth)
		if !ok {
			return
		}
		eventsBuf = p.safeDeliverBatch(batchBuf, eventsBuf, timeout)
	}
}

// safeDeliverBatch wraps deliverBatch with panic recovery.
// If sendBatch panics, the panic is logged with its stack, recorded as a
// recovered-panic crash file, and all pending result channels are signaled with
// the panic error so callers (e.g., onPeerStateChange) are not blocked forever.
func (p *Process) safeDeliverBatch(batch []EventDelivery, eventsBuf []string, timeout time.Duration) (result []string) {
	defer func() {
		if rec := recover(); rec != nil {
			stack := debug.Stack()
			origin := "plugin process delivery-batch"
			if p.config.Name != "" {
				origin += ", plugin " + p.config.Name
			}
			crashAttr := recordRecoveredCrashAttr(origin, rec, stack)
			panicErr := fmt.Errorf("delivery panic: %v", rec)
			if p.projectionErr == nil {
				p.projectionErr = panicErr
				p.recordProjectionErr(panicErr)
			}
			logger().Error("deliveryLoop panic recovered",
				"plugin", p.config.Name,
				"panic", rec,
				"stack", string(stack),
				"code", diagnostic.CodeDoctorPluginPanic,
				crashAttr,
			)
			// Signal all waiting callers so they are not blocked forever.
			for _, req := range batch {
				if req.answered {
					continue
				}
				if req.Result != nil {
					deliveryErr := panicErr
					if req.Barrier {
						deliveryErr = p.projectionErr
					}
					req.Result <- EventResult{
						ProcName: p.config.Name,
						Err:      deliveryErr,
					}
				} else if req.OnFailure != nil {
					req.OnFailure()
				}
			}
			result = eventsBuf
		}
	}()
	return p.deliverBatch(batch, eventsBuf, timeout)
}

// deliverBatch sends a batch of events and notifies callers.
// Uses DirectBridge for internal plugins (direct function call),
// text lines for text-mode plugins, or SendDeliverBatch for JSON-RPC plugins.
// eventsBuf is a reusable slice for the string events — returned for reuse.
func (p *Process) deliverBatch(batch []EventDelivery, eventsBuf []string, timeout time.Duration) []string {
	eventsBuf = eventsBuf[:0]
	for _, req := range batch {
		// A barrier is answered like every other item below, and carries
		// nothing to the plugin: it exists to be ordered, not to be delivered.
		if req.Barrier {
			continue
		}
		eventsBuf = append(eventsBuf, req.Output)
	}
	events := eventsBuf

	// A batch of barriers alone has nothing to send. Calling sendBatch with an
	// empty event set would hand the plugin an empty delivery, which a text
	// consumer writes as a bare newline and a bridge consumer counts as a call.
	var batchErr error
	if len(events) != 0 {
		start := time.Now()
		batchErr = p.sendBatch(batch, events, timeout)
		failure, unwaited := batchFailure(batch, batchErr)
		p.noteBatch(time.Since(start), len(events), cmp.Or(unwaited, failure), unwaited != nil)
		if failure != nil {
			if p.projectionErr == nil {
				p.projectionErr = failure
				p.recordProjectionErr(failure)
			}
		}
	}

	isCacheConsumer := p.IsCacheConsumer()
	for i := range batch {
		req := &batch[i]
		failure := req.failure(batchErr)
		switch {
		case req.answered:
			// Its caller heard the failure while the batch was still being sent.
		case req.Result != nil:
			deliveryErr := failure
			if req.Barrier {
				deliveryErr = p.projectionErr
			}
			req.Result <- EventResult{
				ProcName:      p.config.Name,
				Err:           deliveryErr,
				CacheConsumer: deliveryErr == nil && isCacheConsumer,
			}
		case failure != nil:
			// Fire-and-forget delivery (no Result channel): log errors here
			// since no caller is waiting to collect them. This covers sent
			// event delivery which uses nil Result to avoid re-entrant deadlock.
			// dropOversized already logged an event that it dropped.
			if req.refusal == nil {
				logger().Warn("event delivery failed (fire-and-forget)", "plugin", p.config.Name, "error", failure,
					"code", CodeDoctorPluginDeliveryFailed)
			}
			if req.OnFailure != nil {
				req.OnFailure()
			}
		}
		// Return pooled StructuredEvent after the handler is done with it.
		// Moved here from the dispatcher (events.go) so fire-and-forget
		// delivery can recycle SEs without waiting for result collection.
		if se, ok := req.Event.(*rpc.StructuredEvent); ok {
			rpc.PutStructuredEvent(se)
		}
	}

	return eventsBuf
}

// answerWaiters gives err to every caller that waits for the result of batch, while the
// rest of the batch is still being sent. The result of the batch cannot get better than
// err, and a caller can stop a plugin that does not answer, which ends the batch. A
// barrier waits for the end of the batch, because it reports on every event before it.
// deliverBatch and safeDeliverBatch skip an item that was answered here, so each caller
// gets one result.
func (p *Process) answerWaiters(batch []EventDelivery, err error) {
	for i := range batch {
		item := &batch[i]
		waits := item.Result != nil && !item.Barrier
		if waits && !item.answered {
			item.answered = true
			item.Result <- EventResult{ProcName: p.config.Name, Err: item.failure(err)}
		}
	}
}

// batchFailure returns the first failure among the events of a carried batch, and the
// first one of an event that has no caller waiting for its result, which reaches nobody
// but the log and the doctor record.
func batchFailure(batch []EventDelivery, batchErr error) (first, unwaited error) {
	for i := range batch {
		item := &batch[i]
		if item.Barrier {
			continue
		}
		err := item.failure(batchErr)
		if err == nil {
			continue
		}
		first = cmp.Or(first, err)
		if item.Result == nil {
			unwaited = cmp.Or(unwaited, err)
		}
	}
	return first, unwaited
}

// stopEventChan closes the event queue, causing deliveryLoop to drain and exit.
// Safe for concurrent use and idempotent.
func (p *Process) stopEventChan() {
	p.eventMu.Lock()
	if p.eventClosed {
		p.eventMu.Unlock()
		return
	}
	q := p.eventQueue
	if q == nil {
		p.eventMu.Unlock()
		return
	}
	p.eventClosed = true
	p.eventMu.Unlock()

	q.Close()
}

// startDeliveryLocked starts the event delivery goroutine.
// Caller must hold p.mu.
func (p *Process) startDeliveryLocked() {
	q := newEventQueue(p.effectiveDeliveryQueueMax())
	p.eventMu.Lock()
	p.eventQueue = q
	p.eventClosed = false
	p.eventMu.Unlock()
	p.wg.Go(p.deliveryLoop)
}

// StartDelivery starts only the event delivery goroutine.
// Used by tests that inject connections via SetConn without starting a real process.
func (p *Process) StartDelivery(ctx context.Context) {
	p.eventMu.Lock()
	if p.eventQueue != nil {
		p.eventMu.Unlock()
		return
	}
	p.eventMu.Unlock()

	p.mu.Lock()
	defer p.mu.Unlock()

	p.eventMu.Lock()
	if p.eventQueue != nil {
		p.eventMu.Unlock()
		return
	}
	p.eventMu.Unlock()

	if p.ctx == nil {
		p.ctx, p.cancel = context.WithCancel(ctx)
	}

	p.startDeliveryLocked()
}

// sendBatch sends events through the appropriate transport path. The string
// slice already omits barriers. Structured delivery skips them in the batch.
func (p *Process) sendBatch(batch []EventDelivery, events []string, timeout time.Duration) error {
	bridgeReady := p.bridge != nil && p.bridge.Ready()

	if bridgeReady && p.bridge.HasStructuredHandler() {
		return p.deliverMixedBatch(batch)
	}
	if bridgeReady {
		return safeBridgeCallFor(p.config.Name, func() error { return p.bridge.DeliverEvents(events) })
	}
	return p.deliverViaConn(batch, events, timeout)
}

// deliverMixedBatch handles batches with both structured and text events. It
// delivers them in batch order, one run of consecutive same-kind items per
// bridge call: the FIFO of the process's one event queue is what orders a
// bus event a plugin emitted inside its state handler (a text item, such as
// bgp-gr/retention) ahead of the state event the engine delivers next (a
// structured item), and gathering each kind into one call would reverse them.
func (p *Process) deliverMixedBatch(batch []EventDelivery) error {
	var structuredBuf []any
	var textBuf []string
	for _, req := range batch {
		if req.Barrier {
			continue
		}
		if req.Event != nil {
			if err := p.flushTextRun(&textBuf); err != nil {
				return err
			}
			structuredBuf = append(structuredBuf, req.Event)
			continue
		}
		if req.Output == "" {
			continue
		}
		if err := p.flushStructuredRun(&structuredBuf); err != nil {
			return err
		}
		textBuf = append(textBuf, req.Output)
	}
	if err := p.flushStructuredRun(&structuredBuf); err != nil {
		return err
	}
	return p.flushTextRun(&textBuf)
}

// flushStructuredRun hands deliverMixedBatch's pending structured run to the
// bridge and empties it. An empty run costs no call.
func (p *Process) flushStructuredRun(run *[]any) error {
	if len(*run) == 0 {
		return nil
	}
	events := *run
	*run = nil
	return safeBridgeCallFor(p.config.Name, func() error { return p.bridge.DeliverStructured(events) })
}

// flushTextRun hands deliverMixedBatch's pending text run to the bridge and
// empties it. An empty run costs no call.
func (p *Process) flushTextRun(run *[]string) error {
	if len(*run) == 0 {
		return nil
	}
	events := *run
	*run = nil
	return safeBridgeCallFor(p.config.Name, func() error { return p.bridge.DeliverEvents(events) })
}

// deliveryTimeoutMax is the longest time that repeats of unsent events grow to, unless
// the configured timeout is longer. The write ahead of a try holds the connection for
// rpc.WriteTimeMax at most, so a try of twice that time gets its turn behind it.
const deliveryTimeoutMax = 2 * rpc.WriteTimeMax

// longerDeliveryTimeout returns the timeout for the repeat of a try that spent timeout
// and wrote nothing: twice as long, up to deliveryTimeoutMax, and never less than
// timeout.
func longerDeliveryTimeout(timeout time.Duration) time.Duration {
	if timeout < deliveryTimeoutMax/2 {
		return 2 * timeout
	}
	return max(timeout, deliveryTimeoutMax)
}

// unsentWarnInterval is the least time between two warnings that the events of one
// batch still wait for the connection.
const unsentWarnInterval = 30 * time.Second

// deliverViaConn sends events, the payloads of batch, through the socket connection.
func (p *Process) deliverViaConn(batch []EventDelivery, events []string, timeout time.Duration) error {
	conn := p.Conn()
	if conn == nil {
		return ErrConnectionClosed
	}
	// deliverBatch times every transport, so the slow-batch line is there.
	return p.deliverUntilSent(batch, events, timeout, func(events []string, timeout time.Duration) error {
		return p.sendEvents(conn, events, timeout)
	})
}

// deliverUntilSent calls try until every event was written once. try makes one attempt
// to deliver events within timeout. events are the payloads of batch, without its
// barriers.
//
// Events that were never written, because other messages held the connection for the
// whole timeout, are sent again: the plugin goes on, so it must not miss them. The wait
// for the connection uses up the timeout of a try, so each repeat gets a longer one, or
// a busy connection could refuse them for ever.
//
// Nothing else is repeated. An event that was written can have reached the plugin. When
// the plugin answers one part of a split batch late, or refuses it, the parts behind it
// are still sent, for the same reason as above. The first such failure is then the
// result, also when the rest succeeds: the plugin did not confirm the whole batch, and
// nil would let DrainEventsApplied claim that it was applied.
//
// An event that fits in no frame is dropped alone, and the others are sent. It is no
// failure of the batch: only its own caller gets the refusal (EventDelivery.refusal), so
// nobody stops the plugin over an event that it did get. deliverBatch keeps the refusal
// for DrainEventsApplied.
//
// A plugin that reads and never answers costs one timeout for each part. So the callers
// that wait hear the first failure at once (answerWaiters), and one that then stops the
// plugin ends the loop. The parts after a failure have the configured timeout again,
// however long a repeat before it had become.
//
// The delivery goroutine is the only sender of events, so their order stands.
//
// The loop ends with the process, and with the connection. Every try waits for the
// writers before it, and each of those completes, or closes the connection at its write
// deadline. The next try then gets that error.
func (p *Process) deliverUntilSent(batch []EventDelivery, events []string, timeout time.Duration, try func([]string, time.Duration) error) error {
	start := time.Now()
	configured := timeout
	var warned time.Time // The last warning about the wait, zero before the first.
	var failure error    // The first part that the plugin did not confirm.
	for {
		err := try(events, timeout)
		if tooLarge, refused := errors.AsType[*rpc.EventsTooLargeError](err); refused {
			events = p.dropOversized(batch, events, tooLarge)
			if len(events) == 0 {
				return nil // Each event has its own refusal.
			}
			continue // The call refused the batch before any wait.
		}
		cut, stopped := errors.AsType[*rpc.BatchCutError](err)
		if stopped {
			events = events[cut.Sent:]
			failure = p.firstFailure(failure, cut.Failure)
		} else if _, unsent := errors.AsType[*rpc.NotSentError](err); !unsent {
			return p.firstFailure(failure, err)
		}
		if p.ctx.Err() != nil {
			return cmp.Or(failure, err) // The process stops.
		}
		if stopped && cut.Failure != nil {
			p.answerWaiters(batch, failure)
			timeout = configured
			continue
		}
		if now := time.Now(); warned.IsZero() || now.Sub(warned) >= unsentWarnInterval {
			warned = now
			why := "other messages held it for the whole delivery timeout"
			if stopped {
				why = "the delivery timeout ended before ze could write all of them"
			}
			logger().Warn("events wait for the connection of the plugin: "+why+
				", so the plugin works on old state; ze sends the events again until the plugin takes them or its connection ends",
				"plugin", p.config.Name, "events", len(events), "timeout", timeout, "elapsed", now.Sub(start), "error", err,
				"code", CodeDoctorPluginDeliveryFailed, "fix", "ze show system goroutines | limit plugin "+p.config.Name)
		}
		timeout = longerDeliveryTimeout(timeout)
	}
}

// firstFailure returns first, or next when nothing failed before it. The caller of the
// batch gets one error, so a failure that comes after another one is logged here. A stop
// of the process fails the part that is under way, which is no news to anyone.
func (p *Process) firstFailure(first, next error) error {
	if first == nil {
		return next
	}
	if next != nil && p.ctx.Err() == nil {
		logger().Warn("a second part of a large batch of events failed, so the plugin can miss events of both parts",
			"plugin", p.config.Name, "error", next, "first-error", first,
			"code", CodeDoctorPluginDeliveryFailed, "fix", "ze request plugin restart "+p.config.Name)
	}
	return first
}

// droppedEventTextMax bounds the text of a dropped event in the log. The start of an
// event names its type and its peer.
const droppedEventTextMax = 200

// dropOversized returns events without the ones that refusal names. It logs each of
// those, and gives its item in batch the refusal. No repeat can deliver such an event,
// and the others MUST NOT be lost with it.
//
// A call looks at the size of every event before it writes one, so the refusal comes
// before any part was sent, and events still has one entry for each item of batch that is
// no barrier.
func (p *Process) dropOversized(batch []EventDelivery, events []string, refusal *rpc.EventsTooLargeError) []string {
	kept := make([]string, 0, len(events))
	place, next := 0, 0 // The event of batch[item], and the refused event to find.
	for item := range batch {
		if batch[item].Barrier {
			continue
		}
		event := events[place]
		if next < len(refusal.Events) && refusal.Events[next].Index == place {
			batch[item].refusal = refusal
			logger().Warn("an event was dropped, because it is larger than one message to an external plugin can be; "+
				"the plugin goes on without it; run the plugin inside the daemon, where an event has no such limit",
				"plugin", p.config.Name, "event", boundDoctorText(event, droppedEventTextMax),
				"event-bytes", refusal.Events[next].Size, "max-bytes", rpc.MaxMessageSize,
				"code", CodeDoctorPluginDeliveryFailed, "fix", "ze show diagnostic "+CodeDoctorPluginDeliveryFailed)
			next++
		} else {
			kept = append(kept, event)
		}
		place++
	}
	return kept
}

// sendEvents makes one try to deliver events within timeout.
func (p *Process) sendEvents(conn *ipc.PluginConn, events []string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(p.ctx, timeout)
	defer cancel()
	return conn.SendDeliverBatch(ctx, events)
}

// DrainEvents returns when every event enqueued before the call has finished
// its delivery attempt, or when ctx ends.
//
// This is soft quiesce: failed deliveries and a stopped process do not fail the
// drain. Callers requiring successful application MUST use DrainEventsApplied.
func (p *Process) DrainEvents(ctx context.Context) error {
	result := make(chan EventResult, 1)
	if !p.Deliver(EventDelivery{Barrier: true, Result: result}) {
		return nil
	}
	select {
	case <-result:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("plugin %s: event delivery did not drain: %w", p.Name(), ctx.Err())
	}
}

// DrainEventsApplied waits for successful application of every prior admission.
// The first delivery failure is retained for this Process lifetime, including
// fire-and-forget failures, timeouts and panics. Success never clears it.
//
// Nil means the FIFO receipt succeeded and the owner was still accepting work
// at the final liveness check; it does not lease the owner's future lifetime.
// Callers MUST NOT hold locks needed by plugin handlers while waiting.
// Safe for concurrent use after process startup.
func (p *Process) DrainEventsApplied(ctx context.Context) error {
	result := make(chan EventResult, 1)
	if err := p.admitAppliedBarrier(ctx, result); err != nil {
		return fmt.Errorf("plugin %s: event application did not drain: %w", p.Name(), err)
	}
	select {
	case receipt := <-result:
		if receipt.Err != nil {
			return fmt.Errorf("plugin %s: %w: %w", p.Name(), ErrEventApplicationFailed, receipt.Err)
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("plugin %s: event application did not drain: %w", p.Name(), err)
		}
		p.eventMu.RLock()
		err := p.deliveryOwnerError()
		p.eventMu.RUnlock()
		if err != nil {
			return fmt.Errorf("plugin %s: event owner stopped: %w", p.Name(), err)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("plugin %s: event application did not drain: %w", p.Name(), ctx.Err())
	case <-p.ctx.Done():
		return fmt.Errorf("plugin %s: event owner stopped: %w", p.Name(), ErrConnectionClosed)
	case <-p.engineDone:
		return fmt.Errorf("plugin %s: event owner exited: %w", p.Name(), ErrConnectionClosed)
	}
}

// DrainEventsHandled waits until the plugin has handled every prior admission,
// whether or not it applied each one. It is DrainEventsApplied for a caller that
// needs the order alone: an event that failed, now or earlier, was reported then
// and is not an error here.
//
// Nil means everything admitted before the call had its delivery attempt and the
// owner was still accepting work at the final check. ctx bounds the whole wait,
// a full queue included. A stopped plugin is an error.
// Callers MUST NOT hold locks needed by plugin handlers, and MUST NOT call this
// from a handler of the same plugin.
// Safe for concurrent use after process startup.
func (p *Process) DrainEventsHandled(ctx context.Context) error {
	err := p.DrainEventsApplied(ctx)
	if !errors.Is(err, ErrEventApplicationFailed) {
		return err
	}
	// The strict drain answers a kept failure before it looks at the deadline and
	// at the owner. A queue that closed answers its barrier with a failure too.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("plugin %s: queued events were not handled in time: %w", p.Name(), ctxErr)
	}
	p.eventMu.RLock()
	ownerErr := p.deliveryOwnerError()
	p.eventMu.RUnlock()
	if ownerErr != nil {
		return fmt.Errorf("plugin %s: event owner stopped: %w", p.Name(), ownerErr)
	}
	return nil
}

// admitAppliedBarrier bounds queue admission by the caller's context too.
// Deliver's ordinary fire-and-forget admission semantics remain unchanged.
func (p *Process) admitAppliedBarrier(ctx context.Context, result chan<- EventResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.eventMu.RLock()
	err := p.deliveryOwnerError()
	q := p.eventQueue
	p.eventMu.RUnlock()
	if err != nil {
		return err
	}
	switch q.enqueue(ctx, p.ctx, p.engineDone, EventDelivery{Barrier: true, Result: result}, p.onDeliveryBackpressure, p.noteDeliveryQueueDepth) {
	case enqueueAdmitted:
		p.noteDelivered()
		return nil
	case enqueueCallerCanceled:
		return ctx.Err()
	case enqueueProcessClosed:
		return ErrConnectionClosed
	case enqueueOutcomeUnspecified:
		panic("BUG: plugin/process: unspecified enqueue outcome")
	default:
		panic("BUG: plugin/process: unknown enqueue outcome")
	}
}

// deliveryOwnerError reads lifecycle state without invoking a handler or IPC.
// Caller MUST hold eventMu for reading; no lock survives a handler call.
func (p *Process) deliveryOwnerError() error {
	if p.eventClosed {
		return ErrConnectionClosed
	}
	if p.eventQueue == nil {
		return ErrConnectionClosed
	}
	if p.ctx == nil {
		return ErrConnectionClosed
	}
	if p.ctx.Err() != nil {
		return ErrConnectionClosed
	}
	select {
	case <-p.engineDone:
		return ErrConnectionClosed
	default:
	}
	// Internal runners may leave their allocated bridge unused and retain IPC.
	// Once activated, a stopped bridge must fail rather than fall back to IPC.
	if p.bridge != nil && p.bridge.Activated() {
		return p.bridge.DeliveryError()
	}
	conn := p.Conn()
	if conn == nil {
		return ErrConnectionClosed
	}
	return conn.Err()
}
