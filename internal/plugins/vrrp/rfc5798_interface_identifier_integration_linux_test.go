//go:build linux

// Design: docs/architecture/vrrp/vrrp-macvlan-vmac-dataplane.md -- which device forms an interface identifier
// Related: rfc9568_vmac_link_local_integration_linux_test.go -- linkLocalEUI64, linkLocalHeld, and the macvlan half
package vrrp

import (
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/internal/test/userns"
)

// TestVRRPParentDerivesItsOwnInterfaceIdentifier checks that the interface an
// IPv6 virtual router protects still forms its interface identifier from its
// own MAC address, the Modified EUI-64 way RFC 2464 Section 4 describes.
//
// Method: the group's macvlan is created on the parent and both devices get the
// product's IPv6 recipe. The parent then goes down, which removes its link-local,
// and up, so the kernel forms the identifier again with VRRP in place.
func TestVRRPParentDerivesItsOwnInterfaceIdentifier(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// RFC requirement: RFC5798-7.4-1 positive -- with an IPv6 virtual router's macvlan and sysctl recipe on it, an interface brought up holds the link-local whose interface identifier is the Modified EUI-64 of the interface's own MAC address, and none built from the virtual router MAC
	w := newGatewayWire(t)
	parent := w.parent.Attrs().Name
	vmac := packet.VirtualMAC(packet.V6, 27)
	if err := w.backend.CreateMacvlanDevice(iface.MacvlanSpec{
		Name: "zi6", Parent: parent, MAC: macString(vmac),
		Mode: iface.MacvlanModePrivate, Alias: "ze:owned:interface-identifier-proof",
	}); err != nil {
		t.Fatal(err)
	}
	if err := applyDataplaneSysctls(parent, "zi6", familyIPv6); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { revertDataplaneSysctls(parent, "zi6", familyIPv6) })

	link := gatewayLink(t, parent)
	own := linkLocalEUI64([6]byte(link.Attrs().HardwareAddr))
	if err := netlink.LinkSetDown(link); err != nil {
		t.Fatal(err)
	}
	awaitLinkLocal := func(held bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); linkLocalHeld(t, link, own) != held; {
			if time.Now().After(deadline) {
				t.Fatalf("%s holds %s = %v, want %v", parent, own, !held, held)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	awaitLinkLocal(false)
	if err := netlink.LinkSetUp(link); err != nil {
		t.Fatal(err)
	}
	awaitLinkLocal(true)
	if virtual := linkLocalEUI64(vmac); linkLocalHeld(t, link, virtual) {
		t.Fatalf("%s holds %s, built from the virtual router MAC", parent, virtual)
	}
}
