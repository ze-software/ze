// Design: docs/architecture/plugin/plugin-system.md -- a block in a network instance starts, keeps and stops its owner
// Related: startup_autoload.go -- rootRemovalStopsOwner, getConfigPathAutoLoaded
// Related: startup_removal.go -- restoreRemovedPlugin
// Related: reload_dataplane_writer.go -- computeWillRunProducers
// Related: autoload_reasons.go -- EvaluateImpliedEndpoints

package server

import (
	"context"
	"errors"
	"maps"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	instanceBlock      = "instance-block"
	instanceBlockRoot  = "network/instance/*/" + instanceBlock
	instanceBlockOwner = "instance-block-owner"
	instanceListOwner  = "instance-list-owner"
	instanceFIBWriter  = "instance-fib-writer"
	instanceBystander  = "instance-bystander"
)

// instanceBlockTree is a config with the block at the top level when top is set,
// and in each instance of names, red in table 1001 and any other in 1002. An
// instance written "-name" has no block.
func instanceBlockTree(top bool, names ...string) map[string]any {
	instances := make(map[string]any, len(names))
	table := func(name string) string {
		if name == "red" {
			return "1001"
		}
		return "1002"
	}
	for _, name := range names {
		if name[0] == '-' {
			instances[name[1:]] = map[string]any{"table": table(name[1:])}
			continue
		}
		instances[name] = map[string]any{"table": table(name), instanceBlock: map[string]any{"value": name}}
	}
	tree := map[string]any{"network": map[string]any{"instance": instances}}
	if top {
		tree[instanceBlock] = map[string]any{"value": "main"}
	}
	return tree
}

// instanceBlockFixture is a server that runs one plugin with no config. The
// registry has the owner of the block, the owner of the list of instances and
// the FIB writer of the default data plane. Only the config starts those three.
type instanceBlockFixture struct {
	*Server
	mu         sync.Mutex
	configured []string
}

func newInstanceBlockFixture(t *testing.T) *instanceBlockFixture {
	t.Helper()
	withoutOperations(t)
	plane := ConfigDataPlane(map[string]any{})
	require.NotEmpty(t, plane)
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })

	f := &instanceBlockFixture{}
	noCLI := func([]string) int { return 0 }
	require.NoError(t, registry.Register(registry.Registration{
		Name: instanceBlockOwner, Description: "owner of the block", CLIHandler: noCLI, NeedsDataPlane: true,
		ConfigRoots: []string{instanceBlock, instanceBlockRoot},
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(instanceBlockOwner, conn)
			p.OnConfigure(func(sections []sdk.ConfigSection) error {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.configured = nil
				for i := range sections {
					f.configured = append(f.configured, sections[i].NetworkInstance)
				}
				return nil
			})
			p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
			p.OnConfigRollback(func(string) error { return nil })
			defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
			if err := p.Run(context.Background(), &sdk.Registration{WantsConfig: []string{instanceBlock, instanceBlockRoot}}); err != nil {
				return 1
			}
			return 0
		},
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name: instanceListOwner, Description: "owner of the list of instances", CLIHandler: noCLI,
		ConfigRoots:          []string{"network"},
		OptionalDependencies: []string{instanceBlockOwner},
		ConfigNeeds: []registry.ConfigNeed{{
			Path: []string{"network", "instance", registry.AnyEntry, instanceBlock}, Value: registry.AnyValue, Providers: []string{instanceBlockOwner},
		}},
		RunEngine: runInstancePlugin(instanceListOwner, &orderRecorder{}, nil),
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name: instanceFIBWriter, Description: "writer of the default data plane", CLIHandler: noCLI,
		ProgramsFIB: true, DataPlane: plane, ConfigRoots: []string{"fixture-fib"},
		RunEngine: runInstancePlugin(instanceFIBWriter, &orderRecorder{}, nil),
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name: instanceBystander, Description: "plugin with no config", CLIHandler: noCLI,
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath: "/interface/backend", Roots: []string{"interface"}, SelectsDataPlane: true,
			RegisteredBackends: func() []string { return []string{plane} },
		},
		RunEngine: runInstancePlugin(instanceBystander, &orderRecorder{}, nil),
	}))

	f.Server, _ = newLifecycleStartupServer(t)
	reactor := &removalRecoveryReactor{}
	reactor.tree = map[string]any{}
	f.reactor = reactor
	require.NoError(t, f.runPluginPhase([]plugin.PluginConfig{{Name: instanceBystander, Internal: true, Encoder: plugin.EncodingJSON}}))
	require.Empty(t, f.running())
	return f
}

