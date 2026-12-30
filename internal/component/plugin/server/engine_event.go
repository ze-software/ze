// Design: docs/architecture/api/process-protocol.md -- engine-side stream pub/sub
// Related: dispatch.go -- deliverEvent fans out to engine handlers as well as plugins
// Related: subscribe.go -- parallel mechanism for plugin-process subscriptions
// Related: engine_event_gateway.go -- ConfigEventGateway adapter for the transaction package

package server

import (
	"context"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
)

// EngineEventHandler is invoked when a stream event matches an engine
// subscription. The payload is the publisher's typed Go value, passed as
// `any`. Consumers type-assert to the documented payload type for the
// (namespace, eventType) pair. Handlers are called synchronously from
// deliverEvent; they MUST NOT block on external I/O.
//
// A handler that panics is recovered by the dispatch loop, logged with its
// stack, recorded as a recovered-panic crash file, and the remaining handlers
// for the same event still fire. The panic does NOT propagate to the emitter.
type EngineEventHandler func(payload any)

// engineSubscription pairs a registered handler with a retired mark set
// without blocking by unregister. dispatch checks retired immediately before
// calling handler so a subscription retired after the snapshot was taken is
// skipped without blocking unregister on any running handler.
type engineSubscription struct {
	id      uint64
	handler EngineEventHandler
	retired atomic.Bool
}

// engineEventSubscribers tracks engine-side subscriptions to stream events.
// Parallel to SubscriptionManager (which tracks plugin-process subscriptions).
// Engine handlers fire from deliverEvent in addition to plugin process delivery.
type engineEventSubscribers struct {
	mu     sync.RWMutex
	nextID uint64
	// handlers holds the subscriptions of each event in the order they were made.
	// Read and written under mu, and copied by dispatch.
	handlers map[engineSubKey][]*engineSubscription
	// panics are the recovered handler panics the doctor reads
	// (doctor_delivery.go).
	panics handlerPanicRecord
}

// engineSubKey identifies an engine subscription by namespace and event type.
type engineSubKey struct {
	Namespace events.NamespaceID
	EventType events.EventTypeID
}

func newEngineEventSubscribers() *engineEventSubscribers {
	return &engineEventSubscribers{
		handlers: make(map[engineSubKey][]*engineSubscription),
	}
}

