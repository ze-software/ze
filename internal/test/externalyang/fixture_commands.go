// Design: docs/plugin-development/commands.md -- every declared command is the path of a ze:command node
// Related: ../fixture/fixture_commands.go -- the Stage 1 schema declaration the fixtures send
// Related: ../../component/plugin/server/stage1_commands.go -- refuseNodelessCommands, the check this module satisfies

package externalyang

import (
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
// A node carries no ze:help and no description, so the help texts the
// declaration states are the ones every surface shows. It carries no leaf,
// because no fixture that sends this module reads a word typed after its
// command. A hidden command's node carries ze:hidden, so the command tree
// hides it as the declaration does.
func FixtureCommands(fixture string, commands []rpc.CommandDecl) Module {
	// String empties a Buffer, so each name is read out of its buffer once.
	var nameText, namespaceText textbuf.Buffer
	name := nameText.Str("ze-fixture-").Str(fixture).Str("-cmd").String()
	namespace := namespaceText.Str("urn:ze:test:fixture:").Str(fixture).Str(":cmd").String()
	root := &fixtureCommandWord{}
	for i := range commands {
		root.add(strings.Fields(commands[i].Name), commands[i].Hidden)
	}
	var text textbuf.Buffer
	text.Str("module ").Str(name).Str(" {\n")
	text.Str(fixtureIndent).Str("namespace \"").Str(namespace).Str("\";\n")
	text.Str(fixtureIndent).Str("prefix ").Str(name).Str(";\n")
	text.Str(fixtureIndent).Str("import ze-extensions { prefix ze; }\n\n")
	text.Str(fixtureIndent).Str("description \"The commands the ").Str(fixture).Str(" test fixture declares at Stage 1.\";\n")
	for _, child := range root.children {
		text.Byte('\n')
		child.write(&text, name, 1)
	}
	text.Str("}\n")
	return Module{Name: name, Namespace: namespace, Text: text.String()}
}

// fixtureCommandWord is one word of the command tree FixtureCommands writes:
// a container, and the commands that start with the words above it. command
// is the declared command that ends at this word, empty when none does.
type fixtureCommandWord struct {
	word     string
	command  string
	hidden   bool
	children []*fixtureCommandWord
}

// add places the command whose words are words below w, creating each
// container it lacks in the order the commands are declared, so the module
// text is the same on every start.
func (w *fixtureCommandWord) add(words []string, hidden bool) {
	current := w
	for _, word := range words {
		current = current.child(word)
	}
	if current == w {
		// A command with no word has no path, so it names no node.
		return
	}
	current.command = strings.Join(words, " ")
	current.hidden = hidden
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
// levels of indentation. It recurses once for each word of a command, so its
// depth is bounded by the longest command a fixture declares.
func (w *fixtureCommandWord) write(text *textbuf.Buffer, module string, depth int) {
	text.Repeat(fixtureIndent, depth).Str("container ").Str(w.word).Str(" {\n")
	text.Repeat(fixtureIndent, depth+1).Str("config false;\n")
	if w.hidden {
		text.Repeat(fixtureIndent, depth+1).Str("ze:hidden true;\n")
	}
	if w.command != "" {
		text.Repeat(fixtureIndent, depth+1).Str("ze:command \"").Str(module).Byte(':').
			Str(strings.ReplaceAll(w.command, " ", "-")).Str("\";\n")
	}
	for _, child := range w.children {
		child.write(text, module, depth+1)
	}
	text.Repeat(fixtureIndent, depth).Str("}\n")
}
