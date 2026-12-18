// Design: docs/architecture/api/commands.md -- every spelling of a command's selector is read as the one its usage shows
// Related: selector_keyword_test.go -- keywordDispatcher, and the keyword spelling alone

package server

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
)

// The peers of the profile entries below.
const (
	spellingDenied  = "192.0.2.9"
	spellingAllowed = "192.0.2.7"
)

// selectorShape is one shape a command's usage gives its selector, with every
// spelling the dispatcher takes.
type selectorShape struct {
	name string
	// path is the registered command.
	path string
	// before is the words the usage writes in front of the selector.
	before string
	// spellings are lines that run path, each with P where the peer is typed.
	spellings []string
}

// selectorShapes answers the shapes keywordDispatcher registers whose selector
// moves beside no free text (TestSelectorGivenTwiceIsRefused has those).
func selectorShapes() []selectorShape {
	return []selectorShape{
		{"selector after the path", keywordTrailing, keywordTrailing, []string{
			"clear demo out P",
			`clear demo out "P"`,
			"clear demo out P family ipv4/unicast",
			"clear demo out selector P",
			`clear demo out selector "P"`,
			"clear demo out family ipv4/unicast selector P",
			"clear demo out family ipv4/unicast P",
			`clear demo out family ipv4/unicast "P"`,
			"clear P demo out",
			`clear "P" demo out`,
			"clear demo P out",
			"clear demo P out family ipv4/unicast",
		}},
		{"selector after a word of the path", keywordAnchored, "request demo", []string{
			"request demo P teardown 2",
			`request demo "P" teardown 2`,
			"request demo teardown 2 selector P",
			"request demo teardown selector P 2",
			"request demo teardown P subcode 2",
			"request demo teardown subcode 2 P",
			`request demo teardown subcode 2 "P"`,
			"request P demo teardown 2",
			`request "P" demo teardown 2`,
		}},
		{"command with no selector guard", keywordUnguarded, keywordUnguarded, []string{
			"request demo release P",
			`request demo release "P"`,
			"request demo release selector P",
			"request demo release family ipv4/unicast selector P",
			"request demo release family ipv4/unicast P",
			"request P demo release",
			"request demo P release",
		}},
		{"beside a mandatory leaf with a pattern", keywordPatterned, "request demo", []string{
			"request demo P refresh ipv4/unicast",
			"request demo P refresh family ipv4/unicast",
			"request demo refresh selector P ipv4/unicast",
			"request demo refresh family ipv4/unicast selector P",
			"request demo refresh family ipv4/unicast P",
			"request P demo refresh ipv4/unicast",
		}},
		{"beside a mandatory leaf with no pattern", keywordLoose, "send demo", []string{
			"send demo P withdraw tag maint",
			"send demo P withdraw tag key maint value a",
			"send demo withdraw tag selector P maint",
			"send demo withdraw tag key maint selector P value a",
			"send demo withdraw tag key maint P",
		}},
	}
}

// denyEntry answers a section that allows every command but the ones match
// begins.
func denyEntry(match string) authz.Section {
	return authz.Section{Default: authz.Allow, Entries: []authz.Entry{{Number: 10, Action: authz.Deny, Match: match}}}
}

// allowEntry answers a section that refuses every command but the ones match
// begins.
func allowEntry(match string) authz.Section {
	return authz.Section{Default: authz.Deny, Entries: []authz.Entry{{Number: 10, Action: authz.Allow, Match: match}}}
}

// dispatchScoped dispatches line as a user whose one profile holds edit, judged
// by the real profile store, and answers the calls the handlers received.
func dispatchScoped(t *testing.T, edit authz.Section, line string) ([]keywordCall, error) {
	t.Helper()
	d, calls := keywordDispatcher(t)
	store := authz.NewStore()
	store.AddProfile(authz.Profile{Name: keywordOperator, Run: authz.Section{Default: authz.Deny}, Edit: edit})
	store.AssignProfiles(keywordOperator, []string{keywordOperator})
	d.SetAuthorizer(authz.StoreAuthorizer{Store: store})
	_, err := d.Dispatch(&CommandContext{Username: keywordOperator}, line)
	return *calls, err
}

