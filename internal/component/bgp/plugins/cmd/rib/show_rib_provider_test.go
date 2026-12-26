// Design: docs/architecture/api/commands.md — per-command declarations: protocol providers (the bgp provider of show rib)
// Related: show_rib_provider.go — ribProvider, the declaration these tests read back from the registry
// Related: rib.go — forwardRibRoutes, the handler of request bgp rib provider-query

package rib

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// show bgp peer and its declarations, which no view of the bgp provider
	// may reach.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/peer"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"

	// show rib, opened to providers, with its shared `| limit` keys, views and
	// default selector, and the kinds they name.
	_ "github.com/ze-software/ze/internal/component/sysrib"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// TestBGPProviderRegistered proves that bgp-cmd-rib registers one bgp provider
// of show rib from init(): its hidden RPC is request bgp rib provider-query,
// each `| limit` key BGP adds carries the kind that judges its value (the
// three keys of C-1 among them), its views are BGP's own and none of show
// rib's shared views, no `| sent` view remains, and the redirect tries show
// rib's IP forms before BGP's own keys. It proves too that the provider's
// hidden RPC is registered once engine-side, naming no plugin command, since
// its handler routes each line to bgp-rib's request bgp rib query-routes or
// to a hidden bgp-adj-rib-in command and no plugin declares its own name, and
// that no registration of show bgp rib or show bgp rib rpf remains.
//
// VALIDATES: AC-1, AC-2, AC-3, AC-14 of spec-show-rib-4-bgp-commands at the
// registry.
// PREVENTS: show rib bgp reaching no provider, a BGP key judged by no kind or
// by the wrong one, a provider view shadowing a shared view of show rib, the
// deleted `| sent` surviving, and a leftover IP form fixed as an AS number.
func TestBGPProviderRegistered(t *testing.T) {
	provider, found := command.ProtocolProviderFor(ribProviderCommand, ribProviderProtocol)
	require.True(t, found, "bgp-cmd-rib must register the bgp provider of show rib")
	assert.Equal(t, cmdRibProviderQuery, provider.HiddenCommand)
	assert.Equal(t, "request bgp rib provider-query", provider.HiddenCommand)
	assert.Empty(t, provider.Families, "BGP answers every registered family, so its provider narrows none")

	kinds := make(map[string]string, len(provider.Keys))
	for _, key := range provider.Keys {
		kinds[key.Key] = key.Kind
	}
	assert.Equal(t, map[string]string{
		"peer":           "peer-selection",
		"asn":            "as-number",
		"path":           "rib-path-pattern",
		"regexp":         "as-path-regexp",
		"community":      "community",
		"community-list": command.ValueKindName,
		"as-path-list":   command.ValueKindName,
		"origin":         "bgp-origin",
		"rpki":           "rpki-validation-state",
		"stale":          "bgp-stale",
	}, kinds)

	views := make(map[string]command.PipeFilter, len(provider.Views))
	for _, view := range provider.Views {
		views[view.Name] = view
	}
	for _, name := range []string{
		"received", "advertised", "sent-received", "candidates", "reason", "adj-rib-in", "pre-policy",
		"status", "summary", "count", "first", "last", "match", "depth", "recursive", "cidr-only", "graph",
	} {
		assert.Contains(t, views, name, "the bgp provider must declare the view %s", name)
	}
	assert.NotContains(t, views, "sent", "| sent is deleted: | advertised is the one spelling")
	for _, shared := range []string{ribrows.ViewBest, ribrows.ViewHidden, ribrows.ViewECMP, ribrows.ViewTotals, ribrows.ViewHistogram} {
		assert.NotContains(t, views, shared, "%s is a shared view of show rib, not BGP's", shared)
	}
	assert.ElementsMatch(t, []string{
		"received", "advertised", "sent-received", "candidates", "reason", "adj-rib-in", "pre-policy",
		"status", "summary", "count", "first", "last", "match", "depth", "recursive", "cidr-only", "graph",
	}, slices.Collect(maps.Keys(views)), "the bgp provider declares exactly these views, no retired bare filter among them")
	assert.True(t, views["reason"].ReplacesAnswer)
	assert.True(t, views["graph"].ReplacesAnswer)

	require.GreaterOrEqual(t, len(provider.Redirect), 4)
	assert.Equal(t, ribrows.KeyLongestMatch, provider.Redirect[0].Key)
	assert.Equal(t, ribrows.KeyExact, provider.Redirect[1].Key)
	assert.Equal(t, ribrows.KeyPrefix, provider.Redirect[2].Key)
	assert.Equal(t, "ip-prefix-fragment", provider.Redirect[2].Kind)
	assert.Equal(t, "asn", provider.Redirect[3].Key, "an AS number is tried only after every IP form")
	assert.Equal(t, "peer", provider.Redirect[len(provider.Redirect)-1].Key, "a peer selection reads any word, so it is tried last")
	assert.Equal(t, []command.RedirectEntry{
		{Key: ribrows.KeyLongestMatch, Why: whyWordIsAddress},
		{Key: ribrows.KeyExact, Why: whyWordIsPrefix},
		{Key: ribrows.KeyPrefix, Kind: valueKindIPPrefixFragment, Why: whyWordIsFragment},
		{Key: limitKeyASN, Kind: valueKindASNumber, Why: whyWordIsASN},
		{Key: ribrows.KeyFamily, Kind: valueKindAddressFamily, Why: whyWordIsFamily},
		{Key: limitKeyCommunity, Kind: valueKindCommunity, Why: whyWordIsCommunity},
		{Kind: valueKindMistypedIPForm},
		{Key: limitKeyPeer, Kind: valueKindPeerSelection, Why: whyWordIsPeer},
	}, provider.Redirect, "the redirect is exactly show rib's IP forms, then BGP's order")

	// show rib's shared keys and views, which the line that selects BGP reads
	// beside BGP's own: the keyed `| limit` takes text, and its keys hold the
	// family, the IP forms and the protocol that selects the provider.
	var limit command.PipeFilter
	limitFound := false
	for _, filter := range command.PipeFiltersForCommand(ribProviderCommand) {
		if filter.Name == ribrows.OperationLimit {
			limit, limitFound = filter, true
		}
	}
	require.True(t, limitFound, "show rib declares its keyed | limit")
	assert.Equal(t, command.ArgText, limit.Argument)
	assert.Subset(t, limit.Keys, []string{
		ribrows.KeyFamily, ribrows.KeyPrefix, ribrows.KeyExact, ribrows.KeyCovering, ribrows.KeyLongestMatch, ribrows.KeyProtocol,
	}, "show rib's shared keys")
	assert.Contains(t, declaredNames(ribProviderCommand), ribrows.ViewBest, "| best is show rib's shared view")
	for _, retired := range []string{"aspath", "detail", "peer", "family", "prefix", "exact", "covering", "longest-match", "path", "regexp", "community", "community-list", "as-path-list"} {
		assert.NotContains(t, declaredNames(ribProviderCommand), retired, "retired bare filter %q must not be declared on show rib", retired)
	}

	var proxies []plugindispatch.RPCRegistration
	for _, registration := range plugindispatch.AllBuiltinRPCs() {
		assert.NotEqual(t, "ze-bgp:rib-routes", registration.WireMethod, "show bgp rib is deleted")
		assert.NotEqual(t, "ze-bgp:rib-rpf", registration.WireMethod, "show bgp rib rpf is deleted")
		assert.NotEqual(t, "show bgp rib", registration.PluginCommand)
		assert.NotEqual(t, "show bgp rib rpf", registration.PluginCommand)
		if registration.WireMethod == "ze-bgp:rib-provider-query" {
			proxies = append(proxies, registration)
		}
	}
	require.Len(t, proxies, 1, "request bgp rib provider-query is registered once, engine-side")
	assert.Empty(t, proxies[0].PluginCommand,
		"request bgp rib provider-query routes across bgp-rib and bgp-adj-rib-in and proxies no one plugin command, so it names none and keeps its name a builtin")
	assert.NotNil(t, proxies[0].Handler)
}

