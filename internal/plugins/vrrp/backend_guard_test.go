// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- kernel-only backend guard for VRRP parent ifindex resolution
// Related: register.go -- livePlatform.parentIfindex

package vrrp

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	guardBackendKernel = "kernel"
	guardBackendVPP    = "vpp"
	guardTestIface     = "vrrp-guard-eth0"
)

type vrrpGuardStubBackend struct {
	iface.Backend
	ifaces map[string]*iface.InterfaceInfo
}

func (*vrrpGuardStubBackend) Close() error { return nil }

func (b *vrrpGuardStubBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.ifaces[name]
	if !ok {
		return nil, iface.ErrInterfaceNotFound
	}
	cp := *info
	return &cp, nil
}

func (b *vrrpGuardStubBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	out := make([]iface.InterfaceInfo, 0, len(b.ifaces))
	for _, info := range b.ifaces {
		out = append(out, *info)
	}
	return out, nil
}

// TestParentIfindexRequiresKernelBackend proves VRRP's live parentIfindex
// resolver refuses VPP bindings and accepts Linux kernel bindings.
// VALIDATES: AC-5 -- VRRP parentIfindex resolves via ResolveForBackend("kernel")
// and Binding.KernelIndex(), failing closed when active backend is "vpp".
// PREVENTS: a VPP sw_if_index leaking into VRRP macvlan/socket naming.
func TestParentIfindexRequiresKernelBackend(t *testing.T) {
	t.Cleanup(func() { _ = iface.CloseBackend() })

	if !slices.Contains(iface.RegisteredBackends(), guardBackendVPP) {
		vppStub := &vrrpGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				guardTestIface: {Name: guardTestIface, OsName: guardTestIface, Index: 7, State: iface.LinkStateUp},
			},
		}
		if err := iface.RegisterBackend(guardBackendVPP, func() (iface.Backend, error) { return vppStub, nil }); err != nil {
			t.Fatalf("register vpp stub backend: %v", err)
		}
	}

	targetName := "lo"
	wantExact := 0
	if !slices.Contains(iface.RegisteredBackends(), guardBackendKernel) {
		kernelStub := &vrrpGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				guardTestIface: {Name: guardTestIface, OsName: guardTestIface, Index: 13, State: iface.LinkStateUp},
			},
		}
		if err := iface.RegisterBackend(guardBackendKernel, func() (iface.Backend, error) { return kernelStub, nil }); err != nil {
			t.Fatalf("register kernel stub backend: %v", err)
		}
		targetName = guardTestIface
		wantExact = 13
	}

	plat := livePlatform()

	if err := iface.LoadBackend(guardBackendVPP); err != nil {
		t.Fatalf("load vpp backend: %v", err)
	}
	idx, err := plat.parentIfindex(guardTestIface)
	if err == nil {
		t.Fatalf("parentIfindex on vpp succeeded with index %d, want backend refusal", idx)
	}
	if !strings.Contains(err.Error(), guardBackendKernel) {
		t.Fatalf("parentIfindex error on vpp = %v, want mention of %q", err, guardBackendKernel)
	}

	if err := iface.LoadBackend(guardBackendKernel); err != nil {
		t.Fatalf("load kernel backend: %v", err)
	}
	got, err := plat.parentIfindex(targetName)
	if err != nil {
		t.Fatalf("parentIfindex(%q) on kernel failed: %v", targetName, err)
	}
	if got <= 0 {
		t.Fatalf("parentIfindex(%q) = %d, want > 0", targetName, got)
	}
	if wantExact > 0 {
		if got != wantExact {
			t.Fatalf("parentIfindex(%q) = %d, want %d", targetName, got, wantExact)
		}
	}
}
