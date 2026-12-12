// Design: docs/architecture/api/commands.md -- a command's two help texts
// Related: stage1_checks.go -- the Stage 1 table, whose help-texts entry calls refuseUnsummarizedCommandNodes
// Related: stage1_commands.go -- commandModules, the module set the node checks read
// Related: startup.go -- validateDeclaredText and the bounds of a declared text
// Related: ../../config/yang/join_command.go -- CommandHelpNodes, the nodes judged here

package server

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// missingSummaryWhy says why a command node with no summary is refused, and
// that a compiled-in module is held to the same rule.
const missingSummaryWhy = "ze prints a node's ze:help summary in every list, completion and help page that names " +
	"it, so a node with none shows a blank cell there. A module compiled into ze is held to the same rule when ze " +
	"is built"

// summaryBoundWhy says why a node's summary is bounded to one line.
const summaryBoundWhy = "ze writes a node's ze:help summary into the tab-separated shell completion format and " +
	"the one-line completion candidate, where a newline or a tab breaks every row after it and an escape " +
	"character writes to the operator's terminal"

// explanationBoundWhy says why a node's description is bounded.
const explanationBoundWhy = "ze prints a node's description on the command's help page, in a terminal, an HTML " +
	"page and a JSON document, so it keeps the newlines its author wrote and no other control character"

// refuseUnsummarizedCommandNodes refuses the Stage 1 declaration of the
// plugin named name when a node its modules write has no usable help text:
// each ze:command node of the plugin's -cmd modules, and each container on
// the way to one that only the plugin's modules declare, needs a ze:help
// summary that is not blank. A container a module compiled into ze also
// declares takes its summary from there (yang.CommandHelpNode.Shared). Every
// text the plugin's modules write on those nodes is held to the bounds of a
// Stage 1 text: the summary one line of at most maxSummaryLen bytes with no
// control character, the description at most maxDescriptionLen bytes with no
// control character but a newline.
//
// It is the rule `./le doc yang-contract help-shape` holds the compiled-in
// modules to when ze is built (ruleMissingSummary). Only the time differs,
// which is the transport: an external plugin's modules arrive at Stage 1. A
// plugin compiled into ze, and a plugin that brought no module, are not
// judged here. A module set the join refuses answers the join's own refusal.
func refuseUnsummarizedCommandNodes(name string, input *rpc.DeclareRegistrationInput, site stage1Site) error {
	if site.compiledIn {
		// A compiled-in plugin's modules are judged when ze is built.
		return nil
	}
	schema, modules, err := commandModules(name, input.Schemas)
	if err != nil {
		return err
	}
	if len(modules) == 0 {
		// The plugin brought no module, so it writes no node.
		return nil
	}
	for _, node := range yang.CommandHelpNodes(schema, modules, otherExternalModules(name)) {
		if err := refuseNodeHelp(name, node); err != nil {
			return err
		}
	}
	return nil
}

// otherExternalModules answers the modules the process published for the
// external plugins other than the plugin named name. A process that published
// none, as a checker that runs one program, knows no other plugin.
func otherExternalModules(name string) []string {
	// An unpublished set and a published empty set both have no peers.
	published, _ := yang.PublishedExternalModules()
	var others []string
	for _, module := range published {
		if module.Plugin != name {
			others = append(others, module.Module)
		}
	}
	return others
}

// refuseNodeHelp refuses node, a node a module of the plugin named name
// writes, when its summary is blank, or absent where no compiled-in module
// gives it one, or when either of its texts breaks its bound.
func refuseNodeHelp(name string, node yang.CommandHelpNode) error {
	if strings.TrimSpace(node.Summary) == "" {
		if node.Summary != "" {
			return missingSummaryRefusal(name, node, "with a blank ze:help summary")
		}
		if node.Command {
			return missingSummaryRefusal(name, node, "with no ze:help summary")
		}
		if !node.Shared {
			return missingSummaryRefusal(name, node, "with no ze:help summary")
		}
	}
	if err := validateDeclaredText(node.Summary, maxSummaryLen, textOneLine); err != nil {
		var fix textbuf.Buffer
		fix.Str("rewrite the ze:help of node ").Quoted(node.Path).Str(" in module ").Quoted(node.Module).
			Str(" as one line of at most ").Int(int64(maxSummaryLen)).Str(" bytes with no control character")
		return nodeTextRefusal(name, node, "ze:help summary", err, summaryBoundWhy, fix.String())
	}
	if err := validateDeclaredText(node.Explanation, maxDescriptionLen, textParagraph); err != nil {
		var fix textbuf.Buffer
		fix.Str("shorten the description of node ").Quoted(node.Path).Str(" in module ").Quoted(node.Module).
			Str(" to at most ").Int(int64(maxDescriptionLen)).Str(" bytes with no control character but a newline")
		return nodeTextRefusal(name, node, "description", err, explanationBoundWhy, fix.String())
	}
	return nil
}

// missingSummaryRefusal is the refusal of node, which the plugin named name
// brings with the summary state says it has.
func missingSummaryRefusal(name string, node yang.CommandHelpNode, state string) error {
	var problem textbuf.Buffer
	problem.Str("plugin ").Quoted(name).Str(" brings node ").Quoted(node.Path).Str(" in module ").
		Quoted(node.Module).Byte(' ').Str(state)
	var fix textbuf.Buffer
	fix.Str("add a ze:help statement of one sentence that says what it does to node ").Quoted(node.Path).
		Str(" in module ").Quoted(node.Module)
	return opererr.New(problem.String(), missingSummaryWhy, inPluginSchemas(&fix, name))
}

// nodeTextRefusal is the refusal of the text named text on node, which the
// plugin named name brings, and which its bound refused with cause.
func nodeTextRefusal(name string, node yang.CommandHelpNode, text string, cause error, why, fix string) error {
	var problem textbuf.Buffer
	problem.Str("plugin ").Quoted(name).Str(" brings node ").Quoted(node.Path).Str(" in module ").
		Quoted(node.Module).Str(" whose ").Str(text).Str(" is invalid: ").Str(cause.Error())
	var full textbuf.Buffer
	full.Str(fix)
	return opererr.New(problem.String(), why, inPluginSchemas(&full, name))
}

// inPluginSchemas ends fix, an edit to a module of the plugin named name,
// with where that module is and the restart that reads it again.
func inPluginSchemas(fix *textbuf.Buffer, name string) string {
	return fix.Str(", in the schemas that plugin ").Quoted(name).Str(" declares, then restart ze").String()
}