// TestProviderQueryForwardsToQueryRoutes proves where forwardRibRoutes, the
// handler of request bgp rib provider-query, sends a line: every line but the
// Adj-RIB-In views to bgp-rib's request bgp rib query-routes (show rib's
// shared views | best, | hidden and | ecmp included), the Adj-RIB-In views to
// the hidden bgp-adj-rib-in commands, and never to request bgp rib
// provider-query itself. A plugin registering a single command proves the
// target: the forward reaches routeToProcess and stops there, at
// ErrPluginProcessNotRunning, only when the plugin holds the command it
// forwarded to.
//
// VALIDATES: AC-14 of spec-show-rib-4-bgp-commands (D-1 b).
// PREVENTS: the provider's handler forwarding to the deleted show bgp rib, or
// to its own name, which the dispatcher would land back on.
func TestProviderQueryForwardsToQueryRoutes(t *testing.T) {
	serverHolding := func(t *testing.T, pluginName, name string) *pluginserver.Server {
		t.Helper()
		srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
		require.NoError(t, err)
		proc := process.NewProcess(plugin.PluginConfig{Name: pluginName})
		for _, res := range srv.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: name}}) {
			require.True(t, res.OK, "register %s: %s", res.Name, res.Error)
		}
		return srv
	}
	forward := func(t *testing.T, srv *pluginserver.Server, ops []command.PipeOperation) error {
		t.Helper()
		ctx := &plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}
		validated, err := command.ValidateArgs(nil, nil, nil)
		require.NoError(t, err)
		_, err = forwardRibRoutes(ctx, validated.WithPipeOperations(ops))
		return err
	}

	lines := map[string][]command.PipeOperation{
		"received":       nil,
		"advertised":     {{Name: pipeOpAdvertised}},
		"best":           {{Name: ribrows.ViewBest}},
		"hidden":         {{Name: ribrows.ViewHidden}},
		"ecmp":           {{Name: ribrows.ViewECMP}},
		"status":         {{Name: pipeOpStatus}},
		"limit-and-view": {{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "edge1"}}, {Name: pipeOpCandidates}},
	}
	for _, name := range slices.Sorted(maps.Keys(lines)) {
		ops := lines[name]
		t.Run(name, func(t *testing.T) {
			err := forward(t, serverHolding(t, "bgp-rib", cmdRibQueryRoutes), ops)
			require.ErrorIs(t, err, plugindispatch.ErrPluginProcessNotRunning, "the line must reach %s", cmdRibQueryRoutes)

			// The provider's own name is a builtin no plugin may hold, so a
			// forward of it can never reach a plugin; a server whose plugin
			// was refused that name holds no query-routes, and the forward is
			// refused naming the command it forwarded to.
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
			require.NoError(t, err)
			proc := process.NewProcess(plugin.PluginConfig{Name: "bgp-rib"})
			results := srv.Dispatcher().Registry().Register(proc, []plugindispatch.CommandDef{{Name: cmdRibProviderQuery}})
			require.Len(t, results, 1)
			assert.False(t, results[0].OK, "no plugin may hold the name of %s", cmdRibProviderQuery)
			assert.Contains(t, results[0].Error, "conflicts with builtin")

			err = forward(t, srv, ops)
			require.ErrorIs(t, err, plugindispatch.ErrUnknownCommand)
			assert.Contains(t, err.Error(), cmdRibQueryRoutes, "the forward must name query-routes")
			assert.NotContains(t, err.Error(), cmdRibProviderQuery, "the handler must never forward to its own name")
		})
	}

	adjRIBIn := map[string]struct {
		target string
		ops    []command.PipeOperation
	}{
		"adj-rib-in":        {cmdAdjRIBInQueryRoutes, []command.PipeOperation{{Name: pipeOpAdjRIBIn}}},
		"pre-policy":        {cmdAdjRIBInQueryPrePolicy, []command.PipeOperation{{Name: pipeOpPrePolicy}}},
		"adj-rib-in-status": {cmdAdjRIBInQueryStatus, []command.PipeOperation{{Name: pipeOpAdjRIBIn}, {Name: pipeOpStatus}}},
	}
	for name, line := range adjRIBIn {
		t.Run(name, func(t *testing.T) {
			err := forward(t, serverHolding(t, "bgp-adj-rib-in", line.target), line.ops)
			require.ErrorIs(t, err, plugindispatch.ErrPluginProcessNotRunning, "the line must reach %s", line.target)
		})
	}
}

