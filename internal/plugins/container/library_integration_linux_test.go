//go:build integration && linux

// Design: docs/architecture/container/runtime.md -- patched libcontainer integration checks
// Related: library_linux.go -- the patched runtime library wrapper
// Related: describe_linux.go -- describeContainer, which builds the configs tested here

package container

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/opencontainers/runc/libcontainer"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/earlyrole"
)

// TestMain dispatches the registered container init role when libcontainer
// re-execs this test binary with _LIBCONTAINER_INITPIPE set.
func TestMain(m *testing.M) {
	if handled, code := earlyrole.Dispatch(); handled {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func requireRootCgroupV2(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("container library integration tests require root")
	}
	var stat unix.Statfs_t
	if err := unix.Statfs(cgroupMount, &stat); err != nil {
		t.Skipf("cannot statfs %s: %v", cgroupMount, err)
	}
	if stat.Type != unix.CGROUP2_SUPER_MAGIC {
		t.Skipf("%s is not cgroup v2 unified hierarchy", cgroupMount)
	}
}

func minimalIntegrationInstance(name string) instanceConfig {
	return instanceConfig{
		name:            name,
		enabled:         true,
		memoryMiB:       memoryMiBMin,
		sharedMemoryMiB: 16,
		cpuPercent:      cpuPercentDefault,
		processLimit:    processLimitDefault,
		restart:         restartPolicyNever,
		log:             logModeNone,
	}
}

func prepareIntegrationRootfs(t *testing.T) string {
	t.Helper()
	rootfs := t.TempDir()
	entry := filepath.Join(rootfs, "entry")
	if err := os.WriteFile(entry, []byte("#!/bin/sh\n"), 0o755); err != nil { //nolint:gosec // integration test dummy entrypoint executable
		t.Fatalf("write dummy entrypoint: %v", err)
	}
	return rootfs
}

func cleanupContainer(t *testing.T, c *libcontainer.Container, name string) {
	t.Helper()
	if c == nil {
		return
	}
	if err := c.Destroy(); err != nil {
		t.Errorf("destroy container %s: %v", name, err)
	}
	closeDeviceFilter(filepath.Join(cgroupMount, cgroupParent, name))
}

func createStartedIntegrationContainer(t *testing.T, suffix string) (*libcontainer.Process, string) {
	t.Helper()
	name := fmt.Sprintf("ze-int-%s-%d", suffix, os.Getpid())
	stateRoot := t.TempDir()
	rootfs := prepareIntegrationRootfs(t)
	inst := minimalIntegrationInstance(name)
	cfg := describeContainer(&inst, rootfs, nil, nil, nil)
	c, err := libcontainer.Create(stateRoot, name, cfg)
	if err != nil {
		t.Fatalf("libcontainer.Create(%s): %v", name, err)
	}
	t.Cleanup(func() { cleanupContainer(t, c, name) })
	proc := &libcontainer.Process{
		Args: []string{"/entry"},
		Init: true,
	}
	if err := c.Start(proc); err != nil {
		t.Fatalf("container.Start(%s): %v", name, err)
	}
	return proc, name
}

// TestPatchedLibraryRefusesAParentDeathSignal validates H-1: a container whose
// config sets ParentDeathSignal is refused by the patched newInitProcess.
func TestPatchedLibraryRefusesAParentDeathSignal(t *testing.T) {
	requireRootCgroupV2(t)

	name := fmt.Sprintf("ze-int-pds-%d", os.Getpid())
	stateRoot := t.TempDir()
	rootfs := prepareIntegrationRootfs(t)
	inst := minimalIntegrationInstance(name)
	cfg := describeContainer(&inst, rootfs, nil, nil, nil)
	cfg.ParentDeathSignal = int(unix.SIGKILL)

	c, err := libcontainer.Create(stateRoot, name, cfg)
	if err != nil {
		if !strings.Contains(err.Error(), "parent death signal") {
			t.Fatalf("Create failed with unexpected error: %v", err)
		}
		return
	}
	t.Cleanup(func() { cleanupContainer(t, c, name) })

	startErr := c.Start(&libcontainer.Process{
		Args: []string{"/entry"},
		Init: true,
	})
	if startErr == nil {
		t.Fatal("patched library started a container with ParentDeathSignal set, want refusal")
	}
	if !strings.Contains(startErr.Error(), "parent death signal") {
		t.Fatalf("Start error %q does not mention parent death signal", startErr.Error())
	}
}

// TestPatchedLibraryStartsSecondProcessInContainer validates H-3 and H-7:
// starting a non-init process (Init=false) inside an existing container
// succeeds, places the entering process in the container's non-mount
// namespaces, and exits cleanly with status 0.
func TestPatchedLibraryStartsSecondProcessInContainer(t *testing.T) {
	requireRootCgroupV2(t)

	name := fmt.Sprintf("ze-int-setns-%d", os.Getpid())
	stateRoot := t.TempDir()
	rootfs := t.TempDir()
	copySelfAsEntry(t, rootfs)
	inst := minimalIntegrationInstance(name)
	cfg := describeContainer(&inst, rootfs, nil, nil, nil)
	c, err := libcontainer.Create(stateRoot, name, cfg)
	if err != nil {
		t.Fatalf("libcontainer.Create(%s): %v", name, err)
	}
	t.Cleanup(func() { cleanupContainer(t, c, name) })

	initProc := &libcontainer.Process{Args: []string{"/entry", "-test.run=^$"}, Init: true}
	if err := c.Start(initProc); err != nil {
		t.Fatalf("container.Start(Init=true): %v", err)
	}
	initPid, err := initProc.Pid()
	if err != nil {
		t.Fatalf("initProc.Pid(): %v", err)
	}

	namespaces := []string{"net", "ipc", "uts", "cgroup", "pid"}
	wantNS := make(map[string]string, len(namespaces))
	for _, ns := range namespaces {
		target, readErr := os.Readlink("/proc/" + strconv.Itoa(initPid) + "/ns/" + ns)
		if readErr != nil {
			t.Fatalf("readlink init ns %s: %v", ns, readErr)
		}
		wantNS[ns] = target
	}

	observedCh := make(chan []string, 1)
	obs := func(pid int) {
		var diffs []string
		for _, ns := range namespaces {
			got, readErr := os.Readlink("/proc/" + strconv.Itoa(pid) + "/ns/" + ns)
			if readErr != nil {
				diffs = append(diffs, fmt.Sprintf("ns=%s readlink=%v", ns, readErr))
				continue
			}
			if got != wantNS[ns] {
				diffs = append(diffs, fmt.Sprintf("ns=%s got=%s want=%s", ns, got, wantNS[ns]))
			}
		}
		observedCh <- diffs
	}
	secondProcessObserver.Store(&obs)
	t.Cleanup(func() { secondProcessObserver.Store(nil) })

	second := &libcontainer.Process{
		Args: []string{"/entry", "-test.run=^$"},
		Init: false,
	}
	if err := c.Start(second); err != nil {
		t.Fatalf("container.Start(Init=false): %v", err)
	}
	state, err := second.Wait()
	if err != nil {
		t.Fatalf("second.Wait(): %v", err)
	}
	if state == nil || !state.Success() {
		t.Fatalf("second process exited unsuccessfully: state=%v", state)
	}
	if diffs := <-observedCh; len(diffs) > 0 {
		t.Fatalf("second process did not share container non-mount namespaces: %v", diffs)
	}
}

// TestContainerInitRunsFromASealedBinary validates A-4: at the created call
// (before Exec releases the entrypoint), init's /proc/<pid>/exe does not point
// at the test binary's file on disk.
func TestContainerInitRunsFromASealedBinary(t *testing.T) {
	requireRootCgroupV2(t)

	selfExe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		t.Fatalf("readlink /proc/self/exe: %v", err)
	}
	selfStat, err := os.Stat(selfExe)
	if err != nil {
		t.Fatalf("stat %s: %v", selfExe, err)
	}

	proc, _ := createStartedIntegrationContainer(t, "seal")
	pid, err := proc.Pid()
	if err != nil {
		t.Fatalf("proc.Pid(): %v", err)
	}
	initExePath := "/proc/" + strconv.Itoa(pid) + "/exe"
	initTarget, err := os.Readlink(initExePath)
	if err != nil {
		t.Fatalf("readlink %s: %v", initExePath, err)
	}
	t.Logf("self=%s init=%s", selfExe, initTarget)
	if initTarget == selfExe {
		t.Fatalf("init /proc/%d/exe resolves directly to on-disk binary %s", pid, selfExe)
	}
	if initStat, statErr := os.Stat(initExePath); statErr == nil {
		if os.SameFile(selfStat, initStat) {
			t.Fatalf("init /proc/%d/exe refers to the same file as on-disk binary %s", pid, selfExe)
		}
	}
}

// TestContainerInitFootprintIsBelowTheMemoryFloor validates A-8: the init role's
// cgroup v2 peak memory before Exec releases the entrypoint stays below the
// 64 MiB memory floor.
func TestContainerInitFootprintIsBelowTheMemoryFloor(t *testing.T) {
	requireRootCgroupV2(t)

	_, name := createStartedIntegrationContainer(t, "mem")
	peakPath := filepath.Join(cgroupMount, cgroupParent, name, "memory.peak")
	raw, err := os.ReadFile(peakPath) //nolint:gosec // fixed cgroup v2 path constructed from test container name
	if err != nil {
		t.Fatalf("read %s: %v", peakPath, err)
	}
	peak, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		t.Fatalf("parse %s value %q: %v", peakPath, strings.TrimSpace(string(raw)), err)
	}
	const floorBytes = uint64(memoryMiBMin) << 20
	t.Logf("container init memory.peak = %d bytes (%.2f MiB), floor = %d bytes (%d MiB)",
		peak, float64(peak)/(1024*1024), floorBytes, memoryMiBMin)
	if peak >= floorBytes {
		t.Fatalf("init memory.peak %d bytes reached or exceeded the %d MiB floor (%d bytes)", peak, memoryMiBMin, floorBytes)
	}
}
