// Design: docs/architecture/api/commands.md -- a word left over after a command's declared grammar is refused
// Related: rib.go -- positionalCommands, positionalArgs and the proxies they register

package rib

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Paths of the positional commands the tests below judge, as the model
// declares them.
const (
	pathMarkStale             = "request bgp rib mark-stale"
	pathPurgeStale            = "request bgp rib purge-stale"
	pathRetainRoutes          = "request bgp rib retain-routes"
	pathReleaseRoutes         = "request bgp rib release-routes"
	pathAttachCommunity       = "request bgp rib attach-community"
	pathDeleteWithCommunity   = "request bgp rib delete-with-community"
	pathWithdrawProtocol      = "request bgp rib withdraw protocol"
	pathWithdrawRouter        = "request bgp rib withdraw router"
	pathSourceRetain          = "request bgp rib source retain-routes"
	pathSourceRelease         = "request bgp rib source release-routes"
	pathSourceMarkStale       = "request bgp rib source mark-stale"
	pathSourcePurgeStale      = "request bgp rib source purge-stale"
	pathSourceAttachCommunity = "request bgp rib source attach-community"
	pathSourceDeleteCommunity = "request bgp rib source delete-with-community"
	pathRecovery              = "request bgp rib recovery"
	pathDrainReplay           = "request bgp rib drain-replay"
	pathReconcileExportLocal  = "request bgp rib reconcile-export-local"
	pathRefeedLocal           = "request bgp rib refeed-local"
	pathRefreshSelected       = "request bgp rib refresh-selected"
	pathFlowSpecGate          = "request bgp rib flowspec-gate"
	pathQuerySelected         = "request bgp rib query-selected"
	pathQueryRetained         = "request bgp rib query-retained"
	pathPurgeRetained         = "request bgp rib purge-retained"
	pathAdjReplay             = "request bgp adj-rib-in replay peer"
	pathAdjReplayRoutes       = "request bgp adj-rib-in replay routes"
	pathAdjReplayPath         = "request bgp adj-rib-in replay path"
	pathAcceptRoutes          = "request bgp adj-rib-in accept-routes"
	pathRejectRoutes          = "request bgp adj-rib-in reject-routes"
	pathRevalidate            = "request bgp adj-rib-in revalidate"
	pathEnableValidation      = "request bgp adj-rib-in enable-validation"
	pathEligibility           = "request bgp adj-rib-in eligibility"
	pathBatchValidate         = "request bgp adj-rib-in batch-validate"
)

// positionalOf answers the positionalCommand declared for path.
func positionalOf(t *testing.T, path string) positionalCommand {
	t.Helper()
	for _, positional := range positionalCommands() {
		if positional.path == path {
			return positional
		}
	}
	t.Fatalf("positionalCommands declares no %q", path)
	return positionalCommand{}
}

// judgePositional runs a line through what the dispatcher and the proxy do
// with it: the model's validation of the words after path, then the words
// the proxy hands the plugin.
func judgePositional(t *testing.T, path string, tokens []string) ([]string, error) {
	t.Helper()
	validated, err := command.ValidateModelArgs(path, tokens, nil)
	if err != nil {
		return nil, err
	}
	args, fault := positionalArgs(path, validated, positionalOf(t, path).leaves)
	if fault != nil {
		return nil, fault
	}
	return args, nil
}