// TestRetiredRibRPCsStayAbsent proves no wire method of show bgp rib, of its
// deleted rpf child, or of the subpaths an earlier stage retired is
// registered, beside the provider's hidden RPC, which is.
//
// VALIDATES: AC-14 of spec-show-rib-4-bgp-commands, with the retired RPCs
// TestShowBGPRIBUnifiedLimitAndBestWiring held absent.
// PREVENTS: a retired or deleted RPC registered again, so a deleted spelling
// reaches a handler.
func TestRetiredRibRPCsStayAbsent(t *testing.T) {
	registered := map[string]bool{}
	for _, reg := range plugindispatch.AllBuiltinRPCs() {
		registered[reg.WireMethod] = true
	}
	require.True(t, registered["ze-bgp:rib-provider-query"], "control: the provider's hidden RPC is registered")
	for _, retired := range []string{
		"ze-bgp:rib-routes", "ze-bgp:rib-rpf", "ze-bgp:rib-status", "ze-bgp:rib-best",
		"ze-bgp:rib-best-status", "ze-bgp:rib-protocol", "ze-bgp:peer-rib",
	} {
		assert.False(t, registered[retired], "retired RPC %q must not remain registered", retired)
	}
}

// TestBGPPeerDeclaresNoProviderView proves no view of BGP's table, neither
// one the bgp provider adds nor one of show rib's shared views, leaks onto
// show bgp peer, and the retired show bgp peer rib declares no pipe
// operation.
//
// VALIDATES: the non-leakage half of TestPeerRibDeclaresItsOperations, on the
// provider's views (spec-show-rib-4-bgp-commands AC-2, AC-3).
// PREVENTS: a RIB view reaching the peer list, where it answers nothing the
// operator asked for.
func TestBGPPeerDeclaresNoProviderView(t *testing.T) {
	bgpOps := declaredNames("show bgp peer")
	require.NotEmpty(t, bgpOps, "control: show bgp peer declares its own operations")
	for _, ribOnly := range []string{
		pipeOpReceived, pipeOpAdvertised, pipeOpSentReceived, pipeOpCandidates,
		ribrows.ViewBest, pipeOpReason, pipeOpAdjRIBIn, pipeOpPrePolicy,
		ribrows.ViewHistogram, pipeOpGraph, ribrows.ViewTotals, pipeOpCIDROnly,
	} {
		assert.NotContains(t, bgpOps, ribOnly, "show bgp peer inherits the RIB operation %s", ribOnly)
	}
	assert.Empty(t, declaredNames("show bgp peer rib"), "retired show bgp peer rib must declare no pipe operations")
}

