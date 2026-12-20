// Design: docs/architecture/container/runtime.md -- the container description

package container

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	devices "github.com/opencontainers/cgroups/devices/config"
	"github.com/opencontainers/runc/libcontainer/configs"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/plugins/container/seccomp"
)

// TestDescriptionHasTheDefaultConfinement proves the description of a
// container with no grant holds the default confinement: its own six
// namespaces, the default mounts, masked paths, read-only paths and devices,
// the fourteen capabilities in each set that grants one (including CAP_MKNOD
// alongside the default-deny cgroup v2 device allowlist), no-new-privileges,
// the default system-call profile of that bounding set (EPERM for an unlisted
// call), the instance name as host name, the loopback device, and a control
// group of its own under the plugin's parent with the default limits.
//
// Method: describe one container and compare each field with the expected
// value, written out here rather than read back from the tables the code uses.
func TestDescriptionHasTheDefaultConfinement(t *testing.T) {
	config := describeContainer(&instanceConfig{name: "web", enabled: true, memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault, cpuPercent: cpuPercentDefault, processLimit: processLimitDefault}, "/run/ze-container/root/web", nil, nil, nil)

	if config.Rootfs != "/run/ze-container/root/web" {
		t.Errorf("rootfs is %q, want the mount point", config.Rootfs)
	}
	for _, namespace := range []configs.NamespaceType{configs.NEWNS, configs.NEWUTS, configs.NEWIPC, configs.NEWPID, configs.NEWNET, configs.NEWCGROUP} {
		if !config.Namespaces.IsPrivate(namespace) {
			t.Errorf("the container does not get a %s namespace of its own", namespace)
		}
	}
	if config.Namespaces.Contains(configs.NEWUSER) {
		t.Error("the description asks for a user namespace, which the patched library refuses")
	}
	if len(config.Namespaces) != 6 {
		t.Errorf("the description holds %d namespaces, want 6", len(config.Namespaces))
	}

	capabilities := []string{
		"CAP_AUDIT_WRITE", "CAP_CHOWN", "CAP_DAC_OVERRIDE", "CAP_FOWNER", "CAP_FSETID", "CAP_KILL",
		"CAP_MKNOD", "CAP_NET_BIND_SERVICE", "CAP_NET_RAW", "CAP_SETFCAP", "CAP_SETGID", "CAP_SETPCAP", "CAP_SETUID", "CAP_SYS_CHROOT",
	}
	for set, held := range map[string][]string{
		"bounding":  config.Capabilities.Bounding,
		"effective": config.Capabilities.Effective,
		"permitted": config.Capabilities.Permitted,
	} {
		if !slices.Equal(slices.Sorted(slices.Values(held)), capabilities) {
			t.Errorf("the %s set is %v, want the fourteen defaults %v", set, held, capabilities)
		}
	}
	if len(config.Capabilities.Inheritable) != 0 || len(config.Capabilities.Ambient) != 0 {
		t.Errorf("the inheritable or ambient set is not empty: %v, %v", config.Capabilities.Inheritable, config.Capabilities.Ambient)
	}
	if !config.NoNewPrivileges {
		t.Error("no-new-privileges is not set")
	}
	// The default system-call profile, selected by the container's own
	// bounding set: a profile built for another set would allow the calls of
	// a capability the container does not hold.
	if config.Seccomp == nil {
		t.Fatal("the description holds no system-call profile")
	}
	if !reflect.DeepEqual(config.Seccomp, seccomp.DefaultProfile(config.Capabilities.Bounding)) {
		t.Error("the system-call profile is not the default profile of the container's bounding set")
	}
	if config.Seccomp.DefaultAction != configs.Errno {
		t.Errorf("the profile's default action is %v, want Errno", config.Seccomp.DefaultAction)
	}
	if config.Seccomp.DefaultErrnoRet == nil {
		t.Fatal("the profile's default carries no error number, want EPERM")
	}
	if *config.Seccomp.DefaultErrnoRet != uint(unix.EPERM) {
		t.Errorf("the profile's default error number is %d, want EPERM", *config.Seccomp.DefaultErrnoRet)
	}
	if config.Hostname != "web" {
		t.Errorf("the host name is %q, want the instance name", config.Hostname)
	}

	destinations := make([]string, 0, len(config.Mounts))
	for _, mount := range config.Mounts {
		destinations = append(destinations, mount.Destination)
	}
	wantMounts := []string{"/proc", "/dev", "/dev/pts", "/dev/shm", "/dev/mqueue", "/sys", "/sys/fs/cgroup"}
	if !slices.Equal(destinations, wantMounts) {
		t.Errorf("the mounts are %v, want %v", destinations, wantMounts)
	}

	devicePaths := make([]string, 0, len(config.Devices))
	for _, device := range config.Devices {
		devicePaths = append(devicePaths, device.Path)
	}
	wantDevices := []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom", "/dev/tty"}
	if !slices.Equal(devicePaths, wantDevices) {
		t.Errorf("the devices are %v, want %v", devicePaths, wantDevices)
	}

	for _, path := range []string{"/proc/kcore", "/proc/keys", "/proc/timer_list", "/sys/firmware"} {
		if !slices.Contains(config.MaskPaths, path) {
			t.Errorf("%s is not masked", path)
		}
	}
	for _, path := range []string{"/proc/sys", "/proc/sysrq-trigger", "/proc/irq", "/proc/bus", "/proc/fs"} {
		if !slices.Contains(config.ReadonlyPaths, path) {
			t.Errorf("%s is not read-only", path)
		}
	}

	if len(config.Networks) != 1 || config.Networks[0].Type != "loopback" {
		t.Errorf("the networks are %v, want the loopback device alone", config.Networks)
	}

	if config.Cgroups == nil || config.Cgroups.Resources == nil {
		t.Fatal("the description holds no control group")
	}
	if config.Cgroups.Path != "/ze-container/web" {
		t.Errorf("the control group is %q, want /ze-container/web", config.Cgroups.Path)
	}
	if config.Cgroups.Resources.Memory != 512<<20 {
		t.Errorf("the memory limit is %d, want 512 MiB", config.Cgroups.Resources.Memory)
	}
	if config.Cgroups.Resources.MemorySwap != 512<<20 {
		t.Errorf("the memory swap limit is %d, want 512 MiB", config.Cgroups.Resources.MemorySwap)
	}
	if config.Cgroups.Resources.CpuPeriod != 100000 {
		t.Errorf("the CPU period is %d, want 100000", config.Cgroups.Resources.CpuPeriod)
	}
	if config.Cgroups.Resources.CpuQuota != 100000 {
		t.Errorf("the CPU quota is %d, want 100000", config.Cgroups.Resources.CpuQuota)
	}
	if limit := config.Cgroups.Resources.PidsLimit; limit == nil || *limit != 256 {
		t.Errorf("the process limit is %v, want 256", limit)
	}
	wantRules := []*devices.Rule{
		{Type: devices.CharDevice, Major: 1, Minor: 3, Permissions: "rwm", Allow: true},
		{Type: devices.CharDevice, Major: 1, Minor: 5, Permissions: "rwm", Allow: true},
		{Type: devices.CharDevice, Major: 1, Minor: 7, Permissions: "rwm", Allow: true},
		{Type: devices.CharDevice, Major: 1, Minor: 8, Permissions: "rwm", Allow: true},
		{Type: devices.CharDevice, Major: 1, Minor: 9, Permissions: "rwm", Allow: true},
		{Type: devices.CharDevice, Major: 5, Minor: 0, Permissions: "rwm", Allow: true},
		{Type: devices.CharDevice, Major: 5, Minor: 2, Permissions: "rwm", Allow: true},
		{Type: devices.CharDevice, Major: 136, Minor: devices.Wildcard, Permissions: "rwm", Allow: true},
	}
	if !reflect.DeepEqual(config.Cgroups.Resources.Devices, wantRules) {
		t.Errorf("cgroup device rules are %+v, want %+v", config.Cgroups.Resources.Devices, wantRules)
	}
	var shmData string
	for _, mount := range config.Mounts {
		if mount.Destination == "/dev/shm" {
			shmData = mount.Data
			break
		}
	}
	if shmData != "mode=1777,size=65536k" {
		t.Errorf("/dev/shm mount options are %q, want mode=1777,size=65536k", shmData)
	}
}

