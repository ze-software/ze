// Design: docs/architecture/container/runtime.md -- the test store and its fixture image
// Related: hostcheck.go -- the table that names the kill-process and respawned modes

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The bounds of the waits of this file: a killed process ends at once, and
// a respawned plugin starts within the daemon's restart.
const (
	endWaitStep      = 100 * time.Millisecond
	endWaitSteps     = 30
	respawnWaitStep  = 200 * time.Millisecond
	respawnWaitSteps = 50
)

// procRoot is the directory where the kernel lists every process by its pid.
const procRoot = "/proc"

// processMatch is one process whose arguments hold the words a mode names.
type processMatch struct {
	pid  int
	args []string
}

// killProcess finds the one process whose arguments hold words, one after
// the other, kills it with SIGKILL, waits until it ended, and records its pid
// in the file record names, for respawned.
func killProcess(args []string) bool {
	record, words := args[0], args[1:]
	matches, err := matchingProcesses(words)
	if err != nil {
		return judge("the processes are listed", false, err.Error())
	}
	if !judge("one process runs "+strings.Join(words, " "), len(matches) == 1, describeMatches(matches)) {
		return false
	}
	pid := matches[0].pid
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		return judge("SIGKILL reaches pid "+strconv.Itoa(pid), false, err.Error())
	}
	if !awaitProcessEnd(pid) {
		return judge("pid "+strconv.Itoa(pid)+" ended after its SIGKILL", false, "still running")
	}
	if err := os.WriteFile(record, []byte(strconv.Itoa(pid)+"\n"), 0o644); err != nil { //nolint:gosec // cliio:allow containerprobe records the killed pid for a later step
		return judge("the killed pid is recorded in "+record, false, err.Error())
	}
	fmt.Println("probe: killed pid=" + strconv.Itoa(pid) + " running " + strings.Join(matches[0].args, " "))
	return true
}

// respawned waits, a bounded time, until exactly one process other than the
// one record names holds words, one after the other: the process started in
// place of the one killProcess killed.
func respawned(args []string) bool {
	record, words := args[0], args[1:]
	lines, err := readLines(record)
	if err != nil {
		return judge("the killed pid is read from "+record, false, err.Error())
	}
	if len(lines) == 0 {
		return judge("the killed pid is read from "+record, false, "an empty file")
	}
	old := lines[0]
	var seen string
	for range respawnWaitSteps {
		matches, err := matchingProcesses(words)
		if err != nil {
			return judge("the processes are listed", false, err.Error())
		}
		matches = slices.DeleteFunc(matches, func(match processMatch) bool { return strconv.Itoa(match.pid) == old })
		if len(matches) == 1 {
			fmt.Println("probe: respawned " + old + " -> " + strconv.Itoa(matches[0].pid))
			return true
		}
		seen = describeMatches(matches)
		time.Sleep(respawnWaitStep)
	}
	return judge("one process other than "+old+" runs "+strings.Join(words, " "), false, seen)
}

// matchingProcesses answers every process, the probe excepted, whose
// arguments hold words one after the other, and that is not answering a
// plugin declaration query: such a process starts nothing and ends at once.
// A process that ends while it is read is no match.
func matchingProcesses(words []string) ([]processMatch, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	self := os.Getpid()
	var matches []processMatch
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		if pid == self {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(procRoot, entry.Name(), "cmdline")) //nolint:gosec // a process the kernel lists
		if err != nil {
			continue
		}
		arguments := splitCmdline(raw)
		if !holdsRun(arguments, words) {
			continue
		}
		environ, err := os.ReadFile(filepath.Join(procRoot, entry.Name(), "environ")) //nolint:gosec // a process the kernel lists
		if err != nil {
			continue
		}
		if declaring(environ) {
			continue
		}
		matches = append(matches, processMatch{pid: pid, args: arguments})
	}
	return matches, nil
}

// splitCmdline answers the arguments of a /proc cmdline: NUL-terminated.
func splitCmdline(raw []byte) []string {
	trimmed := strings.TrimRight(string(raw), "\x00")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\x00")
}

// holdsRun says whether arguments hold words, one after the other.
func holdsRun(arguments, words []string) bool {
	if len(words) == 0 {
		return false
	}
	for start := 0; start+len(words) <= len(arguments); start++ {
		if slices.Equal(arguments[start:start+len(words)], words) {
			return true
		}
	}
	return false
}

// declaring says whether a /proc environ sets the plugin mode to declare,
// under any spelling of its key Ze accepts (ze.plugin.mode, ZE_PLUGIN_MODE).
func declaring(environ []byte) bool {
	for entry := range strings.SplitSeq(string(environ), "\x00") {
		key, value, found := strings.Cut(entry, "=")
		if !found {
			continue
		}
		if strings.ReplaceAll(strings.ToLower(key), "_", ".") == "ze.plugin.mode" && value == "declare" {
			return true
		}
	}
	return false
}

// describeMatches says which processes matched, for a failure line.
func describeMatches(matches []processMatch) string {
	if len(matches) == 0 {
		return "none"
	}
	described := make([]string, 0, len(matches))
	for _, match := range matches {
		described = append(described, strconv.Itoa(match.pid)+": "+strings.Join(match.args, " "))
	}
	return strings.Join(described, "; ")
}

// awaitProcessEnd waits, a bounded time, until pid is gone or a zombie.
func awaitProcessEnd(pid int) bool {
	stat := filepath.Join(procRoot, strconv.Itoa(pid), "stat")
	for range endWaitSteps {
		data, err := os.ReadFile(stat) //nolint:gosec // the process this probe killed
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err == nil && processState(string(data)) == "Z" {
			return true
		}
		time.Sleep(endWaitStep)
	}
	return false
}

// processState answers the state field of a /proc stat line, the first field
// after the command name, which closes with the last parenthesis.
func processState(stat string) string {
	_, afterName, closed := strings.CutLast(stat, ")")
	// refuse-by-default: guards awaitProcessEnd -- a line with no closing parenthesis names no state, and "" is never "Z", so the wait runs on to its bound
	if !closed {
		return ""
	}
	fields := strings.Fields(afterName)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}
