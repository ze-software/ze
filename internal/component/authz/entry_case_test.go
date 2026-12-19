// Design: docs/guide/authorization.md -- a profile entry ignores the case of the command
// Related: authz.go -- compileEntryRegexp, asciiSpelling, Entry.matches, Store.AddProfile

package authz

import (
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// entryCaseStore answers a store whose user "op" is judged by one entry in both
// sections, each section defaulting to fallback. No test here validates the
// profile first, so the pattern is compiled where the daemon compiles it.
func entryCaseStore(entry Entry, fallback Action) *Store {
	section := Section{Default: fallback, Entries: []Entry{entry}}
	store := NewStore()
	store.AddProfile(Profile{Name: "case", Run: section, Edit: section})
	store.AssignProfiles("op", []string{"case"})
	return store
}

// TestRegexEntryIgnoresCase asks whether a regex entry gives a command the
// verdict it gives the same command in other letters.
//
// Method: one entry, as a deny entry in an allowing section and as an allow entry
// in a denying one. The dispatcher runs every spelling below.
//
// VALIDATES: each spelling is matched, whatever the case of the pattern, with
// alternatives and with a leading (?i); a (?-i:...) group still compares its own
// letters exactly.
// PREVENTS: `deny "^request peer .+ pause( |$)"` passed by `REQUEST peer
// 192.0.2.9 PAUSE`.
// MUTATION: compile the pattern without (?i) in compileEntryRegexp; every row
// whose letters differ from the pattern goes red.
func TestRegexEntryIgnoresCase(t *testing.T) {
	for _, test := range []struct {
		name    string
		pattern string
		command string
		matched bool
	}{
		{"letters of the pattern", `^request peer .+ pause( |$)`, "request peer 192.0.2.9 pause", true},
		{"first word in upper case", `^request peer .+ pause( |$)`, "REQUEST peer 192.0.2.9 pause", true},
		{"last word in upper case", `^request peer .+ pause( |$)`, "request peer 192.0.2.9 PAUSE", true},
		{"pattern in upper case", `^RESTART$`, "restart", true},
		{"second alternative", `^restart$|^kill$`, "KILL", true},
		{"leading (?i)", `(?i)^restart$`, "RESTART", true},
		{"another command", `^request peer .+ pause( |$)`, "REQUEST peer 192.0.2.9 RESUME", false},
		{"excluded class, upper-case letters", `^request peer [^a-z]+ disable$`, "request peer EDGE1 disable", false},
		{"exact group, same letters", `^request peer (?-i:Edge-A) pause$`, "REQUEST peer Edge-A pause", true},
		{"exact group, other letters", `^request peer (?-i:Edge-A) pause$`, "request peer edge-a pause", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			deny := entryCaseStore(Entry{Number: 10, Action: Deny, Match: test.pattern, Regex: true}, Allow)
			allow := entryCaseStore(Entry{Number: 10, Action: Allow, Match: test.pattern, Regex: true}, Deny)
			underDeny, underAllow := Allow, Deny
			if test.matched {
				underDeny, underAllow = Deny, Allow
			}
			assert.Equal(t, underDeny, deny.Authorize("op", test.command, false), "deny entry")
			assert.Equal(t, underAllow, allow.Authorize("op", test.command, false), "allow entry")
		})
	}
}

