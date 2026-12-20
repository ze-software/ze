// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- detector events delivered to a responder over the plugin protocol
// Related: event.go -- the four detector events this file declares and decodes

package ddosevent

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

// LocalBus is a responder plugin's own dispatch of the detector's events,
// inside its process, whichever way it runs. The daemon delivers each event
// the plugin declared (DetectorReceives) over the plugin protocol, on
// DirectBridge in the daemon and over the connection when forked, and Deliver
// re-emits it here. The plugin subscribes its handlers here, so an event that
// arrives while nothing is subscribed reaches nobody.
//
// The daemon's EventBus is a Go value only a plugin in the daemon's own
// process can hold. A responder that subscribed on it, or on a plugin-local bus
// nothing fed, started cleanly when forked and never heard an attack: the
// defect of ddos-flowspec, then of ddos-flowtriq, that this type replaced.
//
// Safe for concurrent use.
type LocalBus struct {
	mu   sync.Mutex
	next uint64
	subs map[string]map[uint64]func(any)
}

var _ ze.EventBus = (*LocalBus)(nil)

// NewLocalBus returns an empty LocalBus.
func NewLocalBus() *LocalBus {
	return &LocalBus{subs: make(map[string]map[uint64]func(any))}
}

func localBusKey(namespace, eventType string) string {
	var tb textbuf.Buffer
	return tb.Str(namespace).Byte('/').Str(eventType).String()
}

// Emit delivers payload synchronously to local subscribers of (namespace,
// eventType) in subscription order. Returns 0 because a process-local bus has
// no external plugin-process subscribers.
func (b *LocalBus) Emit(namespace, eventType string, payload any) (int, error) {
	key := localBusKey(namespace, eventType)
	b.mu.Lock()
	bucket := b.subs[key]
	if len(bucket) == 0 {
		b.mu.Unlock()
		return 0, nil
	}
	ids := slices.Sorted(maps.Keys(bucket))
	handlers := make([]func(any), 0, len(ids))
	for _, id := range ids {
		handlers = append(handlers, bucket[id])
	}
	b.mu.Unlock()
	for _, h := range handlers {
		h(payload)
	}
	return 0, nil
}

// Subscribe registers handler for (namespace, eventType) and returns an
// idempotent unsubscribe function. A nil handler registers nothing.
func (b *LocalBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if handler == nil {
		return func() {}
	}
	key := localBusKey(namespace, eventType)
	b.mu.Lock()
	b.next++
	id := b.next
	bucket := b.subs[key]
	if bucket == nil {
		bucket = make(map[uint64]func(any))
		b.subs[key] = bucket
	}
	bucket[id] = handler
	b.mu.Unlock()

	return func() {
		b.mu.Lock()
		if cur := b.subs[key]; cur != nil {
			delete(cur, id)
			if len(cur) == 0 {
				delete(b.subs, key)
			}
		}
		b.mu.Unlock()
	}
}

// DetectorReceives declares the detector's four events as bus receptions. The
// daemon activates a declared reception at Stage 5 for an in-daemon and a
// forked run alike, so a responder that declares these hears the detector
// however either of them runs. A responder puts this list on both its registry
// registration and its Stage 1 SDK declaration, so the delivery graph and
// `| implied` show the same wiring for both runs.
func DetectorReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: Namespace + ":" + Detected.EventType()},
		{Message: Namespace + ":" + Characterized.EventType()},
		{Message: Namespace + ":" + Ongoing.EventType()},
		{Message: Namespace + ":" + Cleared.EventType()},
	}
}

// Deliver decodes one event the daemon delivered (an rpc.EventEnvelope, which
// the plugin opts into with SetEnvelope) into its registered type and emits it
// on dispatch, where the subscribed handlers run before this returns. An event
// outside DetectorReceives, or a payload that does not decode, is refused with
// an error the SDK answers the daemon with, never dropped in silence.
func Deliver(dispatch ze.EventBus, text string) error {
	envelope, err := rpc.ParseEventEnvelope(text)
	if err != nil {
		return fmt.Errorf("decode the delivered DDoS event envelope: %w", err)
	}
	if envelope.Namespace != Namespace {
		return fmt.Errorf("delivered event %s/%s is not a DDoS detector event declared in the receives",
			envelope.Namespace, envelope.Event)
	}
	switch envelope.Event {
	case Detected.EventType():
		return emitDelivered(dispatch, Detected, envelope.Payload)
	case Characterized.EventType():
		return emitDelivered(dispatch, Characterized, envelope.Payload)
	case Ongoing.EventType():
		return emitDelivered(dispatch, Ongoing, envelope.Payload)
	case Cleared.EventType():
		return emitDelivered(dispatch, Cleared, envelope.Payload)
	}
	return fmt.Errorf("delivered event %s/%s is not a DDoS detector event declared in the receives",
		envelope.Namespace, envelope.Event)
}

// emitDelivered decodes payload as the event's registered type and emits it on
// dispatch.
func emitDelivered[T any](dispatch ze.EventBus, event *events.Event[*T], payload json.RawMessage) error {
	var value T
	if err := json.Unmarshal(payload, &value); err != nil {
		return fmt.Errorf("decode delivered %s/%s: %w", event.Namespace(), event.EventType(), err)
	}
	_, err := event.Emit(dispatch, &value)
	return err
}
