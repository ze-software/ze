// Design: docs/architecture/plugin/plugin-system.md -- a declared config path that crosses the list of network instances
// Related: plugin_verify.go -- BuildReloadSections and BuildEndpointDiffs, which make one section for each entry
// Related: ../plugin/server/reload_compensation.go -- reloadConfigSections, which asks which entries changed

package config

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// wildcardRoot is the declared root that means every root. It is no path, so
// its "*" crosses no list.
const wildcardRoot = "*"

// instanceRootDepth is the number of segments of "network/instance/*", which
// stand before the block a declared path names inside an instance.
const instanceRootDepth = 3

// RootEntry is one place that a declared config root names in a pair of
// configurations. A root that crosses no list names one place, itself. A root
// such as "network/instance/*/static" names one place for each instance that
// has the block in either configuration.
type RootEntry struct {
	// Root is the path as the plugin declared it.
	Root string
	// Path is Root with the key of the list entry in place of "*". It is a path
	// of the tree, so it compares with the keys of a ConfigDiff.
	Path string
	// NetworkInstance, Table and Interfaces describe the instance that has the
	// block, as the candidate configures it, or as the previous configuration
	// did when the candidate has no such instance. They are empty for a root
	// that crosses no list.
	NetworkInstance string
	Table           uint32
	Interfaces      []string
	// InPrevious and InCandidate say which configuration has the subtree.
	InPrevious  bool
	InCandidate bool
	// PlacementChanged reports that both configurations have the block, and
	// that the table, the interfaces or the storage key of its instance differ.
	// The block then needs a new delivery although no value in it changed.
	PlacementChanged bool
}

// Key answers the identity of the section that carries this entry.
func (e *RootEntry) Key() rpc.SectionKey {
	return rpc.SectionKey{Root: e.Root, NetworkInstance: e.NetworkInstance}
}

// Resolve answers the references of this place, resolved against visible, a tree
// from PluginConfigMap. The plan answers for every instance at once, so a place
// in an instance gives it a tree in which that instance is the only one. It
// answers "" when plan is nil or has no contract for the root.
func (e *RootEntry) Resolve(plan *yang.ProjectionPlan, visible map[string]any) (string, error) {
	if plan == nil {
		return "", nil
	}
	view, err := e.instanceView(visible)
	if err != nil {
		return "", err
	}
	return plan.Project(e.Root, view)
}

// instanceView answers visible with the instance of e alone in the list of
// instances, or visible itself for a place in the default instance. visible is
// not changed.
func (e *RootEntry) instanceView(visible map[string]any) (map[string]any, error) {
	if e.NetworkInstance == "" {
		return visible, nil
	}
	network, held := visible[networkinstance.ConfigRoot].(map[string]any)
	// refuse-by-default: guards Resolve -- a tree with no network section has no block of an instance, so nothing in it is left to resolve
	if !held {
		return visible, nil
	}
	alone := make(map[string]any, 1)
	for _, entry := range configvalue.ListEntries(network[networkinstance.InstanceListKey]) {
		name, err := configvalue.EntryKey(entry.Key, entry.Fields)
		if err != nil {
			return nil, err
		}
		if name == e.NetworkInstance {
			alone[entry.Key] = entry.Fields
		}
	}
	network = maps.Clone(network)
	network[networkinstance.InstanceListKey] = alone
	// The order names entries that the view does not have.
	delete(network, configorder.OrderKey(networkinstance.InstanceListKey))
	view := maps.Clone(visible)
	view[networkinstance.ConfigRoot] = network
	return view, nil
}

// DeclaredRootPaths lists the paths at which tree has the container that root
// declares: one for each instance that has the block when root crosses the list
// of instances, and root itself or nothing for any other root. An empty answer
// means that tree has nothing for a plugin that owns root.
func DeclaredRootPaths(tree map[string]any, root string) []string {
	segments := rootSegments(root)
	if !crossesList(root) {
		var paths []string
		if _, held := subtreeAt(tree, segments).(map[string]any); held {
			paths = append(paths, root)
		}
		return paths
	}
	settings := heldSettings(tree, registry.ConfigNeed{Path: segments, Value: registry.AnyValue})
	paths := make([]string, len(settings))
	for i := range settings {
		paths[i] = strings.Join(settings[i], PathSep)
	}
	return paths
}

// DeclaredRootEntries lists the places that roots name in two configurations,
// in the order of roots, and by instance name for one root. previous is nil
// when there is no earlier configuration. A root that crosses no list always
// has its one entry, also when neither configuration has it. A block that only
// the previous configuration has keeps its entry, because the plugin is owed
// the news that it is gone.
//
// Every reader of a declared root MUST use this answer: a comparison of the
// declared text with a path of the tree never matches a root that crosses a
// list. It refuses a root that crosses another list than the one of the network
// instances, because a section has no field that names such an entry. Neither
// map is changed.
func DeclaredRootEntries(previous, candidate map[string]any, roots []string) ([]RootEntry, error) {
	return visibleRootEntries(PluginConfigMap(previous), PluginConfigMap(candidate), roots)
}