// TestSelectorSpellingsGetOneVerdict asks whether one profile entry gives the
// same verdict for every spelling of a command's selector.
//
// Method: the real profile store. Each spelling is dispatched with a denied and
// an allowed peer, under a deny entry that names the denied peer, under an allow
// entry that names the allowed one, and under a deny entry on the words the
// usage writes in front of the selector.
//
// VALIDATES: the denied peer is refused and no handler runs; the allowed peer
// runs the command on that peer and no other.
// PREVENTS: `deny clear bgp rib out 192.0.2.9` passed by `clear bgp rib out
// family ipv4/unicast 192.0.2.9`, and `deny clear bgp` by `clear 192.0.2.9 bgp
// rib out`.
// MUTATION: make placeSelector leave a bare word where it is typed, or
// placeInlineSelector return nil; the denied peer then passes in the spellings
// that end with a bare word, or that type it between two path words.
func TestSelectorSpellingsGetOneVerdict(t *testing.T) {
	for _, shape := range selectorShapes() {
		for _, spelling := range shape.spellings {
			t.Run(shape.name+"/"+spelling, func(t *testing.T) {
				denied := strings.ReplaceAll(spelling, "P", spellingDenied)
				allowed := strings.ReplaceAll(spelling, "P", spellingAllowed)

				for _, refused := range []struct {
					why  string
					edit authz.Section
					line string
				}{
					{"deny entry on the peer", denyEntry(shape.before + " " + spellingDenied), denied},
					{"allow entry on another peer", allowEntry(shape.before + " " + spellingAllowed), denied},
					{"deny entry on the command", denyEntry(shape.before), allowed},
				} {
					calls, err := dispatchScoped(t, refused.edit, refused.line)
					require.ErrorIs(t, err, ErrUnauthorized, refused.why)
					assert.Empty(t, calls, refused.why)
				}

				for _, served := range []struct {
					why  string
					edit authz.Section
				}{
					{"deny entry on another peer", denyEntry(shape.before + " " + spellingDenied)},
					{"allow entry on the peer", allowEntry(shape.before + " " + spellingAllowed)},
				} {
					calls, err := dispatchScoped(t, served.edit, allowed)
					require.NoError(t, err, served.why)
					require.Len(t, calls, 1, served.why)
					assert.Equal(t, shape.path, calls[0].path, served.why)
					assert.Equal(t, spellingAllowed, calls[0].value, served.why)
				}
			})
		}
	}
}

// TestProfileEntryComparesTheSelectorAsText pins what a profile entry does not
// do: resolve a selector to the peers it names. docs/guide/authorization.md
// tells the administrator so, under "What string gets matched".
//
// VALIDATES: a selector that covers the denied peer without spelling its
// address passes a deny entry on that address, and an allow entry on one
// address in a denying section refuses each of them.
// PREVENTS: the guide promising that a deny entry confines a user to the other
// peers, and an allow entry widened by a list, a pattern or an exclusion.
// MUTATION: default the section of allowEntry to allow; every refusal goes red.
func TestProfileEntryComparesTheSelectorAsText(t *testing.T) {
	for _, selector := range []string{
		"*",
		"192.0.2.*",
		spellingAllowed + "," + spellingDenied,
		"!" + spellingAllowed,
		"edge9",
		spellingDenied + ":179",
		" " + spellingDenied,
	} {
		t.Run(selector, func(t *testing.T) {
			line := keywordTrailing + " " + strconv.Quote(selector)

			calls, err := dispatchScoped(t, denyEntry(keywordTrailing+" "+spellingDenied), line)
			require.NoError(t, err)
			require.Len(t, calls, 1)
			assert.Equal(t, selector, calls[0].value)

			calls, err = dispatchScoped(t, allowEntry(keywordTrailing+" "+spellingAllowed), line)
			require.ErrorIs(t, err, ErrUnauthorized)
			assert.Empty(t, calls)
		})
	}
}