// TestRetiredPeerRibDeclaresNothing verifies the retired `show bgp peer rib`
// declares no shape, column order or address field.
//
// VALIDATES: Stage 3 AC-3, AC-5 and AC-K3, the retired half.
// PREVENTS: retired `show bgp peer rib` retaining route shape declarations.
func TestRetiredPeerRibDeclaresNothing(t *testing.T) {
	const retiredPeerRib = "show bgp peer rib"
	if _, has := command.ShapeForCommand(retiredPeerRib); has {
		t.Errorf("retired %s must not declare a shape", retiredPeerRib)
	}
	if orders := command.ColumnsForCommand(retiredPeerRib); len(orders) != 0 {
		t.Errorf("retired %s must not declare column orders, got %v", retiredPeerRib, orders)
	}
	if fields := command.AddressFieldsForCommand(retiredPeerRib); len(fields) != 0 {
		t.Errorf("retired %s must not declare address fields, got %v", retiredPeerRib, fields)
	}
}

// providerTwoRoutes is a two-row answer of the bgp provider: a row operator
// that ran on it would answer 2.
const providerTwoRoutes = `{"routes":[` +
	`{"prefix":"192.0.2.0/24","family":"ipv4/unicast","protocol":"bgp","selected":true},` +
	`{"prefix":"203.0.113.0/24","family":"ipv4/unicast","protocol":"bgp","selected":true}]}`

