// Design: docs/guide/authorization.md -- a prefix is written as a command line is
// Related: authz.go -- PrefixWords, LinePrefix, writtenAsLine, Entry.matches, Entry.matchesExplicitAllow

package authz

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
)

// TestPrefixWrittenAsNoLineIs asks what a prefix entry does when no command line is
// written as its match is.
//
// Method: the dispatcher writes one space between two words and none at the ends,
// and quotes a word only when it has to. Each match below breaks that once, as a
// deny entry in an allowing section and as an allow entry, in a store nobody
// validated.
//
// VALIDATES: Entry.Validate refuses the match. The deny entry denies every command
// that reaches it, and the allow entry decides nothing.
// PREVENTS: `deny "request peer "` denying nothing, because the comparison asks for
// a space behind the one the entry ends with, and `deny "request peer \"edge1\""`
// denying nothing, because the line holds that name without quotes.
// MUTATION: drop the writtenAsLine check of Entry.matches; each deny verdict turns
// into allow. Drop the one of Entry.Validate; no match is refused.
func TestPrefixWrittenAsNoLineIs(t *testing.T) {
	const reached = "request peer edge1 disable"
	for _, test := range []struct{ name, match string }{
		{"space at the end", "request peer "},
		{"space at the start", " request peer"},
		{"two spaces between two words", "request  peer"},
		{"space alone", " "},
		{"tab between two words", "request\tpeer"},
		{"space behind a word in quotes", `request peer "edge 1" `},
		{"quotes around a word that needs none", `request peer "edge1"`},
		{"backslash outside quotes", `request peer edge\1`},
		{"quote inside a word", `request peer ed"ge1`},
		{"quote that never closes", `request peer "edge1`},
		{"escape a line does not write", `request peer "edge\x201"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			deny := Entry{Number: 10, Action: Deny, Match: test.match}
			allow := Entry{Number: 10, Action: Allow, Match: test.match}
			require.Error(t, deny.Validate())

			assert.Equal(t, Deny, entryCaseStore(deny, Allow).Authorize("op", reached, false), "deny entry")
			assert.Equal(t, Deny, entryCaseStore(allow, Deny).Authorize("op", reached, false), "allow entry, denying default")
			assert.Equal(t, Allow, entryCaseStore(allow, Allow).Authorize("op", reached, false), "allow entry, allowing default")
		})
	}
}

// TestPrefixKeepsTheSpacesInQuotes asks whether spaces inside a quoted word stay the
// word's own.
//
// VALIDATES: a prefix that holds two spaces inside quotes is accepted, denies the
// line with that word, and leaves the line with another one to the default.
// PREVENTS: a refusal of an entry that a line can begin with.
// MUTATION: cut at each space in PrefixWords, inside quotes too; the entry is
// refused.
func TestPrefixKeepsTheSpacesInQuotes(t *testing.T) {
	entry := Entry{Number: 10, Action: Deny, Match: `request peer "edge  1"`}
	require.NoError(t, entry.Validate())
	store := entryCaseStore(entry, Allow)
	assert.Equal(t, Deny, store.Authorize("op", `request peer "edge  1" disable`, false))
	assert.Equal(t, Allow, store.Authorize("op", `request peer "edge 1" disable`, false))
}

// TestPrefixTakesTheQuotesOfTheLine asks whether an entry that writes a word as the
// line does is compared with it, for each kind of word a line quotes.
//
// Method: aaa.CanonicalCommand writes both the entry and the lines, so the entry
// holds the quotes and the escapes of a line.
//
// VALIDATES: the entry is accepted, denies the line with that word, and leaves the
// line with another one to the default. LinePrefix answers the entry unchanged.
// PREVENTS: a refusal of an entry a line can begin with.
// MUTATION: refuse each word that begins with a quote in LinePrefix; every row but
// the plain word is refused.
func TestPrefixTakesTheQuotesOfTheLine(t *testing.T) {
	const path = "request peer"
	for _, test := range []struct{ name, word string }{
		{"plain", "edge1"},
		{"space", "edge 1"},
		{"quote", `edge"1`},
		{"backslash", `edge\1`},
		{"tab", "edge\t1"},
		{"empty", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry := Entry{Number: 10, Action: Deny, Match: aaa.CanonicalCommand(path, []string{test.word}, "")}
			require.NoError(t, entry.Validate())
			line, readable := LinePrefix(entry.Match)
			assert.True(t, readable)
			assert.Equal(t, entry.Match, line)

			store := entryCaseStore(entry, Allow)
			assert.Equal(t, Deny, store.Authorize("op", aaa.CanonicalCommand(path, []string{test.word, "disable"}, ""), false))
			assert.Equal(t, Allow, store.Authorize("op", aaa.CanonicalCommand(path, []string{"edge2", "disable"}, ""), false))
		})
	}
}

// TestExplicitGrantNeedsASpacedPrefix asks whether an allow entry no line is spaced
// as grants a command that needs an explicit grant.
//
// VALIDATES: the entry grants it with the spaces of a line, and not with one more at
// the end.
// PREVENTS: one entry that grants nothing to Authorize and private-key export to
// AuthorizeExplicit, which compares the words without their spaces.
// MUTATION: drop the writtenAsLine check of matchesExplicitAllow; the second verdict
// turns into allow.
func TestExplicitGrantNeedsASpacedPrefix(t *testing.T) {
	const path = "show pki certificate bundle pem"
	spaced := entryCaseStore(Entry{Number: 10, Action: Allow, Match: path}, Deny)
	assert.Equal(t, Allow, spaced.AuthorizeExplicit("op", path, path, false))
	stray := entryCaseStore(Entry{Number: 10, Action: Allow, Match: path + " "}, Deny)
	assert.Equal(t, Deny, stray.AuthorizeExplicit("op", path, path, false))
}
