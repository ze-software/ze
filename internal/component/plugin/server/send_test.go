// Design: docs/architecture/cli/command-verbs.md -- the send verb and what it costs
//
// The send family is the one command family whose every member puts operator
// bytes on a wire, so two properties are asserted from the DISPATCHER rather
// than from a handler or a predicate: a send with no destination is refused, and
// a profile that denies writes denies every send.
//
// Both properties hold today by DEFAULT, which is why they are pinned here. No
// rule anywhere names `send`: IsReadOnlyPath allowlists the read verbs and
// answers false for a verb it has never heard of, and a read-only profile's Edit
// section denies by default. A later edit that adds `send` to either list would
// remove the property with no line that mentions it. The shape of the BUILT-IN
// read-only profile is pinned beside it, in
// TestBuiltinReadOnlyProfileDeniesEverySendByDefault
// (internal/component/authz/authz_test.go), which this package cannot reach
// because the profile's constructor is unexported.

package server_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	cliclient "github.com/ze-software/ze/internal/component/cli/client"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/grammar"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"

	// Trigger every builtin RPC and YANG module init(), matching the composition
	// root the running daemon assembles (mirrors all_import_test.go).
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

// sendRawPath is the CLI path the raw form answers at under the new grammar.
const sendRawPath = "send bgp raw"

// TestSendRefusesAMissingSelector asserts a send with no destination never
// reaches a handler.
//
// A send names WHERE the message goes, so an absent destination is not a
// defaultable value. Before this grammar, PeerSelector answered "*" for an
// unbound selector, which made "the operator asked for every peer" and "nothing
// bound" one value (ai/rules/principles.md). RequiresSelector plus a mandatory
// leaf is what removes that case for the send family.
//
// VALIDATES: `send bgp raw hex FF` is refused by Dispatch, by name, before the
// handler runs.
// PREVENTS: a send inheriting the wildcard default and putting operator bytes on
// every session.
func TestSendRefusesAMissingSelector(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	cmd := server.Dispatcher().Lookup(sendRawPath)
	require.NotNil(t, cmd, "the send form must be registered at %q", sendRawPath)
	assert.True(t, cmd.RequiresSelector, "every send must carry the selector guard")

	ctx := &plugindispatch.CommandContext{Server: server}
	_, err = server.Dispatcher().Dispatch(ctx, "send bgp raw hex FF")
	require.Error(t, err)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal must be an operator error: %v", err)
	assert.Equal(t, sendRawPath+" requires a selector", refusal.Problem())
	// hex and FF bind raw's encoding and data, so the selector is the lone
	// missing argument: the why is its declared purpose, and the fix is the
	// whole command with the selector after bgp.
	assert.True(t, strings.HasPrefix(refusal.Why(), "This command needs selector: "),
		"the why must be the missing selector's declared purpose: %q", refusal.Why())
	assert.Contains(t, refusal.Why(), "* for every peer", "the why must say what a selector is")
	assert.Equal(t, "send bgp <selector> raw hex FF", refusal.Fix(),
		"the refusal must name the selector after bgp, the keyword the model anchors it to, and keep what was typed")
	assert.Empty(t, ctx.Peer, "a refused send must leave no destination bound")
}

// TestSendIsDeniedToAReadOnlyProfile drives the whole authorization path from
// the dispatcher for a read-only operator.
//
// The denial is reached by two defaults and by no entry. IsReadOnlyPath is an
// ALLOWLIST of the read verbs, so it answers false for `send` without naming it,
// and the command is then judged in the profile's Edit section, whose default is
// Deny. Asserting a read command SUCCEEDS under the same profile is what proves
// the refusal came from that section rather than from a profile that denies
// everything.
//
// VALIDATES: AC-16 -- a send is unauthorized for a read-only profile, through
// Dispatch, with no rule that names the verb.
// PREVENTS: `send` being added to the read-verb allowlist, which would make every
// send a read and hand it to any operator who can run `show`.
func TestSendIsDeniedToAReadOnlyProfile(t *testing.T) {
	require.False(t, plugindispatch.IsReadOnlyPath(sendRawPath),
		"a send writes to a wire, so the read-verb allowlist must not name it")

	store := authz.NewStore()
	store.AddProfile(authz.Profile{
		Name: "read-only",
		Run:  authz.Section{Default: authz.Allow},
		Edit: authz.Section{Default: authz.Deny},
	})
	store.AssignProfiles("watcher", []string{"read-only"})

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	server.Dispatcher().SetAuthorizer(authz.StoreAuthorizer{Store: store})

	ctx := &plugindispatch.CommandContext{Server: server, Username: "watcher"}
	resp, err := server.Dispatcher().Dispatch(ctx, "send bgp 192.0.2.1 raw hex FF")
	require.ErrorIs(t, err, plugindispatch.ErrUnauthorized)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)

	// The same profile, a read command: allowed. The refusal above is therefore
	// the Edit section's default, not a profile that refuses every command.
	assert.Equal(t, authz.Allow, store.Authorize("watcher", "show bgp summary", true),
		"a read-only profile must still allow reads, or the assertion above proves nothing")
}

