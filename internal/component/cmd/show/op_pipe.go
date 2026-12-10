// Design: docs/architecture/api/commands.md -- command-owned keyed | limit and | first pipe filter helpers
// Related: show.go -- show event recent, show errors, and show warnings pipe filters
// Related: audit.go -- show audit | limit <key> <value> and | first <n>
// Related: reload_status.go -- show system reload | status, | history, | limit operation <id>, | first <n>

package show

import (
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	pipeOpLimit       = "limit"
	pipeOpFirst       = "first"
	pipeOpStatus      = "status"
	pipeOpSummary     = "summary"
	pipeOpRecursive   = "recursive"
	pipeOpHistory     = "history"
	limitKeyOperation = "operation"
	limitKeyPlugin    = "plugin"
	limitKeyProtocol  = "protocol"
	limitKeySubsystem = "subsystem"
	limitKeySource    = "source"
	limitKeyNamespace = "namespace"
	limitKeyAction    = "action"
	limitKeyActor     = "actor"
	limitKeySurface   = "surface"
	limitKeySince     = "since"
	limitKeyUntil     = "until"
	limitKeyMode      = "mode"
	limitKeyID        = "id"
	limitKeyName      = "name"
	keyOperationID    = "operation-id"
)

// extractLimitKeyValue returns the value of the one `| limit <key> <value>`
// operation naming key. The partition refuses a malformed chain typed at the
// CLI; an API caller can hand the handler operations directly, so a `| limit
// <key>` with no value or with more than one is refused here too, rather than
// dropped as though it were absent.
func extractLimitKeyValue(ops []command.PipeOperation, key, example string) (value string, present bool, refusal *plugin.Response) {
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) == 0 {
			continue
		}
		if !strings.EqualFold(op.Args[0], key) {
			continue
		}
		if len(op.Args) == 1 {
			return "", true, plugin.OperatorErrorResponse(opererr.New(
				"| limit "+key+" requires a value",
				"a non-empty value must follow | limit "+key,
				example,
			))
		}
		if len(op.Args) > 2 {
			return "", true, plugin.OperatorErrorResponse(opererr.New(
				"| limit "+key+" takes exactly one value",
				"only one value may follow | limit "+key+"; quote a value holding spaces",
				example,
			))
		}
	}
	values := command.PipeKeyValues(ops, pipeOpLimit, key)
	if len(values) == 0 {
		return "", false, nil
	}
	if len(values) > 1 {
		return "", true, plugin.OperatorErrorResponse(opererr.New(
			"duplicate | limit "+key+" pipe operation",
			"only one | limit "+key+" filter may be given on a command line",
			example,
		))
	}
	value = strings.TrimSpace(values[0])
	if value == "" {
		return "", true, plugin.OperatorErrorResponse(opererr.New(
			"| limit "+key+" requires a value",
			"a non-empty value must follow | limit "+key,
			example,
		))
	}
	return value, true, nil
}

func extractLimitOperationTarget(validated command.ValidatedArgs, example string) (opID string, present bool, refusal *plugin.Response) {
	return extractLimitKeyValue(validated.PipeOperations(), limitKeyOperation, example)
}

func extractFirstPipeCount(ops []command.PipeOperation, defaultVal, maxVal int, cmdLabel, example string) (limit int, refusal *plugin.Response) {
	limit = defaultVal
	present := false
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeOpFirst) {
			continue
		}
		if len(op.Args) != 1 {
			return 0, plugin.OperatorErrorResponse(opererr.New(
				cmdLabel+": | first requires a positive integer",
				"provide a positive integer after | first",
				example,
			))
		}
		raw := strings.TrimSpace(op.Args[0])
		n, err := strconv.Atoi(raw)
		if err != nil {
			return 0, plugin.OperatorErrorResponse(opererr.New(
				cmdLabel+": invalid | first count "+strconv.Quote(raw),
				"count must be a positive integer",
				example,
			))
		}
		if n < 1 {
			return 0, plugin.OperatorErrorResponse(opererr.New(
				cmdLabel+": | first count "+strconv.Itoa(n)+" is below 1",
				"count must be a positive integer",
				example,
			))
		}
		if maxVal > 0 {
			if n > maxVal {
				return 0, plugin.OperatorErrorResponse(opererr.New(
					cmdLabel+": | first count "+strconv.Itoa(n)+" exceeds "+strconv.Itoa(maxVal),
					"count must be between 1 and "+strconv.Itoa(maxVal),
					example,
				))
			}
		}
		if !present || n < limit {
			limit = n
		}
		present = true
	}
	return limit, nil
}
