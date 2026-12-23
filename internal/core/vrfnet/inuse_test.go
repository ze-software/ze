// Design: docs/architecture/iface/management.md -- VRF devices, their members and sockets
// Related: inuse.go -- MarkInUse, InUse, Watching, CurrentPresence

package vrfnet

import "testing"

// VALIDATES: a router has no network instance until MarkInUse, and has one from then on.
// PREVENTS: every reader of addresses asking the kernel on a router with no instance.
//
// MUTATION: make MarkInUse store nothing.
func TestInUseFollowsMarkInUse(t *testing.T) {
	previous := inUse.Load()
	t.Cleanup(func() { inUse.Store(previous) })
	inUse.Store(false)
	if InUse() {
		t.Fatal("in use before the first mark")
	}
	MarkInUse()
	if !InUse() {
		t.Fatal("not in use after the mark")
	}
}

// VALIDATES: nothing is known until somebody watches the links, and again after the last
// watcher withdrew. An instance is known whether or not somebody watches.
// PREVENTS: a reader that asks the kernel nothing after the watcher lost a link message.
//
// MUTATION: take the once out of Watching, the watched test out of CurrentPresence, or
// ask for watched before InUse there.
func TestPresenceFollowsTheWatchers(t *testing.T) {
	previous, watching := inUse.Load(), watchers.Load()
	t.Cleanup(func() { inUse.Store(previous); watchers.Store(watching) })
	inUse.Store(false)
	watchers.Store(0)
	expect := func(what string, want Presence) {
		t.Helper()
		if got := CurrentPresence(); got != want {
			t.Errorf("%s: presence %d, want %d", what, got, want)
		}
	}
	expect("at the start", PresenceUnknown)
	first, second := Watching(), Watching()
	expect("with two watchers", PresenceNone)
	first()
	first()
	expect("with one watcher left", PresenceNone)
	MarkInUse()
	expect("with an instance and a watcher", PresenceInUse)
	inUse.Store(false)
	second()
	expect("after the last watcher", PresenceUnknown)
	MarkInUse()
	expect("with an instance and no watcher", PresenceInUse)
}
