// Design: docs/architecture/api/commands.md — log command registration

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func init() {
	pluginserver.RegisterRPCs(RPCs()...)
	// show log levels answers {levels: {subsystem: level}, count}; show log
	// recent answers {entries: [...], count}, one row per buffered entry.
	command.RegisterShape([]string{"show log levels"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show log levels"}, command.ColumnOrder{"levels", fieldCount})
	command.RegisterShape([]string{cmdShowLogRecent}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowLogRecent}, command.ColumnOrder{
		fieldTimestamp, fieldLevel, fieldComponent, fieldMessage, fieldOperationID, fieldAttributes,
	})
	command.RegisterPipeFilters(
		[]string{cmdShowLogRecent},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow recent log entries by level, component, plugin endpoint (its own process log), or operation ID",
			Argument:    command.ArgText,
			Keys:        logRecentLimitKeyNames,
		},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Limit returned log entries to the newest N",
			Argument:    command.ArgCount,
		},
	)
}
