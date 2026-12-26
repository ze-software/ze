// Design: docs/architecture/ldp/mpls-ldp.md -- Linux control-plane resolution on VPP LCP
// Related: register.go -- resolveDiscoveryInterface and waitForInterface

package ldp

import (
	"errors"
	"fmt"
	"net"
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

// VALIDATES: AC-4 -- LDP discovery resolves interfaces through
// iface.ResolveLinuxControl. On VPP with a placeOwn LCP TAP pair it looks up
// the TAP's Linux device name rather than VPP's OsName; without an LCP pair it
// refuses cleanly propagating the vpp lcp enabled true opererr without calling
// net.InterfaceByName.
// PREVENTS: calling net.InterfaceByName on a VPP interface name such as
// GigabitEthernet0/8/0 or hiding missing-LCP refusals behind generic OS errors.
func TestLDPResolveLinuxControl(t *testing.T) {
	const (
		tapName     = "lcp-tap0"
		wantLCPHint = "vpp lcp enabled true"
	)

	t.Run("vpp with placeOwn LCP looks up TAP Linux device name", func(t *testing.T) {
		const ifName = "ldp-vpp-lcp0"
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:   ifName,
					OsName: "GigabitEthernet0/8/0",
					Index:  3,
					State:  iface.LinkStateUp,
				},
			},
			map[int]iface.LinuxControlDevice{
				3: {Name: tapName, Index: 61},
			},
		)

		prevLookup := lookupDiscoveryInterface
		t.Cleanup(func() { lookupDiscoveryInterface = prevLookup })
		var lookedUp string
		lookupDiscoveryInterface = func(name string) (*net.Interface, error) {
			lookedUp = name
			return &net.Interface{Index: 61, Name: name}, nil
		}

		ifi, err := resolveDiscoveryInterface(ifName)
		if err != nil {
			t.Fatalf("resolveDiscoveryInterface(%q): %v", ifName, err)
		}
		if lookedUp != tapName {
			t.Fatalf("lookup name = %q, want LCP TAP %q (not VPP OsName)", lookedUp, tapName)
		}
		if ifi.Name != tapName {
			t.Fatalf("ifi.Name = %q, want %q", ifi.Name, tapName)
		}
		if ifi.Index != 61 {
			t.Fatalf("ifi.Index = %d, want 61", ifi.Index)
		}
	})

	t.Run("vpp without LCP refuses with vpp lcp enabled true before kernel lookup", func(t *testing.T) {
		const ifName = "ldp-vpp-nolcp0"
		loadFakeVPPControlBackend(t,
			map[string]*iface.InterfaceInfo{
				ifName: {
					Name:   ifName,
					OsName: "GigabitEthernet0/9/0",
					Index:  5,
					State:  iface.LinkStateUp,
				},
			},
			nil,
		)

		prevLookup := lookupDiscoveryInterface
		t.Cleanup(func() { lookupDiscoveryInterface = prevLookup })
		lookupCalled := false
		lookupDiscoveryInterface = func(string) (*net.Interface, error) {
			lookupCalled = true
			return nil, errors.New("unexpected net.InterfaceByName call")
		}

		_, err := resolveDiscoveryInterface(ifName)
		if lookupCalled {
			t.Fatal("resolveDiscoveryInterface called net.InterfaceByName despite missing VPP LCP pair")
		}
		if err == nil {
			t.Fatal("resolveDiscoveryInterface succeeded on VPP without LCP, want refusal")
		}
		oe, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error = %T (%v), want wrapped *opererr.Error", err, err)
		}
		if !strings.Contains(oe.Fix(), wantLCPHint) {
			t.Fatalf("opererr.Fix() = %q, want it to name %q", oe.Fix(), wantLCPHint)
		}
		if fix := ifaceReadFix(err, ifName); !strings.Contains(fix, wantLCPHint) {
			t.Fatalf("ifaceReadFix = %q, want it to surface opererr.Fix() naming %q", fix, wantLCPHint)
		}
	})
}
