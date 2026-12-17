// Detail: leftover_redirect.go -- providerWordRefusal, the why of a word typed after `<command> <p>`

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestProviderWordRefusalWhyKeepsTheChoiceRefusals proves the why of a word
// typed after `<command> <p>` that a redirect entry takes as a key's value
// still says why each of the command's own selector choices refused it, as
// on a line that selected no provider, before the entry's sentence: on the
// real show rib, `show rib bgp fe80` is told that an IPv6 start is written
// with at least one colon, beside being read as a peer.
//
// VALIDATES: spec-show-rib-4-bgp-commands AC-6 (D-2), the round-1 test
// judge's addition H: the guidance of a refused IP form survives a keyed
// redirect.
// PREVENTS: the reasons of the refused selector choices dropped from the why
// whenever a redirect entry takes the word.
func TestProviderWordRefusalWhyKeepsTheChoiceRefusals(t *testing.T) {
	setUpRedirectProviders(t)

	refusal := refusalOf(t, "show rib bgp member-a", providerResolver)
	assert.Equal(t, "show rib bgp | limit peer member-a", refusal.Fix())
	assert.Contains(t, refusal.Why(), "a test-fragment", "the why says why the prefix choice refused the word")
	assert.Contains(t, refusal.Why(), "a name is a peer", "the why keeps the sentence of the entry that took it")
}

// TestKeyWhyReadsTheFirstEntryNamingTheKey proves keyWhy, which gives a word
// a selector choice of `<command>` took after `<command> <p>` the sentence
// the redirects state for that choice's key: the first entry naming the key,
// the command's own redirect read before the protocol's, and no sentence
// when no entry names the key or the one that does states none.
//
// VALIDATES: spec-show-rib-4-bgp-commands AC-6 (D-2), the round-1 test
// judge's addition L: `show rib bgp 10.1.1.1` carries the sentence of the
// longest-match entry.
// PREVENTS: a second entry's sentence read before the first, or an empty
// sentence written as one.
func TestKeyWhyReadsTheFirstEntryNamingTheKey(t *testing.T) {
	own := []RedirectEntry{{Key: "table", Why: "a word names a table"}, {Key: "exact"}}
	provider := []RedirectEntry{
		{Key: "longest-match", Why: "an address selects its longest match"},
		{Key: "table", Why: "a provider table"},
		{Key: "exact", Why: "a prefix selects itself"},
	}

	sentence, named := keyWhy("longest-match", own, provider)
	assert.True(t, named)
	assert.Equal(t, "an address selects its longest match", sentence)

	sentence, named = keyWhy("table", own, provider)
	assert.True(t, named)
	assert.Equal(t, "a word names a table", sentence, "the command's own redirect is read first")

	_, named = keyWhy("exact", own, provider)
	assert.False(t, named, "the first entry naming exact states no sentence")

	_, named = keyWhy("prefix", own, provider)
	assert.False(t, named, "no entry names prefix")
}
