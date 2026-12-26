// Design: docs/architecture/container/runtime.md -- show container log command and buffer reader
// Related: output.go -- bounded per-container output buffer
// Related: register_stream.go -- monitor container log forwards to this command
// Related: state_view.go -- | limit name extraction and unknown-container refusal

package container

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The log command path, wire method, answer key, and bounds matching
// yang/ze-container-cmd.yang and spec-container-4-operator-surface.md Table C-1.
const (
	cmdShowLog      = "show container log"
	wireShowLog     = "ze-container:show-log"
	keyRows         = "rows"
	leafLines       = "lines"
	leafAfter       = "after"
	logLinesDefault = 100
	logLinesMin     = 1
	logLinesMax     = 10000
)

// LogRow is one row of show container log and monitor container log.
type LogRow struct {
	Name     string    `json:"name"`
	Sequence uint64    `json:"sequence"`
	Time     time.Time `json:"time"`
	Stream   string    `json:"stream"`
	Line     string    `json:"line"`
}

// logCommandDecl is the Stage 1 declaration for show container log.
func logCommandDecl() sdk.CommandDecl {
	return sdk.CommandDecl{
		Name:            cmdShowLog,
		Shape:           shapeTable,
		Columns:         []string{"name", "sequence", "time", "stream", "line"},
		DefaultSelector: leafName,
	}
}

// logCommandRPC is the proxy registration for show container log.
func logCommandRPC() plugindispatch.RPCRegistration {
	return plugindispatch.RPCRegistration{
		WireMethod:    wireShowLog,
		Handler:       forwardLog,
		PluginCommand: cmdShowLog,
	}
}

// forwardLog forwards optional lines and after leaves plus pipe operations
// (including | limit name <name>) to the plugin process.
func forwardLog(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	var args []string
	if value, found := validated.Value(leafLines); found {
		args = append(args, leafLines, value)
	}
	if value, found := validated.Value(leafAfter); found {
		args = append(args, leafAfter, value)
	}
	return forwardArgs(ctx, cmdShowLog, args)
}

// answerContainerLog reads rows from one configured container's bounded
// in-memory output buffer, or merges the newest rows across all configured
// containers (skipping log none) when no | limit name filter is given.
func answerContainerLog(sup *supervisor, args []string, pipe []sdk.PipeOperation) (string, any, error) {
	name, present, refusal := extractSingleLimitName(cmdShowLog, pipe)
	if refusal != nil {
		return rpc.StatusError, nil, refusal
	}
	lines, afterSeq, hasAfter, err := parseLogArgs(name, args)
	if err != nil {
		return rpc.StatusError, nil, err
	}
	if !present {
		if hasAfter {
			return rpc.StatusError, nil, opererr.New(
				cmdShowLog+": after requires a container name",
				"sequence numbers are per container, so after cannot span multiple containers",
				command.LimitFix(cmdShowLog, leafName),
			)
		}
		return answerAllContainerLogs(sup, lines)
	}
	inst, configured := sup.instance(name)
	if !configured {
		return rpc.StatusError, nil, unknownContainerError(name, sup.configuredNames())
	}
	if inst.log == logModeNone {
		return rpc.StatusError, nil, opererr.New(
			"container "+name+" keeps no output: its log setting is none",
			"nothing was kept to show",
			setInstanceStatement(name, leafLog, logDefaultWord),
		)
	}

	buf := sup.outputs.of(name)
	var rawRows []outputRow
	if hasAfter {
		rawRows = buf.after(afterSeq).rows
		if len(rawRows) > lines {
			rawRows = rawRows[:lines]
		}
	} else {
		rawRows = buf.newest(lines)
	}

	rows := make([]LogRow, 0, len(rawRows))
	for _, r := range rawRows {
		rows = append(rows, LogRow{
			Name:     name,
			Sequence: r.sequence,
			Time:     r.time,
			Stream:   r.stream.String(),
			Line:     r.line,
		})
	}
	return rpc.StatusDone, map[string]any{keyRows: rows}, nil
}

// answerAllContainerLogs merges the newest rows across every configured
// container whose log mode retains output, ordered oldest first.
func answerAllContainerLogs(sup *supervisor, lines int) (string, any, error) {
	rows := make([]LogRow, 0)
	for _, cName := range sup.configuredNames() {
		inst, ok := sup.instance(cName)
		if !ok {
			continue
		}
		if inst.log == logModeNone {
			continue
		}
		for _, r := range sup.outputs.of(cName).newest(lines) {
			rows = append(rows, LogRow{
				Name:     cName,
				Sequence: r.sequence,
				Time:     r.time,
				Stream:   r.stream.String(),
				Line:     r.line,
			})
		}
	}
	slices.SortFunc(rows, compareLogRows)
	if len(rows) > lines {
		rows = rows[len(rows)-lines:]
	}
	return rpc.StatusDone, map[string]any{keyRows: rows}, nil
}

func compareLogRows(a, b LogRow) int {
	if c := a.Time.Compare(b.Time); c != 0 {
		return c
	}
	if c := cmp.Compare(a.Name, b.Name); c != 0 {
		return c
	}
	return cmp.Compare(a.Sequence, b.Sequence)
}

// parseLogArgs reads optional `lines <n>` and `after <seq>` keyword pairs.
func parseLogArgs(name string, args []string) (lines int, afterSeq uint64, hasAfter bool, err error) {
	lines = logLinesDefault
	if len(args)%2 != 0 {
		return 0, 0, false, opererr.New(
			cmdShowLog+" received an incomplete argument pair",
			"lines and after each require a numeric value after their keyword",
			command.LimitFix(cmdShowLog, leafName),
		)
	}
	for i := 0; i < len(args); i += 2 {
		key := args[i]
		val := args[i+1]
		switch key {
		case leafLines:
			parsed, parseErr := strconv.Atoi(val)
			if parseErr != nil {
				return 0, 0, false, refuseLogLines(val)
			}
			if parsed < logLinesMin {
				return 0, 0, false, refuseLogLines(val)
			}
			if parsed > logLinesMax {
				return 0, 0, false, refuseLogLines(val)
			}
			lines = parsed
		case leafAfter:
			parsed, parseErr := strconv.ParseUint(val, 10, 64)
			if parseErr != nil {
				fixName := name
				if fixName == "" {
					fixName = "NAME"
				}
				return 0, 0, false, opererr.New(
					"show container log: after value "+val+" is not a sequence number",
					"after expects an unsigned integer cursor from a previous row's sequence field",
					"ze show container log | limit name "+fixName,
				)
			}
			afterSeq = parsed
			hasAfter = true
		default:
			return 0, 0, false, opererr.New(
				"show container log: unknown argument "+key,
				"only lines and after are accepted",
				command.LimitFix(cmdShowLog, leafName),
			)
		}
	}
	return lines, afterSeq, hasAfter, nil
}

func refuseLogLines(val string) *opererr.Error {
	return opererr.New(
		"show container log: lines "+val+" must be between 1 and 10000",
		"the log buffer query is bounded to between 1 and 10000 rows per call",
		"ze show container log lines 100 | limit name NAME",
	)
}
