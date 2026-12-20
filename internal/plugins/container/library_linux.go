// Design: docs/architecture/container/runtime.md -- the runtime library behind the supervisor
// Related: describe_linux.go -- the description the library creates from
// Related: rootfs_linux.go -- the root it mounts first
// Related: supervise.go -- runtimeLibrary and createdContainer, which this file implements

package container

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/opencontainers/cgroups"
	devices "github.com/opencontainers/cgroups/devices/config"
	"github.com/opencontainers/runc/libcontainer"

	"github.com/ze-software/ze/internal/core/opererr"
)

// cgroupMount is where the runtime library reads the cgroup v2 hierarchy. The
// library fixes it there.
const cgroupMount = "/sys/fs/cgroup"

// signalExitBase is added to the signal that killed init to make its exit
// code, as a shell reports it.
const signalExitBase = 128

// patchedLibrary drives the vendored runtime library, as patched, for the
// supervisor. Each container is a libraryContainer; log receives container
// stdout/stderr lines when a container sets log system.
type patchedLibrary struct {
	log *slog.Logger
}

// newRuntimeLibrary answers the runtime library of this platform. The
// library's own log lines go through its global logger, which the log bridge
// work points at Ze's.
func newRuntimeLibrary(log *slog.Logger) runtimeLibrary {
	return patchedLibrary{log: log}
}

// create mounts the container's root, describes it and starts its init,
// which blocks before the entrypoint. A failure removes what it made: the
// root, and the control group and the state directory the library made
// before init started (the patched parent creates the control group first,
// and the library's own cleanup is not in place yet when the start fails).
func (l patchedLibrary) create(_ context.Context, request *startRequest) (createdContainer, error) {
	name := request.instance.name
	extraDevices := make([]*devices.Device, 0, len(request.instance.devices))
	for _, devCfg := range request.instance.devices {
		dev, err := resolveHostDevice(name, devCfg)
		if err != nil {
			return nil, err
		}
		extraDevices = append(extraDevices, dev)
	}
	rootfs, err := mountRoot(name, request.ready)
	if err != nil {
		return nil, err
	}
	process, err := describeEntrypoint(name, rootfs, &request.instance, request.ready)
	if err != nil {
		return nil, errors.Join(err, unmountRoot(rootfs))
	}
	cgPath := filepath.Join(cgroupMount, cgroupParent, name)
	container, err := libcontainer.Create(libraryStateRoot, name, describeContainer(&request.instance, rootfs, request.mounts, request.ready.Volumes, extraDevices))
	if err != nil {
		return nil, errors.Join(createFailed(name, "the runtime library refused its description", err), unmountRoot(rootfs))
	}
	output, err := attachOutput(name, process, request.output, request.instance.log, l.log)
	if err != nil {
		return nil, errors.Join(createFailed(name, "the pipes of its output could not be made", err), container.Destroy(), unmountRoot(rootfs))
	}
	// The daemon's copy of the write ends is closed whatever the start
	// answered: a copy left open would keep the readers from their end.
	startErr := container.Start(process)
	if closeErr := output.closeWriteEnds(); closeErr != nil {
		destroyErr := container.Destroy()
		closeDeviceFilter(cgPath)
		return nil, errors.Join(createFailed(name, "the daemon's end of its output pipes did not close", closeErr), startErr,
			destroyErr, unmountRoot(rootfs))
	}
	if startErr != nil {
		destroyErr := container.Destroy()
		closeDeviceFilter(cgPath)
		return nil, errors.Join(createFailed(name, "its init did not start", startErr), destroyErr, unmountRoot(rootfs))
	}
	pid, err := process.Pid()
	if err != nil {
		destroyErr := container.Destroy()
		closeDeviceFilter(cgPath)
		return nil, errors.Join(createFailed(name, "its init has no process id", err), destroyErr, unmountRoot(rootfs))
	}
	return &libraryContainer{
		name:        name,
		container:   container,
		process:     process,
		output:      output,
		rootfs:      rootfs,
		pid:         pid,
		hostNetwork: request.instance.hostNamespaces.network,
	}, nil
}

// libraryContainer is one container the runtime library created. Its methods
// follow the order createdContainer states; it is used by one supervisor
// worker and its watcher, never by two callers of one method at once.
type libraryContainer struct {
	name        string
	container   *libcontainer.Container
	process     *libcontainer.Process
	output      *containerOutput
	rootfs      string
	pid         int
	hostNetwork bool
}