// TestSendIsAVerbTheGrammarGateAccepts pins the verb declaration itself.
//
// R1 of the grammar ruleset requires the first token of every command path to be
// a canonical verb, and CheckName reads command.Verbs for that set. So this
// assertion answers AC-17 at the gate rather than at the map: a `send` path is
// grammar-clean because the verb is declared, and it stops being so the moment
// the entry is removed.
//
// The path is exempt from the gate TODAY (ze-bgp:peer-raw is a bridgeSurface
// member), and that exemption ends in the phase that shrinks the map. Checking
// the name directly is what makes the verb's declaration load-bearing now rather
// than at the end of the move.
//
// VALIDATES: AC-17 -- `send` is a canonical verb and `send bgp raw` produces no
// grammar finding. The ROLE it carries is pinned by TestVerbRegistryCanonical,
// which reads the unexported type this package cannot name.
// PREVENTS: the verb being dropped from command.Verbs, which would make every
// send path a first-token violation the day its exemption is removed.
func TestSendIsAVerbTheGrammarGateAccepts(t *testing.T) {
	assert.True(t, command.IsVerb("send"), "send must be a canonical verb")
	assert.Empty(t, grammar.CheckName(sendRawPath),
		"a send path must be grammar-clean, R1 included")
}

// declaredArgumentPaths are the commands the send spec found taking
// operator-typed tokens the model never stated, with the invocation form each
// one now generates.
//
// The line is the MODEL's answer, rendered by command.Usage. A leaf that stops
// being declared changes it, and so does a leaf declared in another order.
//
// Each expected line is written out rather than derived. A line derived from the
// same ArgDefs the renderer reads would agree with itself, whatever the model
// said.
var declaredArgumentPaths = []struct {
	path  string
	usage string
	reads string
}{
	{
		path:  "send bgp raw",
		usage: "send bgp <selector> raw <hex|b64> <data> [type <open|update|notification|keepalive|route-refresh>]",
		reads: "rawArguments reads the encoding, the data and the optional message type",
	},
	{
		path:  "send bgp update",
		usage: "send bgp <selector> update <text|hex|b64|cursor> [message <message>]",
		reads: "handleUpdate reads the encoding word and hands the rest to that encoding's parser",
	},
	{
		path:  "send bgp cached",
		usage: "send bgp <selector> cached <id>",
		reads: "handleCacheForwardRPC reads the cache id and the bound selector",
	},
}

