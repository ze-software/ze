// Design: docs/architecture/iface/logical-name-resolution.md -- kernel-only backend guard for PPPoE client interface resolution
// Related: resolve.go -- ResolveInterface, resolveInterface

package pppoe

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
)

const (
	resolveBackendKernel = "kernel"
	resolveBackendVPP    = "vpp"
	resolveTestIface     = "pppoe-guard-eth0"
	resolveTestZero      = "pppoe-guard-zero"
)

type pppoeResolveStubBackend struct {
	iface.Backend
	ifaces map[string]*iface.InterfaceInfo
}

func (*pppoeResolveStubBackend) Close() error { return nil }

func (b *pppoeResolveStubBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.ifaces[name]
	if !ok {
		return nil, iface.ErrInterfaceNotFound
	}
	cp := *info
	return &cp, nil
}

func (b *pppoeResolveStubBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	out := make([]iface.InterfaceInfo, 0, len(b.ifaces))
	for _, info := range b.ifaces {
		out = append(out, *info)
	}
	return out, nil
}

// TestResolveInterfaceRequiresKernelBackend proves ResolveInterface refuses
// VPP bindings and zero kernel indices while succeeding on the kernel backend.
// VALIDATES: AC-5 -- pppoe.ResolveInterface resolves through
// ResolveForBackend("kernel") and Binding.KernelIndex(), failing closed when
// the active backend is "vpp".
// PREVENTS: a VPP sw_if_index entering kernel PPPoE discovery sockets.
func TestResolveInterfaceRequiresKernelBackend(t *testing.T) {
	t.Cleanup(func() { _ = iface.CloseBackend() })

	if !slices.Contains(iface.RegisteredBackends(), resolveBackendVPP) {
		vppStub := &pppoeResolveStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				resolveTestIface: {
					Name:   resolveTestIface,
					OsName: resolveTestIface,
					Index:  7,
					MAC:    "02:00:00:00:00:07",
					MTU:    1500,
					State:  iface.LinkStateUp,
				},
			},
		}
		if err := iface.RegisterBackend(resolveBackendVPP, func() (iface.Backend, error) { return vppStub, nil }); err != nil {
			t.Fatalf("register vpp stub backend: %v", err)
		}
	}

	targetName := "lo"
	usingStubKernel := false
	if !slices.Contains(iface.RegisteredBackends(), resolveBackendKernel) {
		kernelStub := &pppoeResolveStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				resolveTestIface: {
					Name:   resolveTestIface,
					OsName: resolveTestIface,
					Index:  11,
					MAC:    "02:00:00:00:00:0b",
					MTU:    1500,
					State:  iface.LinkStateUp,
				},
				resolveTestZero: {
					Name:   resolveTestZero,
					OsName: resolveTestZero,
					Index:  0,
					MAC:    "02:00:00:00:00:0c",
					MTU:    1500,
					State:  iface.LinkStateUp,
				},
			},
		}
		if err := iface.RegisterBackend(resolveBackendKernel, func() (iface.Backend, error) { return kernelStub, nil }); err != nil {
			t.Fatalf("register kernel stub backend: %v", err)
		}
		targetName = resolveTestIface
		usingStubKernel = true
	}

	if err := iface.LoadBackend(resolveBackendVPP); err != nil {
		t.Fatalf("load vpp backend: %v", err)
	}
	if _, err := ResolveInterface(resolveTestIface); err == nil {
		t.Fatal("ResolveInterface on vpp succeeded, want backend refusal")
	} else if !strings.Contains(err.Error(), resolveBackendKernel) {
		t.Fatalf("ResolveInterface error on vpp = %v, want mention of %q", err, resolveBackendKernel)
	}

	if err := iface.LoadBackend(resolveBackendKernel); err != nil {
		t.Fatalf("load kernel backend: %v", err)
	}
	got, err := ResolveInterface(targetName)
	if err != nil {
		t.Fatalf("ResolveInterface(%q) on kernel failed: %v", targetName, err)
	}
	if got.Device != targetName {
		t.Fatalf("Device = %q, want %q", got.Device, targetName)
	}
	if got.Ifindex <= 0 {
		t.Fatalf("Ifindex = %d, want > 0", got.Ifindex)
	}
	if usingStubKernel {
		if got.Ifindex != 11 {
			t.Fatalf("Ifindex = %d, want 11", got.Ifindex)
		}
		wantMAC := [EthALen]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x0b}
		if got.HWAddr != wantMAC {
			t.Fatalf("HWAddr = %v, want %v", got.HWAddr, wantMAC)
		}
		if _, err := ResolveInterface(resolveTestZero); err == nil {
			t.Fatal("ResolveInterface with zero kernel index succeeded, want refusal")
		}
	}
}
