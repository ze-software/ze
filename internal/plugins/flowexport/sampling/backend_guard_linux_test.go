//go:build linux

// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- kernel-only backend guard for sampling link resolution
// Related: tc_linux.go -- resolveIfaceIndex
// Related: link_linux.go -- ResolveLink

package sampling

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	guardBackendKernel = "kernel"
	guardBackendVPP    = "vpp"
)

type samplingGuardStubBackend struct {
	iface.Backend
	ifaces map[string]*iface.InterfaceInfo
}

func (*samplingGuardStubBackend) Close() error { return nil }

func (b *samplingGuardStubBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.ifaces[name]
	if !ok {
		return nil, iface.ErrInterfaceNotFound
	}
	cp := *info
	return &cp, nil
}

func (b *samplingGuardStubBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	out := make([]iface.InterfaceInfo, 0, len(b.ifaces))
	for _, info := range b.ifaces {
		out = append(out, *info)
	}
	return out, nil
}

// TestSamplingResolversRequireKernelBackend proves resolveIfaceIndex and
// ResolveLink fail closed on VPP and succeed on the Linux kernel backend.
// VALIDATES: AC-5 -- flowexport/sampling resolves through
// ResolveForBackend("kernel") and Binding.KernelIndex(), refusing VPP bindings
// before any netlink.LinkByIndex or tc call.
// PREVENTS: a VPP sw_if_index matching an unrelated Linux interface (such as
// loopback at index 1) during tc sampling setup or sample link classification.
func TestSamplingResolversRequireKernelBackend(t *testing.T) {
	t.Cleanup(func() { _ = iface.CloseBackend() })

	if !slices.Contains(iface.RegisteredBackends(), guardBackendVPP) {
		vppStub := &samplingGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				"lo": {Name: "lo", OsName: "lo", Index: 1, State: iface.LinkStateUp},
			},
		}
		if err := iface.RegisterBackend(guardBackendVPP, func() (iface.Backend, error) { return vppStub, nil }); err != nil {
			t.Fatalf("register vpp stub backend: %v", err)
		}
	}
	if !slices.Contains(iface.RegisteredBackends(), guardBackendKernel) {
		kernelStub := &samplingGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				"lo": {Name: "lo", OsName: "lo", Index: 1, State: iface.LinkStateUp},
			},
		}
		if err := iface.RegisterBackend(guardBackendKernel, func() (iface.Backend, error) { return kernelStub, nil }); err != nil {
			t.Fatalf("register kernel stub backend: %v", err)
		}
	}

	if err := iface.LoadBackend(guardBackendVPP); err != nil {
		t.Fatalf("load vpp backend: %v", err)
	}
	idx, err := resolveIfaceIndex("lo")
	if err == nil {
		t.Fatalf("resolveIfaceIndex on vpp succeeded with %d, want backend refusal", idx)
	}
	if !strings.Contains(err.Error(), guardBackendKernel) {
		t.Fatalf("resolveIfaceIndex error on vpp = %v, want mention of %q", err, guardBackendKernel)
	}
	link, err := ResolveLink("lo")
	if err == nil {
		t.Fatalf("ResolveLink on vpp succeeded with %+v, want backend refusal", link)
	}
	if !strings.Contains(err.Error(), guardBackendKernel) {
		t.Fatalf("ResolveLink error on vpp = %v, want mention of %q", err, guardBackendKernel)
	}

	if err := iface.LoadBackend(guardBackendKernel); err != nil {
		t.Fatalf("load kernel backend: %v", err)
	}
	idx, err = resolveIfaceIndex("lo")
	if err != nil {
		t.Fatalf("resolveIfaceIndex(lo) on kernel failed: %v", err)
	}
	if idx <= 0 {
		t.Fatalf("resolveIfaceIndex(lo) = %d, want > 0", idx)
	}
	link, err = ResolveLink("lo")
	if err != nil {
		t.Fatalf("ResolveLink(lo) on kernel failed: %v", err)
	}
	if link.Index != uint32(idx) {
		t.Fatalf("ResolveLink(lo).Index = %d, want %d", link.Index, idx)
	}
	if !link.Ethernet {
		t.Fatal("ResolveLink(lo).Ethernet = false, want true for loopback")
	}
}
