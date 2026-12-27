// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VRRP backend seam tests
// Related: backend.go -- RegisterBackend, extractBackend, validateForBackend, backendHost

package vrrp

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/vrrp/fsm"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

type fakeVRRPDriver struct {
	mu           sync.Mutex
	applied      [][]GroupSpec
	stopped      int
	cleared      int
	applyErr     error
	views        []InstanceView
	stats        []StatisticsView
	clearReturns int
}

func (f *fakeVRRPDriver) Apply(specs []GroupSpec) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := make([]GroupSpec, len(specs))
	copy(copied, specs)
	f.applied = append(f.applied, copied)
	return f.applyErr
}

func (f *fakeVRRPDriver) Stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped++
}

func (f *fakeVRRPDriver) Snapshots() []InstanceView {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]InstanceView, len(f.views))
	copy(out, f.views)
	return out
}

func (f *fakeVRRPDriver) Statistics() []StatisticsView {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]StatisticsView, len(f.stats))
	copy(out, f.stats)
	return out
}

func (f *fakeVRRPDriver) ClearStatistics() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared++
	return f.clearReturns
}

// TestExtractBackend verifies interface.backend extraction defaults to kernel
// when absent or empty and reads explicit non-empty values.
//
// VALIDATES: spec-vrrp-7 AC-1, AC-2 -- backend selection is read cleanly from
// interface config sections without affecting non-interface sections.
// PREVENTS: an absent backend leaf misrouting kernel configs or ignoring vpp.
func TestExtractBackend(t *testing.T) {
	if got := extractBackend(nil); got != BackendKernel {
		t.Fatalf("nil sections: got %q, want %q", got, BackendKernel)
	}
	other := []configSection{{Root: "sysctl", Data: `{"sysctl":{}}`}}
	if got := extractBackend(other); got != BackendKernel {
		t.Fatalf("non-interface section: got %q, want %q", got, BackendKernel)
	}
	absent := []configSection{mkSection(t, map[string]any{"ethernet": map[string]any{}})}
	if got := extractBackend(absent); got != BackendKernel {
		t.Fatalf("absent backend leaf: got %q, want %q", got, BackendKernel)
	}
	empty := []configSection{mkSection(t, map[string]any{"backend": ""})}
	if got := extractBackend(empty); got != BackendKernel {
		t.Fatalf("empty backend leaf: got %q, want %q", got, BackendKernel)
	}
	vppSec := []configSection{mkSection(t, map[string]any{"backend": BackendVPP})}
	if got := extractBackend(vppSec); got != BackendVPP {
		t.Fatalf("explicit vpp backend: got %q, want %q", got, BackendVPP)
	}
}

