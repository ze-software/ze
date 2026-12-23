//go:build linux

// Design: docs/architecture/iface/management.md -- a device made for a network instance never is up outside it
// Related: instance_create_linux.go -- placement, placedCreator

package ifacenetlink

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-3-linux-instances AC-1 -- a device of each kind that Ze makes for an
// instance has the device of that instance as its master in each link message that says it
// is up. A bond stays down, in its instance. The end of a veth pair that belongs to the
// default instance has no master.
// Method: read the link messages of the kernel, which has one for each change.
// PREVENTS: a new interface that takes packets with the routes of the default instance for
// the time between its creation and its join.
//
// MUTATION: take place.join out of placement.setUp or createBond, or
// setMasterLocked out of startLocked.
func TestCreatedDeviceIsNeverUpOutsideItsInstanceNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	backend := instanceBackend(t)
	addInstance(t, backend, "red", redTable, redMark)
	red := readLink(t, "red").Attrs().Index
	vrftest.AddDummy(t, "par0", nil)
	inRed := backend.CreatorIn(func(device string) string {
		if device == "vout0" {
			return ""
		}
		return "red"
	})
	messages := watchLinks(t)

	for _, tc := range []struct {
		device    string
		create    func() error
		staysDown bool
	}{
		{device: "dum0", create: func() error { return inRed.CreateDummy("dum0") }},
		{device: "vin0", create: func() error { return inRed.CreateVeth("vin0", "vout0") }},
		{device: "vin1", create: func() error { return inRed.CreateVeth("vout1", "vin1") }},
		{device: "bri0", create: func() error { return inRed.CreateBridge("bri0") }},
		{device: "par0.7", create: func() error { return inRed.CreateVLAN(iface.VLANSpec{Parent: "par0", VLANID: 7}) }},
		{device: "tun0", create: func() error {
			return inRed.CreateTunnel(iface.TunnelSpec{
				Kind: iface.TunnelKindGRE, Name: "tun0", LocalAddress: "192.0.2.1", RemoteAddress: "192.0.2.2", TTL: 64, TTLSet: true,
			})
		}},
		{device: "wg0", create: func() error { return inRed.CreateWireguardDevice("wg0") }},
		{device: "xfr0", create: func() error { return inRed.CreateXFRM(iface.XFRMSpec{Name: "xfr0", IfID: 7}) }},
		{device: "bnd0", create: func() error { return inRed.CreateBond(iface.BondSpec{Name: "bnd0"}) }, staysDown: true},
	} {
		t.Run(tc.device, func(t *testing.T) {
			err := tc.create()
			if errors.Is(err, unix.EOPNOTSUPP) {
				t.Skipf("this kernel has no driver for the device: %v", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			sawUp := false
			for _, update := range messages.of(t, tc.device) {
				if update.Flags&unix.IFF_UP == 0 {
					continue
				}
				sawUp = true
				if update.Attrs().MasterIndex != red {
					t.Errorf("a link message says up with master %d, want red (%d)", update.Attrs().MasterIndex, red)
				}
			}
			if sawUp == tc.staysDown {
				t.Errorf("a link message says up: %v, want %v", sawUp, !tc.staysDown)
			}
			if got := readLink(t, tc.device).Attrs().MasterIndex; got != red {
				t.Errorf("the device has master %d, want red (%d)", got, red)
			}
		})
	}
	outside := readLink(t, "vout0")
	if outside.Attrs().MasterIndex != 0 || !isUp(outside) {
		t.Errorf("the veth end of the default instance has master %d and up %v, want 0 and true", outside.Attrs().MasterIndex, isUp(outside))
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-1 -- a device whose instance has no device is
// not left behind. A VLAN is, down, and the next creation puts it in its instance.
// A VLAN that joined and could not be set up is in the default instance after a creation
// there.
// PREVENTS: a device of a named instance that runs in the default one after an error, and
// a VLAN of the default instance that runs in a named one.
//
// MUTATION: take rollbackNativeCreate out of the error path of createDummy or createXFRM,
// let startLocked set the VLAN up after an error of the join, or take setMasterLocked out
// of it.
func TestCreationWithNoInstanceDeviceNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	backend := instanceBackend(t)
	addInstance(t, backend, "red", redTable, redMark)
	vrftest.AddDummy(t, "par0", nil)
	inAbsent := backend.CreatorIn(func(string) string { return "absent" })

	for device, create := range map[string]func() error{
		"dum0": func() error { return inAbsent.CreateDummy("dum0") },
		"vin0": func() error { return inAbsent.CreateVeth("vin0", "vout0") },
		"xfr0": func() error { return inAbsent.CreateXFRM(iface.XFRMSpec{Name: "xfr0", IfID: 7}) },
		"bnd0": func() error { return inAbsent.CreateBond(iface.BondSpec{Name: "bnd0"}) },
	} {
		err := create()
		if errors.Is(err, unix.EOPNOTSUPP) {
			continue
		}
		if err == nil {
			t.Errorf("%s was made in an instance that has no device", device)
		}
		if _, err := netlink.LinkByName(device); err == nil {
			t.Errorf("%s was left behind", device)
		}
	}

	unit := iface.VLANSpec{Parent: "par0", VLANID: 9}
	if err := inAbsent.CreateVLAN(unit); err == nil {
		t.Fatal("a VLAN was made in an instance that has no device")
	}
	if isUp(readLink(t, "par0.9")) {
		t.Error("the VLAN that could not join is up")
	}
	if err := backend.CreatorIn(func(string) string { return "red" }).CreateVLAN(unit); err != nil {
		t.Fatal(err)
	}
	link := readLink(t, "par0.9")
	if !isUp(link) {
		t.Error("the VLAN is down after the second creation")
	}
	if got, want := link.Attrs().MasterIndex, readLink(t, "red").Attrs().Index; got != want {
		t.Errorf("the VLAN has master %d, want red (%d)", got, want)
	}

	// The kernel does not set a VLAN up over a parent that is down.
	if err := netlink.LinkSetDown(readLink(t, "par0")); err != nil {
		t.Fatal(err)
	}
	moved := iface.VLANSpec{Parent: "par0", VLANID: 10}
	if err := backend.CreatorIn(func(string) string { return "red" }).CreateVLAN(moved); err == nil {
		t.Fatal("a VLAN was set up over a parent that is down")
	}
	if readLink(t, "par0.10").Attrs().MasterIndex == 0 {
		t.Fatal("the VLAN did not join red, so nothing has to take it out")
	}
	if err := netlink.LinkSetUp(readLink(t, "par0")); err != nil {
		t.Fatal(err)
	}
	if err := backend.CreateVLAN(moved); err != nil {
		t.Fatal(err)
	}
	link = readLink(t, "par0.10")
	if !isUp(link) || link.Attrs().MasterIndex != 0 {
		t.Errorf("the VLAN of the default instance is up: %v, with master %d; want true and 0", isUp(link), link.Attrs().MasterIndex)
	}
}

// VALIDATES: a VLAN has the right master before it is set up: it leaves the VRF device of
// an earlier start that failed, or goes from it to another. A port of a bridge stays one in
// the default instance, and is refused for a named one.
// Method: record the calls of startLocked, with no kernel.
// PREVENTS: a VLAN that is up in the wrong instance.
//
// MUTATION: take setMasterLocked out of startLocked, call it after ops.up, or take the
// test of the VRF device out of it.
func TestStartMovesTheVLANFirst(t *testing.T) {
	links := map[string]netlink.Link{
		"red":  vrfDevice(redIndex, "red", 1001, ""),
		"blue": vrfDevice(blueIndex, "blue", 1003, ""),
		"br0":  &netlink.Bridge{LinkAttrs: netlink.LinkAttrs{Name: "br0", Index: 77}},
	}
	for _, tc := range []struct {
		name     string
		master   int
		instance string
		calls    []string
		refused  bool
	}{
		{"new in the default instance", 0, "", []string{"up"}, false},
		{"new in red", 0, "red", []string{"join " + strconv.Itoa(redIndex), "up"}, false},
		{"in red already", redIndex, "red", []string{"up"}, false},
		{"from red to the default instance", redIndex, "", []string{"join 0", "up"}, false},
		{"from red to blue", redIndex, "blue", []string{"join " + strconv.Itoa(blueIndex), "up"}, false},
		{"a port in the default instance", 77, "", []string{"up"}, false},
		{"a port for red", 77, "red", nil, true},
		{"a master that is gone", 78, "", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			resources := &nativeVLANResources{ops: &nativeVLANOps{
				byName: func(name string) (netlink.Link, error) { return links[name], nil },
				byIndex: func(index int) (netlink.Link, error) {
					for _, link := range links {
						if link.Attrs().Index == index {
							return link, nil
						}
					}
					return nil, netlink.LinkNotFoundError{}
				},
				join: func(_ netlink.Link, master int) error {
					calls = append(calls, "join "+strconv.Itoa(master))
					return nil
				},
				up: func(netlink.Link) error { calls = append(calls, "up"); return nil },
			}}
			vlan := &netlink.Vlan{LinkAttrs: netlink.LinkAttrs{Name: "par0.7", Index: 7, MasterIndex: tc.master}}
			err := resources.startLocked(vlan, func(string) string { return tc.instance })
			if (err != nil) != tc.refused {
				t.Errorf("error %v, want one: %v", err, tc.refused)
			}
			if !slices.Equal(calls, tc.calls) {
				t.Errorf("calls %q, want %q", calls, tc.calls)
			}
		})
	}
}