// TestBGPBestFiltersReachTheProvider proves the operations BGP answers after
// show rib's shared `| best` (`| count`, `| graph`, `| histogram`, `| reason`)
// reach the provider in the declared list, after the selecting stage, and
// are never answered by the generic row operator: the command part stays
// show rib and a two-row answer is not folded into a count.
//
// VALIDATES: AC-22 and Stage 3 AC-5 (TestRibBestFiltersSurviveDeclaration),
// on show rib bgp (spec-show-rib-4-bgp-commands AC-2, AC-3).
// PREVENTS: a declared shape changing which side of the boundary an
// operation the provider answers is answered on.
func TestBGPBestFiltersReachTheProvider(t *testing.T) {
	for _, filter := range []string{pipeOpCount, pipeOpGraph, ribrows.ViewHistogram, pipeOpReason} {
		t.Run(filter, func(t *testing.T) {
			shorthand := "show rib bgp | best | " + filter
			line, err := command.ReadDispatchLineWith(shorthand, deletedShowRIBResolver)
			require.NoError(t, err, shorthand)
			require.NoError(t, line.ResidualRefusal(), shorthand)
			want := []command.PipeOperation{
				{Name: ribrows.OperationLimit, Args: []string{ribrows.KeyProtocol, ribProviderProtocol}},
				{Name: ribrows.ViewBest},
				{Name: filter},
			}
			assert.True(t, slices.EqualFunc(line.DeclaredOperations(), want, samePipeOperation),
				"%s declared %v, want %v", shorthand, line.DeclaredOperations(), want)

			typed := "show rib | limit protocol bgp | best | " + filter
			commandPart, format, errMsg := command.ProcessPipesDefaultFormatChecked(typed, "")
			require.Empty(t, errMsg, typed)
			assert.Equal(t, ribProviderCommand, commandPart, "%s: the command part as typed", typed)
			answer := format(providerTwoRoutes)
			assert.NotEqual(t, "2", answer, "%s was answered by the row operator", typed)
			assert.NotContains(t, answer, `"count": 2`, "%s was answered by the row operator", typed)
		})
	}
}

// TestBGPBestSelectOrdersShowRibColumns proves `| select` after `| best` on
// the line that selects BGP orders the selected columns as typed and drops
// the others, and that `| origin` after `| best` is admitted.
//
// VALIDATES: the `| best | select` ordering and `| best | origin` admission
// of TestRibBestDeclaresItsOwnRows, on show rib bgp (AC-13, AC-15 of
// spec-show-rib-4-bgp-commands: the best-path envelope and best-peer are
// gone). That each show rib column is a key of a BGP `| best` row is child
// 5's TestBGPBestEnvelope.
// PREVENTS: `| select` on BGP's best rows keeping an unselected column or
// reordering the selected ones, or `| origin` refused on them.
func TestBGPBestSelectOrdersShowRibColumns(t *testing.T) {
	typed := "show rib | limit protocol bgp | best | select prefix next-hop"
	_, format, errMsg := command.ProcessPipesDefaultFormatChecked(typed, "")
	require.Empty(t, errMsg, typed)
	answer := format(`{"routes":[{"prefix":"192.0.2.0/24","family":"ipv4/unicast","next-hop":"198.51.100.1"}]}`)
	prefixAt, nextHopAt := strings.Index(answer, "prefix"), strings.Index(answer, "next-hop")
	require.GreaterOrEqual(t, prefixAt, 0, "%s answered %q", typed, answer)
	require.GreaterOrEqual(t, nextHopAt, 0, "%s answered %q", typed, answer)
	assert.Less(t, prefixAt, nextHopAt, "%s put next-hop before prefix: %q", typed, answer)
	assert.NotContains(t, answer, "ipv4/unicast", "%s kept the family column: %q", typed, answer)

	_, _, errMsg = command.ProcessPipesDefaultFormatChecked("show rib | limit protocol bgp | best | origin", "")
	assert.Empty(t, errMsg, "| best | origin is admitted on BGP's rows")
}

// providerDispatcher registers show rib with a handler of its own table, and
// the bgp provider's hidden RPC with a handler that records the declared
// operations it received, so a test sees which handler a line reaches.
func providerDispatcher(t *testing.T) (*plugindispatch.Dispatcher, *bool, *[]command.PipeOperation) {
	t.Helper()

	called := false
	var declared []command.PipeOperation
	own := func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"routes": []any{}}}, nil
	}
	recording := func(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		called = true
		declared = validated.PipeOperations()
		return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{"count": 0}}, nil
	}
	d := plugindispatch.NewDispatcher()
	require.NoError(t, d.RegisterWithOptions(ribProviderCommand, own, "show rib's own table", plugindispatch.RegisterOptions{}))
	require.NoError(t, d.RegisterWithOptions(cmdRibProviderQuery, recording, "under test", plugindispatch.RegisterOptions{}))
	return d, &called, &declared
}

