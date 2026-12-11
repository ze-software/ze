// Design: docs/architecture/firewall/backend-command-dispatch.md -- kernel nftables firewall show handler tests

package firewallnft

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: wiring -- firewall show RPCs reachable via the dispatcher.
// PREVENTS: regression where the handler exists but no init() registers
// it, so `ze show firewall ...` returns "unknown command" at runtime.
func TestShowFirewall_RegisteredWireMethods(t *testing.T) {
	wanted := map[string]bool{
		"ze-firewall:show-ruleset": false,
		"ze-firewall:show-group":   false,
	}
	for _, r := range pluginserver.AllBuiltinRPCs() {
		if _, ok := wanted[r.WireMethod]; ok {
			require.NotNil(t, r.Handler, "%s handler must not be nil", r.WireMethod)
			wanted[r.WireMethod] = true
		}
	}
	for wm, seen := range wanted {
		require.True(t, seen, "%s not registered via pluginserver.RegisterRPCs", wm)
	}
}

// VALIDATES: show firewall ruleset refuses a missing limit value.
func TestHandleShowFirewallRuleset_MissingArg(t *testing.T) {
	line, err := command.ReadDispatchLine("show firewall ruleset | limit name")
	require.NoError(t, err)
	require.Error(t, line.ResidualRefusal())
	assert.Contains(t, line.ResidualRefusal().Error(), "limit")
}

// VALIDATES: both show firewall commands type their | limit name key by the
// name kind and declare name as their default selector, so one word typed
// after either runs as its `| limit name <word>` pipe form (`show firewall
// group web-servers`, the 2026-12-09 ruling) and two words are refused by the
// dispatcher.
// PREVENTS: a handler reading or refusing a positional word itself (AC-9).
func TestShowFirewallWordJudgedByDispatcher(t *testing.T) {
	restore := command.ReplaceArgDefSourceForTest(func(string) ([]command.ArgDef, error) { return nil, nil })
	t.Cleanup(func() { command.ReplaceArgDefSourceForTest(restore) })
	for _, cmdPath := range []string{showFirewallRulesetCommand, showFirewallGroupCommand} {
		filters := command.PipeFiltersForCommand(cmdPath)
		require.Len(t, filters, 1, cmdPath)
		assert.Equal(t, map[string]string{keyName: command.ValueKindName}, filters[0].KeyKinds, cmdPath)
		selector, declared := command.DefaultSelectorForCommand(cmdPath)
		require.True(t, declared, cmdPath)
		key, isKey := selector.Key()
		assert.True(t, isKey, cmdPath)
		assert.Equal(t, keyName, key, cmdPath)
		require.NoError(t, command.RegisterCommandPath(cmdPath))
	}

	for _, tc := range []struct{ input, want string }{
		{"show firewall group web-servers", "show firewall group | limit name web-servers"},
		{"show firewall ruleset wan", "show firewall ruleset | limit name wan"},
	} {
		got, err := command.CanonicalLine(tc.input)
		require.NoError(t, err, tc.input)
		assert.Equal(t, tc.want, got, tc.input)
	}

	_, err := command.CanonicalLine("show firewall group web-servers mail-servers")
	_, ok := errors.AsType[*opererr.Error](err)
	assert.True(t, ok, "two words: want an operator refusal, got %v", err)
}

// VALIDATES: reject clearly under exact-or-reject when the firewall plugin is idle.
// PREVENTS: handler returns an empty ruleset instead of saying "no backend configured".
func TestHandleShowFirewallRuleset_NoBackend(t *testing.T) {
	if firewall.GetBackend() != nil {
		if err := firewall.CloseBackend(); err != nil {
			t.Fatalf("close previous backend: %v", err)
		}
	}
	args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keyName, "wan"}},
	})
	resp, err := handleShowFirewallRuleset(nil, args)
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	msg := resp.Error
	assert.Contains(t, msg, "no backend")
}

type stubRulesetBackend struct {
	firewall.Backend
	counters map[string][]firewall.ChainCounters
}

func (s *stubRulesetBackend) GetCounters(tableName string) ([]firewall.ChainCounters, error) {
	return s.counters[tableName], nil
}

