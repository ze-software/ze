// Design: docs/guide/authorization.md -- the entries validation refuses
// Related: authz.go -- validateAuthorizationProfile, sameNumberEntries, uncomparableEntry, extractAuthzSection

package infra_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestEntriesThatCannotDecideAreRefused asks what happens to a section whose
// entries cannot decide as written: a prefix written as no line is, and two entries
// with one number.
//
// Method: each section allows by default, and its deny entry is meant for
// `request peer edge1 disable`. The same text goes through the loader a reload uses
// and through the one a start uses.
//
// VALIDATES: the reload refuses it, naming the entry under the key the operator
// wrote and the command that corrects it. The start keeps the profile, and the
// command is denied.
// PREVENTS: a deny entry that denies nothing, two entries whose order changes from
// load to load, and a correction that names entry 10 where the file holds 010.
// MUTATION: drop the writtenAsLine check of Entry.Validate, or the taken branch of
// validateAuthorizationProfile; the reload accepts those rows. Compare the number
// alone in extractAuthzSection; the allow entry of the last row decides. Write
// entry.Number in uncomparableEntry; the row with 010 names 10.
func TestEntriesThatCannotDecideAreRefused(t *testing.T) {
	const unlike = ` is not written as a command line is: one space between two words, none at its ends, and quotes only around a word that is empty or holds white space, a quote or a backslash`
	for _, test := range []struct{ name, entries, problem, fix string }{
		{
			"space at the end",
			`entry 10 { action deny; match "request peer "; }`,
			`authorization profile "noc", edit entry 10: "request peer "` + unlike,
			`set system authorization profile noc edit entry 10 match "request peer"`,
		},
		{
			"two spaces, and a quoted word that keeps its own",
			`entry 10 { action deny; match "request  peer \"edge  1\""; }`,
			`authorization profile "noc", edit entry 10: "request  peer \"edge  1\""` + unlike,
			`set system authorization profile noc edit entry 10 match "request peer \"edge  1\""`,
		},
		{
			"space alone",
			`entry 10 { action deny; match " "; }`,
			`authorization profile "noc", edit entry 10: " "` + unlike,
			`set system authorization profile noc edit entry 10 match "<command>"`,
		},
		{
			"quotes around a word that needs none",
			`entry 10 { action deny; match "request peer \"edge1\""; }`,
			`authorization profile "noc", edit entry 10: "request peer \"edge1\""` + unlike,
			`set system authorization profile noc edit entry 10 match "request peer edge1"`,
		},
		{
			"two spaces and quotes around a word that needs none",
			`entry 10 { action deny; match "request  peer \"edge1\""; }`,
			`authorization profile "noc", edit entry 10: "request  peer \"edge1\""` + unlike,
			`set system authorization profile noc edit entry 10 match "request peer edge1"`,
		},
		{
			"backslash outside quotes",
			`entry 10 { action deny; match "request peer edge\\1"; }`,
			`authorization profile "noc", edit entry 10: "request peer edge\\1"` + unlike,
			`set system authorization profile noc edit entry 10 match "request peer \"edge\\\\1\""`,
		},
		{
			"quote that never closes",
			`entry 10 { action deny; match "request peer \"edge1"; }`,
			`authorization profile "noc", edit entry 10: "request peer \"edge1"` + unlike,
			`set system authorization profile noc edit entry 10 match "<command>"`,
		},
		{
			"key with a leading zero",
			`entry 010 { action deny; }`,
			`authorization profile "noc", edit entry 010 has no match`,
			`set system authorization profile noc edit entry 010 match "<command>"`,
		},
		{
			"one number twice",
			`entry 010 { action allow; match "request peer"; } entry 10 { action deny; match "request peer edge1"; }`,
			`authorization profile "noc", edit entries 010 and 10 have the same number`,
			`rename system authorization profile noc edit entry 10 to <another number>`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := `system { authorization { profile noc { edit { default-action allow; ` + test.entries + ` } } } }`

			_, err := config.LoadReloadConfig(input, "test.conf", nil, nil)
			require.ErrorIs(t, err, config.ErrCustomValidation)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "the refusal must be an operator error")
			assert.Equal(t, test.problem, refusal.Problem())
			assert.Equal(t, test.fix, refusal.Fix())

			result, err := config.ReadConfigForStart(input, "test.conf", nil)
			require.NoError(t, err)
			require.Len(t, result.ExcludedBlocks, 1)
			assert.ErrorContains(t, result.ExcludedBlocks[0].Cause, test.problem)
			store, err := infra.ExtractAuthzStore(result.Tree)
			require.NoError(t, err)
			assert.Equal(t, authz.Deny, store.AuthorizeWithProfiles("op", []string{"noc"}, "request peer edge1 disable", false))
		})
	}
}
