// Design: docs/research/vpp-deployment-reference.md -- pidfd-anchored cgroup resolution for systemd unit membership.

package systemdunit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
)

// ParseCgroupPath extracts the systemd unit cgroup path from `/proc/<pid>/cgroup`.
// It handles cgroup v2 unified (`0::<path>`) and hybrid cgroup v1+v2
// (`1:name=systemd:<path>` paired with `0::/` or alone), failing closed on empty
// or unparseable input and ignoring unrelated controller lines.
func ParseCgroupPath(procCgroup []byte) (string, error) {
	var unifiedPath string
	var systemdPath string
	for rawLine := range strings.SplitSeq(string(procCgroup), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		id, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		controllers, cgPath, ok := strings.Cut(rest, ":")
		if !ok {
			continue
		}
		cleaned := cleanCgroupPath(cgPath)
		if cleaned == "" {
			continue
		}
		if id == "0" {
			if controllers == "" {
				unifiedPath = cleaned
				continue
			}
		}
		if hasSystemdController(controllers) {
			systemdPath = cleaned
		}
	}
	if hasNonRootPath(unifiedPath) {
		return unifiedPath, nil
	}
	if hasNonRootPath(systemdPath) {
		return systemdPath, nil
	}
	if unifiedPath == "/" {
		return "/", nil
	}
	if systemdPath == "/" {
		return "/", nil
	}
	return "", errors.New("no cgroup v2 or name=systemd path found in proc cgroup")
}

// MatchesControlGroup reports whether procCgroupPath equals unitControlGroup or
// is a child sub-cgroup beneath it. Both paths must be non-root absolute paths.
func MatchesControlGroup(procCgroupPath, unitControlGroup string) bool {
	proc := cleanCgroupPath(procCgroupPath)
	if !hasNonRootPath(proc) {
		return false
	}
	unit := cleanCgroupPath(unitControlGroup)
	if !hasNonRootPath(unit) {
		return false
	}
	if proc == unit {
		return true
	}
	return strings.HasPrefix(proc, unit+"/")
}

// UnitFromCgroupPath extracts the systemd unit name from a cgroup path when it
// sits under /system.slice (or a top-level system slice/unit under /, never
// /user.slice) and contains a .service or .scope segment.
func UnitFromCgroupPath(cgroupPath string) (unit string, inSystemSlice bool) {
	cleaned := cleanCgroupPath(cgroupPath)
	if !hasNonRootPath(cleaned) {
		return "", false
	}
	trimmed := strings.TrimPrefix(cleaned, "/")
	segments := strings.Split(trimmed, "/")
	if len(segments) == 0 {
		return "", false
	}
	if segments[0] == "user.slice" {
		return "", false
	}
	if isSystemdUnitSegment(segments[0]) {
		return segments[0], true
	}
	if !isSliceSegment(segments[0]) {
		return "", false
	}
	for _, seg := range segments[1:] {
		if isSystemdUnitSegment(seg) {
			return seg, true
		}
		if !isSliceSegment(seg) {
			return "", false
		}
	}
	return "", false
}

// ReadProcessCgroupUnderPidfd reads `/proc/<pid>/cgroup` and then invokes
// checkAlive so any PID reuse between the read and the retained pidfd check
// fails closed. It never reads `/proc/<pid>/exe` or `MainPID`.
func ReadProcessCgroupUnderPidfd(pid int, checkAlive func() error) (string, error) {
	return readProcessCgroupUnderPidfdWith(pid, os.ReadFile, checkAlive)
}

func readProcessCgroupUnderPidfdWith(pid int, readFile func(string) ([]byte, error), checkAlive func() error) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid pid %d for cgroup read", pid)
	}
	if readFile == nil {
		return "", errors.New("cgroup file reader is nil")
	}
	if checkAlive == nil {
		return "", errors.New("pidfd liveness check is nil")
	}
	procPath := "/proc/" + strconv.Itoa(pid) + "/cgroup"
	data, err := readFile(procPath)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", procPath, err)
	}
	if err := checkAlive(); err != nil {
		return "", fmt.Errorf("pidfd liveness check failed after reading %s: %w", procPath, err)
	}
	return ParseCgroupPath(data)
}

// InUnitUnderPidfd queries the unit's current ControlGroup afresh from systemd,
// reads `/proc/<pid>/cgroup` under checkAlive, and reports whether the process
// belongs to unit. Absent or empty unit ControlGroup fails closed.
func InUnitUnderPidfd(ctx context.Context, pid int, unit string, checkAlive func() error) (inUnit bool, procCgroup string, err error) {
	return inUnitUnderPidfdWith(ctx, pid, unit, os.ReadFile, checkAlive)
}

func inUnitUnderPidfdWith(ctx context.Context, pid int, unit string, readFile func(string) ([]byte, error), checkAlive func() error) (inUnit bool, procCgroup string, err error) {
	props, err := Show(ctx, unit, "ControlGroup")
	if err != nil {
		return false, "", err
	}
	unitCG, ok := props.ControlGroup()
	if !ok {
		return false, "", fmt.Errorf("systemd unit %q omitted ControlGroup", unit)
	}
	if !hasNonRootPath(cleanCgroupPath(unitCG)) {
		return false, "", fmt.Errorf("systemd unit %q reported empty or root ControlGroup %q", unit, unitCG)
	}
	procCG, err := readProcessCgroupUnderPidfdWith(pid, readFile, checkAlive)
	if err != nil {
		return false, "", err
	}
	return MatchesControlGroup(procCG, unitCG), procCG, nil
}

func cleanCgroupPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "/") {
		return ""
	}
	for segment := range strings.SplitSeq(trimmed, "/") {
		if segment == ".." {
			return ""
		}
	}
	return path.Clean(trimmed)
}

func hasNonRootPath(p string) bool {
	if p == "" {
		return false
	}
	return p != "/"
}

func hasSystemdController(controllers string) bool {
	for token := range strings.SplitSeq(controllers, ",") {
		if token == "name=systemd" {
			return true
		}
	}
	return false
}

func isSystemdUnitSegment(seg string) bool {
	if strings.HasSuffix(seg, ".service") {
		return len(seg) > len(".service")
	}
	if strings.HasSuffix(seg, ".scope") {
		return len(seg) > len(".scope")
	}
	return false
}

func isSliceSegment(seg string) bool {
	if strings.HasSuffix(seg, ".slice") {
		return len(seg) > len(".slice")
	}
	return false
}
