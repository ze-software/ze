// Design: docs/architecture/api/commands.md -- a line that gives its selector twice is refused
// Related: keyword_value_test.go -- the lines that give a leaf one value
package command_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
)

// TestTakeLeafValueReportsARepeatedKeyword asks whether a line that types a leaf's
// keyword again after its value is answered as giving the leaf two values.
//
// VALIDATES: a second pair and a free text that starts with the keyword set
// Repeated, with the first value answered and both pairs left out of the rest;
// the keyword inside the text, or behind the text's own keyword, does not.
// PREVENTS: the dispatcher taking the first of two peers, with the second one
// left in the line or sent as a message.
// MUTATION: answer the first pair as soon as it is found; the rows that want
// Repeated go red.
func TestTakeLeafValueReportsARepeatedKeyword(t *testing.T) {
	selector := commandtest.Must(command.NewStringArg("selector", nil, nil, command.ArgOptions{Mandatory: true}))
	family := commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{KeywordOnly: true}))
	message := commandtest.Must(command.NewStringArg("message", nil, nil, command.ArgOptions{Rest: true}))
	plain := []command.ArgDef{selector, family}
	text := []command.ArgDef{selector, message}

	for _, test := range []struct {
		name  string
		defs  []command.ArgDef
		words []string
		want  command.LeafWord
	}{
		{"two pairs", plain, []string{"selector", "edge1", "selector", "edge2"}, command.LeafWord{Value: "edge1", Keyed: true, Repeated: true}},
		{"two pairs around another", plain, []string{"selector", "edge1", "family", "ipv4/unicast", "Selector", "edge2"}, command.LeafWord{Value: "edge1", Keyed: true, Repeated: true, Rest: []string{"family", "ipv4/unicast"}}},
		{"a second keyword with no value", plain, []string{"selector", "edge1", "selector"}, command.LeafWord{Value: "edge1", Keyed: true, Repeated: true}},
		{"a pair that starts a free text", text, []string{"selector", "edge1", "selector", "edge2", "down"}, command.LeafWord{Value: "edge1", Keyed: true, Repeated: true, Rest: []string{"down"}}},
		{"bare, then a pair that starts a free text", text, []string{"edge1", "selector", "edge2"}, command.LeafWord{Value: "edge1", Repeated: true}},
		{"the keyword behind the text's own", text, []string{"selector", "edge1", "message", "selector", "edge2"}, command.LeafWord{Value: "edge1", Keyed: true, Rest: []string{"message", "selector", "edge2"}}},
		{"the keyword inside the text", text, []string{"edge1", "the", "selector", "edge2"}, command.LeafWord{Value: "edge1", Rest: []string{"the", "selector", "edge2"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			typed := slices.Clone(test.words)
			got, found := command.TakeLeafValue("clear demo", test.words, test.defs, nil, "selector")
			require.True(t, found)
			assert.Equal(t, test.want.Value, got.Value)
			assert.Equal(t, test.want.Keyed, got.Keyed)
			assert.Equal(t, test.want.Repeated, got.Repeated)
			assert.Equal(t, test.want.At, got.At)
			assert.True(t, slices.Equal(test.want.Rest, got.Rest), "words left = %q, want %q", got.Rest, test.want.Rest)
			assert.Equal(t, typed, test.words, "the words of the caller are not changed")
		})
	}

	_, found := command.TakeLeafValue("clear demo", []string{"selector", "edge1", "family"}, plain, nil, "selector")
	assert.False(t, found, "a last keyword with no value is for ValidateArgs to refuse")
}
