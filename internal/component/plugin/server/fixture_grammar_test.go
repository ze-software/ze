package server

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// fixtureTextLeaf is the name of the one leaf freeTextArgs declares.
const fixtureTextLeaf = "words"

// freeTextArgs declares the grammar of a fixture command whose handler reads
// every word typed after it: one ze:rest-of-line leaf, the way a command that
// takes free text declares it (docs/architecture/api/commands.md, the Design
// decisions row on a word left over after a command's declared grammar). The
// dispatcher refuses a word no leaf of the command takes, so a fixture that
// sends words declares the leaf that takes them; ValidatedArgs.Tokens still
// answers every word as typed.
func freeTextArgs() []command.ArgDef {
	return []command.ArgDef{commandtest.Must(command.NewStringArg(fixtureTextLeaf, nil, nil, command.ArgOptions{Rest: true}))}
}

// withModelFreeText makes the model declare freeTextArgs for each of paths,
// and answer every other path as before. A command a plugin process registers
// holds no leaves in the dispatcher: the tail judgment reads its grammar from
// the model, as it reads a compiled-in plugin's YANG. Not safe for parallel
// tests: the model source is process-wide.
func withModelFreeText(t *testing.T, paths ...string) {
	t.Helper()
	withModelArgDefs(t, freeTextArgs(), paths...)
}

// withModelArgDefs makes the model declare defs for each of paths, and answer
// every other path as before. A builtin's leaves are its YANG node's, so a
// reader that holds no dispatcher (command.CanonicalLine, the pipe processor a
// printed fix is replayed through) judges the builtin's words by the same
// leaves only when the model declares them too. Not safe for parallel tests:
// the model source is process-wide.
func withModelArgDefs(t *testing.T, defs []command.ArgDef, paths ...string) {
	t.Helper()
	var replaced command.ArgDefSource
	replaced = command.ReplaceArgDefSourceForTest(func(path string) ([]command.ArgDef, error) {
		if slices.Contains(paths, path) {
			return defs, nil
		}
		if replaced == nil {
			return nil, nil
		}
		return replaced(path)
	})
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(replaced) })
}

// withModelCommandNodes makes the model declare each of paths as a command
// node, and answer every other path as before, the way an external plugin's
// Stage 1 YANG declares a `ze:command` node below the prefix it registers. Not
// safe for parallel tests: the model source is process-wide.
func withModelCommandNodes(t *testing.T, paths ...string) {
	t.Helper()
	var replaced command.DeclaredCommandSource
	replaced = command.ReplaceDeclaredCommandSourceForTest(func(path string) (bool, error) {
		if slices.Contains(paths, path) {
			return true, nil
		}
		if replaced == nil {
			return false, nil
		}
		return replaced(path)
	})
	t.Cleanup(func() { command.ReplaceDeclaredCommandSourceForTest(replaced) })
}

// withModelModifierGroups makes the model declare, for path, one `ze:modifier
// once` group per entry of groups (its keyword and its leaves), and answer
// every other path as before. Not safe for parallel tests: the model source is
// process-wide.
func withModelModifierGroups(t *testing.T, path string, groups map[string][]command.ArgDef) {
	t.Helper()
	node := &command.Node{Children: make(map[string]*command.Node, len(groups))}
	for keyword, leaves := range groups {
		node.Children[keyword] = &command.Node{Name: keyword, Modifier: command.ModifierOnce, ArgDefs: leaves}
	}
	claims := command.ModifierClaimsOf(node)
	var replaced command.ModifierClaimSource
	replaced = command.ReplaceModifierClaimSourceForTest(func(asked string) (command.ModifierClaims, error) {
		if asked == path {
			return claims, nil
		}
		if replaced == nil {
			return command.ModifierClaims{}, nil
		}
		return replaced(asked)
	})
	t.Cleanup(func() { command.ReplaceModifierClaimSourceForTest(replaced) })
}

// systemCompleteArgs declares the grammar `system command complete` has in
// ze-system-cmd.yang: one mandatory ze:rest-of-line leaf, partial, which takes
// the args form and every word after it.
func systemCompleteArgs() []command.ArgDef {
	return []command.ArgDef{commandtest.Must(command.NewStringArg(leafPartial, nil, nil, command.ArgOptions{Mandatory: true, Rest: true}))}
}
