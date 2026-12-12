package externalyang

import (
	"strings"
	"testing"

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
		{Name: "show fixture-probe concealed", Hidden: true},
	}
	module := FixtureCommands("probe", commands)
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
