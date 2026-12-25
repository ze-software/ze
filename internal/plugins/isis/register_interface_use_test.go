// Design: docs/architecture/cli/command-namespacing.md -- a feature of the default instance that names an interface
// Related: register_interface_use.go -- the registration this file judges

package isis

import (
	"errors"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	_ "github.com/ze-software/ze/internal/plugins/isis/yang"
	_ "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
)

// VALIDATES: AC-17 for IS-IS: an interface of a named instance is refused with
// the path an operator types, the feature and the fix, also when it is not the
// first or is disabled. An interface of the default instance is accepted. The
// registration covers the key of the interface list, which the schema has.
// PREVENTS: an IS-IS circuit that commits in the default instance on an
// interface that another instance owns.
//
// MUTATION: remove the registration, and the covered paths differ. In
// interfaceUseValues return after the first entry, and "second interface" is
// accepted. Change the text of Path, and every row has another path.
func TestISISInterfaceUse(t *testing.T) {
	schema, err := config.YANGSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var covered []string
	for _, use := range ni.InterfaceUses() {
		if use.Feature == "IS-IS" {
			covered = append(covered, use.SchemaPaths...)
		}
	}
	slices.Sort(covered)
	if want := []string{
		"isis/interfaces/interface/name",
		"network/instance/isis/interfaces/interface/name",
	}; !slices.Equal(covered, want) {
		t.Fatalf("IS-IS covers %q, want %q", covered, want)
	}
	for _, leaf := range covered {
		parent, err := schema.Lookup(path.Dir(leaf))
		if err != nil {
			t.Fatalf("the schema has no %s: %v", leaf, err)
		}
		if list, isList := parent.(*config.ListNode); !isList || list.KeyName != path.Base(leaf) {
			t.Fatalf("%s is no list with the key %s: %+v", path.Dir(leaf), path.Base(leaf), parent)
		}
	}

	registry, err := ni.NewRegistry([]ni.Instance{{Name: "red", TableID: 1001, Interfaces: []string{"eth0", "eth1.100"}}})
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	judge := func(t *testing.T, lines string) error {
		t.Helper()
		tree, err := config.NewSetParser(schema).Parse(lines)
		if err != nil {
			t.Fatalf("parse %s: %v", lines, err)
		}
		return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
	}

	const list = "isis interfaces interface "
	for _, tc := range []struct{ name, before, after, member string }{
		{name: "one interface", member: "eth0"},
		{name: "second interface", before: "set " + list + "ens1\n", member: "eth1.100"},
		{name: "disabled interface", after: " enabled false", member: "eth0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := judge(t, tc.before+"set "+list+tc.member+tc.after)
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want an operator refusal, got %v", err)
			}
			if want := list + tc.member + `: interface "` + tc.member + `" belongs to network instance red`; !strings.HasPrefix(refusal.Problem(), want) {
				t.Errorf("problem %q, want %q", refusal.Problem(), want)
			}
			if want := "IS-IS works in the default network instance only"; refusal.Why() != want {
				t.Errorf("why %q, want %q", refusal.Why(), want)
			}
			if want := "delete network instance red interface " + tc.member; refusal.Fix() != want {
				t.Errorf("fix %q, want %q", refusal.Fix(), want)
			}
			if err := judge(t, tc.before+"set "+list+"eth2"+tc.after); err != nil {
				t.Errorf("eth2 is in the default instance and is refused: %v", err)
			}
		})
	}
}

// VALIDATES: a config with no IS-IS block, or with one that lists no interface,
// gives the check no value. An entry stored under a generated key answers the
// written name.
// PREVENTS: a panic on a router with no IS-IS, and a generated key compared with
// the interfaces of an instance.
//
// MUTATION: in interfaceUseValues use entry.Key as Value, and the generated key
// answers eth0#1.
func TestISISInterfaceUseValues(t *testing.T) {
	for name, root := range map[string]map[string]any{
		"no block":     {},
		"empty block":  {"isis": map[string]any{}},
		"no interface": {"isis": map[string]any{"interfaces": map[string]any{}}},
	} {
		if got := interfaceUseValues(root); len(got) != 0 {
			t.Errorf("%s: names %+v, want nothing", name, got)
		}
	}

	root := map[string]any{"isis": map[string]any{"interfaces": map[string]any{"interface": map[string]any{
		"eth0#1": map[string]any{"!list-key": []any{"eth0"}},
	}}}}
	if got := interfaceUseValues(root); len(got) != 1 || got[0].Value != "eth0" {
		t.Errorf("a generated key answers %+v, want eth0", got)
	}
}

