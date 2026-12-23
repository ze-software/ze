// Design: docs/architecture/iface/management.md -- a device made for a network instance never is up outside it
// Overview: ifacenetlink.go -- package hub
// Related: instance_linux.go -- the devices of the instances and their members

//go:build linux

package ifacenetlink

import (
	"fmt"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/component/iface"
)

// placement answers the network instance of a new device by its kernel name, and "" for
// the default one. A nil placement puts every device in the default one.
//
// Every kind joins between its creation and its set-up. The kernel makes a device down,
// and a device that is down takes no packet and has no address. The library does not send
// a master in the message that creates a device: it asks for it in a second message, and
// its error then does not tell whether the device was made.
type placement func(device string) string

func (place placement) instanceOf(link netlink.Link) string {
	if place == nil {
		return ""
	}
	return place(link.Attrs().Name)
}

// join puts a new device, which MUST be down, in its instance.
func (place placement) join(link netlink.Link) error {
	instance := place.instanceOf(link)
	if instance == "" {
		return nil
	}
	device, err := instanceDevice(instance)
	if err != nil {
		return err
	}
	if err := netlink.LinkSetMaster(link, device); err != nil {
		return fmt.Errorf("put %q in network instance %q: %w", link.Attrs().Name, instance, err)
	}
	return nil
}

// setUp puts a new device in its instance and then sets it up. On an error the caller
// deletes the device.
func (place placement) setUp(link netlink.Link) error {
	if err := place.join(link); err != nil {
		return err
	}
	return netlink.LinkSetUp(link)
}

// placedCreator is the answer of CreatorIn.
type placedCreator struct {
	backend *netlinkBackend
	place   placement
}

func (b *netlinkBackend) CreatorIn(instanceOf func(device string) string) iface.DeviceCreator {
	return placedCreator{backend: b, place: instanceOf}
}

func (c placedCreator) CreateDummy(name string) error {
	return c.backend.createDummy(name, c.place)
}

func (c placedCreator) CreateVeth(name, peerName string) error {
	return c.backend.createVeth(name, peerName, c.place)
}

func (c placedCreator) CreateBridge(name string) error {
	return c.backend.createBridge(name, c.place)
}

func (c placedCreator) CreateVLAN(spec iface.VLANSpec) error {
	return c.backend.nativeVLANs.create(spec, c.place)
}

func (c placedCreator) CreateTunnel(spec iface.TunnelSpec) error {
	return c.backend.createTunnel(spec, c.place)
}

func (c placedCreator) CreateWireguardDevice(name string) error {
	return c.backend.createWireguardDevice(name, c.place)
}

func (c placedCreator) CreateXFRM(spec iface.XFRMSpec) error {
	return c.backend.createXFRM(spec, c.place)
}

func (c placedCreator) CreateBond(spec iface.BondSpec) error {
	return c.backend.createBond(spec, c.place)
}