// running answers which of the three plugins that the config starts run.
func (f *instanceBlockFixture) running() []string {
	var names []string
	for _, name := range []string{instanceListOwner, instanceBlockOwner, instanceFIBWriter} {
		if proc := f.procManager.Load().Get(keytest.Default(name)); proc != nil && proc.Running() {
			names = append(names, name)
		}
	}
	return names
}

// VALIDATES: the owner of a block starts with the first block. It stays while one
// instance has the block, when the top-level block goes, and when the block of one
// instance goes. It stops with the list of instances, and the FIB writer stops
// with it. A commit that is rejected after that stop brings each of them back.
// PREVENTS: the routes of red withdrawn because the operator removed a block of
// the default instance, and a rejected commit that leaves red with no owner, or
// with routes that no plugin writes.
// MUTATION: call navigateNestedMap in place of config.DeclaredRootPaths in
// rootRemovalStopsOwner and "top-level block removed" stops the owner; drop
// sourceGone from reattributeAutoLoadReasons and the reason names a block that is
// gone; drop the call of registry.HeldNeedProducers in computeWillRunProducers and
// the rejected commit brings back no writer.
func TestInstanceBlockKeepsItsOwner(t *testing.T) {
	f := newInstanceBlockFixture(t)
	all := []string{instanceListOwner, instanceBlockOwner, instanceFIBWriter}
	for _, step := range []struct {
		name string
		tree map[string]any
		want []string
	}{
		{"instance with no block", instanceBlockTree(false, "-red"), []string{instanceListOwner}},
		{"first blocks", instanceBlockTree(true, "red", "blue"), all},
		{"top-level block removed", instanceBlockTree(false, "red", "blue"), all},
		{"block of blue removed", instanceBlockTree(false, "red", "-blue"), all},
	} {
		require.NoError(t, f.ReloadConfig(t.Context(), step.tree), step.name)
		require.Equal(t, step.want, f.running(), step.name)
	}
	reason, recorded := f.AutoLoadReasonFor(keytest.Default(instanceBlockOwner))
	require.True(t, recorded)
	require.Equal(t, "config section network/instance/red/"+instanceBlock, reason.Detail)

	ctx, finish := f.DeferReloadAcceptance(t.Context())
	require.NoError(t, f.ReloadConfig(ctx, map[string]any{}))
	require.Empty(t, f.running(), "the list of instances is gone")
	require.NoError(t, finish(false))
	require.Eventually(t, func() bool { return slices.Equal(all, f.running()) }, 5*time.Second, 10*time.Millisecond,
		"the rejected commit brings the owners and the writer back")
	f.mu.Lock()
	require.Equal(t, []string{"red"}, f.configured)
	f.mu.Unlock()

	// The plugins run a moment before their recovery gives back the transaction lock.
	var err error
	require.Eventually(t, func() bool {
		err = f.ReloadConfig(t.Context(), map[string]any{})
		return !errors.Is(err, ErrReloadInProgress)
	}, 5*time.Second, 10*time.Millisecond, "the recovery of the removal gives the lock back")
	require.NoError(t, err)
	require.Empty(t, f.running())
}

// VALIDATES: one commit on a router with no instance adds the list and a block in
// red. It starts the owner of the list, the owner of the block that the need of
// the list loads, and the FIB writer.
// PREVENTS: the static routes of a first instance that no plugin writes.
// MUTATION: drop the call of registry.HeldNeedProducers in computeWillRunProducers
// and the writer does not start.
func TestFirstInstanceBlockLoadsFIBWriter(t *testing.T) {
	f := newInstanceBlockFixture(t)
	require.NoError(t, f.ReloadConfig(t.Context(), instanceBlockTree(false, "red")))
	require.Equal(t, []string{instanceListOwner, instanceBlockOwner, instanceFIBWriter}, f.running())
}

// VALIDATES: a removal that is rejected with no reload to undo starts the owner of
// a block again, because the running configuration has the block in red.
// PREVENTS: red with no owner after a removal that did not complete.
// MUTATION: call navigateNestedMap in place of config.DeclaredRootPaths in
// restoreRemovedPlugin and the owner stays stopped.
func TestRemovedInstanceBlockOwnerIsRestored(t *testing.T) {
	f := newInstanceBlockFixture(t)
	require.NoError(t, f.ReloadConfig(t.Context(), instanceBlockTree(false, "red")))
	owner := f.procManager.Load().Get(keytest.Default(instanceBlockOwner))
	require.NotNil(t, owner)

	attempt := &pluginRemoval{conn: owner.Conn(), done: make(chan struct{})}
	close(attempt.done)
	f.finishPluginRemoval(owner, attempt)
	require.NotContains(t, f.running(), instanceBlockOwner)
	f.mu.Lock()
	f.configured = nil
	f.mu.Unlock()

	require.NoError(t, f.txLock.acquire(t.Context()))
	defer f.txLock.release()
	require.NoError(t, f.restoreRemovedPlugin(f.Context(), owner, attempt))
	require.Contains(t, f.running(), instanceBlockOwner)
	f.mu.Lock()
	defer f.mu.Unlock()
	require.Equal(t, []string{"red"}, f.configured)
}

