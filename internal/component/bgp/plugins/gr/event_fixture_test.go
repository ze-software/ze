// Design: docs/guide/graceful-restart.md -- original physical GR event fixtures.
package gr

import "testing"

// grEventFixtureOwner is the captured owner grEventFixture binds its original
// sent OPEN to.
const grEventFixtureOwner uint64 = 701

// grEventFixture binds an original sent OPEN and owns its state-manager timers.
// Callers MUST supply the captured connection used by their events, whose
// owner MUST be grEventFixtureOwner; cleanup MUST retire this manager's same
// original owner after the test.
func grEventFixture(t testing.TB, address string, connection uint64) *grPlugin {
	t.Helper()
	source := grFixtureSource(t, address, grEventFixtureOwner, connection)
	gp := &grPlugin{
		peerCaps:     make(map[uint64]*grPeerCap),
		peerLLGRCaps: make(map[uint64]*llgrPeerCap),
		state:        grFixtureState(t, source, nil),
	}
	gp.recordSentLLGR(source, nil)
	return gp
}