// TestDescriptionAppliesConfiguredLimits proves memory, shared-memory, cpu,
// and process-limit from instanceConfig reach the libcontainer description.
func TestDescriptionAppliesConfiguredLimits(t *testing.T) {
	instance := instanceConfig{
		name:            "limited",
		enabled:         true,
		memoryMiB:       256,
		sharedMemoryMiB: 32,
		cpuPercent:      150,
		processLimit:    64,
	}
	config := describeContainer(&instance, "/run/ze-container/root/limited", nil, nil, nil)
	if config.Cgroups.Resources.Memory != 256<<20 {
		t.Errorf("memory is %d, want %d", config.Cgroups.Resources.Memory, 256<<20)
	}
	if config.Cgroups.Resources.MemorySwap != 256<<20 {
		t.Errorf("memory swap is %d, want %d", config.Cgroups.Resources.MemorySwap, 256<<20)
	}
	if config.Cgroups.Resources.CpuPeriod != 100000 {
		t.Errorf("cpu period is %d, want 100000", config.Cgroups.Resources.CpuPeriod)
	}
	if config.Cgroups.Resources.CpuQuota != 150000 {
		t.Errorf("cpu quota is %d, want 150000", config.Cgroups.Resources.CpuQuota)
	}
	if limit := config.Cgroups.Resources.PidsLimit; limit == nil || *limit != 64 {
		t.Errorf("pids limit is %v, want 64", limit)
	}
	var shmData string
	for _, mount := range config.Mounts {
		if mount.Destination == "/dev/shm" {
			shmData = mount.Data
			break
		}
	}
	if shmData != "mode=1777,size=32768k" {
		t.Errorf("/dev/shm mount options are %q, want mode=1777,size=32768k", shmData)
	}
}

