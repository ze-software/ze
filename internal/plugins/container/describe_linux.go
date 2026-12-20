// Design: docs/architecture/container/runtime.md -- the container description
// Related: library_linux.go -- the runtime library that creates from the description
// Related: devices_linux.go -- default and configured cgroup v2 device allowlist rules
// Related: user_linux.go -- root-scoped image user and group resolution
// Related: rootfs_linux.go -- the root the description names

package container

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/opencontainers/cgroups"
	devices "github.com/opencontainers/cgroups/devices/config"
	"github.com/opencontainers/runc/libcontainer"
	"github.com/opencontainers/runc/libcontainer/configs"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/container/seccomp"
)

// cgroupParent is the control group, under the cgroup v2 mount, that holds one
// control group for each container. It holds no process itself, so the
// kernel lets it hand controllers to its children.
const cgroupParent = "/ze-container"

// CPU bandwidth control constants for cgroup v2 cpu.max: a 100 ms period, and
// 1000 us of quota per 1% of one processor.
const (
	cpuPeriodMicros    uint64 = 100000
	cpuQuotaPerPercent int64  = 1000
)

// defaultCapabilities are the fourteen capabilities a container holds by
// default (the owner's ruling), including CAP_MKNOD now that the cgroup v2
// eBPF device allowlist (devices_linux.go) enforces default-deny.
var defaultCapabilities = []string{
	"CAP_AUDIT_WRITE",
	capChown,
	"CAP_DAC_OVERRIDE",
	"CAP_FOWNER",
	"CAP_FSETID",
	"CAP_KILL",
	capMknod,
	capNetBindService,
	capNetRaw,
	"CAP_SETFCAP",
	"CAP_SETGID",
	capSetpcap,
	"CAP_SETUID",
	"CAP_SYS_CHROOT",
}

// The masked and read-only paths of the runtime library's default
// description (upstream specconv.Example at v1.5.3): kernel files a
// container must neither read nor write.
var (
	defaultMaskedPaths = []string{
		"/proc/acpi",
		"/proc/asound",
		"/proc/kcore",
		"/proc/keys",
		"/proc/latency_stats",
		"/proc/timer_list",
		"/proc/timer_stats",
		"/proc/sched_debug",
		"/proc/scsi",
		"/sys/firmware",
	}
	defaultReadonlyPaths = []string{
		"/proc/bus",
		"/proc/fs",
		"/proc/irq",
		"/proc/sys",
		"/proc/sysrq-trigger",
	}
)

// defaultMountFlags are the flags of every pseudo-filesystem mount that holds
// no program and no device.
const defaultMountFlags = unix.MS_NOEXEC | unix.MS_NOSUID | unix.MS_NODEV

// defaultDevice describes one device node the library makes in the
// container's device directory.
func defaultDevice(path string, major, minor int64) *devices.Device {
	return &devices.Device{
		Rule: devices.Rule{ //nolint:modernize // explicit embedded struct type required for clarity across external devices package
			Type:        devices.CharDevice,
			Major:       major,
			Minor:       minor,
			Permissions: devPermsAll,
			Allow:       true,
		},
		Path:     path,
		FileMode: 0o666,
	}
}

