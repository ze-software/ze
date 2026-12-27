//go:build linux

package vpp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
)

func writeNUMASMTFixtureFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newTwoNodeSMTFixture(t *testing.T, isolated, numaBalancing, pciNUMA string) string {
	t.Helper()
	root := t.TempDir()
	writeNUMASMTFixtureFile(t, root, "proc/cpuinfo", `processor	: 0
vendor_id	: GenuineIntel
physical id	: 0
core id		: 0

processor	: 1
vendor_id	: GenuineIntel
physical id	: 0
core id		: 0

processor	: 2
vendor_id	: GenuineIntel
physical id	: 1
core id		: 0

processor	: 3
vendor_id	: GenuineIntel
physical id	: 1
core id		: 0
`)
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/online", "0-3\n")
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/isolated", isolated)
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/cpu0/topology/core_cpus_list", "0-1\n")
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/cpu1/topology/core_cpus_list", "0-1\n")
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/cpu2/topology/core_cpus_list", "2-3\n")
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/cpu3/topology/core_cpus_list", "2-3\n")
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/node/online", "0-1\n")
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/node/node0/cpulist", "0-1\n")
	writeNUMASMTFixtureFile(t, root, "sys/devices/system/node/node1/cpulist", "2-3\n")
	if pciNUMA != "" {
		writeNUMASMTFixtureFile(t, root, "sys/bus/pci/devices/0000:05:00.0/numa_node", pciNUMA)
	}
	if numaBalancing != "" {
		writeNUMASMTFixtureFile(t, root, "proc/sys/kernel/numa_balancing", numaBalancing)
	}
	return root
}

func buildVPPNUMASMTTestTree(enabled, external bool, mainCore, workerCores string) *config.Tree {
	const pciAddr = "0000:05:00.0"
	tree := config.NewTree()
	vppNode := tree.GetOrCreateContainer(componentVPP)
	if enabled {
		vppNode.Set("enabled", yangTrue)
	} else {
		vppNode.Set("enabled", "false")
	}
	if external {
		vppNode.Set("external", yangTrue)
	}
	cpuNode := vppNode.GetOrCreateContainer("cpu")
	if mainCore != "" {
		cpuNode.Set("main-core", mainCore)
	}
	if workerCores != "" {
		cpuNode.Set("worker-cores", workerCores)
	}
	if pciAddr != "" {
		dpdkNode := vppNode.GetOrCreateContainer("dpdk")
		ifaceNode := config.NewTree()
		ifaceNode.Set("name", "xe0")
		dpdkNode.AddListEntry("interface", pciAddr, ifaceNode)
	}
	return tree
}