// TestDescriptionNeverSetsAParentDeathSignal proves no description carries a
// parent death signal: the patched library refuses one, because the standard
// library would make init kill itself inside its new pid namespace.
func TestDescriptionNeverSetsAParentDeathSignal(t *testing.T) {
	instances := []instanceConfig{
		{name: "web", enabled: true, memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault, cpuPercent: cpuPercentDefault, processLimit: processLimitDefault},
		{name: "db", enabled: false, memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault, cpuPercent: cpuPercentDefault, processLimit: processLimitDefault},
	}
	for i := range instances {
		instance := instances[i]
		if signal := describeContainer(&instance, "/run/ze-container/root/"+instance.name, nil, nil, nil).ParentDeathSignal; signal != 0 {
			t.Errorf("container %s is described with parent death signal %d, want none", instance.name, signal)
		}
	}
}

// TestDescriptionNeverFillsTheLibraryNetworkDevices proves the library's
// network-device list stays empty: a container's link is made by a
// participant at the created call, never moved in by the library.
func TestDescriptionNeverFillsTheLibraryNetworkDevices(t *testing.T) {
	if devices := describeContainer(&instanceConfig{name: "web", enabled: true, memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault, cpuPercent: cpuPercentDefault, processLimit: processLimitDefault}, "/run/ze-container/root/web", nil, nil, nil).NetDevices; len(devices) != 0 {
		t.Errorf("the description moves network devices into the container: %v", devices)
	}
}

// TestDescriptionMountsContributedFilesReadOnly proves a file a participant
// contributed is in the description, after the default mounts: a bind of the
// host file at its container path, read-only, with no execution, no set-user
// program and no device. Before this, the description never read the
// contributions, and a contributed file was dropped in silence.
//
// Method: describe one container with two contributions and compare the
// mounts after the defaults with the expected entries, written out here.
func TestDescriptionMountsContributedFilesReadOnly(t *testing.T) {
	contributed := []FileMount{
		{HostPath: "/run/ze-container/network/web/resolv.conf", ContainerPath: "/etc/resolv.conf"},
		{HostPath: "/run/ze-container/network/web/hosts", ContainerPath: "/etc/hosts"},
	}
	config := describeContainer(&instanceConfig{name: "web", enabled: true, memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault, cpuPercent: cpuPercentDefault, processLimit: processLimitDefault}, "/run/ze-container/root/web", contributed, nil, nil)

	defaults := len(defaultMounts(sharedMemoryMiBDefault))
	if len(config.Mounts) != defaults+len(contributed) {
		t.Fatalf("the description holds %d mounts, want the %d defaults and the %d contributions", len(config.Mounts), defaults, len(contributed))
	}
	flags := unix.MS_BIND | unix.MS_RDONLY | unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC
	for i, mount := range contributed {
		got := config.Mounts[defaults+i]
		want := configs.Mount{Source: mount.HostPath, Destination: mount.ContainerPath, Device: "bind", Flags: flags}
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("contribution %d is described as %+v, want %+v", i, *got, want)
		}
	}
}

