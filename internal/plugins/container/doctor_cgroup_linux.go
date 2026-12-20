//go:build linux

// Design: docs/architecture/container/runtime.md -- the doctor codes the container plugin owns
// Related: register_kernelcap_linux.go -- registers container-cgroup alongside the kernel enrolments
// Related: doctor.go -- defines codeCgroupUnavailable and its explanation

package container

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// requiredCgroupControllers are the cgroup v2 controllers a container's
// memory, process and hard CPU limits depend on.
var requiredCgroupControllers = []string{"memory", "pids", "cpu"}

// cgroupV2Probe returns an error describing why cgroupMount cannot enforce
// container limits, plus the operator fix command. Tests replace it.
var cgroupV2Probe = probeCgroupV2

// cgroupProbeError pairs a plain-word problem with the command that fixes it.
type cgroupProbeError struct {
	message string
	fix     string
}

func (e *cgroupProbeError) Error() string { return e.message }

// checkContainerCgroup reports doctor-container-cgroup-unavailable when the
// configuration holds an enabled container and /sys/fs/cgroup is not a cgroup
// v2 unified mount exposing the memory, pids, and cpu controllers.
func checkContainerCgroup(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards containerInUse -- a post-config context without a parsed config tree has no container block to inspect
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	if !containerInUse(tree) {
		return nil
	}
	err := cgroupV2Probe()
	if err == nil {
		return nil
	}
	fix := "mount -t cgroup2 none " + cgroupMount
	if probeErr, ok := errors.AsType[*cgroupProbeError](err); ok {
		fix = probeErr.fix
	}
	return []diagnostic.Diagnostic{{
		Code:     codeCgroupUnavailable,
		Severity: diagnostic.SeverityError,
		Message:  err.Error(),
		Fix:      fix,
	}}
}

func probeCgroupV2() error {
	var stat unix.Statfs_t
	if err := unix.Statfs(cgroupMount, &stat); err != nil {
		return &cgroupProbeError{
			message: "cannot inspect " + cgroupMount + " for cgroup v2: " + err.Error(),
			fix:     "mount -t cgroup2 none " + cgroupMount,
		}
	}
	if stat.Type != unix.CGROUP2_SUPER_MAGIC {
		return &cgroupProbeError{
			message: cgroupMount + " is not a cgroup v2 unified hierarchy",
			fix:     "mount -t cgroup2 none " + cgroupMount,
		}
	}
	return checkCgroupControllers(cgroupMount)
}

func checkCgroupControllers(dir string) error {
	controllersPath := filepath.Join(dir, "cgroup.controllers")
	data, err := os.ReadFile(controllersPath) //nolint:gosec // fixed cgroup v2 mount path or test temp dir
	if err != nil {
		return &cgroupProbeError{
			message: "cannot read " + controllersPath + ": " + err.Error(),
			fix:     "mount -t cgroup2 none " + cgroupMount,
		}
	}
	available := strings.Fields(string(data))
	var missing []string
	for _, want := range requiredCgroupControllers {
		if !slices.Contains(available, want) {
			missing = append(missing, want)
		}
	}
	if len(missing) > 0 {
		return &cgroupProbeError{
			message: "cgroup v2 at " + dir + " lacks required controller(s): " + strings.Join(missing, ", "),
			fix:     `echo "+memory +pids +cpu" > ` + filepath.Join(cgroupMount, "cgroup.subtree_control"),
		}
	}
	return nil
}
