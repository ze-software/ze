// Design: docs/architecture/le-tooling.md -- resident memory of a Linux job

//go:build !darwin

package job

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// The fields of /proc/<pid>/stat that follow the command name, counted from the
// process state (proc_pid_stat(5) numbers the state 3).
const (
	statGroup    = 5 - 3
	statResident = 24 - 3
)

// sampleMemory reads /proc itself. Starting ps for each sample needs a free core
// within a time limit, so a busy host stopped jobs that used little memory.
func sampleMemory(pgid int) (uint64, error) {
	total, err := readGroupMemory("/proc", pgid, os.Getpid())
	if err != nil {
		return 0, fmt.Errorf("read process memory from /proc: %w", err)
	}
	return total, nil
}

// readGroupMemory sums the resident bytes of process group pgid, or of the process
// self when pgid is zero. proc is the root of the process table.
func readGroupMemory(proc string, pgid, self int) (uint64, error) {
	directory, err := os.Open(proc) //nolint:gosec // reads /proc from caller-supplied proc root
	if err != nil {
		return 0, err
	}
	names, err := directory.Readdirnames(-1)
	if err := errors.Join(err, directory.Close()); err != nil {
		return 0, err
	}
	var total uint64
	seen := false
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue // Not a process: /proc also holds files such as meminfo.
		}
		stat, err := os.ReadFile(filepath.Join(proc, name, "stat")) //nolint:gosec // reads /proc/<pid>/stat from caller-supplied proc root
		if isProcessGone(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		group, resident, err := parseStat(stat)
		if err != nil {
			return 0, fmt.Errorf("pid %d: %w", pid, err)
		}
		seen = true
		if pgid == 0 {
			if pid != self {
				continue
			}
		} else if group != pgid {
			continue
		}
		if resident > math.MaxUint64-total {
			return 0, errors.New("the process group's resident size overflows its byte counter")
		}
		total += resident
	}
	if !seen {
		return 0, errors.New("the process table is empty")
	}
	// The group can exit between the owner's liveness check and this scan.
	return total, nil
}

// isProcessGone reports a process that exited after the directory was listed.
func isProcessGone(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH)
}

// parseStat answers the process group and the resident bytes of one stat line. The
// command name can hold spaces and parentheses, so the fields start after the last one.
func parseStat(stat []byte) (int, uint64, error) {
	_, after, found := bytes.CutLast(stat, []byte(")"))
	if !found {
		return 0, 0, errors.New("no command name in its stat line")
	}
	fields := bytes.Fields(after)
	if len(fields) <= statResident {
		return 0, 0, errors.New("its stat line ends before the resident size")
	}
	group, err := strconv.Atoi(string(fields[statGroup]))
	if err != nil {
		return 0, 0, fmt.Errorf("process group: %w", err)
	}
	pages, err := strconv.ParseUint(string(fields[statResident]), 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("resident size: %w", err)
	}
	size := uint64(os.Getpagesize()) //nolint:gosec // A page size is positive.
	if pages > math.MaxUint64/size {
		return 0, 0, errors.New("its resident size overflows a byte counter")
	}
	return group, pages * size, nil
}