// TestRuntimeMountPointsCoverTheDefaultMounts holds the copy in
// runtimeMountPoints to the description: every default mount lies at or
// under one of its paths, so no contribution can land on a mount the runtime
// makes.
//
// Method: each default mount's destination against the list.
func TestRuntimeMountPointsCoverTheDefaultMounts(t *testing.T) {
	for _, mount := range defaultMounts(sharedMemoryMiBDefault) {
		covered := slices.ContainsFunc(runtimeMountPoints, func(point string) bool { return isAtOrUnder(mount.Destination, point) })
		if !covered {
			t.Errorf("the default mount at %s lies under no path of runtimeMountPoints %v", mount.Destination, runtimeMountPoints)
		}
	}
}

// TestEntrypointIsTheImageEntrypointThenItsCommand proves the image's
// entrypoint and command become the process's arguments in that order, its
// variables gain a search path only when they hold none, its working
// directory is the image's or the root, a numeric user is used as written,
// and an image that names nothing to run or an unknown user name is refused.
func TestEntrypointIsTheImageEntrypointThenItsCommand(t *testing.T) {
	emptyRoot := t.TempDir()
	process, err := describeEntrypoint("web", emptyRoot, &instanceConfig{name: "web"}, Ready{Entrypoint: []string{"/probe"}, Command: []string{"run", "now"}, User: "1000:100"})
	if err != nil {
		t.Fatalf("the description refused an image with an entrypoint: %v", err)
	}
	if !slices.Equal(process.Args, []string{"/probe", "run", "now"}) {
		t.Errorf("the arguments are %v, want the entrypoint then the command", process.Args)
	}
	if !slices.Contains(process.Env, defaultPath) {
		t.Errorf("the variables %v hold no search path", process.Env)
	}
	if process.Cwd != "/" {
		t.Errorf("the working directory is %q, want / for an image that declares none", process.Cwd)
	}
	if process.UID != 1000 || process.GID != 100 {
		t.Errorf("the user is %d:%d, want 1000:100", process.UID, process.GID)
	}
	if !process.Init {
		t.Error("the entrypoint is not described as the container's init")
	}

	declared, err := describeEntrypoint("web", emptyRoot, &instanceConfig{name: "web"}, Ready{Command: []string{"/bin/sh"}, Environment: []string{"PATH=/bin"}, WorkingDirectory: "/data"})
	if err != nil {
		t.Fatalf("the description refused an image with a command: %v", err)
	}
	if !slices.Equal(declared.Env, []string{"PATH=/bin"}) || declared.Cwd != "/data" {
		t.Errorf("the image's variables and directory became %v and %q", declared.Env, declared.Cwd)
	}

	if _, err := describeEntrypoint("web", emptyRoot, &instanceConfig{name: "web"}, Ready{}); err == nil {
		t.Error("an image with no entrypoint and no command was accepted")
	}
	if _, err := describeEntrypoint("web", emptyRoot, &instanceConfig{name: "web"}, Ready{Entrypoint: []string{"/probe"}, User: "redis"}); err == nil {
		t.Error("an image user given by name with no /etc/passwd was accepted")
	}
}

// TestDescriptionSharesOnlyTheNamedHostNamespaces proves each host-namespace
// entry removes exactly its corresponding private namespace, and sharing
// network omits the loopback setup.
func TestDescriptionSharesOnlyTheNamedHostNamespaces(t *testing.T) {
	base := instanceConfig{
		name: "web", enabled: true,
		memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault,
		cpuPercent: cpuPercentDefault, processLimit: processLimitDefault,
	}
	cases := []struct {
		name    string
		shared  hostNamespaceSet
		omitted configs.NamespaceType
		wantLen int
	}{
		{"network", hostNamespaceSet{network: true}, configs.NEWNET, 5},
		{"pid", hostNamespaceSet{pid: true}, configs.NEWPID, 5},
		{"cgroup", hostNamespaceSet{cgroup: true}, configs.NEWCGROUP, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inst := base
			inst.hostNamespaces = tc.shared
			cfg := describeContainer(&inst, "/run/ze-container/root/web", nil, nil, nil)
			if len(cfg.Namespaces) != tc.wantLen {
				t.Errorf("namespaces count = %d, want %d", len(cfg.Namespaces), tc.wantLen)
			}
			if cfg.Namespaces.Contains(tc.omitted) {
				t.Errorf("shared namespace %s is still listed as private", tc.omitted)
			}
			if tc.shared.network && len(cfg.Networks) != 0 {
				t.Errorf("host network container still configured networks: %v", cfg.Networks)
			}
		})
	}
}

