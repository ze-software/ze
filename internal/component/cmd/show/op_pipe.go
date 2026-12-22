// Design: docs/architecture/api/commands.md -- command-owned keyed | limit and | first pipe filter helpers
// Related: show.go -- show event recent, show errors, and show warnings pipe filters
// Related: audit.go -- show audit | limit <key> <value> and | first <n>
// Related: reload_status.go -- show system reload | status, | history, | limit operation <id>, | first <n>

package show

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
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

// heldNamesShownMax bounds how many held names a refusal lists.
const heldNamesShownMax = 16

// unheldNameRefusal refuses the value of a `| limit <key>` key of the name
// kind that the command's owner does not hold, listing the names it holds, so
// an unknown name is never answered with no rows. held is the whole set the
// owner holds for key, never a filtered answer, so an empty conjunction of
// held names still answers. fold matches without regard to case, as the
// owner's filter does. It answers nil when held holds value.
func unheldNameRefusal(command, key, value string, held []string, fold bool) *plugin.Response {
	return unheldNameRefusalWithFix(command, key, value, held, held, fold)
}

// unheldNameRefusalWithFix is unheldNameRefusal for an owner that holds names a
// client chose without logging in. The fix, a command the operator pastes, is
// built from the names of fixable alone, and is the bare command when none can
// be typed. The refusal still lists every held name, quoted.
func unheldNameRefusalWithFix(command, key, value string, held, fixable []string, fold bool) *plugin.Response {
	names := make([]string, 0, len(held))
	for _, name := range held {
		if name == "" {
			continue
		}
		if name == value {
			return nil
		}
		if fold && strings.EqualFold(name, value) {
			return nil
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	var what, why, fix textbuf.Buffer
	// The typed value is echoed masked, as every echo of a line is: a
	// password hash typed as a name never reaches the refusal or a log line
	// that carries it.
	what.Str(command).Str(" holds no ").Str(key).Byte(' ').Quoted(redact.Command(value))
	fix.Str(command)
	if len(names) == 0 {
		why.Str(command).Str(" holds no ").Str(key).Str(" value now, so | limit ").Str(key).Str(" selects nothing")
		return plugin.OperatorErrorResponse(opererr.New(what.String(), why.String(), fix.String()))
	}
	why.Str("the ").Str(key).Str(" values it holds are ")
	for i, name := range names[:min(len(names), heldNamesShownMax)] {
		if i > 0 {
			why.Str(", ")
		}
		if isPlainText(name) {
			why.Str(configtext.QuoteCommandWord(name))
		} else {
			why.Quoted(name)
		}
	}
	if len(names) > heldNamesShownMax {
		why.Str(" and ").Int(int64(len(names) - heldNamesShownMax)).Str(" more")
	}
	if name, ok := firstFixable(names, fixable); ok {
		fix.Str(" | ").Str(pipeOpLimit).Byte(' ').Str(key).Byte(' ').Str(configtext.QuoteCommandWord(name))
	}
	return plugin.OperatorErrorResponse(opererr.New(what.String(), why.String(), fix.String()))
}

// firstFixable answers the first of the sorted names that is in fixable and can
// be typed at a prompt.
func firstFixable(names, fixable []string) (string, bool) {
	for _, name := range names {
		if !slices.Contains(fixable, name) {
			continue
		}
		if isPlainText(name) {
			return name, true
		}
	}
	return "", false
}

// isPlainText reports whether a terminal prints text as it is. A control
// character can move the cursor or change what the operator sees, and command
// quoting keeps it, so such a name is shown escaped and never put in a command.
func isPlainText(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	return !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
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
