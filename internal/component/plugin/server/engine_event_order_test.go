// Design: docs/architecture/api/process-protocol.md -- engine-side stream pub/sub
// Related: engine_event.go -- dispatch

package server

import (
	"slices"
	"testing"
)

// Goal: the handlers of one event run in the order they subscribed.
// Method: subscribe eight, end one, subscribe another, and emit many times,
// because the order of a map changes from one read to the next.
//
// VALIDATES: a later subscriber hears an event after the earlier ones acted on it.
// PREVENTS: fib-kernel hearing selection-complete before BGP's start hook took the
// stale routes out of the Loc-RIB. fib-kernel then sweeps a kernel route before the
// route of another protocol takes its place.
func TestEngineHandlersRunInSubscriptionOrder(t *testing.T) {
	subs := newEngineEventSubscribers()
	var ran []int
	subscribe := func(n int) uint64 {
		return subs.register(nsID("config"), etID("applied"), func(any) { ran = append(ran, n) })
	}
	var third uint64
	for n := range 8 {
		id := subscribe(n)
		if n == 3 {
			third = id
		}
	}
	subs.unregister(nsID("config"), etID("applied"), third)
	subscribe(8)

	want := []int{0, 1, 2, 4, 5, 6, 7, 8}
	for round := range 20 {
		ran = nil
		subs.dispatch(nsID("config"), etID("applied"), `payload`)
		if !slices.Equal(ran, want) {
			t.Fatalf("round %d: handlers ran in the order %v, want %v", round, ran, want)
		}
	}
}
