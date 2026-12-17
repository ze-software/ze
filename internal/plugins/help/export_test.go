package help

import (
	"encoding/json"
	"io"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/helpfmt"
)

// The tests live in package help_test, because they read the catalog over
// every registered schema and plugin/all, which they import, would cycle back
// into this package. These names hand them the unexported functions. The
// renderers' diagnostics went to stderr before the move and no test read
// them, so the wrappers that keep the earlier signatures discard them.

type (
	CommandEntry    = commandEntry
	CatalogAnswer   = catalogAnswer
	ReferenceAnswer = referenceAnswer
)

const KeyReference = keyReference

var (
	CollectCommands      = collectCommands
	DaemonHandlesPath    = daemonHandlesPath
	ExtractCommandFilter = extractCommandFilter
	FilterCommands       = filterCommands
	FindNode             = findNode
	SelectSections       = selectSections
	OperatorsFor         = pipeOperationsFor
	RenderTo             = renderTo
	DrawCatalog          = drawCatalog
	DrawReference        = drawReference
	AnswerHelpCommand    = answerHelpCommand
	AnswerAIHelp         = answerAIHelp
	AIHelpAnswer         = aiHelpAnswer
)

// RenderAIHelpJSON writes what `ze help ai <args> '|' json` prints: the
// handler's payload rendered by the pipe layer's own `| json`.
func RenderAIHelpJSON(w io.Writer, args []string) int {
	answer := aiHelpAnswer(args)
	if answer.Code != 0 {
		return answer.Code
	}
	return renderPipeJSONAt(w, cmdHelpAI, answer.Payload)
}

// PrintCommandJSON writes what `| json` renders for a catalog answer holding
// entries, through the pipe layer's own `| json` (renderPipeJSON).
func PrintCommandJSON(w io.Writer, entries []commandEntry) int {
	return renderPipeJSON(w, catalogAnswer{Commands: entries})
}

// RenderHelpCommandJSON writes what `ze help command <args> '|' json` prints:
// the handler's payload rendered by the pipe layer's own `| json`.
func RenderHelpCommandJSON(w io.Writer, args []string) int {
	answer := helpCommandAnswer(args)
	if answer.Code != 0 {
		return answer.Code
	}
	return renderPipeJSON(w, answer.Payload)
}

// renderPipeJSON encodes payload as the local route encodes an answer and
// formats it with the `| json` the pipe layer resolves for help command, so
// the bytes are the ones the operator reads.
func renderPipeJSON(w io.Writer, payload any) int {
	return renderPipeJSONAt(w, cmdHelpCommand, payload)
}

// renderPipeJSONAt is renderPipeJSON for the command at path.
func renderPipeJSONAt(w io.Writer, path string, payload any) int {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return 1
	}
	_, format, errMsg := command.ProcessPipesDefaultFormatLocalWithOptions(path+" | json", "", command.RenderOptions{})
	if errMsg != "" {
		return 1
	}
	if _, err := io.WriteString(w, format(string(encoded))); err != nil {
		return 1
	}
	return 0
}

func PrintCommandVerbose(rw *helpfmt.RenderWriter, entries []commandEntry) {
	printCommandVerbose(rw, io.Discard, entries)
}

func PrintCommandTable(rw *helpfmt.RenderWriter, entries []commandEntry) {
	printCommandTable(rw, io.Discard, entries)
}

// RenderHelpCommand and RenderAIHelp run the whole local route: the handler's
// answer, then the renderer both commands register, as `ze help` does.
func RenderHelpCommand(w io.Writer, args []string) int {
	return renderAnswer(w, "help command", helpCommandAnswer(args))
}

func RenderAIHelp(w io.Writer, args []string) int {
	return renderAnswer(w, "help ai", aiHelpAnswer(args))
}

func renderAnswer(w io.Writer, path string, answer command.LocalAnswer) int {
	if answer.Code != 0 {
		return answer.Code
	}
	return renderTo(w, io.Discard, path, answer.Payload)
}

// Aliases answers the alias entries of a catalog row's pipe-operations list,
// the entries the row used to publish under its own `pipe-aliases` key.
func Aliases(entry *commandEntry) []command.PipeOperationEntry {
	var aliases []command.PipeOperationEntry
	for index := range entry.PipeOperations {
		operation := &entry.PipeOperations[index]
		if operation.Source == command.PipeSourceAlias {
			aliases = append(aliases, *operation)
		}
	}
	return aliases
}
