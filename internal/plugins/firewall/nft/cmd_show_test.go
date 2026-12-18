// Design: docs/architecture/firewall/backend-command-dispatch.md -- kernel nftables firewall show handler tests

package firewallnft

import (
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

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
	_, err := command.ReadDispatchLine("show firewall ruleset | limit name")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "refusal is not an operator error: %v", err)
	assert.Equal(t, "missing name in | limit name", refusal.Problem())
	assert.Equal(t, "show firewall ruleset | limit name name1", refusal.Fix())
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

type stubDynamicBackend struct {
	stubRulesetBackend
	liveElems map[string][]firewall.SetElement
	readErr   error
	readCalls []string
}

func (s *stubDynamicBackend) ReadDynamicSetElements(tableName string, _ firewall.TableFamily, setName string) ([]firewall.SetElement, error) {
	key := tableName + "/" + setName
	s.readCalls = append(s.readCalls, key)
	if s.readErr != nil {
		return nil, s.readErr
	}
	return s.liveElems[key], nil
}

// VALIDATES: spec-firewall-dynamic-address-group AC-15 -- handleShowFirewallGroup
// and handleShowFirewallRuleset query live kernel readback for SetFlagDynamic
// sets (exposing dynamic, size, timeout, count, and elements with remaining
// expires), filter synthetic _ze_dyn_ helper chains out of ruleset output while
// keeping operator term counters, and continue reading non-dynamic sets from
// LastApplied().
// PREVENTS: dynamic groups appearing permanently empty from LastApplied(),
// leaking synthetic _ze_dyn_ helper chains in ruleset output, or silently
// swallowing readback errors as zero entries.
func TestShowFirewallGroupDynamicReadback(t *testing.T) {
	stub := &stubDynamicBackend{
		liveElems: map[string][]firewall.SetElement{
			"ze_edge/pg4_scanners": {
				{Value: "192.0.2.10", Timeout: 60, Expires: 42 * time.Second},
				{Value: "198.51.100.5", Timeout: 60, Expires: 15 * time.Second},
			},
		},
	}
	stub.counters = map[string][]firewall.ChainCounters{
		"ze_edge": {{
			Chain: "input",
			Terms: []firewall.TermCounter{{Name: "learn-scanners", Packets: 7, Bytes: 420}},
		}},
	}
	prevBackendFn := rulesetBackend
	rulesetBackend = func() (firewall.Backend, string) { return stub, backendName }
	t.Cleanup(func() { rulesetBackend = prevBackendFn })

	firewall.StoreLastApplied([]firewall.Table{{
		Name:   "ze_edge",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{
			{
				Name:   "input",
				IsBase: true,
				Type:   firewall.ChainFilter,
				Hook:   firewall.HookInput,
				Policy: firewall.PolicyAccept,
				Terms:  []firewall.Term{{Name: "learn-scanners", SuppressCounter: true}},
			},
			{
				Name:   "_ze_dyn_deadbeef_act",
				IsBase: false,
				Terms:  []firewall.Term{{Name: "_add", SuppressCounter: true}, {Name: "learn-scanners"}},
			},
		},
		Sets: []firewall.Set{
			{
				Name:      "pg4_scanners",
				Type:      firewall.SetTypeIPv4,
				Flags:     firewall.SetFlagDynamic | firewall.SetFlagTimeout,
				Size:      4096,
				Timeout:   60,
				GroupName: "scanners",
				// Elements intentionally empty in LastApplied: packet-learned entries exist only in kernel.
			},
			{
				Name:     "static-allow",
				Type:     firewall.SetTypeIPv4,
				Flags:    firewall.SetFlagInterval,
				Elements: []firewall.SetElement{{Value: "10.0.0.0/8"}},
			},
		},
	}})
	t.Cleanup(func() { firewall.StoreLastApplied(nil) })

	// 1. Bare `show firewall group` lists live occupancy for dynamic groups and static count for static sets.
	bareResp, err := handleShowFirewallGroup(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, bareResp.Status)
	bareData, ok := bareResp.Data.(plugin.Map)
	require.True(t, ok)
	groupRows, ok := bareData["groups"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, groupRows, 2)
	assert.Equal(t, "scanners", groupRows[0]["name"])
	assert.Equal(t, true, groupRows[0]["dynamic"])
	assert.Equal(t, uint32(4096), groupRows[0]["size"])
	assert.Equal(t, uint32(60), groupRows[0]["timeout"])
	assert.Equal(t, 2, groupRows[0]["count"])
	assert.Equal(t, 2, groupRows[0]["members"])
	assert.Equal(t, "static-allow", groupRows[1]["name"])
	assert.Equal(t, 1, groupRows[1]["members"])
	assert.Nil(t, groupRows[1]["dynamic"])

	// 2. Narrowed `show firewall group scanners` (and kernel set alias `pg4_scanners`) returns scalar metadata beside elements.
	for _, selector := range []string{"scanners", "pg4_scanners"} {
		resp, err := handleShowFirewallGroup(nil, groupLimitName(selector))
		require.NoError(t, err, selector)
		require.Equal(t, plugin.StatusDone, resp.Status, selector)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, selector)
		assert.Equal(t, "scanners", data["name"])
		assert.Equal(t, "edge", data["table"])
		assert.Equal(t, "ipv4_addr", data["type"])
		assert.Equal(t, true, data["dynamic"])
		assert.Equal(t, uint32(4096), data["size"])
		assert.Equal(t, uint32(60), data["timeout"])
		assert.Equal(t, 2, data["count"])
		elems, ok := data["elements"].([]map[string]any)
		require.True(t, ok, "dynamic group elements should be []map[string]any")
		require.Len(t, elems, 2)
		assert.Equal(t, map[string]any{"address": "192.0.2.10", "expires": "42s"}, elems[0])
		assert.Equal(t, map[string]any{"address": "198.51.100.5", "expires": "15s"}, elems[1])
	}

	// 3. Static group continues reading from LastApplied() without calling dynamic readback.
	callsBeforeStatic := len(stub.readCalls)
	staticResp, err := handleShowFirewallGroup(nil, groupLimitName("static-allow"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, staticResp.Status)
	assert.Equal(t, callsBeforeStatic, len(stub.readCalls), "non-dynamic group must not query live kernel dynamic readback")

	// 4. `show firewall ruleset edge` filters out _ze_dyn_ helper chains, preserves operator term counter, and populates live dynamic set elements.
	rsResp, err := handleShowFirewallRuleset(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keyName, "edge"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, rsResp.Status)
	rsData, ok := rsResp.Data.(plugin.Map)
	require.True(t, ok)
	chains, ok := rsData["chains"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, chains, 1, "synthetic _ze_dyn_ helper chain must be filtered from ruleset display")
	assert.Equal(t, "input", chains[0]["name"])
	terms, ok := chains[0]["terms"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, terms, 1)
	assert.Equal(t, "learn-scanners", terms[0]["name"])
	assert.Equal(t, uint64(7), terms[0]["packets"])
	assert.Equal(t, uint64(420), terms[0]["bytes"])

	sets, ok := rsData["sets"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, sets, 2)
	assert.Equal(t, "pg4_scanners", sets[0]["name"])
	assert.Equal(t, "scanners", sets[0]["group"])
	assert.Equal(t, true, sets[0]["dynamic"])
	assert.Equal(t, uint32(4096), sets[0]["size"])
	assert.Equal(t, uint32(60), sets[0]["timeout"])
	assert.Equal(t, 2, sets[0]["count"])
	dynElems, ok := sets[0]["elements"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, dynElems, 2)
	assert.Equal(t, map[string]any{"value": "192.0.2.10", "expires": "42s"}, dynElems[0])
	assert.Equal(t, map[string]any{"value": "198.51.100.5", "expires": "15s"}, dynElems[1])

	assert.Equal(t, "static-allow", sets[1]["name"])
	assert.Nil(t, sets[1]["dynamic"])

	// 5. Kernel readback failure surfaces as an operator error, never silent empty membership.
	stub.readErr = errors.New("netlink read failed")
	errResp, err := handleShowFirewallGroup(nil, groupLimitName("scanners"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, errResp.Status)
	assert.Contains(t, errResp.Error, "scanners")
}

type stubLiveSetBackend struct {
	stubRulesetBackend
	liveSets  map[string]firewall.Set
	readErr   error
	readCalls []string
}

func (s *stubLiveSetBackend) readLiveSetFromKernel(tableName string, _ firewall.TableFamily, setName string) (firewall.Set, error) {
	key := tableName + "/" + setName
	s.readCalls = append(s.readCalls, key)
	if s.readErr != nil {
		return firewall.Set{}, s.readErr
	}
	return s.liveSets[key], nil
}

// VALIDATES: spec-tproxy-intercept-3 AC-2 -- handleShowFirewallGroup and
// handleShowFirewallRuleset list external address-groups, external
// address-pair-groups, and static address-pair-groups, query live kernel
// elements for SetFlagExternal sets, format unary and pair elements with
// lowercase kebab-case keys, and propagate backend errors rather than returning
// empty membership.
// PREVENTS: external groups appearing empty from LastApplied(), static pair
// groups reporting zero members, or readback errors being swallowed silently.
func TestShowFirewallGroupExternalAndPairReadback(t *testing.T) {
	stub := &stubLiveSetBackend{
		liveSets: map[string]firewall.Set{
			"ze_intercept/pg4_bypass": {
				Name:  "pg4_bypass",
				Type:  firewall.SetTypeIPv4,
				Flags: firewall.SetFlagInterval | firewall.SetFlagTimeout,
				Elements: []firewall.SetElement{
					{Value: "192.0.2.0/24", Timeout: 300, Expires: 120 * time.Second},
					{Value: "198.51.100.5", Timeout: 300, Expires: 45 * time.Second},
				},
			},
			"ze_intercept/pg2v4_extpairs": {
				Name:  "pg2v4_extpairs",
				Type:  firewall.SetTypeIPv4Pair,
				Flags: firewall.SetFlagInterval,
				PairElements: []firewall.SetElementPair{
					{Src: netip.MustParsePrefix("10.0.0.0/24"), Dst: netip.MustParsePrefix("203.0.113.0/24")},
				},
			},
		},
	}
	stub.counters = map[string][]firewall.ChainCounters{
		"ze_intercept": {{Chain: "prerouting", Terms: []firewall.TermCounter{{Name: "t1", Packets: 3, Bytes: 180}}}},
	}
	prevBackendFn := rulesetBackend
	rulesetBackend = func() (firewall.Backend, string) { return stub, backendName }
	t.Cleanup(func() { rulesetBackend = prevBackendFn })

	firewall.StoreLastApplied([]firewall.Table{{
		Name:   "ze_intercept",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name:   "prerouting",
			IsBase: true,
			Type:   firewall.ChainFilter,
			Hook:   firewall.HookPrerouting,
			Policy: firewall.PolicyAccept,
			Terms:  []firewall.Term{{Name: "t1"}},
		}},
		Sets: []firewall.Set{
			{
				Name:      "pg4_bypass",
				Type:      firewall.SetTypeIPv4,
				Flags:     firewall.SetFlagExternal | firewall.SetFlagInterval | firewall.SetFlagTimeout,
				Size:      65536,
				Timeout:   300,
				GroupName: "bypass",
			},
			{
				Name:      "pg2v4_extpairs",
				Type:      firewall.SetTypeIPv4Pair,
				Flags:     firewall.SetFlagExternal | firewall.SetFlagInterval,
				Size:      4096,
				GroupName: "extpairs",
			},
			{
				Name:      "pg2v4_staticpairs",
				Type:      firewall.SetTypeIPv4Pair,
				Flags:     firewall.SetFlagInterval,
				GroupName: "staticpairs",
				PairElements: []firewall.SetElementPair{
					{Src: netip.MustParsePrefix("192.0.2.0/24"), Dst: netip.MustParsePrefix("198.51.100.0/24")},
					{Src: netip.MustParsePrefix("192.0.2.128/25"), Dst: netip.MustParsePrefix("203.0.113.0/24")},
				},
			},
		},
	}})
	t.Cleanup(func() { firewall.StoreLastApplied(nil) })

	// 1. Bare `show firewall group` reports live counts for external sets and static pair count.
	bareResp, err := handleShowFirewallGroup(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, bareResp.Status)
	bareData, ok := bareResp.Data.(plugin.Map)
	require.True(t, ok)
	groupRows, ok := bareData["groups"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, groupRows, 3)

	assert.Equal(t, "bypass", groupRows[0]["name"])
	assert.Equal(t, true, groupRows[0]["external"])
	assert.Equal(t, "pg4_bypass", groupRows[0]["kernel-set"])
	assert.Equal(t, 2, groupRows[0]["members"])
	assert.Equal(t, 2, groupRows[0]["count"])

	assert.Equal(t, "extpairs", groupRows[1]["name"])
	assert.Equal(t, true, groupRows[1]["external"])
	assert.Equal(t, "pg2v4_extpairs", groupRows[1]["kernel-set"])
	assert.Equal(t, 1, groupRows[1]["members"])
	assert.Equal(t, 1, groupRows[1]["count"])

	assert.Equal(t, "staticpairs", groupRows[2]["name"])
	assert.Nil(t, groupRows[2]["external"])
	assert.Equal(t, 2, groupRows[2]["members"])

	// 2. Narrowed external unary group (both logical name and kernel set alias).
	for _, sel := range []string{"bypass", "pg4_bypass"} {
		resp, err := handleShowFirewallGroup(nil, groupLimitName(sel))
		require.NoError(t, err, sel)
		require.Equal(t, plugin.StatusDone, resp.Status, sel)
		data, ok := resp.Data.(plugin.Map)
		require.True(t, ok, sel)
		assert.Equal(t, "bypass", data["name"])
		assert.Equal(t, "intercept", data["table"])
		assert.Equal(t, "pg4_bypass", data["kernel-set"])
		assert.Equal(t, "ipv4_addr", data["type"])
		assert.Equal(t, true, data["external"])
		assert.Equal(t, true, data["interval"])
		assert.Equal(t, uint32(65536), data["size"])
		assert.Equal(t, uint32(300), data["timeout"])
		assert.Equal(t, 2, data["count"])
		elems, ok := data["elements"].([]map[string]any)
		require.True(t, ok, sel)
		require.Len(t, elems, 2)
		assert.Equal(t, map[string]any{"address": "192.0.2.0/24", "expires": "120s"}, elems[0])
		assert.Equal(t, map[string]any{"address": "198.51.100.5", "expires": "45s"}, elems[1])
	}

	// 3. Narrowed external pair group returns source/destination rows.
	extPairResp, err := handleShowFirewallGroup(nil, groupLimitName("extpairs"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, extPairResp.Status)
	extPairData, ok := extPairResp.Data.(plugin.Map)
	require.True(t, ok)
	assert.Equal(t, "ipv4_addr . ipv4_addr", extPairData["type"])
	assert.Equal(t, true, extPairData["external"])
	assert.Equal(t, "pg2v4_extpairs", extPairData["kernel-set"])
	extPairElems, ok := extPairData["elements"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, extPairElems, 1)
	assert.Equal(t, map[string]any{"source": "10.0.0.0/24", "destination": "203.0.113.0/24"}, extPairElems[0])

	// 4. Narrowed static pair group reads from LastApplied without calling kernel readback.
	callsBeforeStatic := len(stub.readCalls)
	staticResp, err := handleShowFirewallGroup(nil, groupLimitName("staticpairs"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, staticResp.Status)
	assert.Equal(t, callsBeforeStatic, len(stub.readCalls))
	staticData, ok := staticResp.Data.(plugin.Map)
	require.True(t, ok)
	staticTables, ok := staticData["tables"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, staticTables, 1)
	assert.Equal(t, "pg2v4_staticpairs", staticTables[0]["kernel-set"])
	assert.Equal(t, "ipv4_addr . ipv4_addr", staticTables[0]["type"])
	staticElems, ok := staticTables[0]["elements"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, staticElems, 2)
	assert.Equal(t, map[string]any{"source": "192.0.2.0/24", "destination": "198.51.100.0/24"}, staticElems[0])

	// 5. `show firewall ruleset` populates external live elements and static pair elements.
	rsResp, err := handleShowFirewallRuleset(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{keyName, "intercept"}},
	}))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, rsResp.Status)
	rsData, ok := rsResp.Data.(plugin.Map)
	require.True(t, ok)
	rsSets, ok := rsData["sets"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, rsSets, 3)
	assert.Equal(t, true, rsSets[0]["external"])
	assert.Equal(t, 2, rsSets[0]["count"])
	assert.Equal(t, true, rsSets[1]["external"])
	assert.Equal(t, 1, rsSets[1]["count"])
	rsStaticElems, ok := rsSets[2]["elements"].([]map[string]any)
	require.True(t, ok)
	assert.Len(t, rsStaticElems, 2)

	// 6. Backend read error on external set surfaces as an operator error.
	stub.readErr = errors.New("netlink read failed")
	errResp, err := handleShowFirewallGroup(nil, groupLimitName("bypass"))
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusError, errResp.Status)
	assert.Contains(t, errResp.Error, "bypass")
}
