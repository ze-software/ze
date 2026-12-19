//go:build ze_bgp

// Design: docs/architecture/api/commands.md -- where the dispatcher writes a command's selector in the line it authorizes
// Related: authz_match_test.go -- storeWithEditMatches, and the config permission strings

package infra

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
)

// The commands below are the BGP ones, so the file carries the ze_bgp tag. The
// external tests of this package link plugin/all, which brings their modules.

// TestUnknownMatchEntriesReadsTheSelectorInItsPlace asks whether an entry is
// compared with the line the dispatcher authorizes, where a mandatory selector
// stands between the words of the command.
//
// Method: entries on the commands of the real YANG model, one at a time.
//
// VALIDATES: an entry that names a peer, with or without the words after it, is
// known; an entry on those words with no peer in front of them is reported, for
// each of the three groupings that declare a selector.
// PREVENTS: a warning on `request peer 192.0.2.9 pause`, which works, and no
// warning on `request peer pause`, which never matches.
// MUTATION: answer false from the selector arm of entryReaches only for an empty
// word; every entry that leaves the selector out is then known.
func TestUnknownMatchEntriesReadsTheSelectorInItsPlace(t *testing.T) {
	for _, test := range []struct {
		match string
		known bool
		// form is the line the operator is shown for an entry that leaves the
		// selector out, and fix what to write or run.
		form string
		fix  string
	}{
		{"request peer", true, "", ""},
		{"request peer 192.0.2.9", true, "", ""},
		{"request peer 192.0.2.9 pause", true, "", ""},
		{"REQUEST peer Edge1 PAUSE", true, "", ""},
		{"request peer * pause", true, "", ""},
		{`request peer " 192.0.2.9" pause`, true, "", ""},
		{"request peer edge1 disable maintenance", true, "", ""},
		{"request peer pause", false, "request peer <selector> pause",
			`match "^request peer [^ \"]+ pause( |$)" with regex true, or one entry for each value`},
		{"request peer teardown", false, "request peer <selector> teardown",
			`match "^request peer [^ \"]+ teardown( |$)" with regex true, or one entry for each value`},
		{"REQUEST peer PAUSE", false, "request peer <selector> pause",
			`match "^request peer [^ \"]+ pause( |$)" with regex true, or one entry for each value`},
		{"request peer 192.0.2.9 pausee", false, "", `ze show command help "request"`},
		{"request peer 192.0.2.9  pause", false, "", `ze show command help "request"`},
		{"send bgp 192.0.2.9 withdraw", true, "", ""},
		{"send bgp withdraw", false, "send bgp <selector> withdraw",
			`match "^send bgp [^ \"]+ withdraw( |$)" with regex true, or one entry for each value`},
		{"update bgp peer edge1 prefix", true, "", ""},
		{"update bgp peer prefix", false, "update bgp peer <selector> prefix",
			`match "^update bgp peer [^ \"]+ prefix( |$)" with regex true, or one entry for each value`},
	} {
		t.Run(test.match, func(t *testing.T) {
			unknown, err := unknownMatchEntries(storeWithEditMatches(t, test.match))

			require.NoError(t, err)
			if test.known {
				assert.Empty(t, unknown)
				return
			}
			assert.Equal(t, []unknownMatchEntry{{profile: "operator", section: "edit", number: 10, action: authz.Allow,
				match: test.match, form: test.form, fix: test.fix}}, unknown)
		})
	}
}

// TestUnknownMatchEntriesOnCommandsWithNoInnerSelector asks whether the entries
// on every other command keep their verdict: the words of the path, then any
// argument or pipe.
//
// VALIDATES: a command whose selector follows its whole path is known with and
// without one; a command with no selector is known as a prefix of its path, as
// its path, and with a pipe after it.
// PREVENTS: `show bg` read as known because the letters of `show bgp` begin with
// it, where the authorizer stops at a word boundary.
// MUTATION: compare a keyword with strings.HasPrefix in entryReaches; `show bg`
// is then known.
func TestUnknownMatchEntriesOnCommandsWithNoInnerSelector(t *testing.T) {
	for _, test := range []struct {
		match string
		known bool
	}{
		{"clear bgp rib out", true},
		{"clear bgp rib out 192.0.2.9", true},
		{"clear bgp rib out 192.0.2.9 family ipv4/unicast", true},
		{"show", true},
		{"show bgp", true},
		{"show rib | limit protocol bgp", true},
		{"show bg", false},
		{"show bgp ", false},
		{"clear bgp ribs", false},
	} {
		t.Run(test.match, func(t *testing.T) {
			unknown, err := unknownMatchEntries(storeWithEditMatches(t, test.match))

			require.NoError(t, err)
			assert.Equal(t, test.known, len(unknown) == 0)
		})
	}
}
