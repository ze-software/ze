// Design: docs/architecture/bfd.md -- when a Down closes an adjacency.
// Related: events.go -- StateChange, PreviousState
// RFC: standards/rfc/short/rfc5882.md -- Sections 3.3, 4.2 and 4.2.1
package api

import "testing"

// TestPathFailed gives each kind of change to the one question clients ask.
//
// VALIDATES: a Down that left Up, or whose previous state is unknown, is a path
// failure. A Down that left Init or AdminDown, one the neighbor's AdminDown
// caused, a snapshot and every other state are not.
// PREVENTS: a handshake that did not complete closing a working adjacency, and a
// producer that leaves Previous unset hiding a real failure.
// MUTATION: drop any one of the guards of PathFailed.
func TestPathFailed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change StateChange
		want   bool
	}{
		{"up-to-down", StateChange{State: StateDown, Previous: PreviousStateOf(StateUp)}, true},
		{"unknown-to-down", StateChange{State: StateDown}, true},
		{"init-to-down", StateChange{State: StateDown, Previous: PreviousStateOf(StateInit)}, false},
		{"admindown-to-down", StateChange{State: StateDown, Previous: PreviousStateOf(StateAdminDown)}, false},
		{"neighbor-admindown", StateChange{State: StateDown, RemoteAdminDown: true, Previous: PreviousStateOf(StateUp)}, false},
		{"snapshot", StateChange{State: StateDown, Initial: true}, false},
		{"up-to-admindown", StateChange{State: StateAdminDown, Previous: PreviousStateOf(StateUp)}, false},
		{"init-to-up", StateChange{State: StateUp, Previous: PreviousStateOf(StateInit)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.change.PathFailed(); got != tc.want {
				t.Fatalf("PathFailed() = %v, want %v for %+v", got, tc.want, tc.change)
			}
		})
	}
}

// TestMissedPathFailureIsAPathFailure sets the flag on changes that report no
// failure of their own.
//
// VALIDATES: the change that stands for a discarded failure answers true in every
// state, and when the neighbor's AdminDown caused its Down.
// PREVENTS: a client that was behind keeping an adjacency over a failed path
// because the newest state is a harmless one.
// MUTATION: test MissedPathFailure after the State test of PathFailed.
func TestMissedPathFailureIsAPathFailure(t *testing.T) {
	for _, change := range []StateChange{
		{State: StateUp, Previous: PreviousStateOf(StateInit)},
		{State: StateInit, Previous: PreviousStateOf(StateDown)},
		{State: StateAdminDown, Previous: PreviousStateOf(StateUp)},
		{State: StateDown, Previous: PreviousStateOf(StateInit)},
		{State: StateDown, RemoteAdminDown: true, Previous: PreviousStateOf(StateUp)},
	} {
		if change.PathFailed() {
			t.Fatalf("%+v is a path failure without the flag, so the case proves nothing", change)
		}
		change.MissedPathFailure = true
		if !change.PathFailed() {
			t.Fatalf("PathFailed() = false for %+v", change)
		}
	}
}

// TestEntered separates a transition from an event that repeats a state.
//
// VALIDATES: only a known previous state that differs from the new one answers
// true.
// PREVENTS: an unset Previous, or a Down sent again, moving a client's entry time.
// MUTATION: answer true for an unknown previous state.
func TestEntered(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change StateChange
		want   bool
	}{
		{"init-to-up", StateChange{State: StateUp, Previous: PreviousStateOf(StateInit)}, true},
		{"admindown-to-down", StateChange{State: StateDown, Previous: PreviousStateOf(StateAdminDown)}, true},
		{"down-sent-again", StateChange{State: StateDown, RemoteAdminDown: true, Previous: PreviousStateOf(StateDown)}, false},
		{"unknown", StateChange{State: StateUp}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.change.Entered(); got != tc.want {
				t.Fatalf("Entered() = %v, want %v for %+v", got, tc.want, tc.change)
			}
		})
	}
}
