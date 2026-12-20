//go:build linux

// Design: docs/architecture/container/runtime.md -- entering a running container
// Related: initrole_linux.go -- joins the mount namespace before libcontainer.Init
// Related: register_initrole_linux.go -- registers the early role key and second-process starter
// Related: shell_terminal_linux.go -- receives and verifies the PTY master descriptor

package container

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// These environment keys belong to the patched runtime library's private init
// handoff protocol, never to Ze's settings (just like _LIBCONTAINER_INITPIPE).
const (
	libraryInitTypeKey   = "_LIBCONTAINER_INITTYPE"
	libraryInitTypeSetns = "setns"
	containerMntNSFDKey  = "_ZE_CONTAINER_MNTNS_FD"
)

// secondProcessNSFlags selects every container namespace joined by the parent
// before spawning the second process. The mount namespace is excluded here and
// joined inside the child so Go still resolves the sealed binary path on the
// host mount namespace.
const secondProcessNSFlags = unix.CLONE_NEWNET |
	unix.CLONE_NEWIPC |
	unix.CLONE_NEWUTS |
	unix.CLONE_NEWCGROUP |
	unix.CLONE_NEWPID

// secondProcessObserver lets integration tests inspect the entering process
// right after cmd.Start returns, before libcontainer.Init receives initConfig
// and replaces the image with the target program.
var secondProcessObserver atomic.Pointer[func(pid int)]

type nsTarget struct {
	name string
	flag int
}

var secondProcessNSTargets = []nsTarget{
	{name: "net", flag: unix.CLONE_NEWNET},
	{name: "ipc", flag: unix.CLONE_NEWIPC},
	{name: "uts", flag: unix.CLONE_NEWUTS},
	{name: "cgroup", flag: unix.CLONE_NEWCGROUP},
	{name: "pid", flag: unix.CLONE_NEWPID},
}

// startSecondProcess joins initPid's non-mount namespaces on a disposable
// locked OS thread and calls cmd.Start from that thread so the child is born
// inside the container's namespaces. The OS thread is intentionally never
// unlocked after setns so Go terminates it when the goroutine returns.
func startSecondProcess(initPid int, cmd *exec.Cmd) error {
	if initPid <= 0 {
		return errors.New("cannot enter container: invalid init process")
	}
	if cmd == nil {
		return errors.New("cannot enter container: missing process command")
	}
	pidfd, err := unix.PidfdOpen(initPid, 0)
	if err != nil {
		return fmt.Errorf("cannot enter container: open init process descriptor: %w", err)
	}
	defer func() {
		//nolint:errcheck // closing a read-only pidfd after the spawn attempt
		_ = unix.Close(pidfd)
	}()

	ch := make(chan error, 1)
	go startSecondProcessLocked(pidfd, initPid, cmd, ch)
	return <-ch
}

// startSecondProcessLocked runs on a goroutine bound to its OS thread. When
// scheduled onto the process main thread (m0), it holds m0 locked and clean
// and delegates to a nested goroutine (bounded to depth 1 because m0 stays
// occupied until innerCh finishes).
func startSecondProcessLocked(pidfd, initPid int, cmd *exec.Cmd, ch chan<- error) {
	runtime.LockOSThread()
	if unix.Gettid() == os.Getpid() {
		// ze-shellprobe A-4 on 7.3.0-ze: never call setns on m0. Keep m0
		// locked untouched while a disposable worker thread performs the join
		// and spawn, then release the clean m0.
		innerCh := make(chan error, 1)
		go startSecondProcessLocked(pidfd, initPid, cmd, innerCh)
		err := <-innerCh
		runtime.UnlockOSThread()
		ch <- err
		return
	}

	if err := joinNonMountNamespaces(pidfd, initPid); err != nil {
		// Deliberately return without UnlockOSThread so Go destroys this thread.
		ch <- err
		return
	}

	err := cmd.Start()
	if err == nil {
		if obs := secondProcessObserver.Load(); obs != nil {
			(*obs)(cmd.Process.Pid)
		}
	}
	// Deliberately return without UnlockOSThread so Go destroys this tainted thread.
	ch <- err
}

func joinNonMountNamespaces(pidfd, initPid int) error {
	err := unix.Setns(pidfd, secondProcessNSFlags)
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.EINVAL) {
		return joinNamespacesByPath(initPid)
	}
	if errors.Is(err, unix.ENOSYS) {
		return joinNamespacesByPath(initPid)
	}
	return fmt.Errorf("cannot enter container: join namespaces: %w", err)
}

// joinNamespacesByPath opens every namespace descriptor before calling setns
// so earlier namespace switches cannot hide later /proc entries.
func joinNamespacesByPath(initPid int) error {
	fds := make([]int, 0, len(secondProcessNSTargets))
	defer func() {
		for _, fd := range fds {
			//nolint:errcheck // closing read-only namespace descriptors
			_ = unix.Close(fd)
		}
	}()

	procPrefix := "/proc/" + strconv.Itoa(initPid) + "/ns/"
	for _, target := range secondProcessNSTargets {
		fd, err := unix.Open(procPrefix+target.name, unix.O_RDONLY|unix.O_CLOEXEC, 0)
		if err != nil {
			return fmt.Errorf("cannot enter container: open %s namespace: %w", target.name, err)
		}
		fds = append(fds, fd)
	}

	for i, target := range secondProcessNSTargets {
		if err := unix.Setns(fds[i], target.flag); err != nil {
			return fmt.Errorf("cannot enter container: join %s namespace: %w", target.name, err)
		}
	}
	return nil
}

// prepareSecondProcessInit runs in the spawned child before libcontainer.Init
// for _LIBCONTAINER_INITTYPE=setns. It disables dumpability, isolates fs_struct
// on its locked main thread, joins the container mount namespace passed by the
// patched parent, closes that descriptor, and moves to the container root.
func prepareSecondProcessInit() error {
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return fmt.Errorf("cannot enter container: disable dumpable flag: %w", err)
	}
	runtime.LockOSThread()
	if err := unix.Unshare(unix.CLONE_FS); err != nil {
		return fmt.Errorf("cannot enter container: unshare filesystem attributes: %w", err)
	}

	rawFD := os.Getenv(containerMntNSFDKey)
	if rawFD == "" {
		return errors.New("cannot enter container: missing mount namespace descriptor")
	}
	mntFD, err := strconv.Atoi(rawFD)
	if err != nil {
		return fmt.Errorf("cannot enter container: invalid mount namespace descriptor: %w", err)
	}
	if mntFD < 3 {
		return errors.New("cannot enter container: invalid mount namespace descriptor")
	}
	if err := os.Unsetenv(containerMntNSFDKey); err != nil {
		//nolint:errcheck // closing inherited mount namespace descriptor on failure
		_ = unix.Close(mntFD)
		return fmt.Errorf("cannot enter container: clear mount namespace environment: %w", err)
	}
	if err := unix.Setns(mntFD, unix.CLONE_NEWNS); err != nil {
		//nolint:errcheck // closing inherited mount namespace descriptor on failure
		_ = unix.Close(mntFD)
		return fmt.Errorf("cannot enter container: join mount namespace: %w", err)
	}
	if err := unix.Close(mntFD); err != nil {
		return fmt.Errorf("cannot enter container: close mount namespace descriptor: %w", err)
	}
	if err := unix.Chdir("/"); err != nil {
		return fmt.Errorf("cannot enter container: change to root directory: %w", err)
	}
	return nil
}
