// Design: docs/architecture/plugin/plugin-system.md -- a declared config path that crosses the list of network instances
// Related: declared_root.go -- DeclaredRootEntries, the producer these tests drive

package config

import (
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const instanceStaticRoot = "network/instance/*/static"

// instanceTree is a configuration with the given network instances.
func instanceTree(instances map[string]any) map[string]any {
	return map[string]any{"network": map[string]any{"instance": instances}}
}

// VALIDATES: a declared path with "*" lists, by instance name, each entry that
// has the block in the old or in the new tree, with the table and interfaces of
// the candidate, or of the old tree for an instance that went, and with the
// storage key in its path. A plain root keeps its one entry.
// PREVENTS: a block inside an instance reaching no plugin, because the text
// "network/instance/*/static" is no path of any tree.
// MUTATION: in instanceEntries, test only current and "gone" disappears; use
// name in place of holder.storageKey in the path and "red" turns red.
func TestDeclaredRootEntries(t *testing.T) {
	before := instanceTree(map[string]any{
		"gone": map[string]any{"table": "1003", "interface": "eth3", "static": map[string]any{"route": "x"}},
		"kept": map[string]any{"table": "1002", "interface": []any{"eth2"}, "static": map[string]any{"route": "b"}},
	})
	after := instanceTree(map[string]any{
		"red#1": map[string]any{
			configvalue.ListKeyField: []any{"red"},
			"table":                  "1001", "interface": []string{"eth1", "eth0"},
			"static": map[string]any{"route": "a"},
		},
		"kept":  map[string]any{"table": "1002", "interface": "eth2", "static": map[string]any{"route": "b"}},
		"empty": map[string]any{"table": "1004", "bgp": map[string]any{"peer": "p"}},
	})
	entries, err := DeclaredRootEntries(before, after, []string{"static", instanceStaticRoot})
	require.NoError(t, err)
	require.Equal(t, []RootEntry{
		{Root: "static", Path: "static"},
		{
			Root: instanceStaticRoot, Path: "network/instance/gone/static",
			NetworkInstance: "gone", Table: 1003, Interfaces: []string{"eth3"}, InPrevious: true,
		},
		{
			Root: instanceStaticRoot, Path: "network/instance/kept/static",
			NetworkInstance: "kept", Table: 1002, Interfaces: []string{"eth2"}, InPrevious: true, InCandidate: true,
		},
		{
			Root: instanceStaticRoot, Path: "network/instance/red#1/static",
			NetworkInstance: "red", Table: 1001, Interfaces: []string{"eth0", "eth1"}, InCandidate: true,
		},
	}, entries)
}

// VALIDATES: a declared path whose list entry no section can name is refused,
// with the form to declare, and the lone "*" stays a root of its own.
// PREVENTS: a plugin that declares another list receiving two entries it cannot
// tell apart, or nothing, with no message.
// MUTATION: remove the checkInstanceRoot call and every refusal turns red.
func TestDeclaredRootEntriesRefusesAnotherList(t *testing.T) {
	for _, root := range []string{
		"network/instance/*", "bgp/peer/*/timers", "network/instance/*/static/*", "*/static", "network/instance/*/bgp/peer/*/timers",
	} {
		_, err := DeclaredRootEntries(nil, map[string]any{}, []string{root})
		require.ErrorContains(t, err, root)
		require.ErrorContains(t, err, "network/instance/*/<block>")
	}
	entries, err := DeclaredRootEntries(nil, map[string]any{"bgp": map[string]any{}}, []string{"*"})
	require.NoError(t, err)
	require.Equal(t, []RootEntry{{Root: "*", Path: "*", InCandidate: true}}, entries)
}

// VALIDATES: two diffs with one root and one instance are refused, and two
// instances of one root are not.
// PREVENTS: a plugin applying one of two sections for an instance and losing
// the other.
// MUTATION: index the diffs by raw.Root in BuildEndpointDiffs and the two
// instances are refused.
func TestBuildEndpointDiffsKeysByInstance(t *testing.T) {
	red := rpc.ConfigDiffSection{Root: instanceStaticRoot, NetworkInstance: "red", Added: "a"}
	blue := rpc.ConfigDiffSection{Root: instanceStaticRoot, NetworkInstance: "blue", Added: "b"}
	diffs, err := BuildEndpointDiffs(nil, nil, nil, []string{instanceStaticRoot}, []rpc.ConfigDiffSection{red, blue})
	require.NoError(t, err)
	require.Equal(t, []rpc.ConfigDiffSection{red, blue}, diffs)
	_, err = BuildEndpointDiffs(nil, nil, nil, []string{instanceStaticRoot}, []rpc.ConfigDiffSection{red, red})
	require.ErrorContains(t, err, instanceStaticRoot)
	require.ErrorContains(t, err, `"red"`)
}

// VALIDATES: a block inside an instance pulls the plugin that declared the need
// for it and no other, and the "*" path in ConfigRoots pulls nothing by itself.
// PREVENTS: an instance with only static routes starting BGP, or a router whose
// instance has no block starting every protocol.
// MUTATION: drop the need of "static-like" and the static case turns red; give
// "bgp-like" the need of static and the same case turns red.
func TestInstanceBlockLoadsItsOwnerOnly(t *testing.T) {
	isolateRegistry(t)
	register := func(name, root string) {
		require.NoError(t, registry.Register(registry.Registration{
			Name: name, Description: "test plugin", ConfigRoots: []string{root},
			RunEngine:  func(net.Conn) int { return 0 },
			CLIHandler: func([]string) int { return 0 },
		}))
	}
	for name, block := range map[string]string{"static-like": "static", "bgp-like": "bgp"} {
		register(name, "network/instance/*/"+block)
		require.NoError(t, registry.AddConfigNeed("instance-owner", registry.ConfigNeed{
			Path: []string{"network", "instance", registry.AnyEntry, block}, Value: registry.AnyValue, Providers: []string{name},
		}))
	}
	register("instance-owner", "network")

	for _, tc := range []struct {
		name   string
		blocks map[string]any
		want   []string
	}{
		{"static alone", map[string]any{"static": map[string]any{}}, []string{"static-like"}},
		{"bgp alone", map[string]any{"bgp": map[string]any{"peer": "p"}}, []string{"bgp-like"}},
		{"no block", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := map[string]any{"table": "1001"}
			for block, body := range tc.blocks {
				entry[block] = body
			}
			tree := instanceTree(map[string]any{"red": entry})
			parsed, err := TreeFromPluginMap(tree)
			require.NoError(t, err)
			for _, path := range CollectContainerPaths(parsed) {
				require.False(t, strings.Contains(path, registry.AnyEntry), "path %q matches a declared root by itself", path)
			}
			resolved, err := registry.ResolveDependencies([]string{"instance-owner"}, nil, ConfigNeedHolds(tree))
			require.NoError(t, err)
			pulled := slices.DeleteFunc(resolved, func(name string) bool { return name == "instance-owner" })
			require.ElementsMatch(t, tc.want, pulled)
		})
	}
}