// TestPositionalCommandsKeepTheirLines proves that every line shape a caller
// sends today to a bgp-rib or bgp-adj-rib-in command whose handler reads
// positional words is judged valid against the leaves ze-rib-cmd.yang
// declares, and that the proxy hands the plugin the words its handler reads:
// the same words for a line typed bare, and the handler's order for a leaf
// typed after its keyword.
//
// VALIDATES: the fixture lines (`request bgp rib mark-stale 127.0.0.1 60 2`,
// `request bgp adj-rib-in replay peer <peer> 0`), the .ci lines of inject, withdraw
// and mark-stale, the argument forms of bgp-gr's source commands, of bgp-bmp's
// withdraw protocol and withdraw router, of bgp-rs and bgp-rr's replay routes
// and replay path, and of the reactor's recovery, drain-replay, refeed-local
// and refresh-selected, the optional trailing values, and the keyword forms.
// PREVENTS: the dispatcher refusing, once it refuses every undeclared word, a
// line a handler reads; a leaf typed after its keyword reaching the plugin out
// of the place its handler reads it from.
func TestPositionalCommandsKeepTheirLines(t *testing.T) {
	const flowJSON = `{"family":"ipv4/flow","nlri":"0a"}`
	decision := []string{"accept", "10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "1", "7", "4", "9"}
	for _, tc := range []struct {
		path   string
		tokens []string
		want   []string // nil: the tokens as typed
	}{
		{path: pathMarkStale, tokens: []string{"127.0.0.1", "60", "2"}},
		{path: pathMarkStale, tokens: []string{"127.0.0.1", "120"}},
		{path: pathMarkStale, tokens: []string{"127.0.0.1", "60", "2", "ipv4/unicast"}},
		{path: pathMarkStale, tokens: []string{"peer", "127.0.0.1", "restart-time", "60"}, want: []string{"127.0.0.1", "60"}},
		{path: pathMarkStale, tokens: []string{"restart-time", "60", "peer", "127.0.0.1"}, want: []string{"127.0.0.1", "60"}},
		{path: pathPurgeStale, tokens: []string{"127.0.0.1"}},
		{path: pathPurgeStale, tokens: []string{"127.0.0.1", "ipv4/unicast"}},
		{path: pathPurgeStale, tokens: []string{"127.0.0.1", "ipv4/flowspec"}},
		{path: pathPurgeStale, tokens: []string{"127.0.0.1", "ipv4/unicast", "2"}},
		{path: pathRetainRoutes, tokens: []string{"*"}},
		{path: pathRetainRoutes, tokens: []string{"127.0.0.1", "on-down", "ipv4/unicast", "ipv6/unicast"}},
		{path: pathRetainRoutes, tokens: []string{"127.0.0.1", "ipv4/unicast"}},
		{path: pathReleaseRoutes, tokens: []string{"127.0.0.1"}},
		{
			path:   cmdRibInject,
			tokens: []string{"10.0.0.99", "ipv4/unicast", "10.1.0.0/24", "origin", "igp", "aspath", "65001", "localpref", "100", "nexthop", "10.0.0.12"},
			want:   []string{"10.0.0.99", "ipv4/unicast", "10.1.0.0/24", "origin", "igp", "nexthop", "10.0.0.12", "aspath", "65001", "localpref", "100"},
		},
		{path: cmdRibInject, tokens: []string{"192.0.2.1", "ipv4/unicast", "10.80.2.0/24", "nexthop", "198.51.100.130"}},
		{path: cmdRibInject, tokens: []string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "origin", "igp"}},
		{path: cmdRibWithdraw, tokens: []string{"10.0.0.1", "ipv4/unicast", "172.16.0.0/16"}},
		{path: pathAttachCommunity, tokens: []string{"127.0.0.1", "ipv4/unicast", "ffff0006"}},
		{path: pathDeleteWithCommunity, tokens: []string{"127.0.0.1", "ipv4/unicast", "ffff0007"}},
		{path: pathWithdrawProtocol, tokens: []string{"bmp", "192.0.2.1"}},
		{path: pathWithdrawRouter, tokens: []string{"bmp", "192.0.2.1"}},
		{path: pathSourceRetain, tokens: []string{"owner", "5", "connection", "9", "on-down", "families", "ipv4/unicast", "ipv6/unicast"}},
		{
			path:   pathSourceRetain,
			tokens: []string{"connection", "9", "owner", "5", "on-down", "ipv4/unicast"},
			want:   []string{"owner", "5", "connection", "9", "on-down", "families", "ipv4/unicast"},
		},
		{path: pathSourceRelease, tokens: []string{"owner", "5", "connection", "9"}},
		{path: pathSourceMarkStale, tokens: []string{"owner", "5", "connection", "9", "restart-time", "120"}},
		{path: pathSourceMarkStale, tokens: []string{"owner", "5", "connection", "9", "restart-time", "0", "stale-level", "2", "family", "ipv4/unicast"}},
		{path: pathSourceMarkStale, tokens: []string{"owner", "5", "connection", "9", "restart-time", "0", "stale-level", "2", "long-lived-remaining", "10000000000", "family", "ipv4/unicast"}},
		{path: pathSourcePurgeStale, tokens: []string{"owner", "5", "connection", "9"}},
		{path: pathSourcePurgeStale, tokens: []string{"owner", "5", "connection", "9", "family", "ipv4/unicast"}},
		{path: pathSourcePurgeStale, tokens: []string{"owner", "5", "connection", "9", "if-held"}},
		{path: pathSourcePurgeStale, tokens: []string{"owner", "5", "connection", "9", "family", "ipv4/unicast", "if-held"}},
		{path: pathSourceAttachCommunity, tokens: []string{"owner", "5", "connection", "9", "family", "ipv4/unicast", "community", "ffff0006"}},
		{path: pathSourceDeleteCommunity, tokens: []string{"owner", "5", "connection", "9", "family", "ipv4/unicast", "community", "ffff0007"}},
		{path: pathRecovery, tokens: []string{"192.0.2.1", "3", "ipv4/unicast", "true", "false", "0a0000=1,2"}},
		{path: pathRecovery, tokens: []string{"192.0.2.1", "3", "ipv4/unicast", "false", "false", "limit", "8", "0a0000=1", "0b0000="}},
		{path: pathDrainReplay, tokens: []string{"generation", "0", "epoch", "1", "cut", "0"}},
		{path: pathDrainReplay, tokens: []string{"generation", "4", "epoch", "2"}},
		{path: pathReconcileExportLocal, tokens: []string{"192.0.2.1", "1", "1"}},
		{path: pathRefeedLocal, tokens: []string{"192.0.2.1", "owner", "1", "session", "2", "family", "ipv4/unicast"}},
		{path: pathRefreshSelected, tokens: []string{"192.0.2.1", "owner", "1", "session", "2", "family", "ipv4/unicast"}},
		{path: pathRefreshSelected, tokens: []string{"192.0.2.1", "owner", "1", "session", "2", "family", "ipv4/unicast", "prefix", "10.0.0.0/24", "18c0a8"}},
		{path: pathFlowSpecGate, tokens: []string{flowJSON}},
		{path: pathQuerySelected, tokens: []string{`{"queries":[]}`}},
		{path: pathQueryRetained, tokens: []string{"192.0.2.1"}},
		{path: pathPurgeRetained, tokens: []string{"192.0.2.1"}},
		{path: pathPurgeRetained, tokens: []string{"192.0.2.1", "ipv4/unicast", "2"}},
		{path: pathAdjReplay, tokens: []string{"127.0.0.2", "0"}},
		{path: pathAdjReplay, tokens: []string{"127.0.0.2"}},
		{path: pathAdjReplay, tokens: []string{"127.0.0.2", "0", "42"}},
		{path: pathAdjReplayRoutes, tokens: []string{"127.0.0.2", "0"}},
		{path: pathAdjReplayRoutes, tokens: []string{"127.0.0.2", "0", "42"}},
		{path: pathAdjReplayRoutes, tokens: []string{"127.0.0.2", "0", "source-progress", `{"sources":[]}`}},
		{path: pathAdjReplayRoutes, tokens: []string{"127.0.0.2", "0", "family", "ipv4/unicast"}},
		{path: pathAdjReplayRoutes, tokens: []string{"127.0.0.2", "7:12", "42", "family", "ipv4/unicast"}},
		{path: pathAdjReplayPath, tokens: []string{"127.0.0.2", "10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "4", "9"}},
		{path: pathAcceptRoutes, tokens: []string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "1"}},
		{path: pathAcceptRoutes, tokens: []string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "3", "7", "4", "9"}},
		{path: pathRejectRoutes, tokens: []string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0"}},
		{path: pathRejectRoutes, tokens: []string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "7", "4", "9"}},
		{path: pathRevalidate, tokens: []string{"ipv4/unicast", "10.0.0.0/24"}},
		{path: pathEnableValidation, tokens: []string{"refresh"}},
		{path: pathEnableValidation, tokens: []string{"refresh", "timeout", "30"}},
		{path: pathEnableValidation, tokens: []string{"timeout", "30"}},
		{path: pathEligibility, tokens: []string{flowJSON}},
		{path: pathBatchValidate, tokens: decision},
		{path: pathBatchValidate, tokens: append(append([]string{}, decision...), decision...)},
	} {
		args, err := judgePositional(t, tc.path, tc.tokens)
		require.NoError(t, err, "%s %q", tc.path, tc.tokens)
		want := tc.want
		if want == nil {
			want = tc.tokens
		}
		assert.Equal(t, want, args, "%s %q", tc.path, tc.tokens)
	}

	args, err := judgePositional(t, pathEnableValidation, nil)
	require.NoError(t, err, "enable-validation takes no word")
	assert.Empty(t, args)
}

