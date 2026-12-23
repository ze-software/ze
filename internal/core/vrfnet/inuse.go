// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Overview: vrfnet.go -- what a named network instance is
// Related: links_linux.go -- InstanceTable, which reads Ze's mark

package vrfnet

import (
	"sync"
	"sync/atomic"
)

// inUse is the answer of InUse. It is set once and never cleared: a router whose last
// instance goes keeps the cost of asking, and no reader has to follow a second change.
var inUse atomic.Bool

// MarkInUse records that this router has a named network instance, or is about to have
// one. Safe for concurrent use.
//
// The code that makes the VRF devices of Ze MUST call it before it makes the first one.
// A reader that finds such a device calls it too: the device can come from an earlier run
// of Ze.
func MarkInUse() { inUse.Store(true) }

// InUse reports whether MarkInUse was called in this process. While it answers false, a
// reader of interface addresses may take each of them as one of the default instance, and
// ask the kernel nothing. Safe for concurrent use.
//
// No address stays misplaced between the two calls. An answer of false is older than the
// first VRF device, so the address was read before its interface joined an instance. The
// kernel sends the link message of that join later, and the reader moves the address when
// it reads the message. A device made by another program is known by its own link message,
// which comes before the message of any join to it.
func InUse() bool { return inUse.Load() }

// Presence is what this process knows about named network instances on the router.
type Presence uint8

const (
	// PresenceUnspecified is no answer.
	PresenceUnspecified Presence = iota
	// PresenceUnknown says that nobody watches the links, so a reader has to look for an
	// instance itself.
	PresenceUnknown
	// PresenceNone says that a watcher of the links has seen no instance.
	PresenceNone
	// PresenceInUse is the answer true of InUse.
	PresenceInUse
)

// watchers counts the callers of Watching that did not withdraw yet.
var watchers atomic.Int64

// Watching records that the caller sees each link of the router from now on, and will
// call MarkInUse for the first device of an instance. withdraw takes that back. Both are
// safe for concurrent use, and a second withdraw does nothing.
//
// The caller MUST have read a complete list of the links that was asked for after its
// subscription, and MUST have called MarkInUse for a device in it. It MUST call withdraw
// when it stops, and as soon as it can have missed a link message.
func Watching() (withdraw func()) {
	watchers.Add(1)
	var once sync.Once
	return func() { once.Do(func() { watchers.Add(-1) }) }
}

// CurrentPresence answers what this process knows, with no request to the kernel. Safe
// for concurrent use.
func CurrentPresence() Presence {
	// The watcher marks before it says that it watches. Read in the other order, a mark
	// between the two reads would be missed.
	watched := watchers.Load() > 0
	if InUse() {
		return PresenceInUse
	}
	if watched {
		return PresenceNone
	}
	return PresenceUnknown
}
