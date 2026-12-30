//go:build linux

// VALIDATES: spec-ospfv3-3-ipv6-transport -- the Linux backend resolves the
// kernel device and its link-local source through the shared iface resolver
// before binding a socket, and reports ErrNoLinkLocal when no fe80:: source is
// ready (IPv6 DAD). PREVENTS binding to the wrong device or sending from a
// non-link-local source (which would fail the peer's checksum).

package transport

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

func withFakeResolver(t *testing.T, control func(string) (iface.LinuxControlDevice, error), addrs func(string) ([]iface.AddrInfo, error)) {
	t.Helper()
	oldControl, oldAddr := resolveLinuxControl, resolveIfaceAddresses
	oldEnsure := ensureIfaceBackend
	t.Cleanup(func() {
		resolveLinuxControl, resolveIfaceAddresses = oldControl, oldAddr
		ensureIfaceBackend = oldEnsure
	})
	resolveLinuxControl = control
	resolveIfaceAddresses = addrs
	// resolveOSPFv3Interface loads the iface backend first (backend_linux.go).
	// A unit-test binary registers no backend, so the real iface.EnsureBackend
	// fails with `unknown backend "kernel" (registered: [])` before either stub
	// above is consulted.
	ensureIfaceBackend = func() error { return nil }
}

func TestOSPFv3ResolveInterfaceUsesIfaceResolver(t *testing.T) {
	withFakeResolver(t,
		func(string) (iface.LinuxControlDevice, error) {
			return iface.LinuxControlDevice{Name: "ens3", Index: 7}, nil
		},
		func(string) ([]iface.AddrInfo, error) {
			return []iface.AddrInfo{
				{Address: "2001:db8::1", Family: "ipv6"},              // global -- skipped
				{Address: "fe80::1", Family: "ipv6", LinkLocal: true}, // link-local -- selected
			}, nil
		},
	)

	resolved, err := resolveOSPFv3Interface("ospf0")
	if err != nil {
		t.Fatalf("resolveOSPFv3Interface: %v", err)
	}
	if resolved.ifi.Index != 7 || resolved.ifi.Name != "ens3" {
		t.Fatalf("resolved ifi = %+v, want index 7 name ens3", resolved.ifi)
	}
	if resolved.linkLocal != netip.MustParseAddr("fe80::1") {
		t.Fatalf("resolved link-local = %v, want fe80::1", resolved.linkLocal)
	}
}

func TestOSPFv3ResolveInterfaceNoLinkLocalIsPending(t *testing.T) {
	withFakeResolver(t,
		func(string) (iface.LinuxControlDevice, error) {
			return iface.LinuxControlDevice{Name: "ens3", Index: 7}, nil
		},
		func(string) ([]iface.AddrInfo, error) {
			return []iface.AddrInfo{{Address: "2001:db8::1", Family: "ipv6"}}, nil // no link-local yet (DAD)
		},
	)
	if _, err := resolveOSPFv3Interface("ospf0"); !errors.Is(err, ErrNoLinkLocal) {
		t.Fatalf("resolveOSPFv3Interface err = %v, want ErrNoLinkLocal", err)
	}
}

func TestOSPFv3ResolveInterfaceSkipsTentativeLinkLocal(t *testing.T) {
	// A DAD-incomplete (IFA_F_TENTATIVE) link-local is not a usable source; the resolver must
	// skip it and pick a ready one instead of binding to the tentative address.
	withFakeResolver(t,
		func(string) (iface.LinuxControlDevice, error) {
			return iface.LinuxControlDevice{Name: "ens3", Index: 7}, nil
		},
		func(string) ([]iface.AddrInfo, error) {
			return []iface.AddrInfo{
				{Address: "fe80::dad", Family: "ipv6", LinkLocal: true, Tentative: true}, // DAD-incomplete -- skipped
				{Address: "fe80::1", Family: "ipv6", LinkLocal: true},                    // ready -- selected
			}, nil
		},
	)
	resolved, err := resolveOSPFv3Interface("ospf0")
	if err != nil {
		t.Fatalf("resolveOSPFv3Interface: %v", err)
	}
	if resolved.linkLocal != netip.MustParseAddr("fe80::1") {
		t.Fatalf("resolved link-local = %v, want fe80::1 (the tentative one must be skipped)", resolved.linkLocal)
	}
}

func TestOSPFv3ResolveInterfaceFallsBackToTentative(t *testing.T) {
	// When the only link-local is still tentative, bind to it anyway: in bridged-container
	// environments IPv6 DAD never completes and the address stays tentative yet is usable, so a
	// tentative source beats never forming an adjacency.
	withFakeResolver(t,
		func(string) (iface.LinuxControlDevice, error) {
			return iface.LinuxControlDevice{Name: "ens3", Index: 7}, nil
		},
		func(string) ([]iface.AddrInfo, error) {
			return []iface.AddrInfo{{Address: "fe80::dad", Family: "ipv6", LinkLocal: true, Tentative: true}}, nil
		},
	)
	resolved, err := resolveOSPFv3Interface("ospf0")
	if err != nil {
		t.Fatalf("resolveOSPFv3Interface fell through instead of using the tentative link-local: %v", err)
	}
	if resolved.linkLocal != netip.MustParseAddr("fe80::dad") {
		t.Fatalf("resolved link-local = %v, want fe80::dad (fallback to the only link-local)", resolved.linkLocal)
	}
}

// VALIDATES: spec-vpp-failure-lifecycle AC-36 -- OSPFv3 resolves and binds to
// the Linux control-plane device's name and kernel ifindex when the logical
// interface's own binding index (e.g. VPP sw_if_index) differs from the LCP TAP.
func TestOpenBindsControlDeviceV3(t *testing.T) {
	const (
		ifName  = "vpp-eth6"
		tapName = "lcp-tap6"
		vppIdx  = 4
		tapIdx  = 53
	)
	loadFakeVPPControlBackend(t,
		map[string]*iface.InterfaceInfo{
			ifName: {
				Name:          ifName,
				OsName:        "GigabitEthernet0/8/0",
				Index:         vppIdx,
				State:         iface.LinkStateUp,
				AddressesRead: true,
				Addresses:     []iface.AddrInfo{{Address: "fe80::1", Family: "ipv6", LinkLocal: true}},
			},
		},
		map[int]iface.LinuxControlDevice{
			vppIdx: {Name: tapName, Index: tapIdx},
		},
	)

	resolved, err := resolveOSPFv3Interface(ifName)
	if err != nil {
		t.Fatalf("resolveOSPFv3Interface(%q): %v", ifName, err)
	}
	if resolved.ifi.Name != tapName {
		t.Fatalf("ifi.Name = %q, want control device %q", resolved.ifi.Name, tapName)
	}
	if resolved.ifi.Index != tapIdx {
		t.Fatalf("ifi.Index = %d, want control ifindex %d (not VPP index %d)", resolved.ifi.Index, tapIdx, vppIdx)
	}
	ctrlIdx, err := (linuxBackend{}).ControlIndex(ifName)
	if err != nil {
		t.Fatalf("ControlIndex(%q): %v", ifName, err)
	}
	if ctrlIdx != tapIdx {
		t.Fatalf("ControlIndex(%q) = %d, want %d", ifName, ctrlIdx, tapIdx)
	}
}
