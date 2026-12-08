// Design: docs/architecture/cli/command-namespacing.md -- call-site checks
//
// report.go holds what `le cli dispatch check` ANSWERS, apart from what produced
// it.
//
// The payload is an object rather than a slice, because the three counts are
// the point: a run that checked 1075 emitters and one that checked none both
// report zero findings, and only the counts tell them apart. One key holds
// rows, so the row operators act on the findings.

package clidispatch

import "github.com/ze-software/ze/internal/core/textbuf"

// The finding kinds a check can emit. They are what `| match dead` selects.
const (
	// KindDead is a command string the dispatcher refuses: ErrUnknownCommand,
	// or IncompleteCommandError for a prefix that names no whole command. The
	// migration deleted its key, or the call site stops before the target.
	KindDead = "dead"
	// KindUnverifiable is a computed command with no static prefix to check.
	// It fails as loudly as a dead one because an unread command is not proof
	// that the call site is valid.
	KindUnverifiable = "unverifiable"
	// KindUndeclaredSend is a plugin package call site invoking an engine
	// operation or CLI command prefix that the plugin's Registration.Sends
	// omits.
	KindUndeclaredSend = "undeclared-send"
)

// Finding is one emitter that does not resolve and one row of the answer.
type Finding struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Kind    string `json:"kind"`
	Emitter string `json:"emitter"`
	Command string `json:"command"`
	Detail  string `json:"detail,omitempty"`
}

// Report is the whole structured answer of one check.
type Report struct {
	SchemaVersion   int       `json:"schema-version"`
	CommandsKnown   int       `json:"commands-known"`
	EmittersChecked int       `json:"emitters-checked"`
	PassThrough     int       `json:"pass-through"`
	PluginsChecked  int       `json:"plugins-checked,omitempty"`
	ExamplesChecked int       `json:"examples-checked,omitempty"`
	Findings        []Finding `json:"findings"`
}

// Valid reports whether every emitter this run read resolves.
func (r Report) Valid() bool { return len(r.Findings) == 0 }

// Text renders the report for a person: the counts, then one two-line
// entry per finding, then the verdict. It ends in a newline.
func (r Report) Text() string {
	var tb textbuf.Buffer
	tb.Str("# Dispatch Command Call-Site Check\n\n")
	tb.Str("Registered commands: ").Int(int64(r.CommandsKnown)).Byte('\n')
	tb.Str("Emitters checked:    ").Int(int64(r.EmittersChecked)).Byte('\n')
	tb.Str("Pass-through (var):  ").Int(int64(r.PassThrough)).Byte('\n')
	if r.PluginsChecked > 0 {
		tb.Str("Plugins checked:     ").Int(int64(r.PluginsChecked)).Byte('\n')
	}
	if r.ExamplesChecked > 0 {
		tb.Str("Examples checked:    ").Int(int64(r.ExamplesChecked)).Byte('\n')
	}
	tb.Byte('\n')

	if len(r.Findings) == 0 {
		tb.Str("ci-dispatch check: OK\n")
		return tb.String()
	}

	dead, unverifiable, undeclared := 0, 0, 0
	for _, finding := range r.Findings {
		switch finding.Kind {
		case KindDead:
			dead++
		case KindUndeclaredSend:
			undeclared++
		default:
			unverifiable++
		}
	}
	for _, finding := range r.Findings {
		tb.Str(finding.File).Byte(':').Int(int64(finding.Line)).Str(": ").
			Str(finding.Kind).Str(": ").Str(finding.Emitter).Byte('(').Quoted(finding.Command).Byte(')').Byte('\n')
		tb.Str("    ").Str(finding.Detail).Byte('\n')
	}
	tb.Byte('\n')
	tb.Str("ci-dispatch check: FAIL (").Int(int64(dead)).
		Str(" dead, ").Int(int64(unverifiable)).Str(" unverifiable")
	if undeclared > 0 {
		tb.Str(", ").Int(int64(undeclared)).Str(" undeclared-send")
	}
	tb.Str(")\n")
	return tb.String()
}