// The two regular expressions docs/guide/authorization.md gives for `request peer
// pause` on every peer.
const (
	guideAllowPause = `(?i)^request peer [^ "]+ pause( |$)`
	guideDenyPause  = `(?i)^request peer .+ pause( |$)`
)

// dispatchGuideLine dispatches line as a user whose one profile holds edit,
// judged by the real profile store, to the commands the guide names, and answers
// each command that ran with the selector its handler read.
func dispatchGuideLine(t *testing.T, edit authz.Section, line string) ([]string, error) {
	t.Helper()
	var ran []string
	d := NewDispatcher()
	for path, others := range map[string][]command.ArgDef{
		"request peer pause":    nil,
		"request peer teardown": {commandtest.Must(command.NewUintArg("subcode", 8, nil, command.ArgOptions{Mandatory: true}))},
		"request peer disable":  {commandtest.Must(command.NewStringArg("message", nil, nil, command.ArgOptions{Rest: true}))},
	} {
		defs := append([]command.ArgDef{
			commandtest.Must(command.NewStringArg(selectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "peer"})),
		}, others...)
		require.NoError(t, d.RegisterWithOptions(path, func(ctx *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			ran = append(ran, path+" on "+ctx.PeerSelector())
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "Act on one peer", RegisterOptions{RequiresSelector: true, ArgDefs: defs}))
	}
	profile := authz.Profile{Name: keywordOperator, Run: authz.Section{Default: authz.Deny}, Edit: edit}
	require.NoError(t, profile.Validate())
	store := authz.NewStore()
	store.AddProfile(profile)
	store.AssignProfiles(keywordOperator, []string{keywordOperator})
	d.SetAuthorizer(authz.StoreAuthorizer{Store: store})
	_, err := d.Dispatch(&CommandContext{Username: keywordOperator}, line)
	return ran, err
}

// TestProfileEntryGuideExpressionsCoverEverySpelling asks whether the two
// regular expressions the guide gives an administrator do what the guide says of
// them, for every spelling of `request peer pause`.
//
// Method: each expression is the one entry of a profile in the real store, the
// deny one in a section that allows the rest and the allow one in a section that
// refuses the rest. Every line goes through the real dispatcher.
//
// VALIDATES: the deny form refuses the command in place, after its keyword, bare
// and last, in upper case, and with a quoted selector that holds a space, and no
// other command but one whose text holds the word. The allow form runs the same
// spellings, and leaves every quoted selector to the default action.
// PREVENTS: a deny entry passed by `REQUEST peer 192.0.2.9 pause`, and an allow
// entry that lets `request peer "x pause y" teardown 2` through.
// MUTATION: write the allow form with [^ ]+ in place of [^ "]+; the line that
// holds "x pause y" then runs teardown.
func TestProfileEntryGuideExpressionsCoverEverySpelling(t *testing.T) {
	const onDenied = "request peer pause on " + spellingDenied
	for _, test := range []struct {
		name string
		line string
		// underDeny and underAllow are the command that runs under each
		// expression, empty when the line is refused.
		underDeny  string
		underAllow string
	}{
		{"in place", "request peer 192.0.2.9 pause", "", onDenied},
		{"after its keyword", "request peer pause selector 192.0.2.9", "", onDenied},
		{"bare and last", "request peer pause 192.0.2.9", "", onDenied},
		{"between two other words", "request 192.0.2.9 peer pause", "", onDenied},
		{"first word in upper case", "REQUEST peer 192.0.2.9 pause", "", onDenied},
		{"last word in upper case", "request peer 192.0.2.9 PAUSE", "", onDenied},
		{"quoted with a space", `request peer " 192.0.2.9" pause`, "", ""},
		{"quoted with a space, bare and last", `request peer pause " 192.0.2.9"`, "", ""},
		{"another command", "request peer 192.0.2.9 teardown 2", "request peer teardown on 192.0.2.9", ""},
		{"another command, the word in its selector", `request peer "x pause y" teardown 2`, "", ""},
		{"another command, the word in its text", "request peer edge1 disable will pause soon", "", ""},
		{"another command, another text", "request peer edge1 disable maintenance", "request peer disable on edge1", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, judged := range []struct {
				why  string
				edit authz.Section
				runs string
			}{
				{"deny form", authz.Section{Default: authz.Allow, Entries: []authz.Entry{{Number: 10, Action: authz.Deny, Match: guideDenyPause, Regex: true}}}, test.underDeny},
				{"allow form", authz.Section{Default: authz.Deny, Entries: []authz.Entry{{Number: 10, Action: authz.Allow, Match: guideAllowPause, Regex: true}}}, test.underAllow},
			} {
				ran, err := dispatchGuideLine(t, judged.edit, test.line)
				if judged.runs == "" {
					require.ErrorIs(t, err, ErrUnauthorized, judged.why)
					assert.Empty(t, ran, judged.why)
					continue
				}
				require.NoError(t, err, judged.why)
				assert.Equal(t, []string{judged.runs}, ran, judged.why)
			}
		})
	}
}

