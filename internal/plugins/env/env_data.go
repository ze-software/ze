// Design: docs/architecture/api/commands.md — where a command is served
// Related: docs/architecture/api/commands.md — the operator model this serves
//
// env_data.go answers `show env list`, `show env get` and `show env registered`
// with structured data, so they reach the pipe layer.
//
// They used to print a tabwriter table and return an exit code. YANG declared a
// wire method for each and no daemon handler implemented one, so the published
// catalog said `global-pipes: true` and the daemon answered `unknown command`:
//
//	$ ze cli -c "show env list | json"
//	error: unknown command
//
// The root `ze env` command keeps its own printing: it is a developer tool with
// its own layout, and its `.ci` tests assert that layout.

package env

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// envRow is one environment variable as the CLI answers it.
type envRow struct {
	Key         string `json:"key"`
	Type        string `json:"type"`
	Default     string `json:"default,omitempty"`
	Current     string `json:"current,omitempty"`
	Description string `json:"description,omitempty"`
}

// envRows answers every registered variable, in key order.
func envRows(withCurrent bool) []envRow {
	entries := env.Entries()
	slices.SortFunc(entries, func(a, b env.EnvEntry) int {
		return strings.Compare(a.Key, b.Key)
	})
	rows := make([]envRow, 0, len(entries))
	for _, e := range entries {
		row := envRow{Key: e.Key, Type: e.Type, Default: e.Default, Description: e.Description}
		if withCurrent {
			row.Current = currentValue(e.Key)
		}
		rows = append(rows, row)
	}
	return rows
}

const (
	// keyVariables is the payload key each of the three answers carries its rows
	// under, so a caller parses one shape whichever command it ran.
	keyVariables  = "variables"
	cmdShowEnvGet = "show env get"
	pipeOpLimit   = "limit"
	limitKeyName  = "name"
	showEnvGetFix = "show env get | limit name <name>"
)

// dataList answers `show env list`. The rows carry their effective values,
// because a reader asking a machine for the list wants what is in force.
func dataList(command.ValidatedArgs) command.LocalAnswer {
	return command.LocalAnswer{Payload: map[string]any{keyVariables: envRows(true)}}
}

// dataRegistered answers `show env registered`: what the code declares, with no
// effective value, which is the difference between the two commands.
func dataRegistered(command.ValidatedArgs) command.LocalAnswer {
	return command.LocalAnswer{Payload: map[string]any{keyVariables: envRows(false)}}
}

// dataGet answers `show env get | limit name <name>` with the one variable, or
// refuses with an operator error. It answers the same row shape as the list,
// so a caller parses one thing.
//
// The row carries the value currentValue answers, so a secret is masked here,
// in the handler, and every route that runs it answers the same mask.
func dataGet(validated command.ValidatedArgs) command.LocalAnswer {
	if spare := validated.Tokens(); len(spare) > 0 {
		var what textbuf.Buffer
		what.Str(cmdShowEnvGet).Str(": unexpected argument ").Quoted(textbuf.Join(spare, " "))
		return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
			what.String(),
			"select an environment variable through the limit pipe filter, not a positional argument",
			showEnvGetFix,
		)))
	}
	ops := validated.PipeOperations()
	for _, op := range ops {
		if strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
			cmdShowEnvGet+": unknown pipe operation "+op.Name,
			"the command supports only | limit name <name>",
			showEnvGetFix,
		)))
	}
	names := command.PipeKeyValues(ops, pipeOpLimit, limitKeyName)
	if len(names) == 0 {
		return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
			cmdShowEnvGet+": an environment variable name is required",
			"show env get prints one registered variable; run show env list to list all registered names",
			showEnvGetFix,
		)))
	}
	key := names[0]
	for _, candidate := range names[1:] {
		if candidate != key {
			var what textbuf.Buffer
			what.Str(cmdShowEnvGet).Str(": conflicting variable names ").Str(key).Str(" and ").Str(candidate)
			return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
				what.String(),
				"show env get prints one registered environment variable",
				cmdShowEnvGet+" | "+pipeOpLimit+" "+limitKeyName+" "+candidate,
			)))
		}
	}
	for _, row := range envRows(true) {
		if row.Key == key {
			return command.LocalAnswer{Payload: map[string]any{keyVariables: []envRow{row}}}
		}
	}
	var what textbuf.Buffer
	what.Str("no environment variable named ").Str(key)
	return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
		what.String(),
		"Ze only inspects environment variables registered by its subsystems",
		"run show env list to see registered variable names",
	)))
}
