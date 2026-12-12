// Design: docs/guide/graceful-restart.md -- original physical GR event fixtures.
package gr

import "testing"

// grEventFixtureOwner is the captured owner grEventFixture binds its original
// sent OPEN to.
const grEventFixtureOwner uint64 = 701

// grEventFixtureConnection is the captured connection grEventFixture binds its
// original sent OPEN to. Callers' events MUST carry it.
const grEventFixtureConnection uint64 = 41

// grEventFixture binds an original sent OPEN and owns its state-manager timers.
// The captured connection is grEventFixtureConnection, whose owner is
// grEventFixtureOwner; cleanup MUST retire this manager's same original owner
// after the test.
func grEventFixture(t testing.TB, address string) *grPlugin {
	t.Helper()
	source := grFixtureSource(t, address, grEventFixtureOwner, grEventFixtureConnection)
	gp := &grPlugin{
		peerCaps:     make(map[uint64]*grPeerCap),
		peerLLGRCaps: make(map[uint64]*llgrPeerCap),
		state:        grFixtureState(t, source, nil),
	}
	gp.recordSentLLGR(source, nil)
	return gp
}