// visibleRootEntries is DeclaredRootEntries over two trees that PluginConfigMap
// already restricted to what a plugin may see.
func visibleRootEntries(before, active map[string]any, roots []string) ([]RootEntry, error) {
	entries := make([]RootEntry, 0, len(roots))
	var old, current map[string]instanceBlocks
	read := false
	for _, root := range roots {
		segments := rootSegments(root)
		if !crossesList(root) {
			entries = append(entries, RootEntry{
				Root: root, Path: root,
				InPrevious:  holdsSubtree(before, root, segments),
				InCandidate: holdsSubtree(active, root, segments),
			})
			continue
		}
		if err := checkInstanceRoot(root, segments); err != nil {
			return nil, err
		}
		if !read {
			var err error
			if old, err = readInstanceBlocks(before); err != nil {
				return nil, err
			}
			if current, err = readInstanceBlocks(active); err != nil {
				return nil, err
			}
			read = true
		}
		entries = append(entries, instanceEntries(root, segments[instanceRootDepth:], old, current)...)
	}
	return entries, nil
}

// rootSegments splits a declared root as extractVisibleSubtree does.
func rootSegments(root string) []string {
	return strings.FieldsFunc(root, func(r rune) bool { return r == '/' })
}

func holdsSubtree(tree map[string]any, root string, segments []string) bool {
	if root == wildcardRoot {
		return tree != nil
	}
	return subtreeAt(tree, segments) != nil
}

// subtreeAt answers the value at segments, or nil when the tree has none. An
// absent block and a null one are the same thing to a plugin.
func subtreeAt(tree map[string]any, segments []string) any {
	var current any = tree
	for _, segment := range segments {
		node, isNode := current.(map[string]any)
		// refuse-by-default: guards visibleRootEntries -- a leaf in place of a container holds no block below it
		if !isNode {
			return nil
		}
		current = node[segment]
	}
	return current
}

// checkInstanceRoot refuses a root whose "*" stands for anything but one
// network instance, and one that names no block of it.
func checkInstanceRoot(root string, segments []string) error {
	const fix = "declare network/instance/*/<block>, with the name of the block the plugin owns"
	instances := []string{networkinstance.ConfigRoot, networkinstance.InstanceListKey, registry.AnyEntry}
	if slices.Equal(segments, instances) {
		return opererr.New("configuration path "+strconv.Quote(root)+" names no block of a network instance",
			"a plugin receives the block it owns in each instance, and never the blocks of other features", fix)
	}
	unnamed := opererr.New("configuration path "+strconv.Quote(root)+" crosses a list whose entries ze cannot name in a section",
		"a section names its network instance and no other list entry, so the plugin could not tell two entries apart", fix)
	if len(segments) <= instanceRootDepth {
		return unnamed
	}
	if !slices.Equal(segments[:instanceRootDepth], instances) {
		return unnamed
	}
	if slices.Contains(segments[instanceRootDepth:], registry.AnyEntry) {
		return unnamed
	}
	return nil
}

// instanceBlocks is one entry of the instance list: the key that the tree
// stores it under, what the operator set for the instance, and its subtree.
type instanceBlocks struct {
	storageKey string
	instance   networkinstance.Instance
	fields     map[string]any
}

// readInstanceBlocks reads the instance list of a tree, by instance name. It
// refuses what networkinstance.ParseMap refuses, so a section never carries a
// table that the operator did not set.
func readInstanceBlocks(tree map[string]any) (map[string]instanceBlocks, error) {
	instances, err := networkinstance.ParseMap(tree)
	if err != nil {
		return nil, err
	}
	named := instances.Named()
	byName := make(map[string]instanceBlocks, len(named))
	for i := range named {
		byName[named[i].Name] = instanceBlocks{instance: named[i]}
	}
	list := subtreeAt(tree, []string{networkinstance.ConfigRoot, networkinstance.InstanceListKey})
	for _, entry := range configvalue.ListEntries(list) {
		name, err := configvalue.EntryKey(entry.Key, entry.Fields)
		if err != nil {
			return nil, err
		}
		blocks := byName[name]
		blocks.storageKey = entry.Key
		blocks.fields = entry.Fields
		byName[name] = blocks
	}
	return byName, nil
}

// instanceEntries lists the instances that have the block in old or in current,
// sorted by name.
func instanceEntries(root string, block []string, old, current map[string]instanceBlocks) []RootEntry {
	names := slices.AppendSeq(slices.Collect(maps.Keys(old)), maps.Keys(current))
	slices.Sort(names)
	var entries []RootEntry
	for _, name := range slices.Compact(names) {
		before, configured := old[name]
		after, remains := current[name]
		inPrevious := configured && subtreeAt(before.fields, block) != nil
		inCandidate := remains && subtreeAt(after.fields, block) != nil
		if !inPrevious && !inCandidate {
			continue
		}
		holder := after
		if !remains {
			holder = before
		}
		moved := false
		if inPrevious && inCandidate {
			moved = before.storageKey != after.storageKey ||
				before.instance.TableID != after.instance.TableID ||
				!slices.Equal(before.instance.Interfaces, after.instance.Interfaces)
		}
		path := append([]string{networkinstance.ConfigRoot, networkinstance.InstanceListKey, holder.storageKey}, block...)
		entries = append(entries, RootEntry{
			Root: root, Path: strings.Join(path, PathSep),
			NetworkInstance: name, Table: holder.instance.TableID, Interfaces: holder.instance.Interfaces,
			InPrevious: inPrevious, InCandidate: inCandidate, PlacementChanged: moved,
		})
	}
	return entries
}
