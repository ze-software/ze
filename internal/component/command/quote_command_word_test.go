// Design: docs/architecture/api/commands.md -- the pipe chain takes the invocation's quote grammar

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/configtext"
)

// TestQuoteCommandWordSurvivesTheLineReader writes each word with
// configtext.QuoteCommandWord into a command part and into a pipe chain, and
// reads both back with the line reader.
//
// VALIDATES: the reader answers the word whole, in the command part
// (scanInvocation) and in the chain (scanChain), for a word holding a pipe
// anywhere, a backslash, or a Unicode space.
// PREVENTS: a word such as `a|b` written bare and read back as `a` followed by
// the pipe operation `b`, or a backslash word refused as an invocation escape.
func TestQuoteCommandWordSurvivesTheLineReader(t *testing.T) {
	words := []string{"|", "a|b", "|x", "x|", `a\b`, "a\vb", "a b", "a b", "edge1"}
	for _, word := range words {
		written := configtext.QuoteCommandWord(word)

		scanned, err := scanInvocation("show probe "+written+" | json", true)
		require.NoError(t, err, "%q written as %s", word, written)
		assert.Equal(t, []string{"show", "probe", word}, scanned.tokens, "%q written as %s", word, written)

		chain, err := scanChain(" match " + written + " | json")
		require.NoError(t, err, "%q written as %s", word, written)
		assert.Equal(t, [][]string{{"match", word}, {"json"}}, chain.operations, "%q written as %s", word, written)
	}
}
