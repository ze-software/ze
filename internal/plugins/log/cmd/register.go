// Design: docs/architecture/api/commands.md — log command registration

package cmd

import (
	"strings"
	"unicode"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/slogutil"
)

func init() {
	plugindispatch.RegisterRPCs(RPCs()...)
	// show log levels answers {levels: {subsystem: level}, descriptions: {subsystem: desc}, count};
	// show log recent answers {entries: [...], count}, one row per buffered entry.
	command.RegisterShape([]string{"show log levels"}, command.ShapeDoc)
	command.RegisterColumns([]string{"show log levels"}, command.ColumnOrder{"levels", fieldDescriptions, fieldCount})
	command.RegisterShape([]string{cmdShowLogRecent}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowLogRecent}, command.ColumnOrder{
		fieldTimestamp, fieldLevel, fieldComponent, fieldMessage, fieldOperationID, fieldAttributes,
	})
	command.RegisterPipeFilters(
		[]string{cmdShowLogRecent},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow recent log entries by level, component, plugin endpoint, operation ID, pending syslog state, or syslog target host",
			Argument:    command.ArgText,
			Keys:        logRecentLimitKeyNames,
			// component, operation, and host are names the local ring holds, and
			// handleLogRecent refuses one it does not hold. plugin is judged by
			// form because the running set is daemon state the CLI process,
			// which also judges the line, does not hold; InspectPlugin refuses
			// a well-formed name no process runs.
			KeyKinds: map[string]string{
				fieldLevel:        kindLogLevel,
				fieldComponent:    command.ValueKindName,
				limitKeyPlugin:    plugindispatch.ValueKindPluginName,
				limitKeyOperation: command.ValueKindName,
				limitKeyState:     kindLogState,
				limitKeyHost:      command.ValueKindName,
			},
		},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Limit returned log entries to the newest N",
			Argument:    command.ArgCount,
		},
	)
	// `show log recent 50` runs as `show log recent | first 50`.
	command.RegisterDefaultSelector([]string{cmdShowLogRecent}, command.SelectFirst())
	command.RegisterValueKind(command.ValueKind{
		Name: kindLogLevel, Check: checkLogLevel,
		Noun: "log level", Plural: "log levels", Example: "warn",
		Enumerate: slogutil.LevelNames,
	})
	command.RegisterValueKind(command.ValueKind{
		Name: kindLogState, Check: checkLogState,
		Noun: "log state", Plural: "log states", Example: logStatePending,
		Enumerate: func() []string { return []string{logStatePending} },
	})
}

// kindLogLevel names the value kind of `show log recent | limit level`: a
// word slogutil parses as a level, in any case.
const kindLogLevel = "log-level"

// kindLogState names the value kind of `show log recent | limit state`: pending.
const kindLogState = "log-state"

// logLevelLenMax bounds a word judged as a log level; the longest level word
// is far shorter, so a longer one is malformed rather than unknown.
const logLevelLenMax = 64

// checkLogLevel accepts what the log ring's level filter accepts
// (slogutil.ValidateLevel, any case), answered lower-case as LevelNames
// spells it.
func checkLogLevel(value string) (string, command.ValueVerdict, string) {
	if slogutil.ValidateLevel(value) {
		return strings.ToLower(value), command.ValueAccepted, ""
	}
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > logLevelLenMax {
		return "", command.ValueMalformed, ""
	}
	if strings.ContainsFunc(value, unicode.IsSpace) {
		return "", command.ValueMalformed, ""
	}
	return "", command.ValueUnknown, ""
}

// checkLogState accepts "pending" (any case) for `show log recent | limit state`.
func checkLogState(value string) (string, command.ValueVerdict, string) {
	if strings.EqualFold(value, logStatePending) {
		return logStatePending, command.ValueAccepted, ""
	}
	if value == "" {
		return "", command.ValueMalformed, ""
	}
	if len(value) > logLevelLenMax {
		return "", command.ValueMalformed, ""
	}
	if strings.ContainsFunc(value, unicode.IsSpace) {
		return "", command.ValueMalformed, ""
	}
	return "", command.ValueUnknown, ""
}
