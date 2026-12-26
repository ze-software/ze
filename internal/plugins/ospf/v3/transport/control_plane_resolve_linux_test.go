//go:build linux

// Design: docs/architecture/ospf/ospfv3-3-ipv6-transport.md -- Linux control-plane resolution on VPP LCP
// Related: backend_linux.go -- resolveOSPFv3Interface and OpenInterface

package transport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/opererr"
)

const testVPPBackendName = "vpp"

type fakeVPPControlBackend struct {
	iface.Backend
	links     map[string]*iface.InterfaceInfo
	lcpDevice map[int]iface.LinuxControlDevice
}

func (b *fakeVPPControlBackend) Close() error { return nil }

func (b *fakeVPPControlBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.links[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", iface.ErrInterfaceNotFound, name)
	}
	cp := *info
	return &cp, nil
}

func (b *fakeVPPControlBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	return b.GetLink(name)
}

func (b *fakeVPPControlBackend) LinuxControlDevice(index int) (iface.LinuxControlDevice, error) {
	if dev, ok := b.lcpDevice[index]; ok {
		return dev, nil
	}
	return iface.LinuxControlDevice{}, opererr.New(
		fmt.Sprintf("interface sw_if_index %d has no Linux control device in Ze's network namespace", index),
		"VPP LCP is not enabled in Ze's network namespace for this interface",
		"set vpp lcp enabled true; ze show doctor",
	)
}

var (
	vppControlBackendInstance = &fakeVPPControlBackend{}
	vppControlBackendRegOnce  sync.Once
)

func loadFakeVPPControlBackend(t *testing.T, links map[string]*iface.InterfaceInfo, lcp map[int]iface.LinuxControlDevice) {
	t.Helper()
	vppControlBackendRegOnce.Do(func() {
		if err := iface.RegisterBackend(testVPPBackendName, func() (iface.Backend, error) {
			return vppControlBackendInstance, nil
		}); err != nil {
			t.Fatalf("register fake vpp backend: %v", err)
		}
	})
	vppControlBackendInstance.links = links
	vppControlBackendInstance.lcpDevice = lcp
	if err := iface.LoadBackend(testVPPBackendName); err != nil {
		t.Fatalf("load fake vpp backend: %v", err)
	}
	t.Cleanup(func() { _ = iface.CloseBackend() })
}

// VALIDATES: AC-4 -- OSPFv3 resolves interfaces through iface.ResolveLinuxControl.
// On VPP with a placeOwn LCP TAP pair it builds *net.Interface with the TAP's
// Linux name and index; without an LCP pair it refuses cleanly propagating the
// vpp lcp enabled true opererr before invoking listenPacket.
// PREVENTS: passing VPP sw_if_index into IPv6 JoinGroup/ControlMessage or VPP
// OsName into SO_BINDTODEVICE.
func TestOSPFv3ResolveLinuxControl(t *testing.T) {
	t.Run("vpp with placeOwn LCP uses TAP name and Linux index", func(t *testing.T) {
		const (
			ifName  = "ospfv3-vpp-lcp0"
			tapName = "lcp-tap1"
		)
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:          ifName,
					OsName:        "GigabitEthernet0/8/0",
					Index:         4,
					State:         iface.LinkStateUp,
					AddressesRead: true,
					Addresses:     []iface.AddrInfo{{Address: "fe80::1", Family: "ipv6"}},
				},
			},
			map[int]iface.LinuxControlDevice{
				4: {Name: tapName, Index: 53},
			},
		)

		got, err := resolveOSPFv3Interface(ifName)
		if err != nil {
			t.Fatalf("resolveOSPFv3Interface(%q): %v", ifName, err)
		}
		if got.ifi.Name != tapName {
			t.Fatalf("ifi.Name = %q, want LCP TAP %q", got.ifi.Name, tapName)
		}
		if got.ifi.Index != 53 {
			t.Fatalf("ifi.Index = %d, want LCP Linux index 53 (not VPP sw_if_index 4)", got.ifi.Index)
		}
		if got.linkLocal != netip.MustParseAddr("fe80::1") {
			t.Fatalf("linkLocal = %v, want fe80::1", got.linkLocal)
		}
	})

	t.Run("vpp without LCP refuses with vpp lcp enabled true before opening socket", func(t *testing.T) {
		const ifName = "ospfv3-vpp-nolcp0"
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:          ifName,
					OsName:        "GigabitEthernet0/9/0",
					Index:         6,
					State:         iface.LinkStateUp,
					AddressesRead: true,
					Addresses:     []iface.AddrInfo{{Address: "fe80::2", Family: "ipv6"}},
				},
			},
			nil,
		)

		socketOpened := false
		backend := linuxBackend{
			listenPacket: func(context.Context, string, string) (net.PacketConn, error) {
				socketOpened = true
				return nil, errors.New("unexpected socket open")
			},
		}
		_, err := backend.OpenInterface(ifName, nil)
		if socketOpened {
			t.Fatal("OpenInterface called listenPacket despite missing VPP LCP pair")
		}
		if err == nil {
			t.Fatal("OpenInterface succeeded on VPP without LCP, want refusal")
		}
		oe, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error = %T (%v), want wrapped *opererr.Error", err, err)
		}
		if !strings.Contains(oe.Fix(), "vpp lcp enabled true") {
			t.Fatalf("opererr.Fix() = %q, want it to name %q", oe.Fix(), "vpp lcp enabled true")
		}
		if !strings.Contains(err.Error(), ifName) {
			t.Fatalf("error = %q, want it to name interface %q", err.Error(), ifName)
		}
	})
}