// TestDenyEntryCoversLettersReadAsASCII asks whether a deny entry covers a
// command typed with a letter outside ASCII that the dispatcher reads as an
// ASCII one.
//
// Method: the long s and the Kelvin sign, which strings.EqualFold matches in a
// built-in command's words, and the capital I with a dot, which strings.ToLower
// turns into i where a plugin's command is looked up. The first assertion holds
// each letter to that claim.
//
// VALIDATES: a prefix entry and a regex entry both deny each spelling.
// PREVENTS: `deny "request peer edge1 disable"` passed by `request peer edge1
// di\u017fable`, which runs the command.
// MUTATION: answer text unchanged from asciiSpelling; the long s passes the
// prefix entry and the capital I with a dot passes the regex entry.
func TestDenyEntryCoversLettersReadAsASCII(t *testing.T) {
	for _, test := range []struct{ name, typed, read string }{
		{"long s", "request peer edge1 di\u017fable", "request peer edge1 disable"},
		{"Kelvin sign", "update bgp pac\u212aage", "update bgp package"},
		{"capital I with a dot", "request demo l\u0130st", "request demo list"},
	} {
		t.Run(test.name, func(t *testing.T) {
			lowered := strings.ToLower(test.typed) // EqualFold does not match the capital I with a dot.
			runs := strings.EqualFold(test.typed, test.read) || lowered == test.read
			require.True(t, runs, "the dispatcher must read the line as the command")

			prefix := entryCaseStore(Entry{Number: 10, Action: Deny, Match: test.read}, Allow)
			assert.Equal(t, Deny, prefix.Authorize("op", test.typed, false), "prefix entry")

			regex := entryCaseStore(Entry{Number: 10, Action: Deny, Match: "^" + test.read + "$", Regex: true}, Allow)
			assert.Equal(t, Deny, regex.Authorize("op", test.typed, false), "regex entry")
		})
	}
}

// TestExplicitGrantIgnoresCase asks whether a command that needs an explicit
// grant gets one verdict in lower and upper case.
//
// Method: the one command Ze ships that needs an explicit grant, on a line scoped
// to one certificate by the pipe stage the guide gives.
//
// VALIDATES: a pattern too broad to grant the command in lower case grants it in
// no case, one that compares a command word exactly included. A deny entry on one
// certificate covers it in upper case, and a targeted pattern grants the command
// in both.
// PREVENTS: private-key export granted to a user whose broad pattern is refused
// only for the lower-case line, and an upper-case line passing a deny entry on
// one certificate.
// MUTATION: compile the pattern without (?i) in compileEntryRegexp; every
// upper-case verdict changes. Drop the spellCanonical call of authorizeExplicit;
// the pattern with an exact word grants the upper-case line.
func TestExplicitGrantIgnoresCase(t *testing.T) {
	const (
		path  = "show pki certificate bundle pem"
		typed = "show pki certificate bundle pem confirm | limit name dev-1"
	)
	for _, test := range []struct {
		name    string
		entries []Entry
		want    Action
	}{
		{"broad pattern", []Entry{{Number: 10, Action: Allow, Match: "^show pki certificate .* (pem|name)", Regex: true}}, Deny},
		{"broad pattern with an exact word", []Entry{{Number: 10, Action: Allow, Match: "^(?-i:show) pki certificate .* (pem|name)", Regex: true}}, Deny},
		{"deny on the certificate before a grant of all", []Entry{
			{Number: 10, Action: Deny, Match: "limit name dev-1$", Regex: true},
			{Number: 20, Action: Allow, Match: path},
		}, Deny},
		{"targeted pattern", []Entry{{Number: 10, Action: Allow, Match: "^show pki certificate bundle pem confirm [|] limit name dev-[12]$", Regex: true}}, Allow},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := NewStore()
			store.AddProfile(Profile{Name: "export", Edit: Section{Default: Deny, Entries: test.entries}})
			store.AssignProfiles("op", []string{"export"})

			assert.Equal(t, test.want, store.AuthorizeExplicit("op", path, typed, false), "lower case")
			assert.Equal(t, test.want, store.AuthorizeExplicit("op", path, strings.ToUpper(typed), false), "upper case")
		})
	}
}

