// Design: docs/architecture/traffic/traffic-usage.md -- kernel-only data-plane gate and resolver guard
// Related: register.go -- DataPlaneFeatures and trafficUsageDataPlaneInUse
// Related: monitor.go -- resolveBinding

package trafficusage

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

const (
	guardBackendKernel = "kernel"
	guardBackendVPP    = "vpp"
	guardIfaceUp       = "tu-guard-eth0"
	guardIfaceZero     = "tu-guard-zero"
)

type tuGuardStubBackend struct {
	iface.Backend
	ifaces map[string]*iface.InterfaceInfo
}

func (*tuGuardStubBackend) Close() error { return nil }

func (b *tuGuardStubBackend) GetLink(name string) (*iface.InterfaceInfo, error) {
	info, ok := b.ifaces[name]
	if !ok {
		return nil, iface.ErrInterfaceNotFound
	}
	cp := *info
	return &cp, nil
}

func (b *tuGuardStubBackend) ListInterfaces() ([]iface.InterfaceInfo, error) {
	out := make([]iface.InterfaceInfo, 0, len(b.ifaces))
	for _, info := range b.ifaces {
		out = append(out, *info)
	}
	return out, nil
}

// TestTrafficUsageDataPlaneFeature validates the kernel-only DataPlaneFeatures
// registration for traffic usage.
// VALIDATES: AC-5 -- traffic-usage registers DataPlaneFeatures with
// Planes: ["kernel"], InUse true iff traffic usage enabled is true (with
// SecondFix "set traffic usage enabled false"), and DisablePaths ["traffic/usage"].
// PREVENTS: committing or starting enabled eBPF TCX traffic-usage on VPP.
func TestTrafficUsageDataPlaneFeature(t *testing.T) {
	t.Parallel()

	reg := registry.Lookup(Name)
	if reg == nil {
		t.Fatal("traffic-usage registration missing from registry")
	}
	if len(reg.DataPlaneFeatures) != 1 {
		t.Fatalf("len(DataPlaneFeatures) = %d, want 1", len(reg.DataPlaneFeatures))
	}
	feat := reg.DataPlaneFeatures[0]
	if feat.ConfigPath != "traffic usage" {
		t.Fatalf("ConfigPath = %q, want %q", feat.ConfigPath, "traffic usage")
	}
	if !slices.Equal(feat.Planes, []string{guardBackendKernel}) {
		t.Fatalf("Planes = %v, want [%s]", feat.Planes, guardBackendKernel)
	}
	if feat.InUseKind != registry.DataPlaneInUsePredicate {
		t.Fatalf("InUseKind = %v, want DataPlaneInUsePredicate", feat.InUseKind)
	}
	if feat.InUse == nil {
		t.Fatal("InUse predicate is nil")
	}
	if !slices.Equal(feat.DisablePaths, []string{configRoot}) {
		t.Fatalf("DisablePaths = %v, want [%s]", feat.DisablePaths, configRoot)
	}

	if feat.InUse(map[string]any{}).InUse {
		t.Fatal("empty config should not mark traffic usage in use")
	}
	disabled := map[string]any{
		"traffic": map[string]any{
			"usage": map[string]any{
				"enabled": "false",
			},
		},
	}
	if feat.InUse(disabled).InUse {
		t.Fatal("traffic usage enabled false should not mark traffic usage in use")
	}
	defaultDisabled := map[string]any{
		"traffic": map[string]any{
			"usage": map[string]any{
				"interval": "2000",
			},
		},
	}
	if feat.InUse(defaultDisabled).InUse {
		t.Fatal("traffic usage without enabled leaf (default false) should not mark traffic usage in use")
	}
	enabled := map[string]any{
		"traffic": map[string]any{
			"usage": map[string]any{
				"enabled": "true",
				"interfaces": map[string]any{
					"interface": map[string]any{
						"eth0": map[string]any{},
					},
				},
			},
		},
	}
	got := feat.InUse(enabled)
	if !got.InUse {
		t.Fatal("traffic usage enabled true should mark traffic usage in use")
	}
	const wantFix = "set traffic usage enabled false"
	if got.SecondFix != wantFix {
		t.Fatalf("SecondFix = %q, want %q", got.SecondFix, wantFix)
	}
}