// TestVPPNUMASMTSiblingDoctorChecks verifies vpp-numa-alignment and
// vpp-smt-siblings detect NUMA mismatches and unisolated SMT siblings on
// multi-node SMT fixtures while staying silent on single-node non-SMT hosts.
//
// VALIDATES: AC-1, AC-2, AC-4 -- VPP NUMA alignment and SMT sibling doctor
// checks.
// PREVENTS: silent cross-NUMA DPDK polling or shared-SMT scheduler contention.
func TestVPPNUMASMTSiblingDoctorChecks(t *testing.T) {
	t.Run("multi-node mismatch, active numa_balancing, and unisolated sibling", func(t *testing.T) {
		root := newTwoNodeSMTFixture(t, "0\n", "1\n", "1\n")
		t.Cleanup(env.ResetCache)
		t.Setenv(hostRootEnv, root)
		t.Setenv(cpuRootEnv, filepath.Join(root, "sys", "devices", "system", "cpu"))
		env.ResetCache()

		ctx := diagnostic.DoctorCheckContext{
			Tree: buildVPPNUMASMTTestTree(true, false, "1", "0"),
		}

		numaDiags := checkVPPNUMAAlignment(ctx)
		if len(numaDiags) != 2 {
			t.Fatalf("checkVPPNUMAAlignment returned %d diagnostics (%+v), want 2 (NIC mismatch + numa_balancing)", len(numaDiags), numaDiags)
		}
		if numaDiags[0].Code != doctorVPPNUMAAlignmentCode {
			t.Errorf("NUMA diag[0] code = %q, want %q", numaDiags[0].Code, doctorVPPNUMAAlignmentCode)
		}
		if !strings.Contains(numaDiags[0].Message, "0000:05:00.0") {
			t.Errorf("NUMA diag[0] message %q does not name PCI 0000:05:00.0", numaDiags[0].Message)
		}
		if !strings.Contains(numaDiags[0].Fix, "set vpp cpu") {
			t.Errorf("NUMA diag[0] fix %q does not name set vpp cpu", numaDiags[0].Fix)
		}
		if numaDiags[1].Code != doctorVPPNUMAAlignmentCode || !strings.Contains(numaDiags[1].Message, "kernel.numa_balancing") {
			t.Errorf("NUMA diag[1] = %+v, want active kernel.numa_balancing warning", numaDiags[1])
		}

		smtDiags := checkVPPSMTSiblings(ctx)
		if len(smtDiags) != 1 {
			t.Fatalf("checkVPPSMTSiblings returned %d diagnostics (%+v), want 1", len(smtDiags), smtDiags)
		}
		if smtDiags[0].Code != doctorVPPSMTSiblingsCode {
			t.Errorf("SMT diag code = %q, want %q", smtDiags[0].Code, doctorVPPSMTSiblingsCode)
		}
		if !strings.Contains(smtDiags[0].Message, "1") {
			t.Errorf("SMT diag message %q does not name unisolated sibling 1", smtDiags[0].Message)
		}
		if !strings.Contains(smtDiags[0].Message, "isolcpus") {
			t.Errorf("SMT diag message %q does not mention isolcpus fix", smtDiags[0].Message)
		}
	})

	t.Run("workers spanning multiple NUMA nodes warn when NIC is on node 1", func(t *testing.T) {
		root := newTwoNodeSMTFixture(t, "0-3\n", "0\n", "1\n")
		t.Cleanup(env.ResetCache)
		t.Setenv(hostRootEnv, root)
		env.ResetCache()

		ctx := diagnostic.DoctorCheckContext{
			Tree: buildVPPNUMASMTTestTree(true, false, "1", "0,2"),
		}
		numaDiags := checkVPPNUMAAlignment(ctx)
		if len(numaDiags) != 1 {
			t.Fatalf("got %d diagnostics %+v, want 1", len(numaDiags), numaDiags)
		}
		if !strings.Contains(numaDiags[0].Message, "0000:05:00.0") {
			t.Errorf("message %q does not name 0000:05:00.0", numaDiags[0].Message)
		}
	})

	t.Run("aligned workers, numa_balancing=0, and isolated or worker siblings stay silent", func(t *testing.T) {
		root := newTwoNodeSMTFixture(t, "2,3\n", "0\n", "1\n")
		t.Cleanup(env.ResetCache)
		t.Setenv(hostRootEnv, root)
		env.ResetCache()

		ctxIsolated := diagnostic.DoctorCheckContext{
			Tree: buildVPPNUMASMTTestTree(true, false, "0", "2"),
		}
		if diags := checkVPPNUMAAlignment(ctxIsolated); len(diags) != 0 {
			t.Errorf("aligned NUMA got diagnostics %+v, want none", diags)
		}
		if diags := checkVPPSMTSiblings(ctxIsolated); len(diags) != 0 {
			t.Errorf("isolated sibling got diagnostics %+v, want none", diags)
		}

		// Sibling 3 is assigned as another worker even when only 2 is isolated.
		root2 := newTwoNodeSMTFixture(t, "2\n", "0\n", "1\n")
		t.Setenv(hostRootEnv, root2)
		env.ResetCache()
		ctxBothWorkers := diagnostic.DoctorCheckContext{
			Tree: buildVPPNUMASMTTestTree(true, false, "0", "2-3"),
		}
		if diags := checkVPPSMTSiblings(ctxBothWorkers); len(diags) != 0 {
			t.Errorf("worker-assigned sibling got diagnostics %+v, want none", diags)
		}
	})

	t.Run("unknown PCI numa_node (-1 or absent) stays silent per AC-1 survivor", func(t *testing.T) {
		root := newTwoNodeSMTFixture(t, "0-3\n", "0\n", "-1\n")
		t.Cleanup(env.ResetCache)
		t.Setenv(hostRootEnv, root)
		env.ResetCache()

		ctx := diagnostic.DoctorCheckContext{
			Tree: buildVPPNUMASMTTestTree(true, false, "1", "0"),
		}
		if diags := checkVPPNUMAAlignment(ctx); len(diags) != 0 {
			t.Errorf("unknown PCI numa_node -1 got diagnostics %+v, want none", diags)
		}
	})

	t.Run("external mode and disabled VPP stay silent", func(t *testing.T) {
		root := newTwoNodeSMTFixture(t, "0\n", "1\n", "1\n")
		t.Cleanup(env.ResetCache)
		t.Setenv(hostRootEnv, root)
		env.ResetCache()

		for _, tc := range []struct {
			name     string
			enabled  bool
			external bool
		}{
			{name: "external", enabled: true, external: true},
			{name: "disabled", enabled: false, external: false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				ctx := diagnostic.DoctorCheckContext{
					Tree: buildVPPNUMASMTTestTree(tc.enabled, tc.external, "1", "0"),
				}
				if diags := checkVPPNUMAAlignment(ctx); len(diags) != 0 {
					t.Errorf("%s NUMA got %+v, want none", tc.name, diags)
				}
				if diags := checkVPPSMTSiblings(ctx); len(diags) != 0 {
					t.Errorf("%s SMT got %+v, want none", tc.name, diags)
				}
			})
		}
	})

	t.Run("single-node non-SMT host stays silent per AC-4", func(t *testing.T) {
		root := t.TempDir()
		writeNUMASMTFixtureFile(t, root, "proc/cpuinfo", `processor	: 0
vendor_id	: GenuineIntel
physical id	: 0
core id		: 0

processor	: 1
vendor_id	: GenuineIntel
physical id	: 0
core id		: 1
`)
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/online", "0-1\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/isolated", "\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/cpu0/topology/core_cpus_list", "0\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/cpu1/topology/core_cpus_list", "1\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/node/online", "0\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/node/node0/cpulist", "0-1\n")
		writeNUMASMTFixtureFile(t, root, "sys/bus/pci/devices/0000:05:00.0/numa_node", "-1\n")
		writeNUMASMTFixtureFile(t, root, "proc/sys/kernel/numa_balancing", "1\n")

		t.Cleanup(env.ResetCache)
		t.Setenv(hostRootEnv, root)
		env.ResetCache()

		ctx := diagnostic.DoctorCheckContext{
			Tree: buildVPPNUMASMTTestTree(true, false, "0", "1"),
		}
		if diags := checkVPPNUMAAlignment(ctx); len(diags) != 0 {
			t.Errorf("single-node NUMA got %+v, want none", diags)
		}
		if diags := checkVPPSMTSiblings(ctx); len(diags) != 0 {
			t.Errorf("non-SMT host got %+v, want none", diags)
		}
	})
}

