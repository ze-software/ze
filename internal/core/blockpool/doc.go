// Design: docs/architecture/buffer-architecture.md -- Choosing a pool

// Package blockpool provides a typed, bounded pool of equal runs of slots. It
// takes memory in blocks when it needs them, so an idle owner holds none.
//
// Use it for records that many owners hold for a long time, such as one event
// history for each subscriber session. The slots can be any Go type. They can
// contain strings, pointers and time.Time, which a pool of bytes can not hold:
// the garbage collector does not see a pointer that is stored in a []byte.
//
// Use another pool for another shape. "Choosing a pool" in
// docs/architecture/buffer-architecture.md compares them:
//
//   - Bytes that goroutines share for a short time: internal/core/bufpool.
//   - BGP read and forward buffers under a byte budget: BufMux, in
//     internal/component/bgp/reactor/bufmux.go.
//   - Equal attribute values stored once: internal/component/bgp/attrtable.
//
// A caller takes a run with Get and gives the same run back with Put:
//
//	histories := blockpool.New[Event](maxSessions, eventsPerSession)
//	events := histories.Get() // nil when maxSessions runs are out
//	histories.Put(events)     // cleared, and ready for the next session
package blockpool