// TestSendArgumentsAreDeclared holds each command's generated usage line to the
// arguments its handler reads.
//
// The commands in plan/journal/command-takes-an-untyped-positional-value.md
// declared a selector and nothing else. Completion then offered nothing after
// the form word, and the generated line stated a command that took no
// arguments. A path no operator has typed before must not ship with that
// grammar.
//
// The second half is what makes the declaration load-bearing rather than
// decorative. A word outside a declared enumeration is refused by the
// DISPATCHER, with the enumeration named, before any handler runs.
//
// The server runs no BGP here. A handler that ran would answer
// plugin.BGPNotRunning instead, and the assertion reads that difference.
//
// VALIDATES: every argument each handler reads is named and typed in the model,
// and a value outside an enumeration is refused before the handler runs.
// PREVENTS: the tail grammar living only in a handler's doc comment, where
// completion, the generated help and the command catalog cannot reach it.
func TestSendArgumentsAreDeclared(t *testing.T) {
	tree, err := cliclient.YANGCommandTree()
	if err != nil {
		t.Fatal(err)
	}
	require.NotNil(t, tree)

	for _, want := range declaredArgumentPaths {
		t.Run(want.path, func(t *testing.T) {
			path := strings.Fields(want.path)
			node := command.FindNode(tree, path)
			require.NotNil(t, node, "the model must carry a node at %q", want.path)
			assert.Equal(t, want.usage, command.UsageLine(command.Usage(path, node)),
				"the generated line must name every argument the handler reads: %s", want.reads)
		})
	}

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	// A refused value names the argument and the value, lists every accepted
	// value on a line of its own in the model's order, and ends with the whole
	// command retyped with the placeholder in its place (AC-12).
	refusals := []struct {
		command string
		says    []string
	}{
		{command: "send bgp 192.0.2.1 raw gzip DEADBEEF", says: []string{
			`send bgp raw encoding: "gzip" is not an accepted value` + "\n",
			"\nencoding accepts only these values:\n  hex", "\n  b64",
			"\nfix: send bgp 192.0.2.1 raw <hex|b64> DEADBEEF",
		}},
		{command: "send bgp 192.0.2.1 raw hex DEADBEEF type heartbeat", says: []string{
			`type: "heartbeat" is not an accepted value` + "\n",
			"\ntype accepts only these values:\n  open", "\n  update", "\n  notification", "\n  keepalive", "\n  route-refresh",
			"\nfix: send bgp 192.0.2.1 raw hex DEADBEEF type <open|update|notification|keepalive|route-refresh>",
		}},
		{command: "send bgp 192.0.2.1 update json", says: []string{
			`encoding: "json" is not an accepted value` + "\n",
			"\nencoding accepts only these values:\n  text", "\n  hex", "\n  b64", "\n  cursor",
			"\nfix: send bgp 192.0.2.1 update <text|hex|b64|cursor>",
		}},
		// The same bad encoding with a route message behind it: restStart
		// reserves the open mandatory encoding slot before binding the
		// rest-of-line message leaf, so the model refuses "json" on encoding
		// directly and preserves the trailing route tokens in the fix line.
		{command: "send bgp 192.0.2.1 update json nlri ipv4/unicast add 10.0.0.0/24", says: []string{
			`send bgp update encoding: "json" is not an accepted value` + "\n",
			"\nencoding accepts only these values:\n  text", "\n  hex", "\n  b64", "\n  cursor",
			"\nfix: send bgp 192.0.2.1 update <text|hex|b64|cursor> nlri ipv4/unicast add 10.0.0.0/24",
		}},
	}
	for _, refusal := range refusals {
		t.Run(refusal.command, func(t *testing.T) {
			ctx := &plugindispatch.CommandContext{Server: server}
			_, dispatchErr := server.Dispatcher().Dispatch(ctx, refusal.command)
			require.Error(t, dispatchErr)
			for _, says := range refusal.says {
				assert.Contains(t, dispatchErr.Error(), says,
					"the refusal must come from the model, so it names the declared set or the declaration")
			}
			assert.NotContains(t, dispatchErr.Error(), "expected one of", "the comma-joined list is gone")
			assert.NotContains(t, dispatchErr.Error(), plugin.BGPNotRunningProblem,
				"a refusal that reached the handler would answer that BGP is not running instead")
		})
	}
}

