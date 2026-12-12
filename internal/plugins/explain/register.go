// Design: docs/features/ai-first.md — show diagnostic command registration

package explain

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
)

// cmdShowDiagnostic is the command path the handler is registered under. It is
// declared here, beside the registration, so the yang contract reads the path
// from this file's source.
const cmdShowDiagnostic = "show diagnostic"

func init() {
	// The command answers DATA, so its answer reaches the pipe layer; the
	// drawing gives the text route the explanation as it was always printed.
	command.MustRegisterTextRenderer(keyDiagnostic, drawText)
	command.MustRegisterLocalData(cmdShowDiagnostic, Run, registry.Meta{
		ShortHelp: "Explain one diagnostic code Ze printed.",
		Description: "The answer gives the meaning of the code, its likely cause and the recommended " +
			"fix. Pass the code you read in a log line or an error message.",
		Mode: "offline",
	}, command.RenderLocalAnswer)
	command.RegisterShape([]string{cmdShowDiagnostic}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowDiagnostic}, command.ColumnOrder{
		"code", "severity", "summary", "cause", "fix", "examples",
	})
}
