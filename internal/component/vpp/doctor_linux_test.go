//go:build linux

package vpp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

// TestDoctorVPPHugepages verifies the four boot-reservation conditions (AC-9
// error on missing/zero pages, AC-10 warning on insufficiency, AC-11 warning on
// kernel clamp, AC-12 warning on 1G without pdpe1gb) and that the check is
// silent when VPP is absent or disabled.
func TestDoctorVPPHugepages(t *testing.T) {
	newRoots := func(t *testing.T) hugepageDoctorRoots {
		t.Helper()
		dir := t.TempDir()
		return hugepageDoctorRoots{
			sysfs:   filepath.Join(dir, "sysfs"),
			cmdline: filepath.Join(dir, "cmdline"),
			meminfo: filepath.Join(dir, "meminfo"),
			cpuinfo: filepath.Join(dir, "cpuinfo"),
		}
	}
	writeNr := func(t *testing.T, roots hugepageDoctorRoots, dirName, nr string) {
		t.Helper()
		d := filepath.Join(roots.sysfs, dirName)
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "nr_hugepages"), []byte(nr), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile := func(t *testing.T, path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	base := func(roots hugepageDoctorRoots, pageSize string) hugepageParams {
		return hugepageParams{
			pageSize: pageSize, mainHeap: "1G", buffers: 128000, statseg: "512M",
			goarch: "amd64", roots: roots,
		}
	}

	t.Run("missing reservation is an error (AC-9)", func(t *testing.T) {
		roots := newRoots(t) // sysfs dir does not exist
		diags := evaluateVPPHugepages(base(roots, "2M"))
		if !hasSeverity(diags, diagnostic.SeverityError) {
			t.Errorf("expected error diagnostic, got %v", diags)
		}
	})

	t.Run("zero reserved is an error (AC-9)", func(t *testing.T) {
		roots := newRoots(t)
		writeNr(t, roots, "hugepages-2048kB", "0")
		diags := evaluateVPPHugepages(base(roots, "2M"))
		if !hasSeverity(diags, diagnostic.SeverityError) {
			t.Errorf("expected error diagnostic, got %v", diags)
		}
	})

	t.Run("sufficient reservation is silent", func(t *testing.T) {
		roots := newRoots(t)
		writeNr(t, roots, "hugepages-2048kB", "1000") // 1000*2MiB ~ 2GiB > need
		diags := evaluateVPPHugepages(base(roots, "2M"))
		if len(diags) != 0 {
			t.Errorf("expected no diagnostics, got %v", diags)
		}
	})

	t.Run("insufficient reservation warns (AC-10)", func(t *testing.T) {
		roots := newRoots(t)
		writeNr(t, roots, "hugepages-2048kB", "10") // 20MiB << need
		diags := evaluateVPPHugepages(base(roots, "2M"))
		if !warnContains(diags, "below the estimated") {
			t.Errorf("expected insufficiency warning, got %v", diags)
		}
	})

	t.Run("kernel clamp warns (AC-11)", func(t *testing.T) {
		roots := newRoots(t)
		writeNr(t, roots, "hugepages-2048kB", "1000") // enough to clear AC-9/AC-10
		writeFile(t, roots.cmdline, "console=ttyS0 default_hugepagesz=2M hugepagesz=2M hugepages=2000 loglevel=8")
		writeFile(t, roots.meminfo, "MemTotal: 8192 kB\nHugePages_Total:    1000\nHugePages_Free:    1000\n")
		diags := evaluateVPPHugepages(base(roots, "2M"))
		if !warnContains(diags, "clamped") {
			t.Errorf("expected clamp warning, got %v", diags)
		}
	})

	t.Run("1G without pdpe1gb warns (AC-12)", func(t *testing.T) {
		roots := newRoots(t)
		writeNr(t, roots, "hugepages-1048576kB", "10") // 10 GiB, clears AC-9/AC-10
		writeFile(t, roots.cpuinfo, "processor\t: 0\nflags\t: fpu vme de pse tsc msr\n")
		diags := evaluateVPPHugepages(base(roots, "1G"))
		if !warnContains(diags, "pdpe1gb") {
			t.Errorf("expected pdpe1gb warning, got %v", diags)
		}
	})

	t.Run("1G with pdpe1gb does not warn about the flag", func(t *testing.T) {
		roots := newRoots(t)
		writeNr(t, roots, "hugepages-1048576kB", "10")
		writeFile(t, roots.cpuinfo, "processor\t: 0\nflags\t: fpu vme pdpe1gb rdtscp lm\n")
		diags := evaluateVPPHugepages(base(roots, "1G"))
		if warnContains(diags, "pdpe1gb") {
			t.Errorf("did not expect a pdpe1gb warning, got %v", diags)
		}
	})

	t.Run("absent vpp is silent", func(t *testing.T) {
		diags := checkVPPHugepages(diagnostic.DoctorCheckContext{Tree: config.NewTree()})
		if diags != nil {
			t.Errorf("expected nil for absent vpp, got %v", diags)
		}
	})

	t.Run("disabled vpp is silent", func(t *testing.T) {
		tree := config.NewTree()
		vpp := config.NewTree()
		vpp.Set("enabled", "false")
		tree.SetContainer("vpp", vpp)
		diags := checkVPPHugepages(diagnostic.DoctorCheckContext{Tree: tree})
		if diags != nil {
			t.Errorf("expected nil for disabled vpp, got %v", diags)
		}
	})
}

func hasSeverity(diags []diagnostic.Diagnostic, sev diagnostic.Severity) bool {
	for i := range diags {
		if diags[i].Severity == sev {
			return true
		}
	}
	return false
}

func warnContains(diags []diagnostic.Diagnostic, substr string) bool {
	for i := range diags {
		if diags[i].Severity == diagnostic.SeverityWarning && strings.Contains(diags[i].Message, substr) {
			return true
		}
	}
	return false
}

// TestVPPHugepagesPerNodeDoctor verifies multi-node per-NUMA sysfs hugepage
// evaluation, per-node cmdline clamping (hugepages=<node>:<count>), and
// buffers-per-numa demand checking while keeping single-node behavior intact.
//
// VALIDATES: AC-3, AC-4 -- multi-node vpp-hugepages doctor checks.
// PREVENTS: silent hugepage starvation on a second NUMA node when node 0 alone
// satisfies the global total.
func TestVPPHugepagesPerNodeDoctor(t *testing.T) {
	writeNodeNr := func(t *testing.T, root, nodeName, sizeDir, nr string) {
		t.Helper()
		dir := filepath.Join(root, "sys", "devices", "system", "node", nodeName, "hugepages", sizeDir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "nr_hugepages"), []byte(nr), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture := func(t *testing.T, root, rel, content string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rootsFor := func(root string) hugepageDoctorRoots {
		return hugepageDoctorRoots{
			sysfs:     filepath.Join(root, "sys", "kernel", "mm", "hugepages"),
			nodeSysfs: filepath.Join(root, "sys", "devices", "system", "node"),
			cmdline:   filepath.Join(root, "proc", "cmdline"),
			meminfo:   filepath.Join(root, "proc", "meminfo"),
			cpuinfo:   filepath.Join(root, "proc", "cpuinfo"),
		}
	}

	t.Run("sufficient per-node reservation via checkVPPHugepages is silent", func(t *testing.T) {
		root := t.TempDir()
		writeNodeNr(t, root, "node0", "hugepages-2048kB", "512") // 1 GiB
		writeNodeNr(t, root, "node1", "hugepages-2048kB", "512") // 1 GiB
		writeFixture(t, root, "proc/cmdline", "default_hugepagesz=2M hugepagesz=2M hugepages=0:512,1:512 numa_balancing=disable\n")

		t.Cleanup(env.ResetCache)
		t.Setenv(hostRootEnv, root)
		env.ResetCache()

		tree := config.NewTree()
		vpp := tree.GetOrCreateContainer(componentVPP)
		vpp.Set("enabled", yangTrue)

		diags := checkVPPHugepages(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 0 {
			t.Errorf("expected no diagnostics for sufficient multi-node reservation, got %+v", diags)
		}
	})

	t.Run("per-node buffers-per-numa shortfall warns naming the node", func(t *testing.T) {
		root := t.TempDir()
		writeNodeNr(t, root, "node0", "hugepages-2048kB", "1024") // 2 GiB
		writeNodeNr(t, root, "node1", "hugepages-2048kB", "64")   // 128 MiB < 256 MiB buffers-per-numa
		p := hugepageParams{
			pageSize: "2M", mainHeap: "1G", buffers: 128000, statseg: "512M",
			goarch: "amd64", roots: rootsFor(root),
		}
		diags := evaluateVPPHugepages(p)
		if !warnContains(diags, "node 1") {
			t.Errorf("expected warning naming node 1 shortfall, got %+v", diags)
		}
		if !warnContains(diags, "buffers-per-numa") {
			t.Errorf("expected warning naming buffers-per-numa, got %+v", diags)
		}
	})

	t.Run("per-node cmdline clamping warns naming the node", func(t *testing.T) {
		root := t.TempDir()
		writeNodeNr(t, root, "node0", "hugepages-2048kB", "512")
		writeNodeNr(t, root, "node1", "hugepages-2048kB", "256")
		writeFixture(t, root, "proc/cmdline", "default_hugepagesz=2M hugepagesz=2M hugepages=0:512,1:512 numa_balancing=disable\n")
		p := hugepageParams{
			pageSize: "2M", mainHeap: "512M", buffers: 64000, statseg: "256M",
			goarch: "amd64", roots: rootsFor(root),
		}
		diags := evaluateVPPHugepages(p)
		if !warnContains(diags, "node 1") || !warnContains(diags, "clamped") {
			t.Errorf("expected node 1 clamp warning, got %+v", diags)
		}
	})

	t.Run("zero pages across all nodes errors", func(t *testing.T) {
		root := t.TempDir()
		writeNodeNr(t, root, "node0", "hugepages-2048kB", "0")
		writeNodeNr(t, root, "node1", "hugepages-2048kB", "0")
		p := hugepageParams{
			pageSize: "2M", mainHeap: "1G", buffers: 128000, statseg: "512M",
			goarch: "amd64", roots: rootsFor(root),
		}
		diags := evaluateVPPHugepages(p)
		if !hasSeverity(diags, diagnostic.SeverityError) {
			t.Errorf("expected error for 0 hugepages across all nodes, got %+v", diags)
		}
	})

	t.Run("single-node sysfs keeps exact single-node output", func(t *testing.T) {
		root := t.TempDir()
		writeNodeNr(t, root, "node0", "hugepages-2048kB", "10")
		writeFixture(t, root, "sys/kernel/mm/hugepages/hugepages-2048kB/nr_hugepages", "10\n")
		p := hugepageParams{
			pageSize: "2M", mainHeap: "1G", buffers: 128000, statseg: "512M",
			goarch: "amd64", roots: rootsFor(root),
		}
		diags := evaluateVPPHugepages(p)
		if !warnContains(diags, "below the estimated VPP need") {
			t.Errorf("expected exact single-node insufficiency warning, got %+v", diags)
		}
	})
}

// TestDoctorVPPFindingsHaveFix verifies AC-16 across doctor_linux.go,
// doctor_cpu_linux.go, and doctor_dpdk_linux.go: every emitted finding sets a
// non-empty Fix and keeps inline fix prose out of Message.
func TestDoctorVPPFindingsHaveFix(t *testing.T) {
	hpRoots := hugepageDoctorRoots{
		sysfs:   filepath.Join(t.TempDir(), "sysfs"),
		cmdline: filepath.Join(t.TempDir(), "cmdline"),
		meminfo: filepath.Join(t.TempDir(), "meminfo"),
		cpuinfo: filepath.Join(t.TempDir(), "cpuinfo"),
	}
	if err := os.MkdirAll(filepath.Join(hpRoots.sysfs, "hugepages-2048kB"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hpRoots.sysfs, "hugepages-2048kB", "nr_hugepages"), []byte("10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hpRoots.cmdline, []byte("hugepages=2000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hpRoots.meminfo, []byte("HugePages_Total: 10\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var all []diagnostic.Diagnostic
	all = append(all, evaluateVPPHugepages(hugepageParams{
		pageSize: "2M", mainHeap: "1G", buffers: 128000, statseg: "512M", goarch: "amd64",
		roots: hugepageDoctorRoots{sysfs: filepath.Join(t.TempDir(), "absent")},
	})...)
	all = append(all, evaluateVPPHugepages(hugepageParams{
		pageSize: "2M", mainHeap: "1G", buffers: 128000, statseg: "512M", goarch: "amd64",
		roots: hpRoots,
	})...)
	all = append(all, evaluateVPPHugepages(hugepageParams{
		pageSize: "1G", mainHeap: "1G", buffers: 128000, statseg: "512M", goarch: "amd64",
		roots: hpRoots,
	})...)

	cpu := CPUSettings{MainCore: new(uint8(0)), Workers: new(uint8(1))}
	all = append(all, evaluateVPPCPUIsolation(&cpu, CPUInventory{Online: []uint8{0, 1}})...)
	all = append(all, evaluateVPPCPUIsolation(&cpu, CPUInventory{Online: []uint8{0, 1}, IsolationKnown: true})...)
	all = append(all, evaluateVPPCPUIsolation(&cpu, CPUInventory{Online: []uint8{0, 1}, Isolated: []uint8{0, 1}, IsolationKnown: true})...)

	withDPDKHost(t, map[string]bool{}, os.ErrNotExist)
	all = append(all, checkVPPDPDK(diagnostic.DoctorCheckContext{Tree: dpdkTree("0000:03:00.0")})...)

	if len(all) < 9 {
		t.Fatalf("got only %d diagnostics, want all finding variants", len(all))
	}
	for i, d := range all {
		if strings.TrimSpace(d.Fix) == "" {
			t.Errorf("diag[%d] (%s) has empty Fix: %+v", i, d.Code, d)
		}
		if strings.Contains(d.Message, "add isolcpus=") || strings.Contains(d.Message, "reserve them via") {
			t.Errorf("diag[%d] (%s) still carries inline fix prose in Message: %q", i, d.Code, d.Message)
		}
	}
}