// register adds a handler and returns its unique id (always non-zero on success).
// Returns 0 without storing anything if handler is nil; callers must treat 0
// as a registration failure. The caller MUST hold no other locks (acquires mu).
func (e *engineEventSubscribers) register(ns events.NamespaceID, et events.EventTypeID, handler EngineEventHandler) uint64 {
	if handler == nil {
		return 0
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nextID++
	id := e.nextID
	key := engineSubKey{Namespace: ns, EventType: et}
	e.handlers[key] = append(e.handlers[key], &engineSubscription{id: id, handler: handler})
	return id
}

// unregister marks a handler retired and removes it by id without blocking on
// any running handler invocation. No-op if id is unknown or zero.
func (e *engineEventSubscribers) unregister(ns events.NamespaceID, et events.EventTypeID, id uint64) {
	if id == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	key := engineSubKey{Namespace: ns, EventType: et}
	subs := e.handlers[key]
	i := slices.IndexFunc(subs, func(sub *engineSubscription) bool { return sub.id == id })
	if i < 0 {
		return
	}
	subs[i].retired.Store(true)
	if len(subs) == 1 {
		delete(e.handlers, key)
		return
	}
	e.handlers[key] = slices.Delete(subs, i, i+1)
}

// dispatch invokes all handlers registered for (namespace, eventType).
//
// Subscriptions are copied to a local slice under read lock and invoked OUTSIDE
// the lock so handler code can call register/unregister without deadlocking.
//
// Handlers run one after the other, in the order they subscribed, so what an
// earlier subscriber does in its handler is done when a later one hears the event.
// BGP's start hook relies on it: it takes the stale routes out of the Loc-RIB at
// selection-complete before fib-kernel, which subscribes later, hears that event.
//
// Mid-dispatch contract: each subscription carries a retired mark set without
// blocking by unregister, and dispatch checks that mark immediately before
// calling each handler in the snapshot. A subscription retired before its turn
// in the snapshot is skipped. An invocation already running when unsubscribe
// returned finishes, and a call whose check passed just before unsubscribe
// returned also runs, because waiting in unsubscribe deadlocks a
// self-unsubscribing handler and any caller holding a lock the handler takes.
// Subscribers that replace state their handler reads guard it under their own
// lock.
//
// Each handler invocation is wrapped in a deferred recover so a single
// panicking handler does not abort the loop or propagate the panic out
// to the emitter. Panics are logged with their stack and recorded as
// recovered-panic crash files.
func (e *engineEventSubscribers) dispatch(ns events.NamespaceID, et events.EventTypeID, payload any) {
	e.mu.RLock()
	subs := slices.Clone(e.handlers[engineSubKey{Namespace: ns, EventType: et}])
	e.mu.RUnlock()

	for _, sub := range subs {
		if sub.retired.Load() {
			continue
		}
		e.invokeHandler(ns, et, payload, sub.handler)
	}
}

// invokeHandler runs a single handler with panic recovery, logs the stack,
// writes a recovered-panic crash record, and records the panic for the doctor.
// Extracted so the dispatch loop is straight-line and the deferred recover
// scope is exactly one handler invocation.
func (e *engineEventSubscribers) invokeHandler(ns events.NamespaceID, et events.EventTypeID, payload any, h EngineEventHandler) {
	defer func() {
		if r := recover(); r != nil {
			stack := debug.Stack()
			origin := "plugin server engine-event, event " + ns.String() + ":" + et.String()
			reportName, recordErr := crashlog.RecordRecoveredPanic(origin, r, stack)
			crashAttr := slog.String("crash-report", reportName)
			if recordErr != nil {
				crashAttr = slog.String("crash-record-error", recordErr.Error())
			}
			logger().Error("engine event handler panicked",
				"namespace", ns,
				"event-type", et,
				"panic", r,
				"stack", string(stack),
				"code", diagnostic.CodeDoctorPluginPanic,
				crashAttr,
			)
			e.recordHandlerPanic(ns, et, r)
		}
	}()
	h(payload)
}

// EmitEngineEvent publishes an event from the engine to the stream system.
// Both engine subscribers and plugin process subscribers receive it.
// Returns the number of plugin processes that received the event (engine
// handler count is intentionally not reported because engine subscribers
// are in-process and always receive synchronously when matching).
//
// The event must use a registered (namespace, eventType) per events.IsValidEvent;
// unknown pairs return an error and deliver to nobody (neither engine handlers
// nor plugin subscribers).
//
// payload is the publisher's typed Go value. In-process subscribers receive
// it directly; plugin-process subscribers receive JSON bytes marshaled once
// per Emit (only when at least one plugin-process subscriber exists).
//
// A payload that states its network instance (events.InstancePayload) does not
// reach an endpoint pinned to another one. Any other payload is an event of the
// default instance. Engine subscribers and endpoints with no pin receive both.
func (s *Server) EmitEngineEvent(namespace, eventType string, payload any) (int, error) {
	return s.deliverEvent(nil, namespace, eventType, "", "", payload)
}

// EmitEngineEventContext publishes an event from the engine while carrying ctx
// into observational taps such as EventRing (recording operation-id when present).
func (s *Server) EmitEngineEventContext(ctx context.Context, namespace, eventType string, payload any) (int, error) {
	return s.deliverEventWithContext(ctx, nil, namespace, eventType, "", "", payload)
}

// Emit satisfies the pkg/ze.EventBus interface. It is a thin alias for
// EmitEngineEvent so engine components can depend on the public ze.EventBus
// type without importing this package directly.
func (s *Server) Emit(namespace, eventType string, payload any) (int, error) {
	return s.EmitEngineEvent(namespace, eventType, payload)
}

// Subscribe satisfies the pkg/ze.EventBus interface. It is a thin alias
// for SubscribeEngineEvent that adapts the handler signature from
// EngineEventHandler (a named type) to a plain func, which is what
// ze.EventBus declares.
func (s *Server) Subscribe(namespace, eventType string, handler func(payload any)) func() {
	if handler == nil {
		return func() {}
	}
	return s.SubscribeEngineEvent(namespace, eventType, EngineEventHandler(handler))
}

// SubscribeEngineEvent registers an engine-side handler for stream events
// matching the given namespace and event type. The returned function marks the
// subscription retired and removes it without blocking; safe to call multiple
// times. A subscription retired before its turn in an in-progress dispatch is
// skipped; an invocation already running when unsubscribe returned finishes.
//
// Handlers fire synchronously from deliverEvent. They must not block on
// external I/O. The handler receives the publisher's typed payload via
// `any`; consumers type-assert to the canonical type documented next to
// the event constant in the publishing package.
//
// Engine subscriptions are parallel to plugin process subscriptions managed
// by SubscriptionManager. Both fire on the same deliverEvent call.
//
// Subscriptions are NOT validated against the event registry: subscribing
// to an unknown (namespace, eventType) pair, or to a per-plugin event type
// that is not yet registered, succeeds silently. Such a subscription is
// dead until the matching emit arrives. This avoids races with per-plugin
// event types like "verify-bgp" that are registered dynamically when the
// plugin starts.
//
// Engine subscribers receive ALL events for the given (namespace, eventType)
// regardless of direction or peer address. Plugin process subscribers can
// filter on direction and peer; engine subscribers cannot. This is intended
// for engine-internal coordination (e.g. config transactions) where direction
// has no meaning.
//
// A nil handler is rejected: the call returns a no-op unsubscribe function
// without registering anything. This catches programmer errors loudly via
// "the handler I just registered never fires" rather than via a nil-pointer
// panic at first dispatch.
func (s *Server) SubscribeEngineEvent(namespace, eventType string, handler EngineEventHandler) func() {
	if s.engineSubscribers == nil {
		return func() {}
	}
	if handler == nil {
		logger().Error("SubscribeEngineEvent called with nil handler",
			"namespace", namespace, "event-type", eventType,
			"code", diagnostic.CodeDoctorInternalDefect)
		raiseServerEvent(diagnostic.CodeDoctorInternalDefect, namespace+" "+eventType, "SubscribeEngineEvent called with nil handler")
		return func() {}
	}
	nsID := events.LookupNamespaceID(namespace)
	etID := events.LookupEventTypeID(eventType)
	id := s.engineSubscribers.register(nsID, etID, handler)
	return func() {
		s.engineSubscribers.unregister(nsID, etID, id)
	}
}

// dispatchEngineEvent is called from deliverEvent's defer to fire any
// engine-side handlers after plugin process delivery completes. The
// (namespace, eventType) pair is already validated by deliverEvent before
// the defer is registered, so this method does no further validation
// beyond the nil-check on the registry.
func (s *Server) dispatchEngineEvent(ns events.NamespaceID, et events.EventTypeID, payload any) {
	if s.engineSubscribers == nil {
		return
	}
	s.engineSubscribers.dispatch(ns, et, payload)
}
