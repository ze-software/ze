// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- kernel log reader from /dev/kmsg (dmesg replacement)

//go:build linux

package cmd

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultKernelLogCount = 50
	maxKernelLogCount     = 10000
	// kmsgRecordMax bounds one /dev/kmsg record. Each read returns exactly one
	// record, and a buffer shorter than the record makes the kernel return
	// EINVAL, so this must stay at or above the kernel's own record ceiling
	// (CONSOLE_EXT_LOG_MAX, 8192).
	kmsgRecordMax = 8192
)

// kmsgLevelNames is the kernel's own syslog level vocabulary, indexed by the
// priority number a /dev/kmsg record carries, so the position is what Go
// holds and the pipe filter accepts. TestKernelLogLevelsMatchTheModel holds
// the pipe registration, YANG absence, and parseLevelArg together
// (ai/rules/principles.md).
// enumeration: gated by TestKernelLogLevelsMatchTheModel
var kmsgLevelNames = [8]string{
	"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug",
}

func registerShowKernelLog() {
	registerKernelLogMetadata()
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-host:show-system-kernel-log", Handler: handleShowSystemKernelLog},
	)
}

func handleShowSystemKernelLog(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if refusal := refuseKernelLogPositionalArgs(validated.Tokens()); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	count, maxLevel, refusal := parseKernelLogPipeOps(validated.PipeOperations())
	if refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}

	entries, err := readKmsg(count, maxLevel)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error in Response
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			"entries": entries,
			"count":   len(entries),
		},
	}, nil
}

// parseKernelLogPipeOps reads `| first <n>` and `| limit level <lvl>` out of
// the declared pipe operations. A chain with no `| first` keeps the default
// count, and the smallest of several counts wins. A count that is missing, not
// a number, or outside 1..maxKernelLogCount is refused, and so is a level the
// kernel does not define, a `| limit` with other than one key and one value,
// and a `| limit` key other than level: answering a typo with the default count, or with
// every level, would show output the operator did not ask for. Split out of
// the handler so the checks are reachable from a test on every host: the
// handler itself cannot run without /dev/kmsg.
func parseKernelLogPipeOps(ops []command.PipeOperation) (count, maxLevel int, refusal *opererr.Error) {
	count = defaultKernelLogCount
	maxLevel = len(kmsgLevelNames) - 1
	countSet := false

	for _, op := range ops {
		switch strings.ToLower(op.Name) {
		case kernelLogPipeFirst:
			n, firstRefusal := parseFirstArg(op.Args)
			if firstRefusal != nil {
				return 0, 0, firstRefusal
			}
			if !countSet || n < count {
				count = n
				countSet = true
			}
		case kernelLogPipeLimit:
			// The dispatcher's keyed-argument check refuses these first today;
			// this command refuses them itself so its answer never depends on
			// that earlier guard staying in place.
			if len(op.Args) != 2 {
				return 0, 0, kernelLogLimitRefusal("| limit on " + cmdShowKernelLog + " needs one key and one value")
			}
			if !strings.EqualFold(op.Args[0], kernelLogLimitKeyLvl) {
				var problem textbuf.Buffer
				problem.Str("unknown | limit key ").Quoted(op.Args[0]).Str(" for ").Str(cmdShowKernelLog)
				return 0, 0, kernelLogLimitRefusal(problem.String())
			}
			level, levelRefusal := parseLevelArg(op.Args[1])
			if levelRefusal != nil {
				return 0, 0, levelRefusal
			}
			maxLevel = level
		}
	}
	return count, maxLevel, nil
}

// parseFirstArg reads the message count of one `| first <n>` operation. The
// count MUST be one whole number from 1 to maxKernelLogCount: anything else is
// refused, never replaced by the default, because the default would answer
// with a number of messages the operator did not ask for.
func parseFirstArg(args []string) (int, *opererr.Error) {
	if len(args) != 1 {
		return 0, kernelLogFirstRefusal("| first on " + cmdShowKernelLog + " needs one message count")
	}
	n, err := strconv.Atoi(strings.TrimSpace(args[0]))
	if err != nil {
		return 0, invalidKernelLogFirst(args[0])
	}
	if n < 1 {
		return 0, invalidKernelLogFirst(args[0])
	}
	if n > maxKernelLogCount {
		return 0, invalidKernelLogFirst(args[0])
	}
	return n, nil
}