// describeContainer builds the library's description of one container whose
// root is mounted at rootfs: its namespaces (minus any shared host namespace),
// the default mounts plus contributed files, tmpfs mounts and store-provided
// volumes, masked and read-only paths, the default and granted device nodes,
// the resulting capability set, no-new-privileges, the default system-call
// profile for that bounding set, its hostname, any per-namespace sysctls, the
// loopback device (when it holds a private network namespace), and its control
// group with limits and the default-deny cgroup v2 device allowlist.
//
// It never sets a parent death signal, which the patched library refuses,
// and never fills the library's network-device list: a container's link is
// made by a participant at the created call.
func describeContainer(instance *instanceConfig, rootfs string, contributed []FileMount, volumes []VolumeFolder, extraDevices []*devices.Device) *configs.Config {
	memory := int64(instance.memoryMiB) << 20
	processLimit := int64(instance.processLimit)
	cpuQuota := int64(instance.cpuPercent) * cpuQuotaPerPercent

	caps := effectiveCapabilities(instance)
	hostname := instance.hostname
	if hostname == "" {
		hostname = instance.name
	}

	mounts := defaultMounts(instance.sharedMemoryMiB)
	mounts = append(mounts, contributedMounts(contributed)...)
	mounts = append(mounts, configuredTmpfsMounts(instance.tmpfs)...)
	mounts = append(mounts, configuredVolumeMounts(instance.volumes, volumes)...)

	devNodes := make([]*devices.Device, 0, 6+len(extraDevices))
	devNodes = append(devNodes,
		defaultDevice("/dev/null", 1, 3),
		defaultDevice("/dev/zero", 1, 5),
		defaultDevice("/dev/full", 1, 7),
		defaultDevice("/dev/random", 1, 8),
		defaultDevice("/dev/urandom", 1, 9),
		defaultDevice("/dev/tty", 5, 0),
	)
	devRules := defaultDeviceRules()
	for _, dev := range extraDevices {
		devNodes = append(devNodes, dev)
		rule := dev.Rule
		devRules = append(devRules, &rule)
	}

	var networks []*configs.Network
	if !instance.hostNamespaces.network {
		// The library's init brings the loopback device up at the start of
		// its sequence, before it blocks.
		networks = []*configs.Network{{Type: "loopback"}}
	}

	var sysctls map[string]string
	if len(instance.sysctls) > 0 {
		sysctls = make(map[string]string, len(instance.sysctls))
		for _, entry := range instance.sysctls {
			sysctls[entry.name] = entry.value
		}
	}

	return &configs.Config{
		Rootfs:     rootfs,
		Namespaces: describeNamespaces(instance.hostNamespaces),
		Capabilities: &configs.Capabilities{
			Bounding:  caps,
			Effective: caps,
			Permitted: caps,
		},
		NoNewPrivileges: true,
		// The profile's capability rules are selected by the bounding set,
		// so it is built from the set the container holds.
		Seccomp:       seccomp.DefaultProfile(caps),
		Hostname:      hostname,
		Sysctl:        sysctls,
		Mounts:        mounts,
		Devices:       devNodes,
		MaskPaths:     defaultMaskedPaths,
		ReadonlyPaths: defaultReadonlyPaths,
		Networks:      networks,
		Cgroups: &cgroups.Cgroup{
			Path: filepath.Join(cgroupParent, instance.name),
			Resources: &cgroups.Resources{
				Memory: memory,
				// Equal to Memory: no swap beyond the memory limit.
				MemorySwap: memory,
				CpuPeriod:  cpuPeriodMicros,
				CpuQuota:   cpuQuota,
				PidsLimit:  &processLimit,
				Devices:    devRules,
			},
		},
	}
}

// describeNamespaces returns the private namespaces of a container, omitting
// any namespace explicitly shared with the host.
func describeNamespaces(shared hostNamespaceSet) configs.Namespaces {
	ns := make([]configs.Namespace, 0, 6)
	ns = append(ns,
		configs.Namespace{Type: configs.NEWNS},
		configs.Namespace{Type: configs.NEWUTS},
		configs.Namespace{Type: configs.NEWIPC},
	)
	if !shared.pid {
		ns = append(ns, configs.Namespace{Type: configs.NEWPID})
	}
	if !shared.network {
		ns = append(ns, configs.Namespace{Type: configs.NEWNET})
	}
	if !shared.cgroup {
		ns = append(ns, configs.Namespace{Type: configs.NEWCGROUP})
	}
	return configs.Namespaces(ns)
}

