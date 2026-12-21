//go:build linux

// Design: docs/architecture/container/runtime.md -- host doctor fix exports for schema guard test

package container

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/projquota"
)

// HostDoctorFixesForTest invokes Linux post-config host doctor checks against
// synthetic failure states and returns every emitted Fix string.
func HostDoctorFixesForTest(tree *config.Tree) []DoctorFixEntry {
	var out []DoctorFixEntry
	ctx := diagnostic.DoctorCheckContext{Tree: tree}

	prevEuid := currentEuid
	prevUser := currentUsername
	currentEuid = func() int { return 1000 }
	currentUsername = func(int) string { return "operator" }
	privFindings := checkContainerPrivilegeDoctor(ctx)
	for i := range privFindings {
		out = append(out, DoctorFixEntry{Source: "host:container-privilege", Line: privFindings[i].Fix})
	}
	currentEuid = func() int { return 0 }
	prevSeal := initSealProbe
	initSealProbe = func() error { return errors.New("overlayfs unavailable") }
	sealFindings := checkContainerSeal(ctx)
	for i := range sealFindings {
		out = append(out, DoctorFixEntry{Source: "host:container-seal", Line: sealFindings[i].Fix})
	}
	initSealProbe = prevSeal
	currentEuid = prevEuid
	currentUsername = prevUser

	prevCgroup := cgroupV2Probe
	cgroupV2Probe = func() error {
		return &cgroupProbeError{
			message: "cgroup v2 unavailable",
			fix:     "mount -t cgroup2 none " + cgroupMount,
		}
	}
	mountFindings := checkContainerCgroup(ctx)
	for i := range mountFindings {
		out = append(out, DoctorFixEntry{Source: "host:container-cgroup:mount", Line: mountFindings[i].Fix})
	}
	cgroupV2Probe = func() error {
		return &cgroupProbeError{
			message: "missing controllers",
			fix:     `echo "+memory +pids +cpu" > /sys/fs/cgroup/cgroup.subtree_control`,
		}
	}
	ctrlFindings := checkContainerCgroup(ctx)
	for i := range ctrlFindings {
		out = append(out, DoctorFixEntry{Source: "host:container-cgroup:controllers", Line: ctrlFindings[i].Fix})
	}
	cgroupV2Probe = prevCgroup

	prevDataDir := storageQuotaDataDir
	prevQuotaProbe := storageQuotaProbe
	storageQuotaDataDir = func() string { return "/" }
	storageQuotaProbe = func(string) projquota.Status {
		return projquota.Status{State: projquota.StateNoFeature}
	}
	quotaUnavailable := checkContainerStorageQuota(ctx)
	for i := range quotaUnavailable {
		out = append(out, DoctorFixEntry{Source: "host:container-storage-quota:unavailable", Line: quotaUnavailable[i].Fix})
	}
	storageQuotaDataDir = func() string { return "" }
	quotaUnknown := checkContainerStorageQuota(ctx)
	for i := range quotaUnknown {
		out = append(out, DoctorFixEntry{Source: "host:container-storage-quota:unknown", Line: quotaUnknown[i].Fix})
	}
	storageQuotaDataDir = prevDataDir
	storageQuotaProbe = prevQuotaProbe

	return out
}