func (c *libraryContainer) initProcessID() int { return c.pid }

// shellRootfs returns the mounted overlay root path for shell pre-open checks.
func (c *libraryContainer) shellRootfs() string { return c.rootfs }

// shellHasPTSMount reports whether the container configuration mounts devpts
// at /dev/pts (spec-container-5-shell AC-17).
func (c *libraryContainer) shellHasPTSMount() bool {
	if c.container == nil {
		return false
	}
	cfg := c.container.Config()
	for _, mount := range cfg.Mounts {
		if mount.Destination != "/dev/pts" {
			continue
		}
		if mount.Device == mountDeviceDevpts {
			return true
		}
		if mount.Source == mountDeviceDevpts {
			return true
		}
	}
	return false
}

// shellProcessDefaults returns the container's effective environment, cwd,
// UID, and GID captured from the entrypoint libcontainer.Process.
func (c *libraryContainer) shellProcessDefaults(fallbackEnv []string, fallbackCwd string) (env []string, cwd string, uid, gid uint32) {
	if c.process == nil {
		return fallbackEnv, fallbackCwd, 0, 0
	}
	env = c.process.Env
	if len(env) == 0 {
		env = fallbackEnv
	}
	cwd = c.process.Cwd
	if cwd == "" {
		cwd = fallbackCwd
	}
	return env, cwd, uint32(c.process.UID), uint32(c.process.GID) //nolint:gosec // Linux UID/GID fit in uint32
}

// shellHandle exposes the underlying libcontainer.Container handle to
// shell_linux.go.
func (c *libraryContainer) shellHandle() any { return c.container }

// networkNamespacePath names the network namespace of init, or empty when the
// container shares the host's network namespace.
func (c *libraryContainer) networkNamespacePath() string {
	if c.hostNetwork {
		return ""
	}
	return "/proc/" + strconv.Itoa(c.pid) + "/ns/net"
}

// release opens the library's exec fifo, which lets init execute the
// entrypoint.
func (c *libraryContainer) release() error {
	return c.container.Exec()
}

// wait reaps init. An init that exited with a failure or was killed is an
// answer, never an error: the library reports both as an exit error that
// carries the process state.
func (c *libraryContainer) wait() (int, error) {
	state, err := c.process.Wait()
	if state == nil {
		return 0, err
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return 0, err
	}
	status, isWaitStatus := state.Sys().(syscall.WaitStatus)
	if !isWaitStatus {
		return state.ExitCode(), nil
	}
	if status.Signaled() {
		return signalExitBase + int(status.Signal()), nil
	}
	return status.ExitStatus(), nil
}

// signal sends sig to the container's init through the library, which
// signals the init process alone: in a container of its own pid namespace,
// init decides what its other processes get.
func (c *libraryContainer) signal(sig syscall.Signal) error {
	return c.container.Signal(sig)
}

// sweep removes what a previous run of the plugin left (sweep_linux.go).
func (patchedLibrary) sweep() []leftover {
	return sweepLeftovers()
}

// events reads memory.events (oom_kill) and pids.events (max) from the
// container's live cgroup v2 directory.
func (c *libraryContainer) events() (cgroupEvents, error) {
	return readCgroupEvents(filepath.Join(cgroupMount, cgroupParent, c.name))
}

// kill ends every process of the container through its control group: the
// kernel kills each process the group holds, whatever session, process group
// or namespace it joined.
func (c *libraryContainer) kill() error {
	return cgroups.WriteFile(filepath.Join(cgroupMount, cgroupParent, c.name), "cgroup.kill", "1")
}

// destroy removes the container's control group and its state directory
// through the library, then unmounts its root, then waits for the readers of
// its output: a control group the kernel removed holds no process, so no
// writer of the pipes is left, and once destroy returns every line the
// container wrote is in its buffer. A destroy that failed does not wait: a
// process may still hold a pipe.
func (c *libraryContainer) destroy() error {
	err := c.container.Destroy()
	closeDeviceFilter(filepath.Join(cgroupMount, cgroupParent, c.name))
	if joined := errors.Join(err, unmountRoot(c.rootfs)); joined != nil {
		return joined
	}
	return c.output.wait()
}

func createFailed(name, step string, err error) error {
	return opererr.Wrap(err,
		"container "+name+" was not created: "+step,
		"the runtime library could not build the container, so nothing of it was left running",
		"ze request container restart name "+name,
	)
}