// TestVRRPBackendRegistrationAndAbsentVPP verifies RegisterBackend validation,
// unregistered vpp fail-closed refusal, and backendHost kernel <-> driver
// switching with show/statistics/clear command dispatch.
//
// VALIDATES: spec-vrrp-7 AC-2, AC-3 -- unregistered vpp fails closed naming
// ze_vpp and interface backend vpp, and registered backends take over apply,
// stop, show, statistics, and clear cleanly.
// PREVENTS: silent fallback to kernel when ze_vpp is absent or leaked state
// across backend switches.
func TestVRRPBackendRegistrationAndAbsentVPP(t *testing.T) {
	t.Run("registration guards", func(t *testing.T) {
		t.Cleanup(snapshotBackends())
		factory := func(BackendDeps) (Driver, error) { return &fakeVRRPDriver{}, nil }

		if err := RegisterBackend("", nil, factory); err == nil {
			t.Fatal("expected error for empty backend name")
		}
		if err := RegisterBackend(BackendKernel, nil, factory); err == nil {
			t.Fatal("expected error for built-in kernel backend name")
		}
		if err := RegisterBackend("custom", nil, nil); err == nil {
			t.Fatal("expected error for nil driver factory")
		}
		if err := RegisterBackend("custom", nil, factory); err != nil {
			t.Fatalf("register custom backend: %v", err)
		}
		if err := RegisterBackend("custom", nil, factory); err == nil {
			t.Fatal("expected error for duplicate backend registration")
		}
	})

	t.Run("absent vpp backend fails closed", func(t *testing.T) {
		t.Cleanup(snapshotBackends())
		backendsMu.Lock()
		delete(registeredBackends, BackendVPP)
		backendsMu.Unlock()

		// Zero groups under vpp stays inert even without ze_vpp.
		if err := validateForBackend(BackendVPP, nil); err != nil {
			t.Fatalf("zero groups on unregistered vpp: got %v, want nil", err)
		}

		tree := oneGroup(FamilyIPv4, "10", map[string]any{
			"virtual-address": vips("192.0.2.1"),
			"checksum":        "rfc5798-compatible",
		})
		tree["backend"] = BackendVPP
		sections := []configSection{mkSection(t, tree)}

		_, _, err := parseAndVerify(sections)
		if err == nil {
			t.Fatal("parseAndVerify accepted vpp VRRP without registered vpp backend")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error type = %T, want *opererr.Error: %v", err, err)
		}
		msg := opErr.Error()
		for _, want := range []string{"interface backend vpp", "ze_vpp", "set interface backend kernel"} {
			if !strings.Contains(msg, want) {
				t.Errorf("error %q must contain %q", msg, want)
			}
		}

		diags := diagnoseSections(sections)
		if len(diags) != 1 {
			t.Fatalf("diagnoseSections returned %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != codeVRRPConfigInvalid {
			t.Errorf("doctor code = %q, want %q", diags[0].Code, codeVRRPConfigInvalid)
		}
		if !strings.Contains(diags[0].Message, "ze_vpp") {
			t.Errorf("doctor message = %q, want ze_vpp", diags[0].Message)
		}
		if diags[0].Fix != "set interface backend kernel" {
			t.Errorf("doctor fix = %q, want %q", diags[0].Fix, "set interface backend kernel")
		}
	})

	t.Run("non-kernel skips kernel proxy-arp check and invokes registered verifier", func(t *testing.T) {
		t.Cleanup(snapshotBackends())
		backendsMu.Lock()
		delete(registeredBackends, BackendVPP)
		backendsMu.Unlock()

		var verified int
		if err := RegisterBackend(BackendVPP, func(specs []GroupSpec) error {
			verified += len(specs)
			return nil
		}, func(BackendDeps) (Driver, error) {
			return &fakeVRRPDriver{}, nil
		}); err != nil {
			t.Fatalf("register fake vpp backend: %v", err)
		}

		tree := oneGroup(FamilyIPv4, "10", map[string]any{
			"virtual-address": vips("192.0.2.1"),
			"checksum":        "rfc5798-compatible",
		})
		tree["backend"] = BackendVPP
		// Set proxy-arp true on the unit: kernel rejects it, non-kernel skips it.
		eths, ok := tree["ethernet"].(map[string]any)
		if !ok {
			t.Fatal("missing ethernet map")
		}
		eth, ok := eths["eth0"].(map[string]any)
		if !ok {
			t.Fatal("missing eth0 map")
		}
		units, ok := eth["unit"].(map[string]any)
		if !ok {
			t.Fatal("missing unit map")
		}
		unit0, ok := units["0"].(map[string]any)
		if !ok {
			t.Fatal("missing unit 0 map")
		}
		fam, ok := unit0[FamilyIPv4].(map[string]any)
		if !ok {
			t.Fatal("missing ipv4 map")
		}
		fam["proxy-arp"] = true

		backend, specs, err := parseAndVerify([]configSection{mkSection(t, tree)})
		if err != nil {
			t.Fatalf("parseAndVerify on vpp with proxy-arp: %v", err)
		}
		if backend != BackendVPP {
			t.Fatalf("backend = %q, want %q", backend, BackendVPP)
		}
		if len(specs) != 1 || verified != 1 {
			t.Fatalf("specs=%d verified=%d, want 1/1", len(specs), verified)
		}
	})

	t.Run("backendHost switching and command dispatch", func(t *testing.T) {
		t.Cleanup(snapshotBackends())
		backendsMu.Lock()
		delete(registeredBackends, BackendVPP)
		backendsMu.Unlock()

		fake := &fakeVRRPDriver{
			views: []InstanceView{{
				Interface: "eth0",
				Unit:      "0",
				Family:    FamilyIPv4,
				Group:     "uplink",
				VRID:      10,
				Device:    "eth0",
				State:     ViewState(fsm.StateMaster),
				Version:   VersionV3,
			}},
			stats: []StatisticsView{{
				Interface:              "eth0",
				Unit:                   "0",
				Family:                 FamilyIPv4,
				Group:                  "uplink",
				VRID:                   10,
				State:                  ViewState(fsm.StateMaster),
				SkewTimeMicroseconds:   609375,
				MasterDownMicroseconds: 3609375,
			}},
			clearReturns: 1,
		}
		factoryCalls := 0
		if err := RegisterBackend(BackendVPP, nil, func(BackendDeps) (Driver, error) {
			factoryCalls++
			return fake, nil
		}); err != nil {
			t.Fatalf("register fake vpp backend: %v", err)
		}

		eng, _ := newTestEngine(t)
		host := newBackendHost(eng, BackendDeps{Logger: logger}, false)
		t.Cleanup(host.stop)

		// Inert on vpp with zero groups: factory is not called.
		if err := host.apply(BackendVPP, nil); err != nil {
			t.Fatalf("apply empty vpp: %v", err)
		}
		if factoryCalls != 0 {
			t.Fatalf("factoryCalls = %d on empty vpp config, want 0", factoryCalls)
		}

		// Start on kernel with one group.
		spec := testSpec()
		spec.IsOwner = true
		if err := host.apply(BackendKernel, []GroupSpec{spec}); err != nil {
			t.Fatalf("apply kernel: %v", err)
		}
		waitSettled(t, eng)
		if got := len(eng.snapshots()); got != 1 {
			t.Fatalf("kernel snapshots = %d, want 1", got)
		}

		// Switch kernel -> vpp.
		if err := host.apply(BackendVPP, []GroupSpec{spec}); err != nil {
			t.Fatalf("apply vpp: %v", err)
		}
		if factoryCalls != 1 {
			t.Fatalf("factoryCalls = %d, want 1", factoryCalls)
		}
		if got := len(eng.snapshots()); got != 0 {
			t.Fatalf("kernel snapshots after switch to vpp = %d, want 0", got)
		}
		if len(fake.applied) != 1 || len(fake.applied[0]) != 1 {
			t.Fatalf("fake driver applied = %+v, want 1 call with 1 spec", fake.applied)
		}

		// show vrrp dispatches through fake driver.
		status, payload, err := handleCommand(host, cmdShowVRRP, nil)
		if err != nil || status != rpc.StatusDone {
			t.Fatalf("show vrrp = (%q, %v), want done", status, err)
		}
		m, ok := payload.(map[string]any)
		if !ok {
			t.Fatalf("show payload type = %T, want map[string]any", payload)
		}
		views, ok := m["instances"].([]InstanceView)
		if !ok || len(views) != 1 || views[0].Group != "uplink" {
			t.Fatalf("show instances = %+v, want fake driver view", m["instances"])
		}

		// show vrrp | statistics dispatches through fake driver.
		status, statsPayload, err := handleCommand(host, cmdShowVRRP, []sdk.PipeOperation{{Name: pipeOpStatistics}})
		if err != nil || status != rpc.StatusDone {
			t.Fatalf("show vrrp | statistics = (%q, %v), want done", status, err)
		}
		statsMap, ok := statsPayload.(map[string]any)
		if !ok {
			t.Fatalf("statistics payload type = %T, want map[string]any", statsPayload)
		}
		statsRows, ok := statsMap["statistics"].([]StatisticsView)
		if !ok || len(statsRows) != 1 || statsRows[0].SkewTimeMicroseconds != 609375 {
			t.Fatalf("statistics rows = %+v, want fake driver stats", statsMap["statistics"])
		}

		// clear vrrp statistics all dispatches through fake driver.
		status, clearPayload, err := handleCommand(host, cmdClearVRRPStats, nil)
		if err != nil || status != rpc.StatusDone {
			t.Fatalf("clear vrrp statistics all = (%q, %v), want done", status, err)
		}
		if clearMap, ok := clearPayload.(map[string]any); !ok || clearMap["cleared"] != 1 {
			t.Fatalf("clear payload = %+v, want cleared=1", clearPayload)
		}
		if fake.cleared != 1 {
			t.Fatalf("fake.cleared = %d, want 1", fake.cleared)
		}

		// Switch vpp -> kernel: fake driver stops and kernel takes over.
		if err := host.apply(BackendKernel, []GroupSpec{spec}); err != nil {
			t.Fatalf("apply back to kernel: %v", err)
		}
		if fake.stopped != 1 {
			t.Fatalf("fake.stopped = %d, want 1", fake.stopped)
		}
		waitSettled(t, eng)
		if got := len(host.snapshots()); got != 1 {
			t.Fatalf("host snapshots back on kernel = %d, want 1", got)
		}
	})
}