// effectiveCapabilities computes the sorted capability set for instance:
// start from the fourteen defaults, clear all if capability-drop includes all
// (else remove each dropped capability), then add each configured capability.
func effectiveCapabilities(instance *instanceConfig) []string {
	set := make(map[string]struct{}, len(defaultCapabilities)+len(instance.capabilities))
	if !instance.capabilityDropAll {
		for _, c := range defaultCapabilities {
			set[c] = struct{}{}
		}
		for _, drop := range instance.capabilityDrops {
			delete(set, drop)
		}
	}
	for _, add := range instance.capabilities {
		set[add] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for c := range set {
		out = append(out, c)
	}
	slices.Sort(out)
	return out
}

// filesystemTmpfs is the memory-backed filesystem type of the device
// directory, shared memory and configured tmpfs mounts.
const filesystemTmpfs = "tmpfs"

// shmMountData builds the mount options for /dev/shm and configured tmpfs
// mounts sized in mebibytes.
func shmMountData(sizeMiB uint32) string {
	var tb textbuf.Buffer
	tb.Str("mode=1777,size=").Uint(uint64(sizeMiB) * 1024).Byte('k')
	return tb.String()
}

// defaultMounts are the mounts of the runtime library's default description:
// proc, a device directory with its pseudo-terminals, shared memory sized to
// sharedMemoryMiB and message queues, sysfs and the container's own cgroup
// tree, both read-only.
func defaultMounts(sharedMemoryMiB uint32) []*configs.Mount {
	return []*configs.Mount{
		{Source: "proc", Destination: "/proc", Device: "proc", Flags: defaultMountFlags},
		{Source: filesystemTmpfs, Destination: "/dev", Device: filesystemTmpfs, Flags: unix.MS_NOSUID | unix.MS_STRICTATIME, Data: "mode=755,size=65536k"},
		{Source: "devpts", Destination: "/dev/pts", Device: "devpts", Flags: unix.MS_NOSUID | unix.MS_NOEXEC, Data: "newinstance,ptmxmode=0666,mode=0620,gid=5"},
		{Source: "shm", Destination: "/dev/shm", Device: filesystemTmpfs, Flags: defaultMountFlags, Data: shmMountData(sharedMemoryMiB)},
		{Source: "mqueue", Destination: "/dev/mqueue", Device: "mqueue", Flags: defaultMountFlags},
		{Source: "sysfs", Destination: "/sys", Device: "sysfs", Flags: defaultMountFlags | unix.MS_RDONLY},
		{Source: fsCgroup, Destination: "/sys/fs/cgroup", Device: fsCgroup, Flags: defaultMountFlags | unix.MS_RELATIME | unix.MS_RDONLY},
	}
}

// contributedMountFlags are the flags of a contributed file mount: a bind of
// the host file, read-only, from which nothing executes, no set-user program
// gains a privilege and no device opens. The library binds, then remounts the
// bind with these flags, which is how a bind becomes read-only.
const contributedMountFlags = unix.MS_BIND | unix.MS_RDONLY | unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC

// deviceBind is the library's device word of a bind mount.
const deviceBind = "bind"

// contributedMounts are the library's mounts of the files the participants
// contributed, in their order. The library makes the file at the target when
// the image holds none.
func contributedMounts(contributed []FileMount) []*configs.Mount {
	mounts := make([]*configs.Mount, 0, len(contributed))
	for _, mount := range contributed {
		mounts = append(mounts, &configs.Mount{
			Source:      mount.HostPath,
			Destination: mount.ContainerPath,
			Device:      deviceBind,
			Flags:       contributedMountFlags,
		})
	}
	return mounts
}

// configuredTmpfsMounts builds the library's tmpfs mounts for an instance's
// tmpfs configuration entries.
func configuredTmpfsMounts(entries []tmpfsConfig) []*configs.Mount {
	mounts := make([]*configs.Mount, 0, len(entries))
	for _, entry := range entries {
		mounts = append(mounts, &configs.Mount{
			Source:      filesystemTmpfs,
			Destination: entry.destination,
			Device:      filesystemTmpfs,
			Flags:       defaultMountFlags,
			Data:        shmMountData(entry.sizeMiB),
		})
	}
	return mounts
}

// configuredVolumeMounts builds bind mounts for store-provided volume folders.
// Image-declared volumes absent from instance.volumes are never mounted here
// and stay inside the container's writable overlay layer.
func configuredVolumeMounts(configured []volumeConfig, resolved []VolumeFolder) []*configs.Mount {
	if len(configured) == 0 {
		return nil
	}
	if len(resolved) == 0 {
		return nil
	}
	readOnlyByName := make(map[string]bool, len(configured))
	for _, v := range configured {
		readOnlyByName[v.name] = v.readOnly
	}
	mounts := make([]*configs.Mount, 0, len(resolved))
	for _, folder := range resolved {
		ro, declared := readOnlyByName[folder.Name]
		if !declared {
			continue
		}
		flags := unix.MS_BIND | unix.MS_NOSUID | unix.MS_NODEV
		if ro {
			flags |= unix.MS_RDONLY
		}
		mounts = append(mounts, &configs.Mount{
			Source:      folder.Folder,
			Destination: folder.Destination,
			Device:      deviceBind,
			Flags:       flags,
		})
	}
	return mounts
}

// defaultPath is the search path of an entrypoint whose image declares none.
const defaultPath = "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// describeEntrypoint builds the library's description of a container's
// entrypoint by merging the image configuration with the container config:
// configured entrypoint and argument each replace the corresponding image
// field independently when non-empty, configured environment overrides image
// variables by name, and configured user/group override the image's user (with
// any remaining name resolved inside rootfs).
func describeEntrypoint(name, rootfs string, instance *instanceConfig, ready Ready) (*libcontainer.Process, error) {
	entrypoint := ready.Entrypoint
	if len(instance.entrypoint) > 0 {
		entrypoint = instance.entrypoint
	}
	command := ready.Command
	if len(instance.arguments) > 0 {
		command = instance.arguments
	}
	args := make([]string, 0, len(entrypoint)+len(command))
	args = append(args, entrypoint...)
	args = append(args, command...)
	if len(args) == 0 {
		return nil, opererr.New(
			"container "+name+": its image declares no entrypoint and no command",
			"a container runs the program its image names, and this image names none",
			setInstanceStatement(name, leafEntrypoint, "PROGRAM"),
		)
	}
	uid, gid, err := resolveProcessUser(name, rootfs, ready.User, instance.user, instance.group)
	if err != nil {
		return nil, err
	}
	env := mergeEnvironment(ready.Environment, instance.environment)
	if !declaresPath(env) {
		env = append(env, defaultPath)
	}
	cwd := ready.WorkingDirectory
	if cwd == "" {
		cwd = "/"
	}
	return &libcontainer.Process{
		Args: args,
		Env:  env,
		UID:  uid,
		GID:  gid,
		Cwd:  cwd,
		Init: true,
	}, nil
}

// mergeEnvironment overlays configured variables onto image variables,
// replacing matching key names in place and preserving order.
func mergeEnvironment(imageEnv []string, configured []envVar) []string {
	merged := make([]string, 0, len(imageEnv)+len(configured))
	indexByKey := make(map[string]int, len(imageEnv)+len(configured))
	for _, entry := range imageEnv {
		key, _, hasEq := strings.Cut(entry, "=")
		if !hasEq {
			merged = append(merged, entry)
			continue
		}
		if idx, exists := indexByKey[key]; exists {
			merged[idx] = entry
			continue
		}
		indexByKey[key] = len(merged)
		merged = append(merged, entry)
	}
	for _, v := range configured {
		line := v.name + "=" + v.value
		if idx, exists := indexByKey[v.name]; exists {
			merged[idx] = line
			continue
		}
		indexByKey[v.name] = len(merged)
		merged = append(merged, line)
	}
	return merged
}

// declaresPath answers whether env holds a PATH variable.
func declaresPath(env []string) bool {
	for _, variable := range env {
		if strings.HasPrefix(variable, "PATH=") {
			return true
		}
	}
	return false
}
