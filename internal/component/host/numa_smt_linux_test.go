//go:build linux

package host

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// VALIDATES: AC-1, AC-2, AC-4 -- DetectCPU, DetectNICs, and PCIDeviceNUMANode
// read multi-node NUMA topology, SMT sibling lists excluding self, and PCI
// NUMA node from sysfs, while omitting NUMA/SMT fields on single-node non-SMT
// hosts and rejecting invalid PCI addresses.
// PREVENTS: silent loss of NUMA or SMT placement facts on multi-socket hosts,
// false warnings on single-node hosts, and path traversal via PCI lookups.
func TestDetectCPUAndNICNUMASMTSysfs(t *testing.T) {
	writeFile := func(t *testing.T, root, rel, content string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("multi-node NUMA and SMT sysfs", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, root, "proc/cpuinfo", `processor	: 0
vendor_id	: GenuineIntel
model name	: Test Xeon
physical id	: 0
core id		: 0
flags		: fpu

processor	: 1
vendor_id	: GenuineIntel
model name	: Test Xeon
physical id	: 0
core id		: 0
flags		: fpu

processor	: 2
vendor_id	: GenuineIntel
model name	: Test Xeon
physical id	: 1
core id		: 0
flags		: fpu

processor	: 3
vendor_id	: GenuineIntel
model name	: Test Xeon
physical id	: 1
core id		: 0
flags		: fpu
`)

		writeFile(t, root, "sys/devices/system/node/online", "0-1\n")
		writeFile(t, root, "sys/devices/system/node/node0/cpulist", "0-1\n")
		writeFile(t, root, "sys/devices/system/node/node1/cpulist", "2-3\n")

		writeFile(t, root, "sys/devices/system/cpu/cpu0/topology/core_cpus_list", "0-1\n")
		writeFile(t, root, "sys/devices/system/cpu/cpu1/topology/core_cpus_list", "0-1\n")
		// Exercise thread_siblings_list fallback on node 1 CPUs.
		writeFile(t, root, "sys/devices/system/cpu/cpu2/topology/thread_siblings_list", "2,3\n")
		writeFile(t, root, "sys/devices/system/cpu/cpu3/topology/thread_siblings_list", "2,3\n")

		writeFile(t, root, "sys/class/net/eth0/address", "00:11:22:33:44:55\n")
		writeFile(t, root, "sys/class/net/eth0/carrier", "1\n")
		writeFile(t, root, "sys/class/net/eth0/speed", "10000\n")
		writeFile(t, root, "sys/class/net/eth0/duplex", "full\n")
		writeFile(t, root, "sys/class/net/eth0/device/uevent", "DRIVER=ixgbe\n")
		writeFile(t, root, "sys/class/net/eth0/device/vendor", "0x8086\n")
		writeFile(t, root, "sys/class/net/eth0/device/device", "0x10fb\n")
		writeFile(t, root, "sys/class/net/eth0/device/numa_node", "1\n")

		writeFile(t, root, "sys/class/net/eth1/address", "00:11:22:33:44:56\n")
		writeFile(t, root, "sys/class/net/eth1/carrier", "1\n")
		writeFile(t, root, "sys/class/net/eth1/device/uevent", "DRIVER=virtio_net\n")
		writeFile(t, root, "sys/class/net/eth1/device/numa_node", "-1\n")

		writeFile(t, root, "sys/bus/pci/devices/0000:05:00.0/numa_node", "1\n")
		writeFile(t, root, "sys/bus/pci/devices/0000:06:00.0/numa_node", "-1\n")

		d := &Detector{Root: root}
		cpu, err := d.DetectCPU()
		if err != nil {
			t.Fatalf("DetectCPU: %v", err)
		}
		if len(cpu.NUMANodes) != 2 {
			t.Fatalf("CPUInfo.NUMANodes len = %d, want 2 (%+v)", len(cpu.NUMANodes), cpu.NUMANodes)
		}
		if cpu.NUMANodes[0].ID != 0 || !slices.Equal(cpu.NUMANodes[0].CPUs, []int{0, 1}) {
			t.Errorf("NUMANodes[0] = %+v, want ID=0 CPUs=[0 1]", cpu.NUMANodes[0])
		}
		if cpu.NUMANodes[1].ID != 1 || !slices.Equal(cpu.NUMANodes[1].CPUs, []int{2, 3}) {
			t.Errorf("NUMANodes[1] = %+v, want ID=1 CPUs=[2 3]", cpu.NUMANodes[1])
		}
		if len(cpu.Cores) != 4 {
			t.Fatalf("Cores len = %d, want 4", len(cpu.Cores))
		}
		if cpu.Cores[0].NUMANode == nil || *cpu.Cores[0].NUMANode != 0 {
			t.Errorf("cpu0 NUMANode = %v, want 0", cpu.Cores[0].NUMANode)
		}
		if !slices.Equal(cpu.Cores[0].SMTSiblings, []int{1}) {
			t.Errorf("cpu0 SMTSiblings = %v, want [1]", cpu.Cores[0].SMTSiblings)
		}
		if !slices.Equal(cpu.Cores[1].SMTSiblings, []int{0}) {
			t.Errorf("cpu1 SMTSiblings = %v, want [0]", cpu.Cores[1].SMTSiblings)
		}
		if cpu.Cores[2].NUMANode == nil || *cpu.Cores[2].NUMANode != 1 {
			t.Errorf("cpu2 NUMANode = %v, want 1", cpu.Cores[2].NUMANode)
		}
		if !slices.Equal(cpu.Cores[2].SMTSiblings, []int{3}) {
			t.Errorf("cpu2 SMTSiblings = %v, want [3]", cpu.Cores[2].SMTSiblings)
		}
		if !slices.Equal(cpu.Cores[3].SMTSiblings, []int{2}) {
			t.Errorf("cpu3 SMTSiblings = %v, want [2]", cpu.Cores[3].SMTSiblings)
		}

		nics, err := d.detectNICs(false)
		if err != nil {
			t.Fatalf("DetectNICs: %v", err)
		}
		if len(nics) != 2 {
			t.Fatalf("NICs len = %d, want 2", len(nics))
		}
		if nics[0].NUMANode == nil || *nics[0].NUMANode != 1 {
			t.Errorf("eth0 NUMANode = %v, want 1", nics[0].NUMANode)
		}
		if nics[1].NUMANode != nil {
			t.Errorf("eth1 NUMANode = %v, want nil for -1", *nics[1].NUMANode)
		}

		if node, ok := PCIDeviceNUMANode(root, "0000:05:00.0"); !ok || node != 1 {
			t.Errorf("PCIDeviceNUMANode(0000:05:00.0) = (%d, %v), want (1, true)", node, ok)
		}
		if node, ok := PCIDeviceNUMANode(root, "05:00.0"); !ok || node != 1 {
			t.Errorf("PCIDeviceNUMANode(05:00.0) = (%d, %v), want (1, true)", node, ok)
		}
		if node, ok := PCIDeviceNUMANode(root, "0000:06:00.0"); ok || node != -1 {
			t.Errorf("PCIDeviceNUMANode(-1) = (%d, %v), want (-1, false)", node, ok)
		}
		if node, ok := PCIDeviceNUMANode(root, "0000:07:00.0"); ok || node != -1 {
			t.Errorf("PCIDeviceNUMANode(absent) = (%d, %v), want (-1, false)", node, ok)
		}
		for _, bad := range []string{"", "../etc/passwd", "0000:05:00.0/../../foo", "0000:05:00.8", "eth0"} {
			if node, ok := PCIDeviceNUMANode(root, bad); ok || node != -1 {
				t.Errorf("PCIDeviceNUMANode(%q) = (%d, %v), want (-1, false)", bad, node, ok)
			}
		}
	})

	t.Run("range list and cpuinfo fallback", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, root, "proc/cpuinfo", `processor	: 0
physical id	: 0
core id		: 0

processor	: 8
physical id	: 0
core id		: 0

processor	: 2
physical id	: 1
core id		: 0

processor	: 10
physical id	: 1
core id		: 0
`)
		writeFile(t, root, "sys/devices/system/node/online", "0,2\n")
		writeFile(t, root, "sys/devices/system/node/node0/cpulist", "0,8\n")
		writeFile(t, root, "sys/devices/system/node/node2/cpulist", "2,10\n")

		d := &Detector{Root: root}
		cpu, err := d.DetectCPU()
		if err != nil {
			t.Fatalf("DetectCPU: %v", err)
		}
		if len(cpu.NUMANodes) != 2 {
			t.Fatalf("NUMANodes len = %d, want 2", len(cpu.NUMANodes))
		}
		if cpu.NUMANodes[1].ID != 2 || !slices.Equal(cpu.NUMANodes[1].CPUs, []int{2, 10}) {
			t.Errorf("NUMANodes[1] = %+v, want ID=2 CPUs=[2 10]", cpu.NUMANodes[1])
		}
		if !slices.Equal(cpu.Cores[0].SMTSiblings, []int{8}) {
			t.Errorf("cpu0 SMTSiblings = %v, want [8]", cpu.Cores[0].SMTSiblings)
		}
		if cpu.Cores[3].NUMANode == nil || *cpu.Cores[3].NUMANode != 2 {
			t.Errorf("cpu10 NUMANode = %v, want 2", cpu.Cores[3].NUMANode)
		}
	})

	t.Run("single-node and non-SMT omit NUMA and SMT fields", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, root, "proc/cpuinfo", `processor	: 0
CPU implementer	: 0x41
CPU part	: 0xd0c

processor	: 1
CPU implementer	: 0x41
CPU part	: 0xd0c
`)
		writeFile(t, root, "sys/devices/system/node/online", "0\n")
		writeFile(t, root, "sys/devices/system/node/node0/cpulist", "0-1\n")
		writeFile(t, root, "sys/devices/system/cpu/cpu0/topology/core_cpus_list", "0\n")
		writeFile(t, root, "sys/devices/system/cpu/cpu1/topology/core_cpus_list", "1\n")
		writeFile(t, root, "sys/class/net/eth0/device/uevent", "DRIVER=virtio_net\n")
		writeFile(t, root, "sys/class/net/eth0/device/numa_node", "0\n")

		d := &Detector{Root: root}
		inv, err := d.Detect()
		if err != nil {
			t.Fatalf("Detect: %v", err)
		}
		if inv.CPU == nil {
			t.Fatal("CPU is nil")
		}
		if inv.CPU.NUMANodes != nil {
			t.Errorf("single-node NUMANodes = %+v, want nil", inv.CPU.NUMANodes)
		}
		for _, c := range inv.CPU.Cores {
			if c.NUMANode != nil {
				t.Errorf("cpu%d NUMANode = %v, want nil on single-node host", c.CPU, *c.NUMANode)
			}
			if c.SMTSiblings != nil {
				t.Errorf("cpu%d SMTSiblings = %v, want nil for 1 thread per core", c.CPU, c.SMTSiblings)
			}
		}
		if len(inv.NICs) != 1 {
			t.Fatalf("NICs len = %d, want 1", len(inv.NICs))
		}
		if inv.NICs[0].NUMANode != nil {
			t.Errorf("eth0 NUMANode = %v, want nil on single-node host", *inv.NICs[0].NUMANode)
		}
	})
}
