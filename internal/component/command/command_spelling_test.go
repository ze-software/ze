// Design: docs/architecture/api/commands.md -- the reader writes the words that name the command as Ze spells them
// Related: tail_judgment.go -- spellCommandWords, judgeCommandTail

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// spellingPath is the command the fixtures of this file name.
const spellingPath = "request demo pause"

// TestSpellCommandWords asks which words of a line's head change when the
// command was typed in other letters than Ze's.
//
// Method: the words are given as the matcher consumed them, so a head longer
// than the path holds a value for each word more.
//
// VALIDATES: each word of the path is written as the path writes it, and a value
// keeps its letters wherever it is typed.
// PREVENTS: a rule of a TACACS+ server on `request demo` passed by `REQUEST
// demo`, and a peer named `Edge1` handed on as `edge1`.
// MUTATION: make spellCommandWords answer head unchanged; every respelled row
// turns red.
func TestSpellCommandWords(t *testing.T) {
	for _, tt := range []struct {
		name      string
		head      []string
		want      []string
		respelled bool
	}{
		{"as Ze spells it", []string{"request", "demo", "pause"}, []string{"request", "demo", "pause"}, false},
		{"first word", []string{"REQUEST", "demo", "pause"}, []string{"request", "demo", "pause"}, true},
		{"last word", []string{"request", "demo", "Pause"}, []string{"request", "demo", "pause"}, true},
		{"value inside keeps its letters", []string{"Request", "demo", "Edge1", "PAUSE"}, []string{"request", "demo", "Edge1", "pause"}, true},
		{"value inside, command as Ze spells it", []string{"request", "demo", "Edge1", "pause"}, []string{"request", "demo", "Edge1", "pause"}, false},
		{"value after the last word keeps its letters", []string{"request", "DEMO", "pause", "Edge1"}, []string{"request", "demo", "pause", "Edge1"}, true},
		{"fewer words than the path", []string{"REQUEST", "demo pause"}, []string{"REQUEST", "demo pause"}, false},
		{"long s", []string{"reque\u017ft", "demo", "pau\u017fe"}, []string{"request", "demo", "pause"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, respelled := spellCommandWords(spellingPath, tt.head)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.respelled, respelled)
		})
	}
}

// TestReadersAnswerTheCommandAsSpelled asks for the line the one-shot reader,
// the stream reader and the formatter answer for a command typed in upper case.
//
// VALIDATES: the three answer one line, with the command as Ze spells it, and
// the words and the pipe chain after it as typed.
// PREVENTS: a stream authorized under other letters than the same line run once.
// MUTATION: drop the respelled head in judgeCommandTail; all three keep the
// upper-case words.
func TestReadersAnswerTheCommandAsSpelled(t *testing.T) {
	resolve := func(words []string) (CommandResolution, error) {
		return CommandResolution{
			Path: spellingPath, Consumed: 4, Known: true, HoldsArgDefs: true,
			ArgDefs: []ArgDef{spellingLeaf(t)},
		}, nil
	}
	const typed = `REQUEST Demo "Edge 1" PAUSE note "Keep This"  |  match Up`
	const want = `request demo "Edge 1" pause note "Keep This" | match Up`

	line, err := ReadDispatchLineWith(typed, resolve)
	require.NoError(t, err)
	assert.Equal(t, []string{"request", "demo", "Edge 1", "pause", "note", "Keep This"}, line.Words())
	assert.Equal(t, []string{"request", "demo", "Edge 1", "pause", "note", "Keep This", "|", "match", "Up"}, line.TypedTokens())

	streamed, err := ReadStreamLineWith(typed, StreamRenderingEngine, resolve)
	require.NoError(t, err)
	assert.Equal(t, line.Text(), streamed.Text(), "the stream route reads another line than the one-shot route")

	formatted, err := canonicalLineWith(typed, resolve)
	require.NoError(t, err)
	assert.Equal(t, line.Text(), formatted)

	again, err := canonicalLineWith(want, resolve)
	require.NoError(t, err)
	assert.Equal(t, want, again, "a line already in Ze's letters was rewritten")
}

// spellingLeaf answers the one leaf of spellingPath, taken by its keyword.
func spellingLeaf(t *testing.T) ArgDef {
	t.Helper()
	def, err := NewStringArg("note", nil, nil, ArgOptions{KeywordOnly: true})
	require.NoError(t, err)
	return def
}