// TestEntryNothingCanBeComparedWith asks what an entry does when no command can
// be compared with it, because it has no match or its pattern does not compile.
//
// Method: the entry stands behind one that allows `show version`, as a deny entry
// and as an allow entry, in a store nobody validated. The user's second profile
// allows every `request` command.
//
// VALIDATES: a deny entry denies every command that reaches it, whatever the
// second profile or an explicit grant behind it says. An allow entry decides
// nothing. The entry in front keeps its verdict.
// PREVENTS: `deny "^request (peer"` denying nothing, and an allow entry with an
// empty pattern, which matches every line, granting everything.
// MUTATION: answer false in Entry.matches for an entry nothing can be compared
// with; every deny verdict of the deny entry turns into allow.
func TestEntryNothingCanBeComparedWith(t *testing.T) {
	const (
		inFront = "show version"
		reached = "request peer edge1 disable"
		granted = "show pki certificate bundle pem"
	)
	for _, test := range []struct {
		name  string
		entry Entry
	}{
		{"pattern that does not compile", Entry{Number: 20, Match: "^request (peer", Regex: true}},
		{"no match", Entry{Number: 20}},
		{"no match, regular expression", Entry{Number: 20, Regex: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := func(action, fallback Action) *Store {
				entry := test.entry
				entry.Action = action
				answer := NewStore()
				answer.AddProfile(Profile{Name: "first", Edit: Section{Default: fallback, Entries: []Entry{
					{Number: 10, Action: Allow, Match: inFront},
					entry,
					{Number: 30, Action: Allow, Match: granted},
				}}})
				answer.AddProfile(Profile{Name: "second", Edit: Section{Default: Deny, Entries: []Entry{
					{Number: 10, Action: Allow, Match: "request"},
				}}})
				answer.AssignProfiles("op", []string{"first", "second"})
				answer.AssignProfiles("one", []string{"first"})
				return answer
			}

			deny := store(Deny, Allow)
			assert.Equal(t, Allow, deny.Authorize("op", inFront, false), "the entry in front decides")
			assert.Equal(t, Deny, deny.Authorize("one", reached, false), "deny entry, allowing default")
			assert.Equal(t, Deny, deny.Authorize("op", reached, false), "deny entry, allowing second profile")
			assert.Equal(t, Deny, deny.AuthorizeExplicit("op", granted, granted, false), "deny entry, explicit grant behind it")

			assert.Equal(t, Deny, store(Allow, Deny).Authorize("one", reached, false), "allow entry, denying default")
			assert.Equal(t, Allow, store(Allow, Allow).Authorize("one", reached, false), "allow entry, allowing default")
			assert.Equal(t, Allow, store(Allow, Deny).AuthorizeExplicit("op", granted, granted, false), "allow entry, explicit grant behind it")
		})
	}
}

// TestInvalidRegexNamesThePatternAsWritten asks whether the refusal of a pattern
// shows the operator the text of the configuration.
//
// VALIDATES: the error holds the pattern and no flag Ze adds to it.
// PREVENTS: an operator searching the configuration for a `(?i)` nobody wrote.
// MUTATION: compile only "(?i)" + match in compileEntryRegexp; the parser then
// prints the pattern with the flag.
func TestInvalidRegexNamesThePatternAsWritten(t *testing.T) {
	entry := Entry{Number: 10, Action: Deny, Match: "^request (peer", Regex: true}
	err := entry.Validate()
	require.ErrorContains(t, err, "^request (peer")
	assert.NotContains(t, err.Error(), "(?i)")
}

// TestAddProfileCompilesForConcurrentReaders asks whether a profile nobody
// validated, as the daemon adds it at boot, is read by several sessions without
// one of them writing it.
//
// VALIDATES: the entry the store holds is compiled before the first command, the
// caller's own entry is left alone, and concurrent readers get one verdict.
// PREVENTS: two sessions that write one entry's compiled pattern under the read
// lock (the race detector reports it).
// MUTATION: drop the loop of AddProfile; the stored entry is not compiled.
func TestAddProfileCompilesForConcurrentReaders(t *testing.T) {
	section := Section{Default: Allow, Entries: []Entry{{Number: 10, Action: Deny, Match: "^restart$", Regex: true}}}
	store := NewStore()
	store.AddProfile(Profile{Name: "case", Edit: section})
	store.AssignProfiles("op", []string{"case"})

	store.WalkEntries(func(_, _ string, entry Entry) {
		assert.NotNil(t, entry.compiled)
	})
	assert.Nil(t, section.Entries[0].compiled)

	var readers sync.WaitGroup
	verdicts := make([]Action, 8)
	for i := range verdicts {
		readers.Go(func() { verdicts[i] = store.Authorize("op", "RESTART", false) })
	}
	readers.Wait()
	for _, verdict := range verdicts {
		assert.Equal(t, Deny, verdict)
	}
}