// VALIDATES: a producer of routes that a block in a network instance or in a
// routing table loads gets the FIB writer at boot and at the reload that adds the
// block. `show config running | implied` names the same one. The setting of
// another feature that loads the producer loads no writer.
// PREVENTS: static routes of an instance that no plugin writes, and an answer
// offline that differs from what the daemon does.
// MUTATION: pass nil in place of held in getConfigPathAutoLoaded and the boot half
// turns red; do the same in EvaluateImpliedEndpoints and the offline half does;
// drop the call of registry.HeldNeedProducers in computeWillRunProducers and the
// reload half does.
func TestInstanceProducerGetsFIBWriter(t *testing.T) {
	const (
		producer  = "fixture-route-producer"
		routes    = "fixture-routes"
		tables    = "fixture-tables"
		feature   = "fixture-feature"
		instances = "fixture-instances"
	)
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	run := func(net.Conn) int { return 0 }
	noCLI := func([]string) int { return 0 }
	require.NoError(t, registry.Register(registry.Registration{
		Name: producer, Description: "producer of routes", RunEngine: run, CLIHandler: noCLI, NeedsDataPlane: true,
		ConfigRoots: []string{routes, "network/instance/*/" + routes}, ConfigReads: []string{tables},
	}))
	for owner, path := range map[string][]string{
		instances: {"network", "instance", registry.AnyEntry, routes},
		tables:    {tables, "table", registry.AnyEntry, routes},
		feature:   {feature, "export"},
	} {
		require.NoError(t, registry.Register(registry.Registration{
			Name: owner, Description: "owner of a need", RunEngine: run, CLIHandler: noCLI, ConfigRoots: []string{owner},
			OptionalDependencies: []string{producer},
			ConfigNeeds:          []registry.ConfigNeed{{Path: path, Value: registry.AnyValue, Providers: []string{producer}}},
		}))
	}
	withEntry := func(tree *config.Tree, list string) {
		entry := config.NewTree()
		entry.GetOrCreateContainer(routes)
		tree.AddListEntry(list, "red", entry)
	}
	for _, tc := range []struct {
		name  string
		build func(*config.Tree)
		want  bool
	}{
		{"network instance", func(tree *config.Tree) {
			tree.GetOrCreateContainer(instances)
			withEntry(tree.GetOrCreateContainer("network"), "instance")
		}, true},
		{"routing table", func(tree *config.Tree) { withEntry(tree.GetOrCreateContainer(tables), "table") }, true},
		{"another feature", func(tree *config.Tree) { tree.GetOrCreateContainer(feature).Set("export", "all") }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree := config.NewTree()
			tc.build(tree)
			treeMap := tree.ToMap()
			plane := ConfigDataPlane(treeMap)
			writer, registered := registry.PluginForDataPlane(plane)
			require.True(t, registered, "data plane %q", plane)
			s := &Server{
				config: &ServerConfig{
					ConfigNeedHolds: config.ConfigNeedHolds(treeMap), ConfiguredPaths: config.CollectContainerPaths(tree), DataPlane: plane,
				},
				registry: plugin.NewPluginRegistry(), loadedPlugins: make(map[instancekey.Key]bool),
			}
			started, err := s.getConfigPathPlugins()
			require.NoError(t, err)
			var boot []string
			for i := range started {
				boot = append(boot, started[i].Name)
			}
			var offline []string
			for _, endpoint := range EvaluateImpliedEndpoints(tree) {
				offline = append(offline, endpoint.Name)
			}
			added := slices.Sorted(maps.Keys(treeMap))
			entries, err := s.selectReloadAutoLoadWithReasons(map[string]any{}, treeMap, added, nil, nil, true)
			require.NoError(t, err)
			for _, names := range [][]string{boot, offline, autoLoadedNames(entries)} {
				require.Contains(t, names, producer)
				require.Equal(t, tc.want, slices.Contains(names, writer), "%v", names)
			}
		})
	}
}
