//go:build linux

// Design: docs/architecture/ospf/ospf-3-ip-transport.md -- Linux control-plane resolution on VPP LCP
// Related: backend_linux.go -- resolveOSPFInterface and OpenInterface

package transport

import (
	"errors"
	"fmt"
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

// VALIDATES: AC-4 -- OSPFv2 resolves interfaces through iface.ResolveLinuxControl.
// On VPP with a placeOwn LCP TAP pair it binds the TAP's Linux name and index;
// without an LCP pair it refuses cleanly propagating the vpp lcp enabled true
// opererr without touching a kernel socket.
// PREVENTS: passing VPP sw_if_index into IPMreqn or VPP OsName into SO_BINDTODEVICE.
func TestOSPFv2ResolveLinuxControl(t *testing.T) {
	t.Run("vpp with placeOwn LCP uses TAP name and Linux index", func(t *testing.T) {
		const (
			ifName  = "ospf-vpp-lcp0"
			tapName = "lcp-tap0"
		)
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:          ifName,
					OsName:        "GigabitEthernet0/8/0",
					Index:         3,
					State:         iface.LinkStateUp,
					AddressesRead: true,
					Addresses:     []iface.AddrInfo{{Address: "192.0.2.10", Family: "ipv4"}},
				},
			},
			map[int]iface.LinuxControlDevice{
				3: {Name: tapName, Index: 42},
			},
		)

		got, err := resolveOSPFInterface(ifName)
		if err != nil {
			t.Fatalf("resolveOSPFInterface(%q): %v", ifName, err)
		}
		if got.osName != tapName {
			t.Fatalf("osName = %q, want LCP TAP %q", got.osName, tapName)
		}
		if got.ifindex != 42 {
			t.Fatalf("ifindex = %d, want LCP Linux index 42 (not VPP sw_if_index 3)", got.ifindex)
		}
		if got.local != [4]byte{192, 0, 2, 10} {
			t.Fatalf("local = %v, want 192.0.2.10", got.local)
		}
	})

	t.Run("vpp without LCP refuses with vpp lcp enabled true before opening socket", func(t *testing.T) {
		const ifName = "ospf-vpp-nolcp0"
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:          ifName,
					OsName:        "GigabitEthernet0/9/0",
					Index:         5,
					State:         iface.LinkStateUp,
					AddressesRead: true,
					Addresses:     []iface.AddrInfo{{Address: "192.0.2.11", Family: "ipv4"}},
				},
			},
			nil,
		)

		_, err := NewBackend().OpenInterface(ifName, nil)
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