// TestResolveBindingRequiresKernelBackend proves resolveBinding fails closed on
// VPP (never attaching TCX) and resolves positive kernel indices on kernel.
// VALIDATES: AC-5 -- resolveBinding uses ResolveForBackend("kernel") and
// Binding.KernelIndex(), returning (0, false, false) when active backend is
// "vpp" or when kernel ifindex <= 0.
// PREVENTS: passing a VPP sw_if_index into link.AttachTCX.
func TestResolveBindingRequiresKernelBackend(t *testing.T) {
	t.Cleanup(func() { _ = iface.CloseBackend() })

	if !slices.Contains(iface.RegisteredBackends(), guardBackendVPP) {
		vppStub := &tuGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				guardIfaceUp: {Name: guardIfaceUp, OsName: guardIfaceUp, Index: 7, State: iface.LinkStateUp},
			},
		}
		if err := iface.RegisterBackend(guardBackendVPP, func() (iface.Backend, error) { return vppStub, nil }); err != nil {
			t.Fatalf("register vpp stub backend: %v", err)
		}
	}
	if !slices.Contains(iface.RegisteredBackends(), guardBackendKernel) {
		kernelStub := &tuGuardStubBackend{
			ifaces: map[string]*iface.InterfaceInfo{
				guardIfaceUp:   {Name: guardIfaceUp, OsName: guardIfaceUp, Index: 9, State: iface.LinkStateUp},
				guardIfaceZero: {Name: guardIfaceZero, OsName: guardIfaceZero, Index: 0, State: iface.LinkStateUp},
			},
		}
		if err := iface.RegisterBackend(guardBackendKernel, func() (iface.Backend, error) { return kernelStub, nil }); err != nil {
			t.Fatalf("register kernel stub backend: %v", err)
		}
	}

	if err := iface.LoadBackend(guardBackendVPP); err != nil {
		t.Fatalf("load vpp backend: %v", err)
	}
	idx, up, present := resolveBinding(guardIfaceUp)
	if present {
		t.Fatalf("resolveBinding on vpp = (%d, %v, %v), want (0, false, false)", idx, up, present)
	}
	if idx != 0 {
		t.Fatalf("resolveBinding index on vpp = %d, want 0", idx)
	}
	if up {
		t.Fatal("resolveBinding up on vpp = true, want false")
	}

	att := newFakeAttacher()
	mon := newMonitor(att, resolveBinding)
	cfg := &Config{
		Enabled: true,
		Interfaces: []InterfaceConfig{
			{Name: guardIfaceUp, MaxEntries: defaultMaxEntries},
		},
	}
	if err := mon.Reconcile(cfg); err != nil {
		t.Fatalf("Reconcile on vpp: %v", err)
	}
	if att.attempts != 0 {
		t.Fatalf("Attach attempts on vpp = %d, want 0", att.attempts)
	}
	if att.availableCalls != 0 {
		t.Fatalf("Available calls on vpp = %d, want 0", att.availableCalls)
	}

	if err := iface.LoadBackend(guardBackendKernel); err != nil {
		t.Fatalf("load kernel backend: %v", err)
	}
	idx, up, present = resolveBinding(guardIfaceUp)
	if !present {
		t.Fatalf("resolveBinding on kernel present = false, want true")
	}
	if !up {
		t.Fatalf("resolveBinding on kernel up = false, want true")
	}
	if idx != 9 {
		t.Fatalf("resolveBinding on kernel idx = %d, want 9", idx)
	}

	idx, up, present = resolveBinding(guardIfaceZero)
	if present {
		t.Fatalf("resolveBinding zero ifindex = (%d, %v, %v), want (0, false, false)", idx, up, present)
	}
	if idx != 0 {
		t.Fatalf("resolveBinding zero ifindex = %d, want 0", idx)
	}
	if up {
		t.Fatal("resolveBinding zero ifindex up = true, want false")
	}
}
