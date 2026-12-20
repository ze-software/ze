// Design: docs/architecture/container/runtime.md -- cgroup v2 memory and pids limit event detection
// Related: library_linux.go -- reads a live container's control group event files
// Related: supervise.go -- samples events while running and before destroy

package container

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// cgroupEvents holds the limit-hit counters read from a container's cgroup v2
// event files (memory.events oom_kill and pids.events max).
type cgroupEvents struct {
	oomKills   uint64
	pidsMaxHit uint64
}

// Names of the cgroup v2 event files and keys read for limit detection.
const (
	cgroupMemoryEventsFile = "memory.events"
	cgroupOOMKillKey       = "oom_kill"
	cgroupPidsEventsFile   = "pids.events"
	cgroupPidsMaxKey       = "max"
)

// readCgroupEvents reads memory.events (oom_kill) and pids.events (max) from
// groupDir. It returns an error when either file cannot be read, when a
// required key is missing, or when a counter is malformed: it never defaults a
// failed read to zero.
func readCgroupEvents(groupDir string) (cgroupEvents, error) {
	memPath := filepath.Join(groupDir, cgroupMemoryEventsFile)
	memData, err := os.ReadFile(memPath) //nolint:gosec // path is built from the plugin's fixed cgroup root and validated instance name
	if err != nil {
		return cgroupEvents{}, fmt.Errorf("read %s: %w", memPath, err)
	}
	oomKills, found, err := parseCgroupEventKey(string(memData), cgroupOOMKillKey)
	if err != nil {
		return cgroupEvents{}, fmt.Errorf("parse %s: %w", memPath, err)
	}
	if !found {
		return cgroupEvents{}, errors.New(memPath + ": missing " + cgroupOOMKillKey + " line")
	}

	pidsPath := filepath.Join(groupDir, cgroupPidsEventsFile)
	pidsData, err := os.ReadFile(pidsPath) //nolint:gosec // path is built from the plugin's fixed cgroup root and validated instance name
	if err != nil {
		return cgroupEvents{}, fmt.Errorf("read %s: %w", pidsPath, err)
	}
	pidsMaxHit, found, err := parseCgroupEventKey(string(pidsData), cgroupPidsMaxKey)
	if err != nil {
		return cgroupEvents{}, fmt.Errorf("parse %s: %w", pidsPath, err)
	}
	if !found {
		return cgroupEvents{}, errors.New(pidsPath + ": missing " + cgroupPidsMaxKey + " line")
	}

	return cgroupEvents{oomKills: oomKills, pidsMaxHit: pidsMaxHit}, nil
}

// parseCgroupEventKey parses the unsigned counter for key from a cgroup v2
// *.events file whose lines have the form "<key> <count>". It returns
// (0, false, nil) when key is absent, and an error when key has an invalid
// count.
func parseCgroupEventKey(content, key string) (uint64, bool, error) {
	prefix := key + " "
	for line := range strings.SplitSeq(content, "\n") {
		raw, matched := strings.CutPrefix(line, prefix)
		if !matched {
			continue
		}
		value, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return 0, true, fmt.Errorf("key %q has non-numeric count %q: %w", key, raw, err)
		}
		return value, true, nil
	}
	return 0, false, nil
}
