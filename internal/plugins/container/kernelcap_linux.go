// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: doctor.go -- the pair of codes each enrolment names
//
// A container cannot run without what its limits need of the kernel. Each
// such option is a capability of its own, so ze doctor names the missing one,
// and validate, the start and a reload refuse a config that holds a container
// on a kernel without it. The enrolments are Linux-only because containers
// are.

//go:build linux

package container

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/paths"
	"github.com/ze-software/ze/internal/core/projquota"
)

// capabilityCPULimit is the hard CPU limit of a container, its cpu statement.
// capabilityQuota is the ext4 project-quota storage cap of a container's
// writable layer and volumes. Every capability this plugin enrolls is named
// container-NAME, and NAME is the word its two codes carry.
const (
	capabilityCPULimit = "container-cpu-limit"
	capabilityQuota    = "container-quota"
)

// cpuBandwidthSysctl is the kernel setting that exists only in a kernel built
// with CONFIG_CFS_BANDWIDTH: kernel.sched_cfs_bandwidth_slice_us, which the
// scheduler registers under that option alone.
const cpuBandwidthSysctl = "sched_cfs_bandwidth_slice_us"

// containerKernelCapabilities answers every kernel capability this plugin
// enrolls: the hard CPU limit and ext4 project-quota storage caps.
func containerKernelCapabilities() []kernelcap.Capability {
	return []kernelcap.Capability{
		{
			Subsystem:    capabilityCPULimit,
			Component:    pluginName,
			Kernel:       "CONFIG_CFS_BANDWIDTH",
			ConfigLeaf:   "a container instance, for its cpu limit,",
			ModuleSource: kernelcap.SourceBuiltIn,
			CodeAbsent:   codeKernelCPULimitUnavailable,
			CodeUnknown:  codeKernelCPULimitUnknown,
			Order:        790,
			InUse:        containerInUse,
			Probe:        cpuLimitProbe,
		},
		{
			Subsystem:    capabilityQuota,
			Component:    pluginName,
			Kernel:       "CONFIG_QUOTA",
			ConfigLeaf:   "a container instance, for its storage cap,",
			ModuleSource: kernelcap.SourceBuiltIn,
			CodeAbsent:   codeKernelQuotaUnavailable,
			CodeUnknown:  codeKernelQuotaUnknown,
			Order:        791,
			InUse:        containerInUse,
			Probe:        quotaProbe,
		},
	}
}

// containerInUse reports whether the configuration holds a container to run:
// an instance whose enabled leaf is not false. The leaf defaults to true
// (enabledDefault), so an instance without it counts. A disabled container
// asks nothing of the kernel, so a config that holds only disabled ones is
// not judged; the commit that enables one is.
func containerInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	root := tree.GetContainer(configRoot)
	if root == nil {
		return false
	}
	for _, instance := range root.GetList(listInstance) {
		if instance == nil {
			continue
		}
		// A value the rule set would refuse still counts: only a stated
		// false says the container does not run.
		if enabled, _ := instance.Get(leafEnabled); enabled != boolFalse {
			return true
		}
	}
	return false
}

// cpuLimitProbe reports whether the kernel holds CPU bandwidth control. It
// reads procfs and changes nothing.
func cpuLimitProbe() kernelcap.Result {
	return sysctlPresence(kernelcap.ProcPath("sys", "kernel"))
}

// quotaDirEnvHint is the operator remediation naming the environment variable
// that selects an ext4 data directory with project quotas enabled.
const quotaDirEnvHint = "export ZE_DATA_DIR=<ext4-with-prjquota>"

// quotaProbe reports whether the data directory filesystem enforces ext4
// project quotas for container writable layers and volumes.
func quotaProbe() kernelcap.Result {
	return probeQuotaDir(paths.DefaultDataDir(), projquota.Probe)
}

// probeQuotaDir walks up from dataDir to the nearest existing ancestor and
// probes ext4 project-quota enforcement with probe. An empty dataDir returns
// StateUnknown without probing "." so a missing path never reports another
// filesystem's quota state.
func probeQuotaDir(dataDir string, probe func(string) projquota.Status) kernelcap.Result {
	if dataDir == "" {
		return kernelcap.Result{
			State:  kernelcap.StateUnknown,
			Reason: errors.New("data directory is not set; " + quotaDirEnvHint),
		}
	}
	cur := filepath.Clean(dataDir)
	// Bounded by the filesystem root (or ".") where filepath.Dir(cur) == cur.
	for {
		_, err := os.Stat(cur)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
		}
		cur = parent
	}
	status := probe(cur)
	switch status.State {
	case projquota.StateEnforced:
		return kernelcap.Result{State: kernelcap.StatePresent}
	case projquota.StateNotEnforced, projquota.StateNoFeature:
		return kernelcap.Result{
			State:  kernelcap.StateAbsent,
			Reason: errors.New("filesystem holding " + dataDir + " does not enforce ext4 project quotas (" + status.State.String() + "); " + quotaDirEnvHint),
		}
	case projquota.StateUnknown, projquota.StateUnspecified:
		return quotaUnknownResult(status)
	default:
		// projquota.State is an open set at this call boundary; unknown future
		// states fail closed as StateUnknown rather than assuming enforcement.
		return quotaUnknownResult(status)
	}
}

// quotaUnknownResult converts an unknown or unspecified projquota.Status into
// a StateUnknown kernelcap.Result while preserving status.Reason when set.
func quotaUnknownResult(status projquota.Status) kernelcap.Result {
	reason := status.Reason
	if reason == "" {
		reason = "project quota state is " + status.State.String()
	}
	return kernelcap.Result{State: kernelcap.StateUnknown, Reason: errors.New(reason)}
}

// sysctlPresence reports whether the CPU bandwidth setting exists in
// directory, which is /proc/sys/kernel or a test's stand-in for it. Only
// existence is read. A directory that cannot be read answers unknown, never
// absent: the setting was not looked for.
func sysctlPresence(directory string) kernelcap.Result {
	if _, err := os.Stat(directory); err != nil {
		return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
	}
	_, err := os.Stat(filepath.Join(directory, cpuBandwidthSysctl))
	if err == nil {
		return kernelcap.Result{State: kernelcap.StatePresent}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return kernelcap.Result{State: kernelcap.StateAbsent, Reason: err}
	}
	return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
}
