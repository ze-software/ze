// Design: docs/architecture/core-design.md -- namespaced event bus (typed payloads)
//
// EventBus is the typed pub/sub interface for cross-component communication
// within the Ze process. In-process subscribers (engine Go code and internal
// plugins running as goroutines) receive the publisher's Go value directly
// via `any`. External plugin processes receive a JSON string marshaled
// lazily inside the bus, at most once per Emit, only when at least one
// external subscriber exists.
//
// The canonical payload type for each (namespace, eventType) pair is fixed by
// the publishing package and documented next to the event constant in that
// package's events subpackage. Consumers type-assert on receive.

package ze

// EventBus is the namespaced pub/sub interface for cross-component
// communication within the Ze process.
//
// Events are addressed by (namespace, eventType) pairs. The namespace
// represents a publishing component (e.g. "bgp", "sysrib", "interface")
// and the eventType identifies the specific event within that namespace
// (e.g. "best-change", "listener-ready", "addr-added").
//
// Payloads are typed Go values, passed as `any`. In-process subscribers
// receive the original value with zero serialization. External plugin
// processes receive JSON bytes; the marshal happens at most once per Emit,
// only when at least one external subscriber exists. For signal-only events
// a nil payload is valid.
//
// Both engine components and internal plugins use this single interface,
// so external plugin authors who fork ze and add a new component import
// only this package -- not internal/component/plugin/server.
type EventBus interface {
	// Emit publishes an event to all subscribers matching the given
	// namespace and eventType. In-process subscribers receive payload
	// directly. External plugin-process subscribers receive a JSON
	// marshaling of payload (produced once per Emit when any external
	// subscriber exists). Returns the number of plugin-process
	// subscribers that received the event; engine subscribers always
	// receive synchronously and are not counted.
	//
	// The (namespace, eventType) pair MUST be registered in the engine's
	// event registry. Unknown pairs return a non-nil error and the event
	// is not delivered to anybody.
	//
	// payload may be nil for signal-only events. Producers that have
	// nothing but bytes may pass a json.RawMessage; subscribers receive
	// the same json.RawMessage.
	Emit(namespace, eventType string, payload any) (int, error)

	// Subscribe registers an in-process handler for events matching
	// (namespace, eventType). The handler runs synchronously when an
	// event is emitted and MUST NOT block on I/O.
	//
	// The in-process handlers of one event run one after the other in the
	// order they subscribed, a handler that subscribes again goes last, and
	// two concurrent emits are not ordered with each other.
	//
	// The handler receives the publisher's typed payload via `any`;
	// consumers type-assert to the documented payload type for that
	// (namespace, eventType). The canonical type is documented next to
	// the event constant in the publishing package's events subpackage.
	//
	// Subscribers MUST treat the payload as read-only. When the payload
	// is a pointer (the common case for large structs like
	// *BestChangeBatch), every engine subscriber receives the SAME
	// pointer; mutating the value would race with peer subscribers. If
	// a subscriber needs to retain or modify state derived from the
	// payload, it must copy what it needs.
	//
	// Returns an unsubscribe function. Calling the returned function
	// marks the subscription retired and removes the handler without
	// blocking. Safe to call multiple times: subsequent calls are no-ops.
	//
	// Dispatch checks each subscription's retired mark immediately before
	// invoking its handler, so a subscription retired before its turn in
	// an in-progress snapshot is skipped. An invocation already running
	// when unsubscribe returned finishes, and a call whose check passed
	// just before unsubscribe returned also runs, because waiting in
	// unsubscribe would deadlock self-unsubscribing handlers and callers
	// holding a lock the handler takes. Subscribers that replace or close
	// state their handler reads MUST guard that state under their own
	// lock.
	//
	// A nil handler returns a no-op unsubscribe and registers nothing.
	Subscribe(namespace, eventType string, handler func(payload any)) (unsubscribe func())
}
