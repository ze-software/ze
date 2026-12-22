// Design: docs/architecture/api/commands.md — command argument definitions
// Related: commandtest.go — Args, the same value for a command that declares no arguments

package commandtest

import (
	"testing"

	"github.com/ze-software/ze/internal/component/command"
)

// Bound answers words bound by command.ValidateArgs to one open leaf,
// positional, and to one keyword-only leaf for each name in keywords. No leaf
// restricts its value and none is mandatory, so a value the model would refuse
// reaches the handler, and a test can prove the handler's own check. A line the
// model judges goes through command.ValidateModelArgs instead. It fails the test
// when the binder refuses the words, such as a keyword with no value.
func Bound(t *testing.T, positional string, keywords, words []string) command.ValidatedArgs {
	t.Helper()
	defs := make([]command.ArgDef, 0, len(keywords)+1)
	defs = append(defs, Must(command.NewStringArg(positional, nil, nil, command.ArgOptions{})))
	for _, keyword := range keywords {
		defs = append(defs, Must(command.NewStringArg(keyword, nil, nil, command.ArgOptions{KeywordOnly: true})))
	}
	validated, err := command.ValidateArgs(words, defs, nil)
	if err != nil {
		t.Fatalf("binding %q: %v", words, err)
	}
	return validated
}
