package externalyang

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	_ "github.com/ze-software/ze/internal/component/config/yang/coreyang" // ze-extensions, which the module imports and the ze binary links
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The two Stage 1 checks that judge a declared command against the ze:command
// nodes of the modules a plugin brings.
const (
	checkCommandsAreNodes = "commands-are-nodes"
	checkNodesServed      = "command-nodes-served"
)

// TestFixtureCommandsMakesEveryDeclaredCommandANode proves the module
// FixtureCommands writes is one Stage 1 accepts for the commands it is written
// for. Method: judge, as the conformance checker does, a declaration that
// brings the module beside commands sharing words, a command that another
// extends, and a hidden command; then judge the same commands with no module.
//
// VALIDATES: the module joins ze's schema, every declared command is the path
// of one of its ze:command nodes (commands-are-nodes), every node is reached
// by a declared command (command-nodes-served), and only the hidden command's
// node carries ze:hidden. Without the module the same commands are refused,
// so the judgement this test reads is live.
// PREVENTS: a fixture module that does not parse, misses a command or adds a
// node nobody serves: Stage 1 refuses the plugin, and every functional test
// that runs the fixture goes red.
func TestFixtureCommandsMakesEveryDeclaredCommandANode(t *testing.T) {
	commands := []rpc.CommandDecl{
		{Name: "show fixture-probe counters"},
		{Name: "show fixture-probe counters rows"},
		{Name: "show fixture-probe concealed"},
	}
	module := FixtureCommands("probe", commands, map[string]FixtureNode{
		"show fixture-probe concealed": {Hidden: true},
	})
	if module.Name != "ze-fixture-probe-cmd" {
		t.Fatalf("module name %q, want ze-fixture-probe-cmd", module.Name)
	}
	if module.Namespace != "urn:ze:test:fixture:probe:cmd" {
		t.Fatalf("module namespace %q, want urn:ze:test:fixture:probe:cmd", module.Namespace)
	}
	if count := strings.Count(module.Text, "ze:hidden true;"); count != 1 {
		t.Fatalf("the module carries ze:hidden %d times, want once, on the hidden command:\n%s", count, module.Text)
	}

	declaration := &rpc.DeclareRegistrationInput{
		ProtocolVersion: rpc.ProtocolVersion,
		Commands:        commands,
		Schemas:         []rpc.SchemaDecl{{Module: module.Name, Namespace: module.Namespace, YANGText: module.Text}},
	}
	judged := 0
	for _, verdict := range pluginserver.JudgeDeclaration("fixture-probe", declaration).Verdicts {
		if verdict.Check != checkCommandsAreNodes && verdict.Check != checkNodesServed {
			continue
		}
		judged++
		if verdict.Err != nil {
			t.Fatalf("%s refused the module:\n%s\n%v", verdict.Check, module.Text, verdict.Err)
		}
	}
	if judged != 2 {
		t.Fatalf("judged %d of the checks %s and %s, want both", judged, checkCommandsAreNodes, checkNodesServed)
	}

	declaration.Schemas = nil
	for _, verdict := range pluginserver.JudgeDeclaration("fixture-probe", declaration).Verdicts {
		if verdict.Check != checkCommandsAreNodes {
			continue
		}
		if verdict.Err == nil {
			t.Fatalf("%s accepted the commands with no module, so this test reads no live judgement", checkCommandsAreNodes)
		}
		return
	}
	t.Fatalf("the judgement holds no %s verdict", checkCommandsAreNodes)
}

// TestFixtureCommandsWritesTheDeclaredTexts proves each text and flag a
// fixture supplies is written on its command's node. Method: join the module
// FixtureCommands writes into ze's schema, as the daemon joins a plugin's
// module, then read each command node's ze:help and description, and the
// command tree's hidden flag, where every surface reads them.
//
// VALIDATES: a command node's ze:help is the summary its fixture supplies
// and its description the explanation, each byte for byte through a double
// quote, a backslash, white space around a line break and the line break
// itself; a command that states no explanation has no description; the
// command tree hides the command declared hidden and shows the others (spec
// cli-command-rationalization-families AC-97).
// PREVENTS: a fixture plugin whose explanation or hidden flag is lost once a
// plugin command's texts and flag are read from its node alone, or a text the
// YANG string changes on the way.
func TestFixtureCommandsWritesTheDeclaredTexts(t *testing.T) {
	const (
		commandExplained = "show fixture-texts explained"
		commandBare      = "show fixture-texts bare"
		commandHidden    = "show fixture-texts concealed"
		summary          = `Show the "quoted" \ counters.`
		explanation      = "A counter resets when the plugin restarts. \n    An indented \"second\" line ends in \\"
	)
	commands := []rpc.CommandDecl{
		{Name: commandExplained},
		{Name: commandBare},
		{Name: commandHidden},
	}
	module := FixtureCommands("texts", commands, map[string]FixtureNode{
		commandExplained: {Summary: summary, Explanation: explanation},
		commandHidden:    {Hidden: true},
	})
	declared := pluginserver.DeclaredModules("fixture-texts",
		[]rpc.SchemaDecl{{Module: module.Name, Namespace: module.Namespace, YANGText: module.Text}})
	schema, err := config.JoinExternalModules(declared)
	if err != nil {
		t.Fatalf("the module does not join ze's schema:\n%s\n%v", module.Text, err)
	}

	nodes := map[string]yang.CommandHelpNode{}
	for _, node := range yang.CommandHelpNodes(schema, []string{module.Name}, nil) {
		if node.Command {
			nodes[node.Path] = node
		}
	}
	explained, found := nodes[commandExplained]
	if !found {
		t.Fatalf("no ze:command node %q in the module:\n%s", commandExplained, module.Text)
	}
	if explained.Summary != summary {
		t.Fatalf("ze:help of %q = %q, want the declared summary %q:\n%s", commandExplained, explained.Summary, summary, module.Text)
	}
	if explained.Explanation != explanation {
		t.Fatalf("description of %q = %q, want the declared explanation %q:\n%s",
			commandExplained, explained.Explanation, explanation, module.Text)
	}
	bare, found := nodes[commandBare]
	if !found {
		t.Fatalf("no ze:command node %q in the module:\n%s", commandBare, module.Text)
	}
	if bare.Explanation != "" {
		t.Fatalf("description of %q = %q, want none, as its fixture supplies none:\n%s", commandBare, bare.Explanation, module.Text)
	}

	tree := yang.BuildCommandTree(schema)
	for _, name := range []string{commandExplained, commandBare, commandHidden} {
		words := strings.Fields(name)
		if commandTreeNode(tree, words) == nil {
			t.Fatalf("the command tree holds no node %q, so its hidden flag reads nothing:\n%s", name, module.Text)
		}
		hidden := command.HiddenAtPath(tree, words)
		if hidden != (name == commandHidden) {
			t.Fatalf("the command tree hides %q: %v, want %v:\n%s", name, hidden, name == commandHidden, module.Text)
		}
	}
}

// commandTreeNode answers the node of the command tree root at the path words,
// nil when the tree holds none.
func commandTreeNode(root *command.Node, words []string) *command.Node {
	node := root
	for _, word := range words {
		node = node.Children[word]
		if node == nil {
			return nil
		}
	}
	return node
}
