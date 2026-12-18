// Design: docs/architecture/api/commands.md -- a selector typed after its command moves to the selector's place
package command_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestTakeLeafValueReadsAsTheBinder asks whether the value taken for a leaf is
// the one ValidateArgs binds to it, by its keyword or as the one bare word, and
// no other word.
//
// Method: each line is read by TakeLeafValue and by ValidateArgs over the same
// leaves; a keyed value is the one ValidateArgs holds as keyed, a bare one the
// one it holds as positional, and the words left are the others in the order
// typed.
//
// VALIDATES: the pair and the bare word are found first, last and behind another
// pair; a name typed as another leaf's value and a word of a rest-of-line text
// are not keywords.
// PREVENTS: a word of a free text, or a value spelled like the leaf, moved into
// the selector's place, where the command would act on a peer nobody named.
// MUTATION: keep read = words for a command with a rest leaf; the free text row
// then gives the selector "change".
func TestTakeLeafValueReadsAsTheBinder(t *testing.T) {
	selector := commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))
	family := commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{KeywordOnly: true}))
	force := commandtest.Must(command.NewFlagArg("force", command.ArgOptions{}))
	message := commandtest.Must(command.NewStringArg("message", nil, nil, command.ArgOptions{Rest: true}))
	plain := []command.ArgDef{selector, family, force}
	text := []command.ArgDef{selector, message}

	for _, test := range []struct {
		name  string
		defs  []command.ArgDef
		words []string
		want  command.LeafWord
	}{
		{"keyword alone", plain, []string{"selector", "*"}, command.LeafWord{Value: "*", Keyed: true}},
		{"keyword first", plain, []string{"selector", "edge1", "family", "ipv4/unicast"}, command.LeafWord{Value: "edge1", Keyed: true, Rest: []string{"family", "ipv4/unicast"}}},
		{"keyword last", plain, []string{"family", "ipv4/unicast", "selector", "edge1"}, command.LeafWord{Value: "edge1", Keyed: true, At: 2, Rest: []string{"family", "ipv4/unicast"}}},
		{"keyword after a flag", plain, []string{"force", "selector", "edge1"}, command.LeafWord{Value: "edge1", Keyed: true, At: 1, Rest: []string{"force"}}},
		{"keyword in any case", plain, []string{"SELECTOR", "edge1"}, command.LeafWord{Value: "edge1", Keyed: true}},
		{"keyword before a free text", text, []string{"selector", "edge1", "the", "selector", "change"}, command.LeafWord{Value: "edge1", Keyed: true, Rest: []string{"the", "selector", "change"}}},
		{"bare alone", plain, []string{"edge1"}, command.LeafWord{Value: "edge1"}},
		{"bare last", plain, []string{"family", "ipv4/unicast", "edge1"}, command.LeafWord{Value: "edge1", At: 2, Rest: []string{"family", "ipv4/unicast"}}},
		{"bare after a flag", plain, []string{"force", "edge1"}, command.LeafWord{Value: "edge1", At: 1, Rest: []string{"force"}}},
		{"bare before a name typed as a value", plain, []string{"edge1", "family", "selector"}, command.LeafWord{Value: "edge1", Rest: []string{"family", "selector"}}},
		{"word of a free text", text, []string{"edge1", "the", "selector", "change"}, command.LeafWord{Value: "edge1", Rest: []string{"the", "selector", "change"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			typed := slices.Clone(test.words)
			got, found := command.TakeLeafValue("clear demo", test.words, test.defs, nil, "selector")
			require.True(t, found)
			assert.Equal(t, test.want.Value, got.Value)
			assert.Equal(t, test.want.Keyed, got.Keyed)
			assert.Equal(t, test.want.At, got.At)
			assert.True(t, slices.Equal(test.want.Rest, got.Rest), "words left = %q, want %q", got.Rest, test.want.Rest)
			assert.Equal(t, typed, test.words, "the words of the caller are not changed")

			validated, err := command.ValidateArgs(test.words, test.defs, nil)
			require.NoError(t, err)
			bound, isBound := validated.Positional("selector")
			if test.want.Keyed {
				bound, isBound = validated.Keyed("selector")
			}
			require.True(t, isBound, "the binder must bind the word the reader took")
			assert.Equal(t, bound, got.Value)
		})
	}

	ordered := []command.ArgDef{
		commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true, PositionalOnly: true})),
		commandtest.Must(command.NewStringArg("group", nil, nil, command.ArgOptions{Mandatory: true, PositionalOnly: true})),
	}
	for _, test := range []struct {
		name  string
		defs  []command.ArgDef
		words []string
	}{
		{"no word", plain, nil},
		{"two bare words", plain, []string{"edge1", "edge2"}},
		{"a keyword with no value", plain, []string{"selector"}},
		{"a bare word beside a keyword with no value", plain, []string{"edge1", "family"}},
		{"a positional-only command", ordered, []string{"selector", "edge1"}},
	} {
		t.Run(test.name+" gives no one value", func(t *testing.T) {
			_, found := command.TakeLeafValue("clear demo", test.words, test.defs, nil, "selector")
			assert.False(t, found)
		})
	}
}

// TestWithCommandWordsKeepsTheChain asks whether a line given new command words
// names them in every field and still holds the chain it was read with.
//
// VALIDATES: Text, Words and TypedTokens all name the new words, a word holding
// a pipe stays one word, and the chain follows.
// PREVENTS: an authorizer that reads the text and one that reads the tokens
// judging two different lines.
// MUTATION: drop the loop over the chain; Text and TypedTokens lose `| count`.
func TestWithCommandWordsKeepsTheChain(t *testing.T) {
	const typed = "unregistered demo selector x | count"
	line, err := command.ReadDispatchLine(typed)
	require.NoError(t, err)

	moved, err := line.WithCommandWords([]string{"unregistered", "demo", "a|b"})
	require.NoError(t, err)
	assert.Equal(t, `unregistered demo "a|b" | count`, moved.Text())
	assert.Equal(t, []string{"unregistered", "demo", "a|b"}, moved.Words())
	assert.Equal(t, []string{"unregistered", "demo", "a|b", "|", "count"}, moved.TypedTokens())
	assert.Equal(t, typed, line.Text(), "the line it was read from is unchanged")
}

// TestLeadingWordsAnswersACopyOrRefuses asks whether a caller that names how
// many words it wants gets those words, or is told the line holds fewer.
//
// VALIDATES: the first words come back, a caller that changes them leaves the
// line as read, and a count past the command part is refused, the words of the
// pipe chain not counted.
// PREVENTS: a command name judged on a short answer, or on words another reader
// changed.
// MUTATION: answer l.words[:count] without the clone; the line then reads
// "changed".
func TestLeadingWordsAnswersACopyOrRefuses(t *testing.T) {
	line, err := command.ReadDispatchLine("unregistered demo x | count")
	require.NoError(t, err)

	words, held := line.LeadingWords(2)
	require.True(t, held)
	assert.Equal(t, []string{"unregistered", "demo"}, words)
	words[0] = "changed"
	assert.Equal(t, []string{"unregistered", "demo", "x"}, line.Words())

	words, held = line.LeadingWords(4)
	assert.False(t, held)
	assert.Empty(t, words)
}
