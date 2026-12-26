//go:build linux

// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- kernel-only backend guard for VRRP Linux transport
// Related: backend_linux.go -- linuxBackend.OpenInstance

package transport

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
)

const (
	guardBackendKernel = "kernel"
	guardBackendVPP    = "vpp"
)

type transportGuardStubBackend struct {
	iface.Backend
	ifaces map[string]*iface.InterfaceInfo
}

func (*transportGuardStubBackend) Close() error { return nil }

func (b *transportGuardStubBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.ifaces[name]
	if !ok {
		return nil, iface.ErrInterfaceNotFound
	}
	cp := *info
	return &cp, nil
}

func (b *transportGuardStubBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	out := make([]iface.InterfaceInfo, 0, len(b.ifaces))
	for _, info := range b.ifaces {
		out = append(out, *info)
	}
	return out, nil
}

// TestOpenInstanceRequiresKernelBackend proves linuxBackend.OpenInstance fails
// closed on VPP before touching Linux macvlan/socket APIs and resolves the
// parent cleanly when the kernel backend is active.
// VALIDATES: AC-5 -- OpenInstance uses ResolveForBackend("kernel") and
// Binding.KernelIndex(), refusing VPP bindings before kernel interface lookup.
// PREVENTS: a VPP sw_if_index entering VRRP's raw socket parentIf metadata.
func TestOpenInstanceRequiresKernelBackend(t *testing.T) {
	t.Cleanup(func() { _ = iface.CloseBackend() })

	if !slices.Contains(iface.RegisteredBackends(), guardBackendVPP) {
		vppStub := &transportGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				"lo": {Name: "lo", OsName: "lo", Index: 7, State: iface.LinkStateUp},
			},
		}
		if err := iface.RegisterBackend(guardBackendVPP, func() (iface.Backend, error) { return vppStub, nil }); err != nil {
			t.Fatalf("register vpp stub backend: %v", err)
		}
	}
	if !slices.Contains(iface.RegisteredBackends(), guardBackendKernel) {
		kernelStub := &transportGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				"lo": {Name: "lo", OsName: "lo", Index: 1, State: iface.LinkStateUp},
			},
		}
		if err := iface.RegisterBackend(guardBackendKernel, func() (iface.Backend, error) { return kernelStub, nil }); err != nil {
			t.Fatalf("register kernel stub backend: %v", err)
		}
	}

	const missingMacvlan = "vrrp-guard-absent-mv"
	spec := InstanceSpec{
		Parent:        "lo",
		MacvlanDevice: missingMacvlan,
		Family:        packet.V4,
		VRID:          1,
	}

	if err := iface.LoadBackend(guardBackendVPP); err != nil {
		t.Fatalf("load vpp backend: %v", err)
	}
	handle, err := (linuxBackend{}).OpenInstance(spec, rxSink{})
	if handle != nil {
		_ = handle.Close()
		t.Fatal("OpenInstance on vpp returned a handle")
	}
	if err == nil {
		t.Fatal("OpenInstance on vpp succeeded, want backend refusal")
	}
	if !strings.Contains(err.Error(), guardBackendKernel) {
		t.Fatalf("OpenInstance error on vpp = %v, want mention of %q", err, guardBackendKernel)
	}
	if strings.Contains(err.Error(), missingMacvlan) {
		t.Fatalf("OpenInstance on vpp reached macvlan lookup: %v", err)
	}

	if err := iface.LoadBackend(guardBackendKernel); err != nil {
		t.Fatalf("load kernel backend: %v", err)
	}
	handle, err = (linuxBackend{}).OpenInstance(spec, rxSink{})
	if handle != nil {
		_ = handle.Close()
		t.Fatal("OpenInstance with absent macvlan returned a handle")
	}
	if err == nil {
		t.Fatal("OpenInstance with absent macvlan succeeded")
	}
	if !strings.Contains(err.Error(), "resolve macvlan "+missingMacvlan) {
		t.Fatalf("OpenInstance on kernel did not pass parent resolution: %v", err)
	}
}
