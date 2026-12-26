//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- the outgoing link of a link-local next hop
// Related: mplsentry_linux.go -- resolveMPLSNextHop, mplsZoneIndex

package fibkernel

import (
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
)

// zoneIfaceBackend is an interface backend that knows one interface, under its Ze name.
// Any other method of the embedded nil Backend panics, which is the test's own defect.
type zoneIfaceBackend struct {
	iface.Backend
	name  string
	index int
}

func (b *zoneIfaceBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	if name != b.name {
		return nil, errors.New("no such interface")
	}
	return &iface.InterfaceInfo{Name: name, OsName: "ze-zone-os0", Index: b.index}, nil
}

func (b *zoneIfaceBackend) LinuxControlDevice(index int) (iface.LinuxControlDevice, error) {
	if index != b.index {
		return iface.LinuxControlDevice{}, errors.New("no such interface")
	}
	return iface.LinuxControlDevice{Name: "ze-zone-os0", Index: b.index}, nil
}

func (b *zoneIfaceBackend) Close() error { return nil }

// zoneNetlinkHandle answers a device lookup for one kernel name, and answers a route
// lookup with the output interface it was asked for, as the kernel does for an on-link
// destination.
type zoneNetlinkHandle struct {
	netlinkHandle
	kernelName  string
	kernelIndex int
	outputs     []int
}

func (h *zoneNetlinkHandle) LinkByName(name string) (netlink.Link, error) {
	if name != h.kernelName {
		return nil, errors.New("link not found")
	}
	return &netlink.Dummy{Name: name, Index: h.kernelIndex}, nil
}

func (h *zoneNetlinkHandle) RouteGetWithOptions(_ net.IP, options *netlink.RouteGetOptions) ([]netlink.Route, error) {
	h.outputs = append(h.outputs, options.OifIndex)
	return []netlink.Route{{LinkIndex: options.OifIndex, Type: unix.RTN_UNICAST}}, nil
}

// VALIDATES: the zone of a link-local label next hop is a Ze interface name, resolved
// through the interface resolver, so an interface whose os-name differs from its Ze name
// programs the device it is bound to.
// PREVENTS: an Adjacency-SID label refused, or sent out of an unrelated device, because
// the zone was looked up as a kernel device name.
func TestMPLSNextHopZoneResolvesTheZeInterfaceName(t *testing.T) {
	const backendName, zeName = "mpls-zone-test", "ze-mpls-zone-uplink"
	if err := iface.RegisterBackend(backendName, func() (iface.Backend, error) {
		return &zoneIfaceBackend{name: zeName, index: 7}, nil
	}); err != nil {
		t.Fatalf("register the interface backend: %v", err)
	}
	if err := iface.LoadBackend(backendName); err != nil {
		t.Fatalf("load the interface backend: %v", err)
	}
	t.Cleanup(func() {
		if err := iface.CloseBackend(); err != nil {
			t.Errorf("close the interface backend: %v", err)
		}
	})

	// The kernel device that happens to carry the Ze name is another one.
	handle := &zoneNetlinkHandle{kernelName: zeName, kernelIndex: 9}
	backend := &netlinkBackend{handle: handle}
	index, err := backend.resolveMPLSNextHop(netip.MustParseAddr("fe80::2").WithZone(zeName))
	if err != nil {
		t.Fatalf("resolve the next hop: %v", err)
	}
	if index != 7 {
		t.Errorf("output interface = %d, want 7, the device the Ze name is bound to", index)
	}

	if _, err := backend.resolveMPLSNextHop(netip.MustParseAddr("fe80::2").WithZone("ze-mpls-absent")); err == nil {
		t.Error("a zone that names no interface was accepted")
	}
	if len(handle.outputs) != 1 {
		t.Errorf("route lookups on interfaces %v, want the one lookup of the resolved zone", handle.outputs)
	}
}

// VALIDATES: with no interface backend loaded no selector exists, so the zone is the
// kernel device's own name.
// PREVENTS: a label install that fails only because the config has no interface block.
func TestMPLSNextHopZoneWithoutAnInterfaceBackend(t *testing.T) {
	if iface.GetBackend() != nil {
		t.Fatal("an interface backend is loaded, so this test cannot run its case")
	}
	backend := &netlinkBackend{handle: &zoneNetlinkHandle{kernelName: "ze-zone-a", kernelIndex: 9}}
	index, err := backend.resolveMPLSNextHop(netip.MustParseAddr("fe80::2").WithZone("ze-zone-a"))
	if err != nil {
		t.Fatalf("resolve the next hop: %v", err)
	}
	if index != 9 {
		t.Errorf("output interface = %d, want 9", index)
	}
}