// VALIDATES: `show firewall ruleset` registers `| limit name <name>`, answers
// every applied table when bare, narrows server-side to one table on `| limit name`,
// and refuses unknown keys and unknown tables.
// PREVENTS: Class K display-selector regressions on firewall rulesets.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(showFirewallRulesetCommand)
	require.Len(t, filters, 1)
	assert.Equal(t, pipeOpLimit, filters[0].Name)
	assert.Equal(t, command.ArgText, filters[0].Argument)
	assert.Equal(t, []string{keyName}, filters[0].Keys)

	line, err := command.ReadDispatchLine("show firewall ruleset | limit name wan")
	require.NoError(t, err)
	require.Len(t, line.DeclaredOperations(), 1)
	assert.True(t, slices.Equal(line.DeclaredOperations()[0].Args, []string{keyName, "wan"}))

	badLine, err := command.ReadDispatchLine("show firewall ruleset | limit bogus wan")
	require.NoError(t, err)
	require.Error(t, badLine.ResidualRefusal())

	stub := &stubRulesetBackend{
		counters: map[string][]firewall.ChainCounters{
			"ze_wan": {{Chain: "in", Terms: []firewall.TermCounter{{Name: "allow", Packets: 7, Bytes: 420}}}},
			"ze_lan": {{Chain: "in", Terms: []firewall.TermCounter{{Name: "drop", Packets: 2, Bytes: 120}}}},
		},
	}
	prevBackendFn := rulesetBackend
	rulesetBackend = func() (firewall.Backend, string) { return stub, backendName }
	t.Cleanup(func() { rulesetBackend = prevBackendFn })

	firewall.StoreLastApplied([]firewall.Table{
		{Name: "ze_wan", Family: firewall.FamilyInet, Chains: []firewall.Chain{{Name: "in", IsBase: true, Terms: []firewall.Term{{Name: "allow"}}}}},
		{Name: "ze_lan", Family: firewall.FamilyInet, Chains: []firewall.Chain{{Name: "in", IsBase: true, Terms: []firewall.Term{{Name: "drop"}}}}},
	})
	t.Cleanup(func() { firewall.StoreLastApplied(nil) })

	// Bare returns all applied tables in deterministic order.
	bareResp, err := handleShowFirewallRuleset(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, bareResp.Status)
	bareMap, ok := bareResp.Data.(plugin.Map)
	require.True(t, ok)
	tables, ok := bareMap["tables"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, tables, 2)
	assert.Equal(t, "lan", tables[0]["table"])
	assert.Equal(t, "wan", tables[1]["table"])

	// Narrowed returns single table object with counters.
	narrowResp, err := handleShowFirewallRuleset(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keyName, "wan"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, narrowResp.Status)
	narrowMap, ok := narrowResp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, "wan", narrowMap["table"])

	// Unknown table name refuses with valid tables listed.
	missingResp, err := handleShowFirewallRuleset(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keyName, "nope"}},
	}))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, missingResp.Status)
	assert.Contains(t, missingResp.Error, "nope")
	assert.Contains(t, missingResp.Error, "wan")
}

// VALIDATES: consistent `groups: []` envelope when the daemon is idle.
func TestHandleShowFirewallGroup_Empty(t *testing.T) {
	firewall.StoreLastApplied(nil)

	resp, err := handleShowFirewallGroup(nil, commandtest.Args())
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	groups, ok := data["groups"].([]map[string]any)
	require.True(t, ok, "groups should be []map[string]any, got %T", data["groups"])
	assert.Empty(t, groups)
}

// VALIDATES: named lookup returns set elements; unknown name rejects with valid list.
// PREVENTS: handler returns an empty result for an unknown name rather than rejecting.
func TestHandleShowFirewallGroup_Lookup(t *testing.T) {
	firewall.StoreLastApplied([]firewall.Table{{
		Name:   "ze_wan",
		Family: firewall.FamilyInet,
		Sets: []firewall.Set{{
			Name: "allow-src",
			Type: firewall.SetTypeIPv4,
			Elements: []firewall.SetElement{
				{Value: "10.0.0.0/8"},
				{Value: "192.168.0.0/16"},
			},
		}},
	}})
	defer firewall.StoreLastApplied(nil)

	resp, err := handleShowFirewallGroup(nil, groupLimitName("allow-src"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	data, ok := resp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, "allow-src", data["name"])
	tables, ok := data["tables"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, tables, 1)
	assert.Equal(t, "wan", tables[0]["table"])
	elems, ok := tables[0]["elements"].([]string)
	require.True(t, ok)
	assert.Contains(t, elems, "10.0.0.0/8")
	assert.Contains(t, elems, "192.168.0.0/16")

	resp, err = handleShowFirewallGroup(nil, groupLimitName("nonexistent"))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	msg := resp.Error
	assert.Contains(t, msg, "nonexistent")
	assert.Contains(t, msg, "allow-src")
	assert.Contains(t, msg, "fix: "+showFirewallGroupCommand)
}

// groupLimitName builds the arguments of `show firewall group | limit name
// <group>`.
func groupLimitName(name string) command.ValidatedArgs {
	return commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keyName, name}},
	})
}

// VALIDATES: two `| limit name` filters on `show firewall group` are refused
// with the pipe form as the fix.
// PREVENTS: the handler silently answering only one of two named groups.
func TestHandleShowFirewallGroup_RefusesTwoNames(t *testing.T) {
	firewall.StoreLastApplied([]firewall.Table{{
		Name:   "ze_wan",
		Family: firewall.FamilyInet,
		Sets:   []firewall.Set{{Name: "allow-src", Type: firewall.SetTypeIPv4}},
	}})
	defer firewall.StoreLastApplied(nil)

	resp, err := handleShowFirewallGroup(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keyName, "allow-src"}},
		{Name: pipeOpLimit, Args: []string{keyName, "other"}},
	}))
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
}
