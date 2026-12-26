// Design: docs/architecture/api/commands.md -- a selector typed by its keyword is bound as one typed in its place
package dispatch

import (
	"regexp"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
)

// The shapes of a command with a mandatory selector: the selector follows the
// whole path, it follows a key token inside the path, or it follows the path of
// a command registered with no selector guard (RequiresSelector).
const (
	keywordTrailing  = "clear demo out"
	keywordAnchored  = "request demo teardown"
	keywordUnguarded = "request demo release"
	keywordOperator  = "scoped"
)

// Commands whose selector shares the line with another leaf: a mandatory string
// with a pattern (`request peer refresh`), a mandatory string with none (`send
// bgp withdraw tag`), and a free text, with the selector guard (`request peer
// disable`) and without it (`request bgp rib retain-routes`).
const (
	keywordPatterned     = "request demo refresh"
	keywordLoose         = "send demo withdraw tag"
	keywordText          = "request demo disable"
	keywordTextUnguarded = "request demo retain"
)

// keywordCall is what a handler of keywordDispatcher was called with.
type keywordCall struct {
	path     string
	peer     string
	selector string
	// value is the selector the handler reads from its arguments, however the
	// dispatcher bound it.
	value  string
	tokens []string
}

// keywordDispatcher registers the commands above, each with a handler that
// records its call.
func keywordDispatcher(t *testing.T) (*Dispatcher, *[]keywordCall) {
	t.Helper()
	calls := &[]keywordCall{}
	d := NewDispatcher()
	register := func(path string, guarded bool, defs []command.ArgDef) {
		require.NoError(t, d.RegisterWithOptions(path, func(ctx *CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
			value, _ := args.Value(SelectorLeaf)
			*calls = append(*calls, keywordCall{path: path, peer: ctx.PeerSelector(), selector: ctx.Selector(SelectorLeaf), value: value, tokens: args.Tokens()})
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "Act on one peer", RegisterOptions{RequiresSelector: guarded, ArgDefs: defs}))
	}
	register(keywordTrailing, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{KeywordOnly: true})),
		commandtest.Must(command.NewUintArg("asn", 32, nil, command.ArgOptions{})),
	})
	register(keywordAnchored, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "demo"})),
		commandtest.Must(command.NewUintArg("subcode", 8, nil, command.ArgOptions{Mandatory: true})),
	})
	register(keywordUnguarded, false, []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{KeywordOnly: true})),
	})
	register(keywordPatterned, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "demo"})),
		commandtest.Must(command.NewStringArg("family", nil, []*regexp.Regexp{regexp.MustCompile(`^[a-z0-9-]+/[a-z0-9-]+$`)}, command.ArgOptions{Mandatory: true})),
	})
	register(keywordLoose, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "demo"})),
		commandtest.Must(command.NewStringArg("key", nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("value", nil, nil, command.ArgOptions{})),
	})
	register(keywordText, true, []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "demo"})),
		commandtest.Must(command.NewStringArg("message", nil, nil, command.ArgOptions{Rest: true})),
	})
	register(keywordTextUnguarded, false, []command.ArgDef{
		commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true})),
		commandtest.Must(command.NewStringArg("family", nil, nil, command.ArgOptions{Rest: true})),
	})
	return d, calls
}

