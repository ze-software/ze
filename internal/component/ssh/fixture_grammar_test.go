// Design: docs/architecture/api/commands.md -- a word left over after a command's declared grammar is refused.

package ssh

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// fixtureTextLeaf is the name of the one leaf fixtureFreeTextArgs declares.
const fixtureTextLeaf = "words"

// fixtureFreeTextArgs declares the grammar of a fixture command whose handler
// reads every word typed after it: one ze:rest-of-line leaf, the way a command
// that takes free text declares it (docs/architecture/api/commands.md, the
// Design decisions row on a word left over after a command's declared
// grammar). The stream line reader refuses a word no leaf of the command
// takes, so a fixture that sends words declares the leaf that takes them;
// ValidatedArgs.Tokens still answers every word as typed.
func fixtureFreeTextArgs() []command.ArgDef {
	return []command.ArgDef{commandtest.Must(command.NewStringArg(fixtureTextLeaf, nil, nil, command.ArgOptions{Rest: true}))}
}

// withModelFreeText makes the model declare fixtureFreeTextArgs for each of
// paths, and answer every other path as before. This package holds no
// dispatcher: the stream line reader (command.ReadStreamLine) and the
// streaming handler lookup read a command's grammar from the model, as they
// read a compiled-in plugin's YANG, so a fixture command that takes words
// declares them there. Not safe for parallel tests: the model source is
// process-wide.
func withModelFreeText(t *testing.T, paths ...string) {
	t.Helper()
	defs := fixtureFreeTextArgs()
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
