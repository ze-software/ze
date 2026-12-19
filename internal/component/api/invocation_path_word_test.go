// Design: docs/architecture/api/commands.md -- a word that names a command is no value its neighbor's leaf refuses
package api

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestInvocationCommandMetaReadsAPathWord asks whether the API engine picks the
// command the dispatcher runs when a longer command matches only by reading a word
// of a shorter one as a value its leaf refuses.
//
// Method: two commands in the shape of `request config artifact save` and `request
// config artifact review`, in both orders of the list.
//
// VALIDATES: the words after `save` do not change the command; a value the leaf
// accepts still selects the longer command.
// PREVENTS: parameters and a pipe list judged by the declaration of another command
// than the one that runs.
// MUTATION: drop the second walk of invocationCommandMeta; the first line picks
// `request demo review`.
func TestInvocationCommandMetaReadsAPathWord(t *testing.T) {
	digits := regexp.MustCompile(`^[0-9a-f]{4}$`)
	demo := commandtest.Must(command.NewStringArg("demo", nil, []*regexp.Regexp{digits}, command.ArgOptions{Mandatory: true}))
	review := commandtest.Must(command.NewStringArg("review", nil, []*regexp.Regexp{digits}, command.ArgOptions{Mandatory: true}))
	all := []CommandMeta{
		{Name: "request demo review", ArgDefs: []command.ArgDef{demo}},
		{Name: "request demo save", ArgDefs: []command.ArgDef{demo, review}},
	}
	for range 2 {
		slices.Reverse(all)
		for _, test := range []struct{ line, want string }{
			{"request demo save review 00ff demo 00ff", "request demo save"},
			{"request demo 00ff save review 00ff", "request demo save"},
			{"request demo 00ff review", "request demo review"},
			{"request demo zz review", "request demo review"},
		} {
			meta, err := invocationCommandMeta(strings.Fields(test.line), all)
			require.NoError(t, err, test.line)
			require.NotNil(t, meta, test.line)
			assert.Equal(t, test.want, meta.Name, test.line)
		}
	}
}

// TestInvocationCommandMetaOfOneLength asks which of two commands of one length a
// line names when both match it.
//
// Method: two commands in the shape of `request config artifact import` and `request
// config artifact review`, in both orders of the list, once with a leaf that takes
// digits and once with one that takes any word.
//
// VALIDATES: the command whose word the other one reads as a value its leaf refuses is
// picked; where the leaf accepts the word, the line is refused as ambiguous.
// PREVENTS: REST and gRPC answering `Cannot choose a command` for a line the
// dispatcher reads as one command.
// MUTATION: drop the two TakesPathWord questions asked of equal lengths; the first
// line is refused.
func TestInvocationCommandMetaOfOneLength(t *testing.T) {
	digits := commandtest.Must(command.NewStringArg("demo", nil, []*regexp.Regexp{regexp.MustCompile(`^[0-9a-f]{4}$`)}, command.ArgOptions{Mandatory: true}))
	anyWord := commandtest.Must(command.NewStringArg("demo", nil, nil, command.ArgOptions{Mandatory: true}))
	words := strings.Fields("request demo import review")

	for _, leaf := range []struct {
		def       command.ArgDef
		ambiguous bool
	}{{digits, false}, {anyWord, true}} {
		all := []CommandMeta{
			{Name: "request demo review", ArgDefs: []command.ArgDef{leaf.def}},
			{Name: "request demo import", ArgDefs: []command.ArgDef{leaf.def}},
		}
		for range 2 {
			slices.Reverse(all)
			meta, err := invocationCommandMeta(words, all)
			if leaf.ambiguous {
				assert.ErrorContains(t, err, "Cannot choose a command")
				continue
			}
			require.NoError(t, err)
			require.NotNil(t, meta)
			assert.Equal(t, "request demo import", meta.Name)
		}
	}
}