// TestVPPNumaBalancingClaimOnlyOnMultiNode verifies VPPManager claims
// kernel.numa_balancing=0 through sysctl only on multi-node hosts whose
// kernel exposes /proc/sys/kernel/numa_balancing, and releases it on stop.
//
// VALIDATES: AC-1, AC-4, R-1 -- multi-node kernel.numa_balancing=0 claim and
// clean release without touching single-node or CONFIG_NUMA_BALANCING=n hosts.
// PREVENTS: spurious sysctl default failures on single-node/arm64 hosts or
// stale numa_balancing=0 claims left behind after VPP stops.
func TestVPPNumaBalancingClaimOnlyOnMultiNode(t *testing.T) {
	runManagerWithFixture := func(t *testing.T, root string, external bool) []string {
		t.Helper()
		var (
			mu     sync.Mutex
			events []string
		)
		removeDefault, err := sysctlreg.RegisterDefaultNow(func(key, value, source string) error {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, "default:"+key+"="+value+":"+source)
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterDefaultNow: %v", err)
		}
		t.Cleanup(removeDefault)

		removeClear, err := sysctlreg.RegisterClearSourceDefaultsNow(func(source string) error {
			mu.Lock()
			defer mu.Unlock()
			events = append(events, "clear:"+source)
			return nil
		})
		if err != nil {
			t.Fatalf("RegisterClearSourceDefaultsNow: %v", err)
		}
		t.Cleanup(removeClear)

		t.Cleanup(env.ResetCache)
		t.Setenv(hostRootEnv, root)
		t.Setenv(cpuRootEnv, filepath.Join(root, "sys", "devices", "system", "cpu"))
		env.ResetCache()

		s := &VPPSettings{
			Enabled:   true,
			External:  external,
			APISocket: "/run/vpp/api.sock",
			Memory:    MemorySettings{MainHeap: "1G", HugepageSize: "2M", Buffers: 128000},
			Stats:     StatsSettings{SegmentSize: "512M", SocketPath: "/run/vpp/stats.sock", PollInterval: 30},
		}
		mgr := NewVPPManager(s, t.TempDir(), "/usr/bin/vpp")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		err = mgr.runWithOps(ctx, managerRunOps{
			bindAll: func([]DPDKInterface) error { return nil },
			runOnce: func(context.Context, string) error {
				mu.Lock()
				events = append(events, "runOnce")
				mu.Unlock()
				cancel()
				return ctx.Err()
			},
			unbindAll: func() error { return nil },
		})
		if err != nil {
			t.Fatalf("runWithOps: %v", err)
		}

		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), events...)
	}

	t.Run("single-node host leaves kernel.numa_balancing untouched", func(t *testing.T) {
		root := t.TempDir()
		writeNUMASMTFixtureFile(t, root, "proc/cpuinfo", "processor\t: 0\n\nprocessor\t: 1\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/online", "0-1\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/cpu/isolated", "\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/node/online", "0\n")
		writeNUMASMTFixtureFile(t, root, "sys/devices/system/node/node0/cpulist", "0-1\n")
		writeNUMASMTFixtureFile(t, root, "proc/sys/kernel/numa_balancing", "1\n")

		events := runManagerWithFixture(t, root, false)
		if len(events) != 1 || events[0] != "runOnce" {
			t.Errorf("single-node events = %v, want [runOnce] only", events)
		}
	})

	t.Run("multi-node without procfs file leaves sysctl untouched", func(t *testing.T) {
		root := newTwoNodeSMTFixture(t, "\n", "", "")
		events := runManagerWithFixture(t, root, false)
		if len(events) != 1 || events[0] != "runOnce" {
			t.Errorf("absent-procfs events = %v, want [runOnce] only", events)
		}
	})

	t.Run("multi-node with procfs file claims 0 before exec and clears on stop", func(t *testing.T) {
		root := newTwoNodeSMTFixture(t, "\n", "1\n", "")
		events := runManagerWithFixture(t, root, false)
		want := []string{
			"default:kernel.numa_balancing=0:vpp",
			"runOnce",
			"clear:vpp",
		}
		if len(events) != len(want) {
			t.Fatalf("events = %v, want %v", events, want)
		}
		for i := range want {
			if events[i] != want[i] {
				t.Errorf("events[%d] = %q, want %q (all=%v)", i, events[i], want[i], events)
			}
		}
	})

	t.Run("external mode on multi-node leaves sysctl untouched", func(t *testing.T) {
		root := newTwoNodeSMTFixture(t, "\n", "1\n", "")
		events := runManagerWithFixture(t, root, true)
		if len(events) != 1 || events[0] != "runOnce" {
			t.Errorf("external events = %v, want [runOnce] only", events)
		}
	})
}