// TestKeywordSelectorIsBound asks whether a command that requires a selector
// runs with the one a line gives by the leaf's keyword, wherever the pair is
// typed and whichever place the command's own form gives the selector.
//
// VALIDATES: the handler sees the value as the peer and as the bound selector,
// and neither the keyword nor the value among its arguments.
// PREVENTS: `clear bgp rib in selector *`, the line every interface builds from
// a typed parameter, refused as having no selector.
// MUTATION: return nil at the top of placeSelector; every row is refused
// with "requires a selector".
func TestKeywordSelectorIsBound(t *testing.T) {
	for _, test := range []struct {
		line   string
		path   string
		peer   string
		tokens []string
	}{
		{keywordTrailing + " selector *", keywordTrailing, "*", nil},
		{keywordTrailing + " selector 192.0.2.7 family ipv4/unicast", keywordTrailing, "192.0.2.7", []string{"family", "ipv4/unicast"}},
		{keywordTrailing + " family ipv4/unicast selector 192.0.2.7", keywordTrailing, "192.0.2.7", []string{"family", "ipv4/unicast"}},
		{keywordTrailing + " selector 192.0.2.7 65001", keywordTrailing, "192.0.2.7", []string{"65001"}},
		{keywordTrailing + ` selector "edge one"`, keywordTrailing, "edge one", nil},
		{keywordAnchored + " 2 selector edge1", keywordAnchored, "edge1", []string{"2"}},
		{keywordAnchored + " selector edge1 subcode 2", keywordAnchored, "edge1", []string{"subcode", "2"}},
	} {
		t.Run(test.line, func(t *testing.T) {
			d, calls := keywordDispatcher(t)
			_, err := d.Dispatch(&CommandContext{}, test.line)
			require.NoError(t, err)
			require.Len(t, *calls, 1)
			call := (*calls)[0]
			assert.Equal(t, test.path, call.path)
			assert.Equal(t, test.peer, call.peer)
			assert.Equal(t, test.peer, call.selector)
			assert.True(t, slices.Equal(test.tokens, call.tokens), "arguments = %q, want %q", call.tokens, test.tokens)
		})
	}
}

// TestKeywordSelectorRefusals asks whether a line whose selector keyword gives
// no one selector is still refused, with the handler never called.
//
// VALIDATES: a keyword with no value, an empty value and a selector given twice
// are refused, and each refusal names its own fault.
// PREVENTS: an empty value reaching the handler, which reads an empty peer as
// every peer (CommandContext.PeerSelector).
// MUTATION: let dispatchLine count an empty value as an explicit selector; the
// empty row runs the handler on `*`.
func TestKeywordSelectorRefusals(t *testing.T) {
	for _, test := range []struct{ name, line, want string }{
		{"keyword with no value", keywordTrailing + " selector", "selector requires a value"},
		{"empty value", keywordTrailing + ` selector ""`, keywordTrailing + " requires a selector"},
		{"given twice", keywordTrailing + " selector edge1 selector edge2", `duplicate keyword "selector"`},
		{"no selector at all", keywordTrailing + " family ipv4/unicast", keywordTrailing + " requires a selector"},
	} {
		t.Run(test.name, func(t *testing.T) {
			d, calls := keywordDispatcher(t)
			_, err := d.Dispatch(&CommandContext{}, test.line)
			require.ErrorContains(t, err, test.want)
			assert.Empty(t, *calls)
		})
	}
}

