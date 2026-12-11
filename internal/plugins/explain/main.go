// Design: docs/features/ai-first.md — show diagnostic command
// Overview: register.go — command registration
//
// `show diagnostic` is a local-data command: Run answers the explanation as a
// value and writes nothing, so every route that calls it decides where the
// answer and the refusal go (docs/architecture/api/commands.md, "Local-data
// commands"). The text an operator reads is the drawing registered for the
// answer's envelope key, identical to what the command printed before.

package explain

import (
	"bytes"
	"encoding/json"
	"os"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/helpfmt"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// keyDiagnostic is the envelope key of the answer, the key its drawing is
// registered under.
const keyDiagnostic = "diagnostic"

// cmdShowDiagnostic is the command path the handler is registered under and
// its refusals name.
const cmdShowDiagnostic = "show diagnostic"

// answer is the explanation of one diagnostic code. Every route renders it
// through the pipe layer: `ze show diagnostic <code> '|' json` prints it as
// JSON, under its envelope key, and the text drawing is drawText.
type answer struct {
	Diagnostic diagnostic.ExplainResult `json:"diagnostic"`
}

// Run answers the show diagnostic command.
func Run(validated command.ValidatedArgs) command.LocalAnswer {
	args := validated.Tokens()
	if len(args) == 0 {
		return command.LocalRefusal(1, usage())
	}

	var codes []string

	for _, arg := range args {
		switch arg {
		case "help", "-h", "--help":
			return command.LocalRefusal(0, usage())
		default:
			codes = append(codes, arg)
		}
	}

	// The command declares no flag, so a flag-shaped word is refused by name
	// rather than read as a code: the retired `--json` with the fix
	// `show diagnostic | json`.
	if refusal := command.RefuseUndeclaredFlags(cmdShowDiagnostic, codes); refusal != nil {
		return command.LocalRefusal(1, command.LocalErrorLine(refusal))
	}

	if len(codes) == 0 {
		return command.LocalRefusal(1, "error: missing diagnostic code\n"+usage())
	}
	if len(codes) > 1 {
		var tb textbuf.Buffer
		return command.LocalRefusal(1, tb.Str("error: expected one diagnostic code, got ").Int(int64(len(codes))).Byte('\n').String())
	}
	code := codes[0]

	meta := diagnostic.Lookup(code)
	if meta == nil {
		var why textbuf.Buffer
		why.Str("If this code belongs to an optional feature, that feature is not in this build.")
		if all := diagnostic.AllCodes(); len(all) > 0 {
			why.Str("\nvalid codes: ").Join(all, ", ")
		}
		return command.LocalRefusal(1, command.LocalErrorLine(opererr.New(
			"unknown diagnostic code: "+code,
			why.String(),
			"ze show diagnostic config-parse",
		)))
	}

	return command.LocalAnswer{Payload: answer{
		Diagnostic: diagnostic.ExplainResult{
			Code:         meta.Code,
			Title:        meta.Title,
			Description:  meta.Description,
			Examples:     meta.Examples,
			RelatedCodes: meta.RelatedCodes,
		},
	}}
}

// drawText draws an explanation as the text the command printed: the code and
// title, the description, then the examples and related codes when present.
func drawText(raw json.RawMessage) (string, error) {
	var meta diagnostic.ExplainResult
	if err := json.Unmarshal(raw, &meta); err != nil {
		return "", err
	}
	var b textbuf.Buffer
	b.Str(meta.Code).Str(": ").Str(meta.Title).Byte('\n').Byte('\n')
	b.Str(meta.Description).Byte('\n')

	if len(meta.Examples) > 0 {
		b.Byte('\n').Str("Examples:\n")
		for _, ex := range meta.Examples {
			b.Str("  ").Str(ex).Byte('\n')
		}
	}
	if len(meta.RelatedCodes) > 0 {
		b.Byte('\n').Str("Related: ").Join(meta.RelatedCodes, ", ").Byte('\n')
	}
	return b.String(), nil
}

// usage answers the help page, colored when stderr, where the local route
// prints it, is a terminal.
func usage() string {
	p := helpfmt.Page{
		Command:   "ze show diagnostic",
		ShortHelp: "Explain a diagnostic code emitted by ze config validate",
		Usage:     []string{"ze show diagnostic <diagnostic-code> [| json]"},
		Sections: []helpfmt.HelpSection{
			{Title: "Options", Entries: []helpfmt.HelpEntry{
				{Name: "| json", Desc: "Print the explanation as JSON, typed after the code (quote the pipe in a shell: '|' json)"},
			}},
		},
		Examples: []string{
			"ze show diagnostic config-parse",
			"ze show diagnostic config-yang-type '|' json",
		},
	}
	var help bytes.Buffer
	p.WriteTo(&help, slogutil.UseColor(os.Stderr))
	return help.String()
}
