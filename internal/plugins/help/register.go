// Design: docs/architecture/api/commands.md — help command and help ai registration
// Related: help_command.go — the command catalog
// Related: help_ai.go — the agent reference
// codegen:skip -- wired via cmd/ze/ze_core_dispatch.go; imports cli/client which cycles with plugin/all.

// Package help owns `help command` and `help ai`: the command catalog and the
// agent reference this binary builds from its own registries. Both are
// local-data commands at the offline root `help`, which is not a verb, so no
// YANG node sits at their own paths: the daemon serves the same handlers as
// `show command catalog` and `show command reference`, the paths
// ze-help-cmd.yang declares and each registration names (registry.Meta.DaemonPath).
package help

import (
	"io"
	"os"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/registry"
	_ "github.com/ze-software/ze/internal/plugins/help/yang" // the daemon paths the registrations name
)

const (
	// flagVerbose and flagVerboseShort ask help command for the detailed text
	// drawing (flagsHelpCommand).
	flagVerbose      = "--verbose"
	flagVerboseShort = "-v"
	// keywordFilter is the filter leaf ze-help-cmd.yang declares.
	keywordFilter = "filter"
	// modeOffline is the registry mode of a command that needs no daemon.
	modeOffline = "offline"
	// keyCatalog is the envelope key of the `help command` answer.
	keyCatalog = "command-catalog"
	// cmdHelpCommand is the local command path of `ze help command`.
	cmdHelpCommand = "help command"
	// cmdShowCommandCatalog is the daemon path that serves `help command`,
	// for the shape and column registrations. The registration's DaemonPath
	// spells the same path as a literal, because the yang contract reads it
	// from source (`./le doc yang-contract command-contract`).
	cmdShowCommandCatalog = "show command catalog"
	// keyReference is the envelope key of the `help ai` answer.
	keyReference = "command-reference"
	// cmdHelpAI is the local command path of `ze help ai`.
	cmdHelpAI = "help ai"
)

func init() {
	// `help command` answers its catalog rows as DATA, so `| json` renders
	// them on every route (`ze help command '|' json`); drawCatalog gives the daemon's text route the table
	// the local route prints. `help ai` answers the reference as DATA too
	// (`ze help ai '|' json`), and drawReference draws its Markdown page on
	// every text route.
	command.MustRegisterTextRenderer(keyCatalog, drawCatalog)
	command.MustRegisterTextRenderer(keyReference, drawReference)
	command.MustRegisterLocalData("help command", answerHelpCommand, registry.Meta{
		ShortHelp: "List every command this binary carries with its summary.",
		Description: "A filter word keeps the commands whose path holds it, and the answer renders as " +
			"JSON for a program to read.",
		Mode:       modeOffline,
		DaemonPath: "show command catalog",
	}, render)
	command.MustRegisterLocalData(cmdHelpAI, answerAIHelp, registry.Meta{
		ShortHelp: "Print the agent reference this binary builds from its own registries.",
		Description: "The sections are cli, api, mcp, dispatch and all, and the answer renders as JSON " +
			"for a program to read.",
		Mode:       modeOffline,
		DaemonPath: "show command reference",
	}, render)
	// The shape belongs to the answer, so it is declared on both paths that
	// return it: the local root and the daemon path.
	command.RegisterShape([]string{cmdHelpCommand, cmdShowCommandCatalog}, command.ShapeMap)
	command.RegisterColumns([]string{cmdHelpCommand, cmdShowCommandCatalog}, command.ColumnOrder{
		"path", "short-help", "mode", "usage", "description",
	})
	command.RegisterShape([]string{cmdHelpAI, "show command reference"}, command.ShapeDoc)
	registry.RegisterCommandFlags(cmdHelpCommand, flagsHelpCommand)
	command.RegisterExamples(
		[]string{cmdHelpAI},
		command.CommandExample{
			Command: cmdHelpAI + " api",
			Summary: "Print the daemon API section of the agent reference.",
		},
		command.CommandExample{
			Command: cmdHelpAI + " | json",
			Summary: "Print the whole agent reference as JSON.",
		},
	)
	command.RegisterExamples(
		[]string{cmdHelpCommand},
		command.CommandExample{
			Command: cmdHelpCommand,
			Summary: "List every command this binary carries with its summary.",
		},
		command.CommandExample{
			Command: cmdHelpCommand + " | json",
			Summary: "Print the full command catalog as JSON.",
		},
	)
}

// flagsHelpCommand are the flags help command reads: the detailed text
// drawing. Rendering is the pipe's, so no format flag is among them.
var flagsHelpCommand = []registry.FlagSpec{
	{Name: flagVerbose, Description: "Print each command in detail"},
	{Name: flagVerboseShort, Description: "Print each command in detail"},
}

// render prints a help answer on the local `ze help` route.
//
// It draws the catalog and reference answers of these two commands itself
// (printCatalog, printReferencePage), and answers 1 when a write fails, as
// command.RenderLocalAnswer does for every other payload, so `ze help ai |
// head` closing the pipe exits non-zero rather than report a truncated page
// as whole.
func render(path string, payload any) int {
	return renderTo(os.Stdout, os.Stderr, path, payload)
}

// renderTo writes a help answer to w, its diagnostics to diag, and answers 1
// when a write to w fails. A payload these commands never answer goes through
// command.RenderLocalAnswer.
func renderTo(w, diag io.Writer, path string, payload any) int {
	switch answer := payload.(type) {
	case catalogAnswer:
		return printCatalog(w, diag, answer)
	case referenceAnswer:
		return printReferencePage(w, diag, &answer)
	}
	return command.RenderLocalAnswer(path, payload)
}
