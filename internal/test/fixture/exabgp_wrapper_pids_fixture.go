// Design: docs/functional-tests.md -- compiled fixtures a .ci drives
// Related: register_exabgp_wrapper_pids.go -- the registration of this check
// Related: exabgp_script_fixture.go -- appendParentPID, which writes the file

package fixture

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	wrapperPIDsUsage       = "usage: exabgp/wrapper-pids two-distinct|exactly-one <file>"
	wrapperPIDsTwoDistinct = "two-distinct"
	wrapperPIDsExactlyOne  = "exactly-one"
)

// wrapperPIDsDriver implements `le test fixture exabgp/wrapper-pids`. The file
// holds one line for each start of a script, the pid of the wrapper that started
// it (`ppid into <file>` of exabgp/script). It is read once.
func wrapperPIDsDriver(_ context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(wrapperPIDsUsage)
	}
	lines, err := readExaBGPLines(args[1])
	if err != nil {
		return err
	}
	pids, err := parseWrapperPIDs(lines)
	if err != nil {
		return fmt.Errorf("%s: %w", args[1], err)
	}
	if err := judgeWrapperPIDs(args[0], pids); err != nil {
		return fmt.Errorf("%s: %w", args[1], err)
	}
	var tb textbuf.Buffer
	if args[0] == wrapperPIDsTwoDistinct {
		tb.Str("OK: wrapper respawned with new PID (").Int(int64(pids[0])).Str(" -> ").Int(int64(pids[1])).Str(")\n")
	} else {
		tb.Str("OK: respawn false kept single wrapper PID (").Int(int64(pids[0])).Str(") with no restart\n")
	}
	return tb.StdOut()
}

// parseWrapperPIDs reads every line that is not blank. A pid of 1 is a wrapper
// that ended before its script looked, which names no wrapper.
func parseWrapperPIDs(lines []string) ([]int, error) {
	var pids []int
	for _, line := range lines {
		text := strings.TrimSpace(line)
		if text == "" {
			continue
		}
		pid, err := strconv.Atoi(text)
		if err != nil {
			return nil, fmt.Errorf("the pid: %w", err)
		}
		if pid < 2 {
			return nil, fmt.Errorf("pid %d is no wrapper", pid)
		}
		pids = append(pids, pid)
	}
	return pids, nil
}

func judgeWrapperPIDs(mode string, pids []int) error {
	switch mode {
	case wrapperPIDsTwoDistinct:
		if len(pids) != 2 {
			return fmt.Errorf("want two starts of the wrapper, got %d: %v", len(pids), pids)
		}
		if pids[0] == pids[1] {
			return fmt.Errorf("the wrapper kept pid %d across its script's exit", pids[0])
		}
		return nil
	case wrapperPIDsExactlyOne:
		if len(pids) != 1 {
			return fmt.Errorf("want one start of the wrapper, got %d: %v", len(pids), pids)
		}
		return nil
	default: // the word comes from the .ci
		return fmt.Errorf("unknown mode %q; %s", mode, wrapperPIDsUsage)
	}
}