// invalidKernelLogFirst refuses a `| first` count that is not a number from 1
// to maxKernelLogCount, naming the value typed.
func invalidKernelLogFirst(typed string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("invalid message count ").Quoted(typed).Str(" for | first")
	return kernelLogFirstRefusal(problem.String())
}

// kernelLogFirstRefusal builds the `| first` refusal: the accepted range is
// the why, and the default count is the fix.
func kernelLogFirstRefusal(problem string) *opererr.Error {
	var why textbuf.Buffer
	why.Str("the message count is a whole number from 1 to ").Int(maxKernelLogCount)
	var fix textbuf.Buffer
	fix.Str(cmdShowKernelLog).Str(" | ").Str(kernelLogPipeFirst).Byte(' ').Int(defaultKernelLogCount)
	return opererr.New(problem, why.String(), fix.String())
}

// kernelLogLimitRefusal builds the refusal of a `| limit` this command cannot
// read: level is its only key, and a level name is the fix.
func kernelLogLimitRefusal(problem string) *opererr.Error {
	var why textbuf.Buffer
	why.Str(cmdShowKernelLog).Str(" narrows only by ").Str(kernelLogLimitKeyLvl).
		Str(", which takes one kernel level name or priority number")
	return opererr.New(problem, why.String(),
		cmdShowKernelLog+" | "+kernelLogPipeLimit+" "+kernelLogLimitKeyLvl+" "+kernelLogLevelExample)
}

// parseLevelArg maps a kernel level name, or its priority number, to the
// priority index kmsgLevelNames holds. Any other word or number is refused,
// and the refusal lists the names from that table, so the accepted words are
// declared once.
func parseLevelArg(s string) (int, *opererr.Error) {
	for i, name := range kmsgLevelNames {
		if s == name {
			return i, nil
		}
	}
	n, err := strconv.Atoi(s)
	if err == nil && n >= 0 && n < len(kmsgLevelNames) {
		return n, nil
	}
	var problem textbuf.Buffer
	problem.Str("unknown kernel log level ").Quoted(s)
	var why textbuf.Buffer
	why.Str("the level is one of ").Str(strings.Join(kmsgLevelNames[:], ", ")).
		Str(", or its priority number from 0 to ").Int(int64(len(kmsgLevelNames) - 1))
	return 0, opererr.New(
		problem.String(),
		why.String(),
		cmdShowKernelLog+" | "+kernelLogPipeLimit+" "+kernelLogLimitKeyLvl+" "+kernelLogLevelExample,
	)
}

// readKmsg drains the kernel ring buffer and returns the newest count entries
// at or below maxLevel.
//
// It reads the descriptor with RAW syscalls, deliberately not os.OpenFile plus
// (*os.File).Read. On Linux os.OpenFile registers every descriptor it hands back
// with the runtime netpoller (os/file_unix.go newFile: `pollable := kind ==
// kindOpenFile || ...`; the "not pollable" carve-out below that line covers only
// the BSDs), and for a pollable descriptor EAGAIN is not returned to the caller
// -- the runtime parks the goroutine until the fd is readable again. /dev/kmsg
// becomes readable again only when the kernel logs a NEW message, so the EAGAIN
// exit below was unreachable: once the ring buffer was drained this function
// blocked, the ze-host:show-system-kernel-log RPC never returned, and `show system
// kernel-log` hung the daemon until its caller timed out.
//
// That went unseen because the open itself fails EPERM on any host with
// kernel.dmesg_restrict=1 and no CAP_SYSLOG, which is every unprivileged host:
// the handler returned a clean StatusError long before it could hang, so the
// hang only appears once the process HAS the capability. Reading the descriptor
// directly keeps EAGAIN observable, which is the entire premise of opening with
// O_NONBLOCK.
func readKmsg(count, maxLevel int) ([]map[string]any, error) {
	fd, err := syscall.Open("/dev/kmsg", syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, kmsgOpenError(err)
	}
	defer syscall.Close(fd) //nolint:errcheck // diagnostic read-only fd, close error not actionable

	return drainKmsg(fd, count, maxLevel), nil
}

