// Design: docs/architecture/iface/logical-name-resolution.md -- the Linux control device for a VPP interface
// Related: host_side_state.go -- ownLinuxDevice, under test

package ifacevpp

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: an interface with a pair answers the Linux control device (name
// and index) of its pair, also while the next apply runs. One with no pair,
// one after VPP connected again, and one whose device is in another namespace
// answer a structured *opererr.Error wrapping errNoLinuxDevice.
// PREVENTS: a route of Linux through the device that has the number VPP gave the interface.
//
// MUTATION: answer index from LinuxControlDevice, let begin forget settled, or drop a test of
// ownLinuxDevice.
func TestLinuxIndexIsThatOfThePair(t *testing.T) {
	wantNone := func(t *testing.T, b *vppBackendImpl, title string) {
		t.Helper()
		got, err := b.LinuxControlDevice(int(pairPort))
		if !errors.Is(err, errNoLinuxDevice) {
			t.Errorf("%s: LinuxControlDevice = %+v, %v, want errNoLinuxDevice", title, got, err)
		}
		if _, ok := errors.AsType[*opererr.Error](err); !ok {
			t.Errorf("%s: error %T is not *opererr.Error", title, err)
		}
	}
	vpp, b := newPairVPP(t, vppcomp.LCPSettings{})
	prepare(t, b)
	wantNone(t, b, "before the pair")
	ensure(t, b, "eth0")
	want := iface.LinuxControlDevice{Name: "eth0", Index: vpp.devices["eth0"]}
	for range 2 {
		if got, err := b.LinuxControlDevice(int(pairPort)); err != nil || got != want {
			t.Errorf("LinuxControlDevice = %+v, %v, want %+v", got, err, want)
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
