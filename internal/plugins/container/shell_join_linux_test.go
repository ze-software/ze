//go:build integration && linux

package container

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/opencontainers/runc/libcontainer"
	"golang.org/x/sys/unix"
)

func copySelfAsEntry(t *testing.T, rootfs string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	src, err := os.Open(exe) //nolint:gosec // copies the running test binary into temp rootfs
	if err != nil {
		t.Fatalf("open test executable %s: %v", exe, err)
	}
	defer func() { _ = src.Close() }()

	dstPath := filepath.Join(rootfs, "entry")
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755) //nolint:gosec // integration test executable in temp rootfs
	if err != nil {
		t.Fatalf("create %s: %v", dstPath, err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		t.Fatalf("copy test executable to %s: %v", dstPath, err)
	}
	if err := dst.Close(); err != nil {
		t.Fatalf("close %s: %v", dstPath, err)
	}
}

// TestShellRunsFromASealedBinary validates A-13: when entering a running
// container with Init=false, the entering process's /proc/<pid>/exe does not
// point at the on-disk binary file.
func TestShellRunsFromASealedBinary(t *testing.T) {
	requireRootCgroupV2(t)

	selfExe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		t.Fatalf("readlink /proc/self/exe: %v", err)
	}
	selfStat, err := os.Stat(selfExe)
	if err != nil {
		t.Fatalf("stat %s: %v", selfExe, err)
	}

	name := fmt.Sprintf("ze-int-shell-seal-%d", os.Getpid())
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

	if err := c.Start(&libcontainer.Process{Args: []string{"/entry", "-test.run=^$"}, Init: true}); err != nil {
		t.Fatalf("container.Start(Init=true): %v", err)
	}

	observedCh := make(chan struct {
		pid    int
		target string
		same   bool
		err    error
	}, 1)
	obs := func(pid int) {
		exePath := "/proc/" + strconv.Itoa(pid) + "/exe"
		target, readErr := os.Readlink(exePath)
		same := false
		if readErr == nil {
			if st, statErr := os.Stat(exePath); statErr == nil {
				same = os.SameFile(selfStat, st)
			}
		}
		observedCh <- struct {
			pid    int
			target string
			same   bool
			err    error
		}{pid: pid, target: target, same: same, err: readErr}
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
	if _, err := second.Wait(); err != nil {
		t.Fatalf("second.Wait(): %v", err)
	}

	got := <-observedCh
	if got.err != nil {
		t.Fatalf("readlink entering process /proc/%d/exe: %v", got.pid, got.err)
	}
	t.Logf("self=%s entering=%s", selfExe, got.target)
	if got.target == selfExe {
		t.Fatalf("entering process /proc/%d/exe resolves directly to on-disk binary %s", got.pid, selfExe)
	}
	if got.same {
		t.Fatalf("entering process /proc/%d/exe refers to the same file as on-disk binary %s", got.pid, selfExe)
	}
}

// TestNoDaemonThreadStaysInContainerNamespaces validates R-3: after 100 joins
// against a container in its own namespaces, every live thread of this process
// matches the parent process's original namespaces.
func TestNoDaemonThreadStaysInContainerNamespaces(t *testing.T) {
	requireRootCgroupV2(t)

	namespaces := []string{"net", "ipc", "uts", "cgroup", "pid", "mnt"}
	orig := make(map[string]string, len(namespaces))
	for _, ns := range namespaces {
		target, err := os.Readlink("/proc/self/ns/" + ns)
		if err != nil {
			t.Fatalf("readlink /proc/self/ns/%s: %v", ns, err)
		}
		orig[ns] = target
	}

	proc, _ := createStartedIntegrationContainer(t, "nsleak")
	initPid, err := proc.Pid()
	if err != nil {
		t.Fatalf("proc.Pid(): %v", err)
	}

	selfExe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable(): %v", err)
	}

	const iterations = 100
	for i := range iterations {
		cmd := exec.CommandContext(t.Context(), selfExe, "-test.run=^$") //nolint:gosec // spawns the running test binary to exit immediately
		cmd.Dir = "/"
		if err := startSecondProcess(initPid, cmd); err != nil {
			t.Fatalf("iteration %d startSecondProcess: %v", i, err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatalf("iteration %d cmd.Wait: %v", i, err)
		}
	}

	runtime.GC()
	deadline := time.Now().Add(2 * time.Second)
	for {
		mismatches := findThreadNamespaceMismatches(t, namespaces, orig)
		if len(mismatches) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("threads left in foreign namespaces after %d joins: %v", iterations, mismatches)
		}
		runtime.GC()
		time.Sleep(25 * time.Millisecond)
	}
}

func findThreadNamespaceMismatches(t *testing.T, namespaces []string, orig map[string]string) []string {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatalf("readdir /proc/self/task: %v", err)
	}
	var mismatches []string
	for _, entry := range entries {
		tid := entry.Name()
		for _, ns := range namespaces {
			nsPath := "/proc/self/task/" + tid + "/ns/" + ns
			target, err := os.Readlink(nsPath)
			if err != nil {
				if errors.Is(err, unix.ENOENT) {
					break // thread exited mid-scan
				}
				t.Fatalf("readlink %s: %v", nsPath, err)
			}
			if target != orig[ns] {
				mismatches = append(mismatches, fmt.Sprintf("tid=%s ns=%s got=%s want=%s", tid, ns, target, orig[ns]))
			}
		}
	}
	return mismatches
}