// TestImageConfigurationMergesWithTheConfig proves entrypoint, argument,
// environment, hostname, working directory and stop signal merge independently.
func TestImageConfigurationMergesWithTheConfig(t *testing.T) {
	ready := Ready{
		Entrypoint:       []string{"/img-entry"},
		Command:          []string{"--img-arg"},
		Environment:      []string{"FOO=image", "BAR=image", "PATH=/img/bin"},
		WorkingDirectory: "/app",
		StopSignal:       "SIGUSR1",
	}
	inst := instanceConfig{
		name:    "svc",
		enabled: true,
		instanceGrants: instanceGrants{ //nolint:modernize // embedded struct literal keeps grant fields grouped
			entrypoint: []string{"/cfg-entry"},
			environment: []envVar{
				{name: "BAR", value: "config"},
				{name: "BAZ", value: "extra"},
			},
			hostname: "custom-host",
		},
		memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault,
		cpuPercent: cpuPercentDefault, processLimit: processLimitDefault,
	}
	proc, err := describeEntrypoint("svc", t.TempDir(), &inst, ready)
	if err != nil {
		t.Fatalf("describeEntrypoint failed: %v", err)
	}
	if !slices.Equal(proc.Args, []string{"/cfg-entry", "--img-arg"}) {
		t.Errorf("args = %v, want [/cfg-entry --img-arg]", proc.Args)
	}
	wantEnv := []string{"FOO=image", "BAR=config", "PATH=/img/bin", "BAZ=extra"}
	if !slices.Equal(proc.Env, wantEnv) {
		t.Errorf("env = %v, want %v", proc.Env, wantEnv)
	}
	if proc.Cwd != "/app" {
		t.Errorf("cwd = %q, want /app", proc.Cwd)
	}
	cfg := describeContainer(&inst, "/run/ze-container/root/svc", nil, nil, nil)
	if cfg.Hostname != "custom-host" {
		t.Errorf("hostname = %q, want custom-host", cfg.Hostname)
	}
	sig, err := stopSignalOf("svc", inst.stopSignal, ready.StopSignal)
	if err != nil || sig != unix.SIGUSR1 {
		t.Errorf("stopSignalOf = %v, %v; want SIGUSR1", sig, err)
	}
}

