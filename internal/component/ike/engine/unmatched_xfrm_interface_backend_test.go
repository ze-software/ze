// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- kernel-only backend guard for XFRM interface SPD reads
// Related: unmatched_xfrm_interface.go -- readXFRMInterface

package engine

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	xfrmBackendKernel = "kernel"
	xfrmBackendVPP    = "vpp"
	xfrmTestIface     = "xfrm0"
	xfrmTestZero      = "xfrm-zero"
)

type xfrmGuardStubBackend struct {
	iface.Backend
	ifaces map[string]*iface.InterfaceInfo
}

func (*xfrmGuardStubBackend) Close() error { return nil }

// GetStats answers counters that never move. The interface row of a health
// report reads them from whichever backend a test left loaded.
func (*xfrmGuardStubBackend) GetStats(string) (*iface.InterfaceStats, error) {
	return &iface.InterfaceStats{}, nil
}

func (b *xfrmGuardStubBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.ifaces[name]
	if !ok {
		return nil, iface.ErrInterfaceNotFound
	}
	cp := *info
	cp.Addresses = nil
	cp.AddressesRead = false
	return &cp, nil
}

func (b *xfrmGuardStubBackend) GetInterface(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.ifaces[name]
	if !ok {
		return nil, iface.ErrInterfaceNotFound
	}
	cp := *info
	cp.Addresses = slices.Clone(info.Addresses)
	return &cp, nil
}

func (b *xfrmGuardStubBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	out := make([]iface.InterfaceInfo, 0, len(b.ifaces))
	for _, info := range b.ifaces {
		out = append(out, *info)
	}
	return out, nil
}

// init registers working stub "kernel" and "vpp" backends before any test runs
// so tests in this package (including address_group_config_test.go) share a
// consistent registered "kernel" backend regardless of test order.
func init() {
	if !slices.Contains(iface.RegisteredBackends(), xfrmBackendKernel) {
		kernelStub := &xfrmGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				xfrmTestIface: {
					Name:          xfrmTestIface,
					OsName:        xfrmTestIface,
					Index:         17,
					State:         iface.LinkStateUp,
					AddressesRead: true,
					Addresses: []iface.AddrInfo{
						{Address: "2001:db8::1", PrefixLength: 64, Family: "ipv6"},
					},
				},
				xfrmTestZero: {
					Name:          xfrmTestZero,
					OsName:        xfrmTestZero,
					Index:         0,
					State:         iface.LinkStateUp,
					AddressesRead: true,
				},
			},
		}
		_ = iface.RegisterBackend(xfrmBackendKernel, func() (iface.Backend, error) { return kernelStub, nil })
	}
	if !slices.Contains(iface.RegisteredBackends(), xfrmBackendVPP) {
		vppStub := &xfrmGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				xfrmTestIface: {
					Name:          xfrmTestIface,
					OsName:        xfrmTestIface,
					Index:         17,
					State:         iface.LinkStateUp,
					AddressesRead: true,
				},
			},
		}
		_ = iface.RegisterBackend(xfrmBackendVPP, func() (iface.Backend, error) { return vppStub, nil })
	}
}

// TestReadXFRMInterfaceRequiresKernelBackend proves readXFRMInterface fails
// closed on VPP and succeeds on the Linux kernel backend.
// VALIDATES: AC-5 -- readXFRMInterface resolves through
// ResolveForBackend("kernel") and Binding.KernelIndex(), refusing VPP bindings
// and zero kernel indices without querying XFRM if_id or emitting SPD rules.
// PREVENTS: a VPP sw_if_index entering Linux XFRM SPD interface exemptions.
func TestReadXFRMInterfaceRequiresKernelBackend(t *testing.T) {
	t.Cleanup(func() { _ = iface.CloseBackend() })

	prevIfID := xfrmIfIDOf
	ifIDCalls := 0
	xfrmIfIDOf = func(string) (uint32, error) {
		ifIDCalls++
		return 42, nil
	}
	t.Cleanup(func() { xfrmIfIDOf = prevIfID })

	if err := iface.LoadBackend(xfrmBackendVPP); err != nil {
		t.Fatalf("load vpp backend: %v", err)
	}
	if _, err := readXFRMInterface(xfrmTestIface); err == nil {
		t.Fatal("readXFRMInterface on vpp succeeded, want backend refusal")
	} else if !strings.Contains(err.Error(), xfrmBackendKernel) {
		t.Fatalf("readXFRMInterface error on vpp = %v, want mention of %q", err, xfrmBackendKernel)
	}
	if ifIDCalls != 0 {
		t.Fatalf("xfrmIfIDOf called %d times on vpp refusal, want 0", ifIDCalls)
	}

	if err := iface.LoadBackend(xfrmBackendKernel); err != nil {
		t.Fatalf("load kernel backend: %v", err)
	}
	facts, err := readXFRMInterface(xfrmTestIface)
	if err != nil {
		t.Fatalf("readXFRMInterface(%q) on kernel failed: %v", xfrmTestIface, err)
	}
	if facts.ifIndex != 17 {
		t.Fatalf("ifIndex = %d, want 17", facts.ifIndex)
	}
	if facts.device != xfrmTestIface {
		t.Fatalf("device = %q, want %q", facts.device, xfrmTestIface)
	}
	if facts.ifID != 42 {
		t.Fatalf("ifID = %d, want 42", facts.ifID)
	}
	wantAddr := netip.MustParseAddr("2001:db8::1")
	if !slices.Equal(facts.addresses, []netip.Addr{wantAddr}) {
		t.Fatalf("addresses = %v, want [%s]", facts.addresses, wantAddr)
	}

	if _, err := readXFRMInterface(xfrmTestZero); err == nil {
		t.Fatal("readXFRMInterface with zero kernel index succeeded, want refusal")
	}
}
