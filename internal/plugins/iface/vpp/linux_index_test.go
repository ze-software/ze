// Design: docs/architecture/iface/logical-name-resolution.md -- the index for a route of Linux
// Related: host_side_state.go -- ownLinuxIndex, under test

package ifacevpp

import (
	"errors"
	"testing"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// VALIDATES: an interface with a pair answers the index of its Linux device, also while the next
// apply runs. One with no pair, one after VPP connected again, and one whose device is in another
// namespace answer an error.
// PREVENTS: a route of Linux through the device that has the number VPP gave the interface.
//
// MUTATION: answer index from LinuxIndex, let begin forget settled, or drop a test of
// ownLinuxIndex.
func TestLinuxIndexIsThatOfThePair(t *testing.T) {
	wantNone := func(t *testing.T, b *vppBackendImpl, title string) {
		t.Helper()
		if got, err := b.LinuxIndex(int(pairPort)); !errors.Is(err, errNoLinuxDevice) {
			t.Errorf("%s: LinuxIndex = %d, %v, want errNoLinuxDevice", title, got, err)
		}
	}
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	prepare(t, b)
	wantNone(t, b, "before the pair")
	ensure(t, b, "eth0")
	for range 2 {
		if got, err := b.LinuxIndex(int(pairPort)); err != nil || got != vpp.devices["eth0"] {
			t.Errorf("LinuxIndex = %d, %v, want %d", got, err, vpp.devices["eth0"])
		}
		b.hostSides.begin() // the next apply starts
	}
	b.hostSides.setUnread()
	wantNone(t, b, "after a new connection")

	_, named := newPairVPP(t, vppcomp.LCPSettings{Netns: "core"})
	netnsFixture(t, "", "core")
	prepare(t, named)
	ensure(t, named, "eth0")
	if _, _, held := named.pairOf("eth0"); !held {
		t.Fatal("the port has no pair in the named namespace, so the case shows nothing")
	}
	wantNone(t, named, "in another namespace")
}
