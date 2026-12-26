//go:build linux

// Design: docs/architecture/isis/isis-3-l2-transport.md -- Linux control-plane resolution on VPP LCP
// Related: backend_linux.go -- resolveInterface and OpenCircuit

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

// VALIDATES: AC-4 -- IS-IS resolves AF_PACKET interface indices through
// iface.ResolveLinuxControl. On VPP with a placeOwn LCP TAP pair it returns
// the TAP's Linux ifindex alongside MAC and MTU; without an LCP pair
// OpenCircuit refuses cleanly propagating the vpp lcp enabled true opererr
// before opening any AF_PACKET socket.
// PREVENTS: binding an AF_PACKET socket to VPP's sw_if_index instead of the
// LCP TAP's Linux kernel ifindex.
func TestISISResolveLinuxControl(t *testing.T) {
	t.Run("vpp with placeOwn LCP uses TAP Linux index with MAC and MTU", func(t *testing.T) {
		const ifName = "isis-vpp-lcp0"
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:   ifName,
					OsName: "GigabitEthernet0/8/0",
					Index:  3,
					MTU:    1500,
					MAC:    "02:aa:bb:cc:dd:ee",
					State:  iface.LinkStateUp,
				},
			},
			map[int]iface.LinuxControlDevice{
				3: {Name: "lcp-tap0", Index: 47},
			},
		)

		ifindex, hwaddr, mtu, err := resolveInterface(ifName)
		if err != nil {
			t.Fatalf("resolveInterface(%q): %v", ifName, err)
		}
		if ifindex != 47 {
			t.Fatalf("ifindex = %d, want LCP Linux index 47 (not VPP sw_if_index 3)", ifindex)
		}
		wantMAC := [MACLen]byte{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0xee}
		if hwaddr != wantMAC {
			t.Fatalf("hwaddr = %x, want %x", hwaddr, wantMAC)
		}
		if mtu != 1500 {
			t.Fatalf("mtu = %d, want 1500", mtu)
		}
	})

	t.Run("vpp without LCP refuses with vpp lcp enabled true before opening socket", func(t *testing.T) {
		const ifName = "isis-vpp-nolcp0"
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:   ifName,
					OsName: "GigabitEthernet0/9/0",
					Index:  5,
					MTU:    1500,
					MAC:    "02:aa:bb:cc:dd:ff",
					State:  iface.LinkStateUp,
				},
			},
			nil,
		)

		_, err := NewBackend().OpenCircuit(ifName)
		if err == nil {
			t.Fatal("OpenCircuit succeeded on VPP without LCP, want refusal")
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
