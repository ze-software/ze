// Design: docs/architecture/le-tooling.md -- resident memory of a Linux job

//go:build !darwin

package job

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Ask for numeric fields only. Process arguments can hold credentials and
// a job with many children need not keep a copy of the entire process table.
func sampleMemory(pgid int) (uint64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,pgid=,rss=")
	output, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	total, err := readGroupMemory(output, pgid)
	if err != nil {
		cancel() // A refused row may have left ps blocked writing to its pipe.
	}
	if err := errors.Join(err, cmd.Wait()); err != nil {
		return 0, fmt.Errorf("read process memory with ps: %w", err)
	}
	return total, nil
}

func readGroupMemory(output io.Reader, pgid int) (uint64, error) {
	var total uint64
	scan := bufio.NewScanner(output)
	seen := false
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) != 3 {
			return 0, errors.New("expected pid, process group and RSS from ps")
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil {
			return 0, err
		}
		group, err := strconv.Atoi(fields[1])
		if err != nil {
			return 0, err
		}
		seen = true
		if pgid == 0 {
			if pid != os.Getpid() {
				continue
			}
		} else if group != pgid {
			continue
		}
		kib, err := strconv.ParseUint(fields[2], 10, 64)
		if err != nil {
			return 0, err
		}
		if kib > (math.MaxUint64-total)/1024 {
			return 0, errors.New("the process group's RSS overflows its byte counter")
		}
		total += kib * 1024
	}
	if err := scan.Err(); err != nil {
		return 0, err
	}
	if !seen {
		return 0, errors.New("ps returned no processes")
	}
	// The group can exit between the owner's liveness check and this scan.
	return total, nil
}