// TestKeywordSelectorIsAuthorizedInItsPlace asks whether a profile scoped to a
// peer judges a selector typed by its keyword as it judges the command's own
// form, so the second spelling gives no peer the first one refuses.
//
// Method: the real profile store over one deny entry on an allowing section and
// one allow entry on a denying section, for both command shapes. Every row is
// dispatched in both spellings, and both must get the same verdict.
//
// VALIDATES: a denied peer is refused and an allowed peer is served, whichever
// spelling names it, with and without a pipe chain.
// PREVENTS: `deny clear demo out 192.0.2.9` passing `clear demo out selector
// 192.0.2.9`, and a user allowed one peer refused that peer over an interface
// that sends the keyword form.
// MUTATION: bind the selector in placeSelector and leave *line as typed;
// authorization then passes the denied rows in their keyword spelling.
func TestKeywordSelectorIsAuthorizedInItsPlace(t *testing.T) {
	entry := func(action authz.Action, match string) []authz.Entry {
		return []authz.Entry{{Number: 10, Action: action, Match: match}}
	}
	denyOne := func(match string) authz.Section {
		return authz.Section{Default: authz.Allow, Entries: entry(authz.Deny, match)}
	}
	allowOne := func(match string) authz.Section {
		return authz.Section{Default: authz.Deny, Entries: entry(authz.Allow, match)}
	}
	const denied, allowed = "192.0.2.9", "192.0.2.7"
	for _, test := range []struct {
		name    string
		edit    authz.Section
		placed  string
		keyword string
		runs    bool
	}{
		{"denied peer", denyOne(keywordTrailing + " " + denied), keywordTrailing + " " + denied, keywordTrailing + " selector " + denied, false},
		{"denied peer, pair typed last", denyOne(keywordTrailing + " " + denied), keywordTrailing + " " + denied + " family ipv4/unicast", keywordTrailing + " family ipv4/unicast selector " + denied, false},
		{"denied peer, with a chain", denyOne(keywordTrailing + " " + denied), keywordTrailing + " " + denied + " | json", keywordTrailing + " selector " + denied + " | json", false},
		{"another peer than the deny entry", denyOne(keywordTrailing + " " + denied), keywordTrailing + " " + allowed, keywordTrailing + " selector " + allowed, true},
		{"allowed peer", allowOne(keywordTrailing + " " + allowed), keywordTrailing + " " + allowed, keywordTrailing + " selector " + allowed, true},
		{"peer outside the allow entry", allowOne(keywordTrailing + " " + allowed), keywordTrailing + " " + denied, keywordTrailing + " selector " + denied, false},
		{"every peer outside the allow entry", allowOne(keywordTrailing + " " + allowed), keywordTrailing + " *", keywordTrailing + " selector *", false},
		{"denied peer inside the path", denyOne("request demo edge9"), "request demo edge9 teardown 2", keywordAnchored + " 2 selector edge9", false},
		{"allowed peer inside the path", allowOne("request demo edge1"), "request demo edge1 teardown 2", keywordAnchored + " 2 selector edge1", true},
		{"peer inside the path outside the allow entry", allowOne("request demo edge1"), "request demo edge9 teardown 2", keywordAnchored + " 2 selector edge9", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, line := range []string{test.placed, test.keyword} {
				d, calls := keywordDispatcher(t)
				store := authz.NewStore()
				store.AddProfile(authz.Profile{Name: keywordOperator, Run: authz.Section{Default: authz.Deny}, Edit: test.edit})
				store.AssignProfiles(keywordOperator, []string{keywordOperator})
				d.SetAuthorizer(authz.StoreAuthorizer{Store: store})

				_, err := d.Dispatch(&CommandContext{Username: keywordOperator, RendersResidualChain: true}, line)
				if test.runs {
					require.NoError(t, err, line)
					assert.Len(t, *calls, 1, line)
					continue
				}
				require.ErrorIs(t, err, ErrUnauthorized, line)
				assert.Empty(t, *calls, line)
			}
		})
	}
}

// TestKeywordSelectorIsAccountedInItsPlace asks whether the accounting record
// and a typed authorizer are given the line that runs, the selector in its place
// and the chain kept.
//
// VALIDATES: the accountant's text and the typed authorizer's tokens name the
// same line.
// PREVENTS: a TACACS+ server that authorizes one spelling and records another.
// MUTATION: call placeSelector after BeginAccounting; the record holds
// the keyword form.
func TestKeywordSelectorIsAccountedInItsPlace(t *testing.T) {
	d, calls := keywordDispatcher(t)
	accountant := &fakeAccountant{}
	authorizer := &captureCommandArgsAuthorizer{allow: true}
	d.SetAccountingHook(accountant)
	d.SetAuthorizer(authorizer)

	_, err := d.Dispatch(&CommandContext{Username: keywordOperator, RendersResidualChain: true}, keywordTrailing+" selector 192.0.2.7 | json")
	require.NoError(t, err)
	require.Len(t, *calls, 1)
	assert.Equal(t, []string{keywordTrailing + " 192.0.2.7 | json"}, accountant.starts)
	assert.Equal(t, "clear", authorizer.command)
	assert.Equal(t, []string{"demo", "out", "192.0.2.7", "|", "json"}, authorizer.args)
}

// TestKeywordSelectorLeavesAnOutOfBandPeer asks whether a selector the caller
// gave out of band still wins over one typed by its keyword.
//
// VALIDATES: the handler acts on CommandContext.Peer and reads the pair among
// its arguments, as it reads a bare word.
// PREVENTS: a typed word replacing the peer a caller bound itself.
// MUTATION: drop the selectorAwaited guard of placeSelector; the handler
// acts on 192.0.2.7.
func TestKeywordSelectorLeavesAnOutOfBandPeer(t *testing.T) {
	d, calls := keywordDispatcher(t)
	_, err := d.Dispatch(&CommandContext{Peer: "10.0.0.9"}, keywordTrailing+" selector 192.0.2.7")
	require.NoError(t, err)
	require.Len(t, *calls, 1)
	assert.Equal(t, "10.0.0.9", (*calls)[0].peer)
	assert.Equal(t, []string{"selector", "192.0.2.7"}, (*calls)[0].tokens)
}
