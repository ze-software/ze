// Design: docs/architecture/api/commands.md -- a word that names a command is no value its neighbor's leaf refuses

package command

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTakesPathWord asks which of two commands a line names when the longer one
// matches only by reading a word of the shorter one as a value.
//
// Method: the shapes of `request config artifact review` and `request config
// artifact save`, once with a leaf that takes hexadecimal digits and once with one
// that takes any word. MatchInvocationPath binds the values, as the dispatcher
// does.
//
// VALIDATES: the shorter command is named only where the leaf refuses the word and
// the shorter path spells it; every other value stays a value.
// PREVENTS: `request config artifact save review <id>` refused as a review of an
// artifact named save.
// MUTATION: answer true without asking ValidateArgString; the rows whose leaf
// accepts the word change.
func TestTakesPathWord(t *testing.T) {
	digits := mustArgDef(NewStringArg("artifact", nil, []*regexp.Regexp{regexp.MustCompile(`^[0-9a-f]{4}$`)}, ArgOptions{Mandatory: true}))
	anyWord := mustArgDef(NewStringArg("artifact", nil, nil, ArgOptions{Mandatory: true}))
	const review = "request artifact review"
	for _, test := range []struct {
		name  string
		line  string
		leaf  ArgDef
		other string
		takes bool
	}{
		{"the leaf refuses a word of the other command", "request artifact save review 00ff", digits, "request artifact save", true},
		{"the same line in upper case", "request artifact SAVE review 00ff", digits, "request artifact save", true},
		{"the leaf accepts the word", "request artifact save review 00ff", anyWord, "request artifact save", false},
		{"the value is accepted", "request artifact 00ff review", digits, "request artifact save", false},
		{"no command spells the refused value", "request artifact zz review", digits, "request artifact save", false},
		{"the other command stops in front of the value", "request artifact save review", digits, "request artifact", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			tokens := strings.Fields(test.line)
			defs := []ArgDef{test.leaf}
			_, bound, matched := MatchInvocationPath(tokens, review, defs)
			require.True(t, matched)
			require.Len(t, bound, 1)

			assert.Equal(t, test.takes, TakesPathWord(tokens, strings.Fields(review), defs, bound, strings.Fields(test.other)))
		})
	}
}