// kmsgDeniedPrefix opens every response produced when the kernel refuses the
// read. Exported-in-spirit as a stable needle: the `show system kernel-log`
// functional test asserts on it to tell "this host will not serve the ring
// buffer" apart from "ze is broken", which a bare errno cannot express.
const kmsgDeniedPrefix = "kernel log unavailable"

// kmsgOpenError turns a failed /dev/kmsg open into a message an operator can act
// on. EPERM/EACCES here is not a defect, it is a host policy: the device node is
// world-readable on a stock kernel, but a reader without CAP_SYSLOG is refused
// while kernel.dmesg_restrict is 1 (the default on Debian/Ubuntu, and on the
// GitHub runners). "open /dev/kmsg: operation not permitted" states the syscall
// and hides both remedies, which is the failure ai/rules/cli.md is
// about; every other errno keeps its bare form because there is no remedy to
// name.
func kmsgOpenError(err error) error {
	pathErr := &os.PathError{Op: "open", Path: "/dev/kmsg", Err: err}
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		return fmt.Errorf("%s: %w -- reading the kernel ring buffer needs CAP_SYSLOG, or kernel.dmesg_restrict=0", kmsgDeniedPrefix, pathErr)
	}
	return pathErr
}

// drainKmsg reads every currently queued record from fd and returns the newest
// count of them at or below maxLevel. Separate from readKmsg so a test can drive
// both loop exits (drained-then-EAGAIN, and end-of-file) over a pipe on a host
// where /dev/kmsg cannot be opened.
func drainKmsg(fd, count, maxLevel int) []map[string]any {
	var entries []map[string]any
	buf := make([]byte, kmsgRecordMax)
	for {
		n, readErr := syscall.Read(fd, buf)
		if readErr != nil {
			// EINTR is not a failure: a raw syscall sees the runtime's own
			// preemption signals, which (*os.File).Read used to absorb.
			if errors.Is(readErr, syscall.EINTR) {
				continue
			}
			// EAGAIN is the documented end of the ring buffer for a
			// non-blocking reader. Any other error ends the scan with what was
			// already collected rather than failing a diagnostic command.
			break
		}
		if n == 0 {
			// A raw read reports end-of-file as (0, nil), where
			// (*os.File).Read reported io.EOF. Without this the loop spins.
			break
		}
		entry := parseKmsgLine(string(buf[:n]))
		if entry != nil {
			level, _ := entry["level-num"].(int)
			if level <= maxLevel {
				entries = append(entries, entry)
			}
		}
	}

	if len(entries) > count {
		entries = entries[len(entries)-count:]
	}
	return entries
}

func isEAGAIN(err error) bool {
	return errors.Is(err, syscall.EAGAIN)
}

func parseKmsgLine(line string) map[string]any {
	line = strings.TrimSpace(line)
	if line == "" {
		return nil
	}

	before, after, ok := strings.Cut(line, ";")
	if !ok {
		return nil
	}
	prefix := before
	message := after

	parts := strings.SplitN(prefix, ",", 4)
	if len(parts) < 3 {
		return nil
	}

	level, _ := strconv.Atoi(parts[0])
	seq, _ := strconv.ParseUint(parts[1], 10, 64)
	timestampUS, _ := strconv.ParseUint(parts[2], 10, 64)

	levelName := "unknown"
	if level >= 0 && level < len(kmsgLevelNames) {
		levelName = kmsgLevelNames[level]
	}

	return map[string]any{
		"level":        levelName,
		"level-num":    level,
		"sequence":     seq,
		"timestamp-us": timestampUS,
		"message":      strings.TrimSpace(message),
	}
}