// movedSendPaths are the FIFTEEN old command paths this grammar left, with the
// line an operator typed at each one.
//
// Nine wire methods sat at fifteen paths, because six of them were reachable
// twice: bare, which reached every peer, and under `peer <selector>`, which
// reached the peers the selector matched. Both spellings are gone and `*` is how
// an operator now says every peer, so the two rows per form are what proves the
// second path went with the first.
//
// It is never a list of paths that were removed and replaced by an alias,
// because an alias is what would make it stale without a failure.
var movedSendPaths = []struct {
	path  string
	typed string
	nowAt string
}{
	{
		path:  "peer raw",
		typed: "peer 192.0.2.1 raw hex DEADBEEF",
		nowAt: "send bgp raw",
	},
	{
		path:  "peer update",
		typed: "peer 192.0.2.1 update text nlri add 10.0.0.0/24",
		nowAt: "send bgp update",
	},
	{
		path:  "announce unicast",
		typed: "announce unicast 10.0.0.0/24 next-hop 10.0.0.1",
		nowAt: "send bgp unicast",
	},
	{
		path:  "peer announce unicast",
		typed: "peer 192.0.2.1 announce unicast 10.0.0.0/24 next-hop 10.0.0.1",
		nowAt: "send bgp unicast",
	},
	{
		path:  "announce blackhole",
		typed: "announce blackhole 10.0.0.0/24",
		nowAt: "send bgp blackhole",
	},
	{
		path:  "peer announce blackhole",
		typed: "peer 192.0.2.1 announce blackhole 10.0.0.0/24",
		nowAt: "send bgp blackhole",
	},
	{
		path:  "announce flowspec",
		typed: "announce flowspec destination-ipv4 10.0.0.0/24 discard",
		nowAt: "send bgp flowspec",
	},
	{
		path:  "peer announce flowspec",
		typed: "peer 192.0.2.1 announce flowspec destination-ipv4 10.0.0.0/24 discard",
		nowAt: "send bgp flowspec",
	},
	{
		path:  "withdraw tag",
		typed: "withdraw tag maint",
		nowAt: "send bgp withdraw tag",
	},
	{
		path:  "peer withdraw tag",
		typed: "peer 192.0.2.1 withdraw tag maint",
		nowAt: "send bgp withdraw tag",
	},
	{
		path:  "withdraw id",
		typed: "withdraw id 7",
		nowAt: "send bgp withdraw id",
	},
	{
		path:  "peer withdraw id",
		typed: "peer 192.0.2.1 withdraw id 7",
		nowAt: "send bgp withdraw id",
	},
	{
		path:  "withdraw all",
		typed: "withdraw all",
		nowAt: "send bgp withdraw all",
	},
	{
		path:  "peer withdraw all",
		typed: "peer 192.0.2.1 withdraw all",
		nowAt: "send bgp withdraw all",
	},
	{
		path:  "request cache forward",
		typed: "request cache forward 7 192.0.2.1",
		nowAt: "send bgp cached",
	},
}

// TestOldSendPathsMatchNothing holds each moved form to one path.
//
// ze is unreleased, so a grammar it replaces is deleted rather than deprecated
// (ai/rules/cli.md). Two paths for one wire method would leave the model saying
// a send names its destination in two places, which is the thing the move
// removes. The model half and the dispatcher half are both asserted, because a
// node deleted from the schema and a handler still reachable through some other
// match are different failures.
//
// VALIDATES: AC-6 over all fifteen old paths -- each old node is gone from the
// merged tree and each old line is refused, while the new line reaches the model.
// PREVENTS: the old spelling surviving as an alias, which no gate would report
// and which every migrated sender would then hide.
func TestOldSendPathsMatchNothing(t *testing.T) {
	tree, err := cliclient.YANGCommandTree()
	if err != nil {
		t.Fatal(err)
	}
	require.NotNil(t, tree)

	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	for _, moved := range movedSendPaths {
		t.Run(moved.path, func(t *testing.T) {
			assert.Nil(t, command.FindNode(tree, strings.Fields(moved.path)),
				"the merged tree must carry no node at the path the form left")
			assert.NotNil(t, command.FindNode(tree, strings.Fields(moved.nowAt)),
				"the form must answer at the path it moved to, or this proves only a deletion")

			ctx := &plugindispatch.CommandContext{Server: server}
			_, dispatchErr := server.Dispatcher().Dispatch(ctx, moved.typed)
			require.ErrorIs(t, dispatchErr, plugindispatch.ErrUnknownCommand,
				"the old line must reach no handler")
		})
	}
}