// VALIDATES: AC-66. The model accepts exactly the positive nanosecond
// durations that the RIB can read as a signed 64-bit remaining LLGR duration.
// PREVENTS: losing the remaining-duration keyword or forwarding an overflowing value.
func TestPositionalLongLivedDeadlineBounds(t *testing.T) {
	for _, remaining := range []string{"1", "9223372036854775807", "0", "-1", "9223372036854775808"} {
		tokens := []string{"owner", "5", "connection", "9", "restart-time", "0", "stale-level", "2",
			"long-lived-remaining", remaining, "family", "ipv4/unicast"}
		args, err := judgePositional(t, pathSourceMarkStale, tokens)
		switch remaining {
		case "1", "9223372036854775807":
			require.NoError(t, err, remaining)
			assert.Equal(t, tokens, args)
		default:
			require.Error(t, err, remaining)
			assert.Contains(t, err.Error(), "long-lived-remaining")
		}
	}
}

// TestPositionalProxyStatesAHeadBoundValueOnce proves that a value the
// dispatcher binds from a word of the command's own path reaches the plugin's
// judgment once. `request bgp adj-rib-in replay peer 127.0.0.2 0` ends its path
// with peer, the name of its peer leaf, so the dispatcher binds 127.0.0.2 to
// that leaf as it matches the path (command.MatchInvocationPath) and leaves 0
// as the tail. The proxy states the peer in its place (positionalArgs), and the
// plugin's path is judged on the forwarded words with the context the proxy
// hands on (route R9, routeToProcess).
//
// VALIDATES: the forwarded words are the peer then 0; judged with the hand-off
// context (boundValuesHandoff) they bind as typed; judged with the caller's
// selectors beside them, the peer is stated twice.
// PREVENTS: the forwarded peer refused as an invalid max-msg-id because the
// caller's binding filled the peer leaf first.
func TestPositionalProxyStatesAHeadBoundValueOnce(t *testing.T) {
	headBound := map[string]string{leafPeer: "127.0.0.2"}
	validated, err := command.ValidateModelArgs(pathAdjReplay, []string{"0"}, headBound)
	require.NoError(t, err)
	args, fault := positionalArgs(pathAdjReplay, validated, positionalOf(t, pathAdjReplay).leaves)
	require.Nil(t, fault)
	assert.Equal(t, []string{"127.0.0.2", "0"}, args)

	caller := &plugindispatch.CommandContext{Selectors: headBound}
	handoff := boundValuesHandoff(caller)
	_, err = command.ValidateModelArgs(pathAdjReplay, args, handoff.Selectors)
	require.NoError(t, err, "the forwarded words alone bind as typed")
	assert.Equal(t, headBound, caller.Selectors, "the caller keeps its own binding")

	_, err = command.ValidateModelArgs(pathAdjReplay, args, caller.Selectors)
	require.Error(t, err, "the caller's binding beside the forwarded words states the peer twice")
}