// TestImageUserNameIsResolvedInsideTheRoot proves named image users and
// groups resolve inside rootfs via os.OpenRoot, numeric overrides skip lookup,
// unknown names fail naming the user, and symlinks escaping root are refused.
func TestImageUserNameIsResolvedInsideTheRoot(t *testing.T) {
	root := t.TempDir()
	etc := filepath.Join(root, "etc")
	if err := os.MkdirAll(etc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "passwd"), []byte("root:x:0:0::/root:/bin/sh\nredis:x:999:998::/data:/sbin/nologin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(etc, "group"), []byte("root:x:0:\nappgrp:x:777:\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Name lookup with primary GID from passwd.
	uid, gid, err := resolveProcessUser("db", root, "redis", nil, nil)
	if err != nil || uid != 999 || gid != 998 {
		t.Fatalf("resolve redis = %d:%d, %v; want 999:998", uid, gid, err)
	}
	// Name lookup with named group from /etc/group.
	uid, gid, err = resolveProcessUser("db", root, "redis:appgrp", nil, nil)
	if err != nil || uid != 999 || gid != 777 {
		t.Fatalf("resolve redis:appgrp = %d:%d, %v; want 999:777", uid, gid, err)
	}
	// Config override skips passwd lookup even for unknown image user.
	cfgUID := uint32(1001)
	cfgGID := uint32(1002)
	uid, gid, err = resolveProcessUser("db", root, "nonexistent", &cfgUID, &cfgGID)
	if err != nil || uid != 1001 || gid != 1002 {
		t.Fatalf("config override = %d:%d, %v; want 1001:1002", uid, gid, err)
	}
	// Unknown user fails naming the user.
	if _, _, err := resolveProcessUser("db", root, "missinguser", nil, nil); err == nil || !strings.Contains(err.Error(), "missinguser") {
		t.Fatalf("expected error naming missinguser, got %v", err)
	}
	// Symlink escaping root is refused.
	escapeRoot := t.TempDir()
	escapeEtc := filepath.Join(escapeRoot, "etc")
	if err := os.MkdirAll(escapeEtc, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "passwd")
	if err := os.WriteFile(outside, []byte("evil:x:123:456::/:/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(escapeEtc, "passwd")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveProcessUser("db", escapeRoot, "evil", nil, nil); err == nil {
		t.Fatal("symlink escaping root was followed")
	}
}

// TestDeclaredVolumeWithoutConfigIsNotMounted proves image-declared volume
// paths absent from instance.volumes add no mount, while configured volumes
// (and read-only flag) are bind-mounted.
func TestDeclaredVolumeWithoutConfigIsNotMounted(t *testing.T) {
	inst := instanceConfig{
		name: "redis", enabled: true,
		memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault,
		cpuPercent: cpuPercentDefault, processLimit: processLimitDefault,
		instanceGrants: instanceGrants{ //nolint:modernize // embedded struct literal keeps mount fields grouped
			volumes: []volumeConfig{
				{name: "cfg", destination: "/etc/redis", sizeMiB: 16, readOnly: true},
			},
			tmpfs: []tmpfsConfig{
				{name: "run", destination: "/run/redis", sizeMiB: 32},
			},
		},
	}
	resolved := []VolumeFolder{
		{Name: "cfg", Destination: "/etc/redis", Folder: "/var/lib/ze/container/volumes/redis/cfg"},
		{Name: "undeclared", Destination: "/data", Folder: "/var/lib/ze/container/volumes/redis/undeclared"},
	}
	cfg := describeContainer(&inst, "/run/ze-container/root/redis", nil, resolved, nil)
	for _, m := range cfg.Mounts {
		if m.Destination == "/data" {
			t.Fatalf("undeclared image volume /data was mounted: %+v", m)
		}
	}
	var sawCfg, sawTmpfs bool
	for _, m := range cfg.Mounts {
		if m.Destination == "/etc/redis" {
			sawCfg = true
			if m.Flags&unix.MS_RDONLY == 0 || m.Flags&unix.MS_BIND == 0 {
				t.Errorf("volume /etc/redis flags = %#x, want MS_BIND|MS_RDONLY", m.Flags)
			}
		}
		if m.Destination == "/run/redis" {
			sawTmpfs = true
			if m.Device != "tmpfs" || m.Data != "mode=1777,size=32768k" {
				t.Errorf("tmpfs /run/redis = %+v, want tmpfs mode=1777,size=32768k", m)
			}
		}
	}
	if !sawCfg {
		t.Error("configured volume /etc/redis was not mounted")
	}
	if !sawTmpfs {
		t.Error("configured tmpfs /run/redis was not mounted")
	}
}

// TestDescriptionDropsNamedCapabilities proves capability-drop removes named
// capabilities, all clears the entire default set, and capability adds back
// explicitly named grants in both the capability sets and the seccomp profile.
func TestDescriptionDropsNamedCapabilities(t *testing.T) {
	base := instanceConfig{
		name: "web", enabled: true,
		memoryMiB: memoryMiBDefault, sharedMemoryMiB: sharedMemoryMiBDefault,
		cpuPercent: cpuPercentDefault, processLimit: processLimitDefault,
	}
	dropped := base
	dropped.capabilityDrops = []string{"CAP_NET_RAW", "CAP_MKNOD"}
	cfg := describeContainer(&dropped, "/run/ze-container/root/web", nil, nil, nil)
	if slices.Contains(cfg.Capabilities.Bounding, "CAP_NET_RAW") || slices.Contains(cfg.Capabilities.Bounding, "CAP_MKNOD") {
		t.Errorf("dropped capabilities remained in bounding set: %v", cfg.Capabilities.Bounding)
	}
	if len(cfg.Capabilities.Bounding) != 12 {
		t.Errorf("bounding set has %d capabilities, want 12", len(cfg.Capabilities.Bounding))
	}

	dropAll := base
	dropAll.capabilityDropAll = true
	dropAll.capabilities = []string{"CAP_NET_BIND_SERVICE"}
	cfgAll := describeContainer(&dropAll, "/run/ze-container/root/web", nil, nil, nil)
	want := []string{"CAP_NET_BIND_SERVICE"}
	if !slices.Equal(cfgAll.Capabilities.Bounding, want) {
		t.Errorf("bounding set = %v, want %v", cfgAll.Capabilities.Bounding, want)
	}
	if !reflect.DeepEqual(cfgAll.Seccomp, seccomp.DefaultProfile(want)) {
		t.Error("seccomp profile does not match the reduced bounding set")
	}
}