// TestEmptySelectorSpellingsAreRefused asks whether a command that requires a
// selector refuses an empty one wherever it is typed.
//
// VALIDATES: each line is refused as having no selector, and no handler runs.
// PREVENTS: `clear bgp rib out ""` acting on every peer, because an empty peer
// reads as every peer (CommandContext.PeerSelector).
// MUTATION: let dispatchLine count an empty value as an explicit selector; every
// row runs the handler on `*`.
func TestEmptySelectorSpellingsAreRefused(t *testing.T) {
	for _, test := range []struct{ line, path string }{
		{`clear demo out ""`, keywordTrailing},
		{`clear demo out family ipv4/unicast ""`, keywordTrailing},
		{`clear "" demo out`, keywordTrailing},
		{`clear demo "" out`, keywordTrailing},
		{`request demo "" teardown 2`, keywordAnchored},
		{`request demo teardown subcode 2 ""`, keywordAnchored},
		{`request demo teardown 2 selector ""`, keywordAnchored},
	} {
		t.Run(test.line, func(t *testing.T) {
			d, calls := keywordDispatcher(t)
			_, err := d.Dispatch(&CommandContext{}, test.line)
			require.ErrorContains(t, err, test.path+" requires a selector")
			assert.Empty(t, *calls)
		})
	}
}

// TestUnguardedSelectorIsPlacedBesideAnOutOfBandPeer asks whether a command with
// no selector guard is accounted under the selector it acts on when the caller
// also gave a peer out of band.
//
// VALIDATES: the line accounted names the typed selector in its place, and the
// handler reads that value.
// PREVENTS: a keyword spelling left in the text because a caller set
// CommandContext.Peer, which such a command does not act on.
// MUTATION: ask selectorAwaited for every command in placeSelector, not only
// for one with the guard; the record then holds the keyword.
func TestUnguardedSelectorIsPlacedBesideAnOutOfBandPeer(t *testing.T) {
	d, calls := keywordDispatcher(t)
	accountant := &fakeAccountant{}
	d.SetAccountingHook(accountant)

	_, err := d.Dispatch(&CommandContext{Peer: "*"}, keywordUnguarded+" selector "+spellingAllowed)
	require.NoError(t, err)
	assert.Equal(t, []string{keywordUnguarded + " " + spellingAllowed}, accountant.starts)
	require.Len(t, *calls, 1)
	assert.Equal(t, spellingAllowed, (*calls)[0].value)
}
