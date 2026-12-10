// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- kernel log display metadata and pipe contract
// Related: show_kernel_log_linux.go -- Linux /dev/kmsg reader
// Related: show_kernel_log_other.go -- non-Linux stub

package cmd

import (
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	cmdShowKernelLog = "show system kernel-log"

	kernelLogPipeLimit    = "limit"
	kernelLogPipeFirst    = "first"
	kernelLogLimitKeyLvl  = "level"
	kernelLogRetiredCount = "count"

	// kernelLogLevelExample is the level a refusal's fix shows.
	kernelLogLevelExample = "err"
)

func registerKernelLogMetadata() {
	command.RegisterShape([]string{cmdShowKernelLog}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowKernelLog},
		command.ColumnOrder{kernelLogLimitKeyLvl, "sequence", "timestamp-us", "message", "level-num"},
		command.ColumnOrder{"count", "entries"},
	)
	command.RegisterAddressFields([]string{cmdShowKernelLog})
	command.RegisterPipeFilters([]string{cmdShowKernelLog},
		command.PipeFilter{
			Name:        kernelLogPipeLimit,
			Description: "Filter kernel log messages by maximum syslog level",
			Argument:    command.ArgText,
			Keys:        []string{kernelLogLimitKeyLvl},
		},
		command.PipeFilter{
			Name:        kernelLogPipeFirst,
			Description: "Return at most N newest kernel log messages (1-10000, default 50)",
			Argument:    command.ArgCount,
		},
	)
}

// refuseKernelLogPositionalArgs refuses retired path arguments (`level <lvl>`,
// `count <n>`) or stray positional words on `show system kernel-log` with an
// actionable pipe replacement fix.
func refuseKernelLogPositionalArgs(args []string) *opererr.Error {
	if len(args) == 0 {
		return nil
	}
	first := strings.ToLower(strings.TrimSpace(args[0]))
	switch first {
	case kernelLogLimitKeyLvl:
		val := "<level>"
		if len(args) >= 2 && strings.TrimSpace(args[1]) != "" {
			val = strings.TrimSpace(args[1])
		}
		return opererr.New(
			"show system kernel-log level argument was retired",
			"syslog level filtering moved to the limit pipe operator",
			cmdShowKernelLog+" | "+kernelLogPipeLimit+" "+kernelLogLimitKeyLvl+" "+val,
		)
	case kernelLogRetiredCount:
		val := "<n>"
		if len(args) >= 2 && strings.TrimSpace(args[1]) != "" {
			val = strings.TrimSpace(args[1])
		}
		return opererr.New(
			"show system kernel-log count argument was retired",
			"message count bounding moved to the first pipe operator",
			cmdShowKernelLog+" | "+kernelLogPipeFirst+" "+val,
		)
	default:
		var problem textbuf.Buffer
		problem.Str("unexpected argument ").Quoted(first).Str(" on ").Str(cmdShowKernelLog)
		return opererr.New(
			problem.String(),
			"show system kernel-log accepts no positional arguments; filter with | limit level <level> and bound with | first <n>",
			cmdShowKernelLog+" | "+kernelLogPipeLimit+" "+kernelLogLimitKeyLvl+" warning | "+kernelLogPipeFirst+" 50",
		)
	}
}