// sendFormsAtTheirNewPath is one operator line per send form, spelled the way
// the grammar publishes it, with the error each must fail on.
//
// It is the whole population: nine wire methods, each reachable at exactly one
// path (movedSendPaths above proves the fifteen old ones are gone). The last row
// is the comma-separated id list, which walks handleBgpCacheBatch instead of
// reaching the per-id handler directly.
var sendFormsAtTheirNewPath = []struct {
	line string
	says string
}{
	{line: "send bgp 192.0.2.1 raw hex DEADBEEF", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 raw hex DEADBEEF type update", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 update text nlri add 10.0.0.0/24", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 unicast 10.0.0.0/24 next-hop 10.0.0.1", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 blackhole 10.0.0.0/24", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 flowspec destination-ipv4 10.0.0.0/24 discard", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 withdraw tag maint", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 withdraw id 7", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 withdraw all", says: plugin.BGPNotRunningProblem},
	{line: "send bgp 192.0.2.1 cached 999", says: plugin.BGPNotRunningProblem},
	// handleBgpCacheBatch refuses for the whole list before its walk, because
	// the walk only counts the per-id failures and would hide the reason. The
	// per-id path would refuse "1,2" as an invalid id, so this answer proves the
	// line reached the batch handler: before the selector moved into ctx,
	// handleCacheForwardRPC refused it first.
	{line: "send bgp 192.0.2.1 cached 1,2", says: plugin.BGPNotRunningProblem},
}

// TestEverySendFormReachesItsHandler asserts each send form gets PAST argument
// binding and into the code that does the sending.
//
// The selector is bound by the model, not by the handler: matchCommandTokens
// consumes the token after `bgp` into ctx.Peer and hands the handler only the
// tail. A handler still reading the selector out of args[0] therefore sees one
// argument fewer than it expects, and answers about a missing argument instead
// of sending anything. That is what `send bgp <selector> cached <id>` did until
// 2026-09-07: it answered `usage: request cache forward <id> <selector>` for
// every input, naming a path the tree no longer has.
//
// The discriminator is the reactor. This server has none, so a form that
// reaches its handler can only fail on the reactor, while a form whose
// arguments never bound fails before it gets there. No other assertion
// separates the two, which is why test/plugin/api-send-cached.ci could not: it
// accepts StatusDone OR StatusError, so the usage refusal read as a pass.
//
// VALIDATES: AC-5 -- every moved form behaves at its new path, argument binding
// included, not merely resolving to a node.
// PREVENTS: a handler left reading the pre-move positional layout, which makes
// the command answer a usage line forever while the model, the completion and
// the grammar gate all stay green.
func TestEverySendFormReachesItsHandler(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	for _, form := range sendFormsAtTheirNewPath {
		t.Run(form.line, func(t *testing.T) {
			ctx := &plugindispatch.CommandContext{Server: server}
			_, dispatchErr := server.Dispatcher().Dispatch(ctx, form.line)
			require.Error(t, dispatchErr, "no reactor is configured, so the send cannot succeed")
			assert.Contains(t, dispatchErr.Error(), form.says,
				"the form must fail inside its handler; any other error means it never reached one")
			assert.NotContains(t, dispatchErr.Error(), "usage:",
				"a usage refusal means the handler read an argument the model had already bound")
		})
	}
}

// TestSendWildcardSelectorReachesTheUpdateHandler asserts the wildcard typed
// after `bgp` is the selector the update handler reads, for the exact line the
// rib-advertised-user-path fixture sends.
//
// The handler resolves its peers from ctx.PeerSelector(), and the reactor
// answers "no peers match selector" for a selector naming no configured peer.
// The method: dispatch the line on a server with no reactor, so the handler
// fails on the reactor after the dispatcher bound the selector, then read what
// the dispatcher left in the context. A dispatcher that bound another word, or
// dropped `*` and let a later word take the slot, fails here.
//
// VALIDATES: `send bgp * update text ...` hands the handler the selector `*`,
// both as the typed selector leaf and as the peer selector.
// PREVENTS: the pipe partition or the path match changing which word of a send
// line becomes its destination.
func TestSendWildcardSelectorReachesTheUpdateHandler(t *testing.T) {
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	const line = "send bgp * update text origin igp local-preference 100 nhop 101.1.101.1 nlri add 1.1.0.0/24"
	ctx := &plugindispatch.CommandContext{Server: server}
	_, dispatchErr := server.Dispatcher().Dispatch(ctx, line)
	require.Error(t, dispatchErr, "no reactor is configured, so the send cannot succeed")
	assert.Contains(t, dispatchErr.Error(), plugin.BGPNotRunningProblem,
		"the line must fail inside the update handler; any other error means it never reached one")
	assert.Equal(t, "*", ctx.Selector("selector"), "the typed selector leaf must hold the wildcard as typed")
	assert.Equal(t, "*", ctx.PeerSelector(), "the peer selector the handler resolves must be the wildcard")
}