// TestPositionalCommandsRefuseAStrayWord proves that a word typed after the
// grammar ze-rib-cmd.yang declares for each positional command is refused
// before any plugin is asked, whatever the handler would have done with it,
// by the dispatcher's judgment alone (command.ValidateModelArgs, the model
// route, which runs the tail judgment every route runs): its leftover refusal
// where every leaf already holds a value, and the model's validation where an
// open leaf refuses the word. The proxy (positionalArgs) is not asked: one
// place declares the refusal (commands.md, Design decisions, the leftover-word
// row).
//
// VALIDATES: one stray word after a complete line of each command is refused,
// after its optional trailing values too, with an operator error that names it.
// PREVENTS: a stray word reaching a handler that reads by position, which
// either took it as a value or ignored it without saying so, and a refusal
// left to the proxy, which a route that skips the proxy would never meet.
func TestPositionalCommandsRefuseAStrayWord(t *testing.T) {
	const stray = "zzstray"
	for _, tc := range []struct {
		path   string
		tokens []string
	}{
		{pathMarkStale, []string{"127.0.0.1", "60", "2", "ipv4/unicast", stray}},
		{pathMarkStale, []string{"127.0.0.1", "60", "2", stray}},
		{pathPurgeStale, []string{"127.0.0.1", "ipv4/unicast", stray}},
		{pathReleaseRoutes, []string{"127.0.0.1", stray}},
		{cmdRibInject, []string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "origin", "igp", stray}},
		{cmdRibWithdraw, []string{"10.0.0.1", "ipv4/unicast", "172.16.0.0/16", stray}},
		{pathAttachCommunity, []string{"127.0.0.1", "ipv4/unicast", "ffff0006", stray}},
		{pathDeleteWithCommunity, []string{"127.0.0.1", "ipv4/unicast", "ffff0007", stray}},
		{pathWithdrawProtocol, []string{"bmp", "192.0.2.1", stray}},
		{pathWithdrawRouter, []string{"bmp", "192.0.2.1", stray}},
		{pathSourceRelease, []string{"owner", "5", "connection", "9", stray}},
		{pathSourceMarkStale, []string{"owner", "5", "connection", "9", "restart-time", "120", stray}},
		{pathSourcePurgeStale, []string{"owner", "5", "connection", "9", stray}},
		{pathSourceAttachCommunity, []string{"owner", "5", "connection", "9", "family", "ipv4/unicast", "community", "ffff0006", stray}},
		{pathDrainReplay, []string{"generation", "0", "epoch", "1", stray}},
		{pathReconcileExportLocal, []string{"192.0.2.1", "1", "1", stray}},
		{pathRefeedLocal, []string{"192.0.2.1", "owner", "1", "session", "2", "family", "ipv4/unicast", stray}},
		{pathFlowSpecGate, []string{"{}", stray}},
		{pathQuerySelected, []string{"{}", stray}},
		{pathQueryRetained, []string{"192.0.2.1", stray}},
		{pathPurgeRetained, []string{"192.0.2.1", "ipv4/unicast", "2", stray}},
		{pathAdjReplay, []string{"127.0.0.2", "0", "42", stray}},
		{pathAdjReplayRoutes, []string{"127.0.0.2", "0", "42", "family", "ipv4/unicast", stray}},
		{pathAdjReplayPath, []string{"127.0.0.2", "10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "4", "9", stray}},
		{pathAcceptRoutes, []string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "1", "7", "4", "9", stray}},
		{pathRejectRoutes, []string{"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "0", "7", "4", "9", stray}},
		{pathRevalidate, []string{"ipv4/unicast", "10.0.0.0/24", stray}},
		{pathEnableValidation, []string{"refresh", stray}},
		{pathEligibility, []string{"{}", stray}},
	} {
		positionalOf(t, tc.path)
		_, err := command.ValidateModelArgs(tc.path, tc.tokens, nil)
		require.Error(t, err, "%s %q: the stray word must be refused", tc.path, tc.tokens)
		_, isOperatorError := errors.AsType[*opererr.Error](err)
		assert.True(t, isOperatorError, "%s %q: the refusal is an operator error: %v", tc.path, tc.tokens, err)
		assert.Contains(t, err.Error(), stray, "%s %q: the refusal names the stray word", tc.path, tc.tokens)
	}

	// Every leaf holds a value, so the word is the leftover refusal's, which
	// quotes the line as typed and gives the line without the word as its fix.
	_, err := command.ValidateModelArgs(pathWithdrawProtocol, []string{"bmp", "192.0.2.1", stray}, nil)
	refusal, isOperatorError := errors.AsType[*opererr.Error](err)
	require.True(t, isOperatorError, "the refusal is an operator error: %v", err)
	assert.Equal(t, `"`+pathWithdrawProtocol+` bmp 192.0.2.1 `+stray+`" holds the word `+stray+", which "+pathWithdrawProtocol+" does not take",
		refusal.Problem())
	assert.Equal(t, pathWithdrawProtocol+" bmp 192.0.2.1", refusal.Fix())
}

// TestPluginCommandIsTheNodePath proves that every builtin of ze-rib-cmd.yang
// that proxies to a plugin command names the plugin command by the path of
// its own node, so the plugin registers, and its senders dispatch, the one
// spelling the model declares.
//
// VALIDATES: for each RPCRegistration whose wire method a ze-rib-cmd.yang node
// declares, PluginCommand is that node's path (withdraw peer, withdraw
// protocol, withdraw router, replay peer, replay routes, replay path among
// them).
// PREVENTS: a plugin command name that is no node path (`withdraw-protocol`
// behind `withdraw protocol`), whose plugin-originated dispatch is judged
// against no node and has every forwarded word refused.
func TestPluginCommandIsTheNodePath(t *testing.T) {
	wireToPath := configyang.WireMethodToPath(ribLoader(t))
	checked := 0
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		path, declared := wireToPath[reg.WireMethod]
		if !declared {
			continue // a wire method of another module
		}
		if reg.PluginCommand == "" {
			continue // a builtin that answers without a plugin
		}
		assert.Equal(t, path, reg.PluginCommand, "%s: the plugin command must be its node path", reg.WireMethod)
		checked++
	}
	require.GreaterOrEqual(t, checked, len(positionalCommands()), "every positional proxy is checked against its node")
}

// TestWireInjectTakesItsRoutingTable judges the line that the engine sends to a
// forked bgp-rib for one route of another protocol (Server.injectWireRoute).
//
// VALIDATES: the routing table is the first word, and the plugin is handed the four
// words as they were sent. A line without it is refused.
// PREVENTS: a model of three words, against which every such route is refused, so
// that a forked bgp-rib holds no BMP route.
func TestWireInjectTakesItsRoutingTable(t *testing.T) {
	const path = "request bgp rib wire-inject"
	line := []string{"254", "bmp", "192.0.2.1 65001", "AAAAAA=="}
	handed, err := judgePositional(t, path, line)
	require.NoError(t, err)
	assert.Equal(t, line, handed)
	_, err = judgePositional(t, path, line[1:])
	require.Error(t, err)
}