// TestBGPProviderRefusesRetiredFilters proves the retired bare filters
// (`aspath`, `detail`, bare `peer`, bare `family`) after show rib bgp are
// refused before the provider's handler runs, naming the operation and the
// valid set, which holds `limit`; and that a former subpath typed as words
// (`protocol x`, `best status`) is refused through the real dispatch with an
// operator error, `best status` fixed with its pipe form.
//
// VALIDATES: TestProtocolRibRefusesScopeOperation's refusals, on show rib bgp
// (spec-show-rib-4-bgp-commands AC-6).
// PREVENTS: a retired filter or subpath reaching BGP's handler, or refused
// without naming its replacement.
func TestBGPProviderRefusesRetiredFilters(t *testing.T) {
	for _, tc := range []struct{ name, input, badOp string }{
		{"aspath", "show rib bgp | aspath 65001", "aspath"},
		{"detail", "show rib bgp | detail", "detail"},
		{"bare_peer", "show rib bgp | peer 192.0.2.1", limitKeyPeer},
		{"bare_family", "show rib bgp | family ipv4/unicast", ribrows.KeyFamily},
	} {
		t.Run("filter_"+tc.name, func(t *testing.T) {
			d, called, _ := providerDispatcher(t)
			_, err := d.Dispatch(&plugindispatch.CommandContext{}, tc.input)
			require.Error(t, err, "retired filter %s was accepted", tc.badOp)
			assert.Contains(t, err.Error(), tc.badOp, "the refusal does not name the operation")
			assert.Contains(t, err.Error(), "valid:", "the refusal does not name the valid set")
			assert.Contains(t, err.Error(), ribrows.OperationLimit, "the valid set does not hold limit")
			assert.False(t, *called, "the handler ran on a refused filter")
		})
	}

	for _, tc := range []struct{ name, input, wantFix string }{
		{"protocol", "show rib bgp protocol x", ""},
		{"best_status", "show rib bgp best status", "show rib bgp | best | status"},
	} {
		t.Run("retired_"+tc.name, func(t *testing.T) {
			d, called, _ := providerDispatcher(t)
			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, tc.input)
			require.Error(t, err, "retired path %q was accepted", tc.input)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			refusal, refused := errors.AsType[*opererr.Error](err)
			require.True(t, refused, "retired path refusal must be an opererr, got %v", err)
			assert.NotEmpty(t, refusal.Problem())
			assert.NotEmpty(t, refusal.Fix())
			if tc.wantFix != "" {
				assert.Equal(t, tc.wantFix, refusal.Fix())
			}
			assert.False(t, *called, "the handler ran on a retired path")
		})
	}
}

// TestBGPProviderHandsItsOperationsToTheHandler is the positive case beside
// the refusals: a line that selects BGP, in the shorthand or the pipe form,
// delivers its operations to the provider's handler in the order typed, less
// the stage that selected the provider.
//
// VALIDATES: TestProtocolRibHandsItsOperationsToTheHandler, on show rib bgp
// (spec-show-rib-4-bgp-commands AC-14).
// PREVENTS: the handler receiving the operations reordered, or the selecting
// stage handed to BGP as a key it narrows by.
func TestBGPProviderHandsItsOperationsToTheHandler(t *testing.T) {
	want := []command.PipeOperation{
		{Name: ribrows.OperationLimit, Args: []string{limitKeyPeer, "192.0.2.1"}},
		{Name: pipeOpCount},
	}
	for _, input := range []string{
		"show rib bgp | limit peer 192.0.2.1 | count",
		"show rib | limit protocol bgp | limit peer 192.0.2.1 | count",
	} {
		t.Run(input, func(t *testing.T) {
			d, called, declared := providerDispatcher(t)
			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, input)
			require.NoError(t, err)
			require.NotNil(t, resp)
			require.True(t, *called, "the provider's handler did not run")
			assert.True(t, slices.EqualFunc(*declared, want, samePipeOperation),
				"the handler received %v, want %v", *declared, want)
		})
	}
}

// samePipeOperation compares two declared operations by name and argument
// words. Nil and empty argument lists differ on purpose: the partition answers
// nil for an operation with no argument on every branch (argumentWords,
// internal/component/command/pipe_partition.go), and a handler compares one
// value.
func samePipeOperation(a, b command.PipeOperation) bool {
	if a.Name != b.Name {
		return false
	}
	if (a.Args == nil) != (b.Args == nil) {
		return false
	}
	return slices.Equal(a.Args, b.Args)
}

// declaredNames answers the names of the operations a command path declares,
// sorted, as help and the partition resolve them.
func declaredNames(path string) []string {
	filters := command.PipeFiltersForCommand(path)
	names := make([]string, 0, len(filters))
	for _, filter := range filters {
		names = append(names, filter.Name)
	}
	slices.Sort(names)
	return names
}
