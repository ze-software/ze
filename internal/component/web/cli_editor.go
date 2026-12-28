// Design: docs/architecture/web-interface.md -- reuse the CLI editor producers.

package web

import (
	"strings"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/configtext"
)

// discardsOtherSession reports whether cmd is `discard session <id>`, which
// drops another editing session's pending changes rather than this user's.
func discardsOtherSession(cmd cliCommand) bool {
	if cmd.Verb != verbDiscard {
		return false
	}
	if len(cmd.Args) == 0 {
		return false
	}
	return cmd.Args[0] == configWordSession
}

// executeTerminalEditorCommand keeps display and supplied-content loading in
// the CLI owner. Both browser transports render this result.
func executeTerminalEditorCommand(mgr *EditorManager, username string, path []string, cmd cliCommand) (terminalCommandResult, bool) {
	answer := terminalCommandResult{path: path, mode: terminalModeConfig}
	switch cmd.Verb {
	case verbShow, verbErrors, verbHistory, verbOption, verbLoad, verbCompare, verbInsert, verbSave, verbRollback, verbUp, verbEdit, verbTop, verbSet, verbDelete, verbRename, verbCopy, verbDeactivate, verbActivate:
	case verbDiscard:
		// The browser's own discard runs in its own handler, which records
		// the audit row; dropping another session's changes is the CLI's.
		if !discardsOtherSession(cmd) {
			return answer, false
		}
	default:
		return answer, false
	}
	line := cmd.words.String()
	if line == "" {
		parts := []string{cmd.Verb}
		for _, word := range cmd.Args {
			parts = append(parts, configtext.QuoteCommandWord(word))
		}
		line = strings.Join(parts, " ")
	}
	if cmd.Verb == verbCompare {
		line = "show | compare"
		for _, argument := range cmd.Args {
			line += " " + configtext.QuoteCommandWord(argument)
		}
	}
	result, err := mgr.ConfigCommand(username, contract.ConfigCommandRequest{
		Line: line, Path: path, Operator: cmd.Operator, Content: cmd.content,
	})
	if err != nil {
		answer.output = "error: " + err.Error()
		return answer, true
	}
	answer.output = result.Output
	if result.Feedback != "" {
		switch cmd.Verb {
		case verbShow, verbCompare:
			// A display's feedback is the editor's status line (the implied
			// notice), which the CLI prints on stderr and its status bar. It
			// stays out of the output, so a pipe after the display answers
			// only the lines the pipe kept.
			answer.notice = result.Feedback
		case verbOption, verbLoad:
			answer.output = result.Feedback + "\n" + result.Output
		case verbSave:
			// A save can have a notice: the next commit is refused over what it
			// says (cli.Editor.SaveNotice).
			answer.output = strings.TrimSpace(result.Feedback + "\n" + result.Output)
		default:
			answer.output = result.Feedback
		}
	}
	answer.input = result.Input
	answer.path = result.Path
	answer.navigated = result.Navigated
	answer.auditSuccess = result.Input == ""
	answer.outputComplete = result.Input == ""
	if result.Input != "" {
		answer.output = "Select a file or paste configuration to finish load " + result.Input + "."
	}
	return answer, true
}
