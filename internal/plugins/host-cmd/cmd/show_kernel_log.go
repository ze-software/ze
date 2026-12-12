// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- kernel log display metadata and pipe contract
// Related: show_kernel_log_linux.go -- Linux /dev/kmsg reader
// Related: show_kernel_log_other.go -- non-Linux stub

package cmd

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
)

const (
	cmdShowKernelLog = "show system kernel-log"

	kernelLogPipeLimit    = "limit"
	kernelLogPipeFirst    = "first"
	kernelLogLimitKeyLvl  = "level"
	kernelLogRetiredCount = "count"

	// kernelLogLevelExample is the level a refusal's fix shows.
	kernelLogLevelExample = "err"

	// kindKernelLogLevel names the value kind of `| limit level`: a kernel
	// syslog level name or its priority number.
	kindKernelLogLevel = "kernel-log-level"

	// kernelLogLevelLenMax bounds a word judged as a kernel level: the longest
	// level name is far shorter, so a longer word is malformed, not unknown.
	kernelLogLevelLenMax = 64
)

// The fixes of the retired spellings of `show system kernel-log`. The fill
// form copies a level the kind accepted into `<level>`; the usage forms name
// what to type without copying the word, which the kind did not accept.
const (
	kernelLogRetiredLevelWhy   = "syslog level filtering moved to the limit pipe operator"
	kernelLogRetiredCountWhy   = "message count bounding moved to the first pipe operator"
	kernelLogFillLevel         = cmdShowKernelLog + " | " + kernelLogPipeLimit + " " + kernelLogLimitKeyLvl + " <level>"
	kernelLogUsageLevel        = cmdShowKernelLog + " | " + kernelLogPipeLimit + " " + kernelLogLimitKeyLvl + " <kernel-level>"
	kernelLogUsageCount        = cmdShowKernelLog + " | " + kernelLogPipeFirst + " <n>"
	kernelLogRetiredLevelTyped = kernelLogLimitKeyLvl + " <level>"
)

// kmsgLevelNames is the kernel's own syslog level vocabulary, indexed by the
// priority number a /dev/kmsg record carries, so the position is what Go
// holds and the pipe filter accepts. It is declared on every OS because the
// kernel-log-level kind, which the dispatcher judges in every process,
// enumerates it. TestKernelLogLevelsMatchTheModel holds the pipe registration,
// YANG absence, and the kind together (ai/rules/principles.md).
// enumeration: gated by TestKernelLogLevelsMatchTheModel
var kmsgLevelNames = [8]string{
	"emerg", "alert", "crit", "err", "warning", "notice", "info", "debug",
}

func registerKernelLogMetadata() {
	command.RegisterShape([]string{cmdShowKernelLog}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowKernelLog},
		command.ColumnOrder{kernelLogLimitKeyLvl, "sequence", "timestamp-us", "message", "level-num"},
		command.ColumnOrder{"count", "entries"},
	)
	command.RegisterAddressFields([]string{cmdShowKernelLog})
	command.RegisterValueKind(command.ValueKind{
		Name: kindKernelLogLevel, Check: checkKernelLogLevel,
		Noun: "kernel log level", Plural: "kernel log levels", Example: kernelLogLevelExample,
		Enumerate: func() []string { return slices.Clone(kmsgLevelNames[:]) },
	})
	command.RegisterPipeFilters([]string{cmdShowKernelLog},
		command.PipeFilter{
			Name:        kernelLogPipeLimit,
			Description: "Filter kernel log messages by maximum syslog level",
			Argument:    command.ArgText,
			Keys:        []string{kernelLogLimitKeyLvl},
			KeyKinds:    map[string]string{kernelLogLimitKeyLvl: kindKernelLogLevel},
		},
		command.PipeFilter{
			Name:        kernelLogPipeFirst,
			Description: "Return at most N newest kernel log messages (1-10000, default 50)",
			Argument:    command.ArgCount,
		},
	)
	// `show system kernel-log err` runs as `show system kernel-log | limit level err`.
	command.RegisterDefaultSelector([]string{cmdShowKernelLog}, command.SelectByKey(kernelLogLimitKeyLvl))
	// The retired path arguments `level <lvl>` and `count <n>`. A level the
	// kind accepts is filled into the fix; any other word, or none, gets the
	// usage fix. The count value is never copied: `| first` judges it.
	command.RegisterRetiredSpellings([]string{cmdShowKernelLog},
		command.RetiredSpelling{Pattern: kernelLogRetiredLevelTyped, Why: kernelLogRetiredLevelWhy, Replacement: kernelLogFillLevel},
		command.RetiredSpelling{Pattern: kernelLogLimitKeyLvl + " *", Why: kernelLogRetiredLevelWhy, Replacement: kernelLogUsageLevel},
		command.RetiredSpelling{Pattern: kernelLogLimitKeyLvl, Why: kernelLogRetiredLevelWhy, Replacement: kernelLogUsageLevel},
		command.RetiredSpelling{Pattern: kernelLogRetiredCount + " *", Why: kernelLogRetiredCountWhy, Replacement: kernelLogUsageCount},
		command.RetiredSpelling{Pattern: kernelLogRetiredCount, Why: kernelLogRetiredCountWhy, Replacement: kernelLogUsageCount},
	)
}

// kernelLogLevelIndex answers the priority index of a kernel level name, or
// of its priority number from 0 to 7, and false for any other word.
func kernelLogLevelIndex(level string) (int, bool) {
	for i, name := range kmsgLevelNames {
		if level == name {
			return i, true
		}
	}
	n, err := strconv.Atoi(level)
	if err != nil {
		return 0, false
	}
	if n < 0 {
		return 0, false
	}
	if n >= len(kmsgLevelNames) {
		return 0, false
	}
	return n, true
}

// checkKernelLogLevel accepts what the kernel-log level filter accepted before
// the kind (an exact level name, or its priority number 0..7), answered as the
// level name, so `| limit level 3` and `| limit level err` are one line.
func checkKernelLogLevel(value string) (string, command.ValueVerdict, string) {
	if index, known := kernelLogLevelIndex(value); known {
		return kmsgLevelNames[index], command.ValueAccepted, ""
	}
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > kernelLogLevelLenMax {
		return "", command.ValueMalformed, ""
	}
	if strings.ContainsFunc(value, unicode.IsSpace) {
		return "", command.ValueMalformed, ""
	}
	return "", command.ValueUnknown, ""
}
