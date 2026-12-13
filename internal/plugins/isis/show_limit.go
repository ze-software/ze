// Design: docs/architecture/api/commands.md -- typed IS-IS identity selectors
// Related: register.go -- commandDecls and pipeDecls publish each default and key
// Related: show_views.go -- the engine applies selectors before building views

package isis

import (
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/isis/types"
)

const (
	colLSPID          = "lsp-id"
	colName           = "name"
	valueKindSystemID = "isis-system-id"
	valueKindLSPID    = "isis-lsp-id"
	exampleSystemID   = "0000.0000.0001"
	exampleLSPID      = exampleSystemID + ".00-00"
)

func registerIdentityKinds() {
	command.RegisterValueKind(command.ValueKind{
		Name:    valueKindSystemID,
		Check:   checkSystemID,
		Noun:    "IS-IS system ID",
		Plural:  "IS-IS system IDs",
		Example: exampleSystemID,
		Form:    "an IS-IS system ID has three groups of four hexadecimal digits separated by dots",
	})
	command.RegisterValueKind(command.ValueKind{
		Name:    valueKindLSPID,
		Check:   checkLSPID,
		Noun:    "IS-IS LSP ID",
		Plural:  "IS-IS LSP IDs",
		Example: exampleLSPID,
		Form:    "an LSP ID includes the system ID, pseudonode and fragment number, as in " + exampleLSPID,
	})
}

func checkSystemID(value string) (string, command.ValueVerdict, string) {
	if len(value) != len(exampleSystemID) {
		return "", command.ValueMalformed, ""
	}
	id, err := types.ParseSystemID(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	return id.String(), command.ValueAccepted, ""
}

func checkLSPID(value string) (string, command.ValueVerdict, string) {
	if len(value) != len(exampleLSPID) {
		return "", command.ValueMalformed, ""
	}
	id, err := types.ParseLSPID(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	return id.String(), command.ValueAccepted, ""
}

// identityLimit reads one canonical identity from the dispatcher. A malformed
// operation must never turn into an unrestricted query at the SDK boundary.
func identityLimit(cmd, key string, ops []command.PipeOperation) (string, error) {
	var value string
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return "", opererr.New(cmd+" received an invalid limit", "the limit requires "+key+" and its value", cmd)
		}
		if !strings.EqualFold(op.Args[0], key) {
			return "", opererr.New(cmd+" received an unknown limit key", "the only limit key is "+key, cmd)
		}
		if op.Args[1] == "" {
			return "", opererr.New(cmd+" received an empty limit", "the limit requires a value for "+key, cmd)
		}
		if value != "" {
			return "", opererr.New(cmd+" received more than one limit", "select one "+key+" at a time",
				cmd+" | limit "+key+" "+configtext.QuoteCommandWord(value))
		}
		value = op.Args[1]
	}
	return value, nil
}

// selectInterface uses the same sorted snapshot for selection and the list
// of names in a refusal, including interfaces that are passive.
func selectInterface(rows []any, name string) ([]any, error) {
	if name == "" {
		return rows, nil
	}
	const shownMax = 16
	var names [shownMax]string
	for i, raw := range rows {
		row, ok := raw.(interfaceRow)
		if !ok {
			return nil, opererr.New("cannot select an IS-IS interface",
				"the IS-IS plugin returned an invalid interface record", "ze doctor")
		}
		if row.Name == name {
			return rows[i : i+1], nil
		}
		if i < shownMax {
			names[i] = row.Name
		}
	}
	problem := "unknown IS-IS interface " + strconv.Quote(name)
	if len(rows) == 0 {
		return nil, opererr.New(problem, "IS-IS has no enabled interfaces", cmdShowInterface)
	}
	var list textbuf.Buffer
	list.Str("the IS-IS interfaces are ").Join(names[:min(len(rows), shownMax)], ", ")
	if rest := len(rows) - shownMax; rest > 0 {
		list.Str(", and ").Int(int64(rest)).Str(" more")
	}
	return nil, opererr.New(problem, list.String(),
		cmdShowInterface+" | limit name "+configtext.QuoteCommandWord(names[0]))
}
