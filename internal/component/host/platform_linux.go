// Design: docs/architecture/host/README.md -- Linux runtime platform and capability detection
// Related: platform_other.go -- non-Linux runtime platform detection stub

//go:build linux

package host

import (
	"os"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/gokrazyutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// DetectPlatform identifies the runtime platform and probes capabilities.
// Detection order matters: gokrazy and container are checked first
// because they are more specific than systemd (gokrazy runs on Linux
// with a read-only root; containers may have systemd paths present).
func (d *Detector) DetectPlatform() (*PlatformInfo, error) {
	info := &PlatformInfo{}

	root := d.root()

	var tb textbuf.Buffer
	info.ReadOnlyRoot = isReadOnlyRoot(root)
	info.PermAvailable = isDir(tb.Str(root).Str("/perm").String())
	info.SystemdAvailable = isDir(tb.Reset().Str(root).Str("/run/systemd/system").String())
	info.GokrazyUpdateSocket = isSocket(tb.Reset().Str(root).Str(gokrazyutil.DefaultSocketPath).String())
	info.GokrazyUIAvailable = info.GokrazyUpdateSocket
	info.RebootAllowed = os.Getuid() == 0
	info.PersistentStorageWritable = isMountedReadWrite(tb.Reset().Str(root).Str("/perm").String())
	probeFDLimits(info)

	info.Type = classifyPlatform(info, root)

	return info, nil
}

// classifyPlatform determines the platform type from probed capabilities.
// Order is most-specific first: gokrazy wins over container (a Docker
// container on a gokrazy host still reports gokrazy), container wins
// over systemd (many containers have /run/systemd/system present).
func classifyPlatform(info *PlatformInfo, root string) PlatformType {
	if isGokrazy(info, root) {
		return PlatformGokrazy
	}
	if isContainer(root) {
		return PlatformContainer
	}
	if info.SystemdAvailable {
		return PlatformSystemd
	}
	return PlatformPlainLinux
}

// isGokrazy detects the gokrazy appliance environment. Gokrazy has a
// read-only root squashfs, a /perm partition for persistent data, and
// the management HTTP socket.
func isGokrazy(info *PlatformInfo, root string) bool {
	if info.GokrazyUpdateSocket {
		return true
	}
	if info.PermAvailable && info.ReadOnlyRoot {
		return true
	}
	// /user/gokrazy directory exists on gokrazy images.
	var tb textbuf.Buffer
	return isDir(tb.Str(root).Str("/user/gokrazy").String())
}

// isContainer detects Docker, Podman, LXC, and similar container
// runtimes via well-known marker files and cgroup hints. Checks both
// cgroups v1 (/proc/1/cgroup) and v2 (/proc/1/mountinfo) because
// pure cgroups v2 writes only "0::/" to /proc/1/cgroup with no
// runtime hint strings.
func isContainer(root string) bool {
	var tb textbuf.Buffer
	if fileExists(tb.Str(root).Str("/.dockerenv").String()) {
		return true
	}
	if fileExists(tb.Reset().Str(root).Str("/run/.containerenv").String()) {
		return true
	}
	if hasCgroupContainerHint(tb.Reset().Str(root).Str("/proc/1/cgroup").String()) {
		return true
	}
	if hasMountinfoContainerHint(tb.Reset().Str(root).Str("/proc/1/mountinfo").String()) {
		return true
	}
	return false
}

func hasCgroupContainerHint(path string) bool {
	data, err := os.ReadFile(path) //nolint:gosec // path built from root
	if err != nil {
		return false
	}
	s := string(data)
	return strings.Contains(s, "docker") ||
		strings.Contains(s, "kubepods") ||
		strings.Contains(s, "lxc") ||
		strings.Contains(s, "containerd")
}

func hasMountinfoContainerHint(path string) bool {
	data, err := os.ReadFile(path) //nolint:gosec // path built from root
	if err != nil {
		return false
	}
	s := string(data)
	return strings.Contains(s, "docker/containers/") ||
		strings.Contains(s, "/kubepods/") ||
		strings.Contains(s, "/lxc/")
}

func isReadOnlyRoot(root string) bool {
	path := root
	if path == "" {
		path = "/"
	}
	readOnly, err := isMountedReadOnly(path)
	return err == nil && readOnly
}

// isMountedReadOnly reports whether the filesystem that holds path is mounted
// read-only.
func isMountedReadOnly(path string) (bool, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return false, err
	}
	const stRdonly = 0x1
	return stat.Flags&stRdonly != 0, nil
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func isSocket(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().Type() == os.ModeSocket
}

// isMountedReadWrite reports whether path is a directory on a filesystem that is
// mounted read-write. A filesystem that cannot be read is not. It does not ask
// whether this process may write there: the appliance's /perm belongs to root, and
// Ze and ze doctor can run as another user.
func isMountedReadWrite(path string) bool {
	if !isDir(path) {
		return false
	}
	readOnly, err := isMountedReadOnly(path)
	return err == nil && !readOnly
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// probeFDLimits reads the current RLIMIT_NOFILE soft/hard limits and
// checks whether the soft limit can be raised (soft < hard).
func probeFDLimits(info *PlatformInfo) {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		return
	}
	info.FDLimitSoftCurrent = limit.Cur
	info.FDLimitHardMax = limit.Max
	info.FDLimitRaisable = limit.Cur < limit.Max
}
