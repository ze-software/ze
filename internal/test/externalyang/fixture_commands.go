// Design: docs/plugin-development/commands.md -- every declared command is the path of a ze:command node
// Related: ../fixture/fixture_commands.go -- the Stage 1 schema declaration the fixtures send
// Related: ../../component/plugin/server/stage1_commands.go -- refuseNodelessCommands, the check this module satisfies

package externalyang

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// fixtureIndent is one level of indentation in the module FixtureCommands
// writes.
const fixtureIndent = "    "

// FixtureCommands answers the -cmd module an external test fixture sends at
// Stage 1 beside the commands it declares, so that each one is the path of a
// ze:command node of a module the plugin brings, as the Stage 1 check
// commands-are-nodes requires (docs/plugin-development/commands.md). The
// commands are the ones the fixture owns: the caller leaves out a command that
// is already a node of ze's own schema, because the join refuses a module that
// declares a command ze holds.
//
// The module is ze-fixture-<fixture>-cmd in the namespace
// urn:ze:test:fixture:<fixture>:cmd, and the ze:command of each node names the
// wire method <module>:<the command's words joined by "-">, so no two fixtures
// share a module, a namespace or a wire method. Each word of a command is a
// config false container, and the container that ends a command carries its
// ze:command.
//
// A command's summary, explanation and hidden flag are read from its node
// alone, never from its declaration, so each one the declaration states is
// written on the node as a statement, and a fixture plugin shows on every
// surface what it declares. Every node below the first word carries a ze:help
// summary, as the Stage 1 help-texts check requires of each node an external
// plugin's module writes (refuseUnsummarizedCommandNodes): a command node the
// summary its declaration states, or a sentence naming its path when it
// states none, and a container a sentence naming its path. The first word is
// a verb (show, set, request), a container ze's own modules declare and
// summarize, so it carries none and no fixture text competes with ze's. A
// command node carries the explanation its declaration states as its
// description, and none when it states none. A hidden command's node carries
// ze:hidden. A node carries no leaf, because no fixture that sends this module
// reads a word typed after its command.
func FixtureCommands(fixture string, commands []rpc.CommandDecl) Module {
	// String empties a Buffer, so each name is read out of its buffer once.
	var nameText, namespaceText textbuf.Buffer
	name := nameText.Str("ze-fixture-").Str(fixture).Str("-cmd").String()
	namespace := namespaceText.Str("urn:ze:test:fixture:").Str(fixture).Str(":cmd").String()
	root := &fixtureCommandWord{}
	for i := range commands {
		root.add(&commands[i])
	}
	var text textbuf.Buffer
	text.Str("module ").Str(name).Str(" {\n")
	text.Str(fixtureIndent).Str("namespace \"").Str(namespace).Str("\";\n")
	text.Str(fixtureIndent).Str("prefix ").Str(name).Str(";\n")
	text.Str(fixtureIndent).Str("import ze-extensions { prefix ze; }\n\n")
	text.Str(fixtureIndent).Str("description \"The commands the ").Str(fixture).Str(" test fixture declares at Stage 1.\";\n")
	for _, child := range root.children {
		text.Byte('\n')
		child.write(&text, name, fixture, nil, 1)
	}
	text.Str("}\n")
	return Module{Name: name, Namespace: namespace, Text: text.String()}
}

// fixtureCommandWord is one word of the command tree FixtureCommands writes:
// a container, and the commands that start with the words above it. command
// is the declared command that ends at this word, empty when none does.
type fixtureCommandWord struct {
	word    string
	command string
	hidden  bool
	// summary is the summary the declaration of command states, empty when
	// it states none.
	summary string
	// explanation is the explanation the declaration of command states,
	// empty when it states none.
	explanation string
	children    []*fixtureCommandWord
}

// add places the command decl declares below w, creating each container it
// lacks in the order the commands are declared, so the module text is the
// same on every start, and keeps the summary, explanation and hidden flag decl
// states for the node that ends it.
func (w *fixtureCommandWord) add(decl *rpc.CommandDecl) {
	words := strings.Fields(decl.Name)
	current := w
	for _, word := range words {
		current = current.child(word)
	}
	if current == w {
		// A command with no word has no path, so it names no node.
		return
	}
	current.command = strings.Join(words, " ")
	current.hidden = decl.Hidden
	current.summary = decl.ShortHelp
	current.explanation = decl.Description
}

// summarized reports whether the container of w, at depth, carries a ze:help
// summary: a command node does, and so does every container below the first
// word, a verb ze's own modules summarize.
func summarized(w *fixtureCommandWord, depth int) bool {
	if w.command != "" {
		return true
	}
	return depth > 1
}

// yangStringEscaper writes a text inside a YANG double-quoted string, where a
// backslash, a double quote, a line break and a tab are escaped. A line break
// written as is would lose the white space before it and the indentation
// after it (RFC 7950 Section 6.1.3), so an explanation of several lines is
// written as \n and reads back as declared.
var yangStringEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`)

// helpText answers the ze:help summary of w, whose path is path, in the
// module of the test fixture named fixture: the summary its declaration
// states, or a sentence naming the path when it states none.
func (w *fixtureCommandWord) helpText(fixture, path string) string {
	if strings.TrimSpace(w.summary) != "" {
		return w.summary
	}
	var text textbuf.Buffer
	if w.command != "" {
		return text.Str("Run the ").Str(path).Str(" command of the ").Str(fixture).Str(" test fixture.").String()
	}
	return text.Str("Commands of the ").Str(fixture).Str(" test fixture under ").Str(path).Str(".").String()
}

// child answers the container of word below w, created when w has none.
func (w *fixtureCommandWord) child(word string) *fixtureCommandWord {
	for _, existing := range w.children {
		if existing.word == word {
			return existing
		}
	}
	created := &fixtureCommandWord{word: word}
	w.children = append(w.children, created)
	return created
}

// write writes the container of w, and the containers below it, at depth
// levels of indentation, in the module of the test fixture named fixture.
// above holds the words of the containers that enclose w. It recurses once
// for each word of a command, so its depth is bounded by the longest command
// a fixture declares.
func (w *fixtureCommandWord) write(text *textbuf.Buffer, module, fixture string, above []string, depth int) {
	words := append(slices.Clone(above), w.word)
	text.Repeat(fixtureIndent, depth).Str("container ").Str(w.word).Str(" {\n")
	text.Repeat(fixtureIndent, depth+1).Str("config false;\n")
	if w.hidden {
		text.Repeat(fixtureIndent, depth+1).Str("ze:hidden true;\n")
	}
	if w.command != "" {
		text.Repeat(fixtureIndent, depth+1).Str("ze:command \"").Str(module).Byte(':').
			Str(strings.ReplaceAll(w.command, " ", "-")).Str("\";\n")
	}
	if summarized(w, depth) {
		help := w.helpText(fixture, strings.Join(words, " "))
		text.Repeat(fixtureIndent, depth+1).Str("ze:help \"").Str(yangStringEscaper.Replace(help)).Str("\";\n")
	}
	if w.explanation != "" {
		text.Repeat(fixtureIndent, depth+1).Str("description \"").Str(yangStringEscaper.Replace(w.explanation)).
			Str("\";\n")
	}
	for _, child := range w.children {
		child.write(text, module, fixture, words, depth+1)
	}
	text.Repeat(fixtureIndent, depth).Str("}\n")
}