// TestISISInstanceInterfaceOutsideRefused exercises AC-3 for named-instance
// IS-IS interface membership, VRF master device refusal via SendsPackets, and
// schema-level refusal of `filter import` and SRv6 locators inside
// `/network/instance/*/isis`.
//
// VALIDATES: spec-vrf-4g AC-3 -- `InterfaceUse.InInstance` refuses any circuit
// under `network instance <name> isis` naming a default-instance interface, an
// interface of another instance, or a VRF master device, with the full path;
// `SendsPackets: true` refuses top-level `isis` naming a VRF master device;
// YANG schema parsing refuses `filter import` and SRv6 locator config inside a
// named instance while accepting `filter export` and per-instance `key-chains`.
// PREVENTS: a named-instance IS-IS circuit opening on an interface outside its
// VRF, top-level IS-IS binding a VRF master device, or unsupported import/SRv6
// blocks slipping into a named instance.
func TestISISInstanceInterfaceOutsideRefused(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	registry, err := ni.NewRegistry([]ni.Instance{
		{Name: "red", TableID: 1001, Interfaces: []string{"eth1"}},
		{Name: "blue", TableID: 1002, Interfaces: []string{"eth2"}},
		{Name: "empty-vrf", TableID: 1003},
	})
	require.NoError(t, err)

	// Without the interface section Ze cannot tell the device of eth1, as for a
	// `mac match`, and red would accept an unconfigured name.
	const configuredInterfaces = "set interface ethernet eth0\nset interface ethernet eth1\nset interface ethernet eth2\n"

	judge := func(t *testing.T, lines string) error {
		t.Helper()
		tree, err := config.NewSetParser(schema).Parse(configuredInterfaces + lines)
		require.NoError(t, err, "parse %s", lines)
		return ni.ValidateInterfaceUses(registry, tree.ToPluginMap(), []string{"ethernet"})
	}

	t.Run("foreign default-instance interface refused with full path", func(t *testing.T) {
		err := judge(t, "set network instance red isis interfaces interface eth0")
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "want operator refusal, got %v", err)
		assert.Equal(t,
			`network instance red isis interfaces interface eth0: interface "eth0" is not in network instance red`,
			refusal.Problem())
		assert.Equal(t, "set network instance red interface eth0", refusal.Fix())

		// A disabled foreign circuit is refused too so it cannot fail later when enabled.
		err = judge(t, "set network instance red isis interfaces interface eth0 enabled false")
		refusal, ok = errors.AsType[*opererr.Error](err)
		require.True(t, ok, "want operator refusal for disabled foreign interface, got %v", err)
		assert.Contains(t, refusal.Problem(), "network instance red isis interfaces interface eth0")
	})

	t.Run("interface belonging to another instance refused", func(t *testing.T) {
		err := judge(t, "set network instance red isis interfaces interface eth2")
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "want operator refusal, got %v", err)
		assert.Equal(t,
			`network instance red isis interfaces interface eth2: interface "eth2" belongs to network instance blue, not to network instance red`,
			refusal.Problem())
		assert.Equal(t,
			"delete network instance blue interface eth2, then set network instance red interface eth2",
			refusal.Fix())
	})

	t.Run("member interface accepted", func(t *testing.T) {
		require.NoError(t, judge(t, "set network instance red isis interfaces interface eth1"))
	})

	t.Run("VRF master device refused inside named instance and on top-level isis", func(t *testing.T) {
		// Inside a named instance (own device or another instance's device).
		for _, dev := range []string{"red", "blue"} {
			err := judge(t, "set network instance red isis interfaces interface "+dev)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want refusal for VRF device %s inside red, got %v", dev, err)
			assert.Equal(t,
				`network instance red isis interfaces interface `+dev+`: "`+dev+`" is a network instance, not an interface`,
				refusal.Problem())
			assert.Equal(t, "delete network instance red isis interfaces interface "+dev, refusal.Fix())
		}

		// Top-level isis naming a VRF master device (including an empty VRF with no interfaces)
		// is refused via SendsPackets: true.
		for _, dev := range []string{"red", "empty-vrf"} {
			err := judge(t, "set isis interfaces interface "+dev)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want refusal for top-level isis naming VRF device %s, got %v", dev, err)
			assert.Equal(t,
				`isis interfaces interface `+dev+`: "`+dev+`" is a network instance, not an interface`,
				refusal.Problem())
			assert.Equal(t, "delete isis interfaces interface "+dev, refusal.Fix())
		}

		// A plain non-instance interface name stays accepted on top-level isis.
		require.NoError(t, judge(t, "set isis interfaces interface green"))
	})

	t.Run("filter import and srv6 locator refused under named instance; filter export and key-chains accepted", func(t *testing.T) {
		_, err := config.NewSetParser(schema).Parse("set network instance red isis filter import final deny")
		require.Error(t, err, "filter import must be refused under /network/instance/*/isis")

		_, err = config.NewSetParser(schema).Parse("set network instance red isis srv6 locator loc1")
		require.Error(t, err, "SRv6 locator config must be refused under /network/instance/*/isis (P-11)")

		validLines := strings.Join([]string{
			"set interface ethernet eth1",
			"set policy statement customer-export default accept",
			"set network instance red table 1001",
			"set network instance red interface [ eth1 ]",
			"set network instance red isis net [ 49.0001.0000.0000.0001.00 ]",
			"set network instance red isis key-chains area-key key 1 secret my-secret",
			"set network instance red isis level-1 key-chain area-key",
			"set network instance red isis interfaces interface eth1 level-1 key-chain area-key",
			"set network instance red isis filter export filters [ customer-export ]",
			"set network instance red isis filter export final accept",
		}, "\n")
		tree, err := config.NewSetParser(schema).Parse(validLines)
		require.NoError(t, err, "valid named-instance IS-IS config with export filter and relative key-chain leafref must parse")
		rootMap := tree.ToPluginMap()
		require.NoError(t, ni.ValidateInterfaceUses(registry, rootMap, []string{"ethernet"}))

		validator, err := config.YANGValidator()
		require.NoError(t, err)
		networkSec, _ := rootMap["network"].(map[string]any)
		assert.Empty(t, validator.ValidateTreeAllModules("network", networkSec),
			"named-instance IS-IS subtree must satisfy YANG tree validation")
		assert.Empty(t, validator.ValidateReferences(rootMap),
			"relative key-chains leafref and policy-filter reference must validate")

		// Key-chain leafref is relative to each instance: a chain defined only
		// in top-level `isis` cannot be referenced from `network instance red isis`.
		crossChainLines := strings.Join([]string{
			"set interface ethernet eth1",
			"set isis key-chains top-only key 1 secret my-secret",
			"set network instance red table 1001",
			"set network instance red interface [ eth1 ]",
			"set network instance red isis net [ 49.0001.0000.0000.0001.00 ]",
			"set network instance red isis level-1 key-chain top-only",
		}, "\n")
		crossTree, err := config.NewSetParser(schema).Parse(crossChainLines)
		require.NoError(t, err)
		assert.NotEmpty(t, validator.ValidateReferences(crossTree.ToPluginMap()),
			"named instance must not resolve a key-chain defined only in top-level isis")

		// policy.MustRegisterRouteChainPath enforces attachment field checks offline
		// on `network instance <name> isis filter export filters`.
		badFilterLines := strings.Join([]string{
			"set interface ethernet eth1",
			"set policy statement L2 default deny",
			"set policy statement L2 rule r when level [ 2 ]",
			"set policy statement L2 rule r action accept",
			"set network instance red table 1001",
			"set network instance red interface [ eth1 ]",
			"set network instance red isis net [ 49.0001.0000.0000.0001.00 ]",
			"set network instance red isis filter export filters [ L2 ]",
			"set network instance red isis filter export final accept",
		}, "\n")
		badFilterTree, err := config.NewSetParser(schema).Parse(badFilterLines)
		require.NoError(t, err)
		assert.NotEmpty(t, validator.ValidateReferences(badFilterTree.ToPluginMap()),
			"export chain matching unsupported level field under named instance must be refused offline")
	})
}
