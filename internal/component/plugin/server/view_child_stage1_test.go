// Design: docs/architecture/api/commands.md -- collision: a view named like a child command
// Related: startup.go -- validatePipeDecls, registerPluginPipes, registerPluginShapes

package server

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/stage1"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VALIDATES: a Stage 1 declare-registration whose pipes[] declares a view (an
// operation or an alias) named like a child command the same message declares
// one word below is refused by the pipe-aliases check, so the whole
// registration fails, and the refusal names the command and the word (AC-9).
// PREVENTS: an external plugin registering a view the dispatcher could reach
// only through the pipe.
func TestStage1ViewNamedLikeOwnChildRefused(t *testing.T) {
	commands := []rpc.CommandDecl{{Name: "show vc own"}, {Name: "show vc own stats"}}
	for _, pipe := range []rpc.PipeDecl{
		{Command: "show vc own", Name: "stats", Argument: "none"},
		{Command: "show vc own", Name: "stats", Expansion: "table"},
	} {
		err := stage1.ValidatePipeDecls([]rpc.PipeDecl{pipe}, commands)
		if err == nil {
			t.Fatalf("pipe %+v accepted; want the view/child refusal", pipe)
		}
		if !strings.Contains(err.Error(), `"show vc own stats"`) || !strings.Contains(err.Error(), "stats of") {
			t.Fatalf("refusal %q does not name the command and the word", err.Error())
		}
		if !strings.Contains(err.Error(), "fix: rename the") {
			t.Fatalf("refusal %q carries no fix", err.Error())
		}
	}
	grandchild := []rpc.CommandDecl{{Name: "show vc own"}, {Name: "show vc own other stats"}}
	if err := stage1.ValidatePipeDecls([]rpc.PipeDecl{{Command: "show vc own", Name: "stats", Argument: "none"}}, grandchild); err != nil {
		t.Fatalf("a grandchild was compared with the view: %v", err)
	}
}

// VALIDATES: a plugin whose operation is named like a child command another
// registration already holds is refused at the registry write, naming the
// plugin, and records nothing (AC-9).
// PREVENTS: a second registration settling the clash by order.
func TestStage1ViewNamedLikeRegisteredChildRefused(t *testing.T) {
	const owner = "vc-plugin"
	t.Cleanup(func() {
		command.UnregisterPluginCommandDeclarations("vc-holder")
		command.UnregisterPluginPipeFilters(owner)
		command.UnregisterPluginAliases(owner)
	})
	if err := command.RegisterPluginCommandDeclarations("vc-holder",
		[]command.PluginCommandDeclaration{{Command: "show vc held stats"}}); err != nil {
		t.Fatalf("record the child: %v", err)
	}
	commands := []rpc.CommandDecl{{Name: "show vc held"}}
	pipes := []rpc.PipeDecl{{Command: "show vc held", Name: "stats", Argument: "none"}}
	if err := stage1.ValidatePipeDecls(pipes, commands); err != nil {
		t.Fatalf("the message alone holds no clash: %v", err)
	}
	err := registerPluginPipes(owner, pipes, commands)
	if err == nil || !strings.Contains(err.Error(), owner) || !strings.Contains(err.Error(), "child command") {
		t.Fatalf("registerPluginPipes = %v; want the refusal naming %s", err, owner)
	}
	if got := command.PipeFiltersForCommand("show vc held"); len(got) != 0 {
		t.Fatalf("a refused registration recorded %v", got)
	}
}

// VALIDATES: a plugin command named like a view its parent already registers
// is refused when its declarations are written, and the shapes written beside
// them are taken back (AC-9).
// PREVENTS: the child side of the pair slipping past the check.
func TestStage1ChildNamedLikeRegisteredViewRefused(t *testing.T) {
	const holder, owner = "vc-view-holder", "vc-child"
	t.Cleanup(func() {
		command.UnregisterPluginPipeFilters(holder)
		command.UnregisterPluginCommandDeclarations(holder)
		command.UnregisterPluginCommandDeclarations(owner)
		command.UnregisterPluginShapes(owner)
	})
	err := command.RegisterPluginPipeFilters(holder, []string{"show vc view"},
		[]command.PluginPipeFilter{{Command: "show vc view", Filter: command.PipeFilter{Name: "peers", Argument: command.ArgNone}}})
	if err != nil {
		t.Fatalf("register the view: %v", err)
	}
	err = registerPluginShapes(owner, []rpc.CommandDecl{{Name: "show vc view peers", Shape: "tab"}})
	if err == nil || !strings.Contains(err.Error(), "child command") {
		t.Fatalf("registerPluginShapes = %v; want the view/child refusal", err)
	}
	if shape, declared := command.ShapeForCommand("show vc view peers"); declared && shape == command.ShapeTab {
		t.Fatal("the refused registration left its shape behind")
	}
}
