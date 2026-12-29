// Design: docs/architecture/config/syntax.md -- single walk over top-level and per-instance BGP blocks
// Related: loader_redistribute.go -- redistributeBlocks shares the same instance-block walk
// Related: validate_mandatory_bgp.go -- BGP mandatory checks over every block
// Related: bgp_peer_in_range.go -- peer-in-dynamic-range check over every block
// Related: bgp_neighbor_sources.go -- BGP neighbor source extraction by instance

package config

import (
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// bgpBlockRoot is the container name of a BGP configuration block, both at the
// top level (`bgp`) and inside `network { instance <name> { bgp { ... } } }`.
const bgpBlockRoot = string(ConfigTypeBGP)

// instanceConfigBlock is one top-level or per-instance container block paired
// with its network-instance metadata. Both BGPBlocks and redistributeBlocks
// derive from this single walk so ordering, table parsing, interface lists,
// and operator path formatting cannot drift.
type instanceConfigBlock struct {
	instance     string
	tableID      uint32
	memberIfaces []string
	block        *Tree
	scope        *Tree
	operatorPath string
}

// instanceConfigBlocks returns the top-level container named blockName first
// (if present), followed by each named network instance that holds blockName,
// sorted by instance name. The table leaf of each instance is parsed as uint32
// without validating its range (0 when absent or unparseable).
func instanceConfigBlocks(tree *Tree, blockName string) []instanceConfigBlock {
	if tree == nil {
		return nil
	}
	var blocks []instanceConfigBlock
	if block := tree.GetContainer(blockName); block != nil {
		blocks = append(blocks, instanceConfigBlock{
			tableID:      networkinstance.DefaultTableID,
			block:        block,
			scope:        tree,
			operatorPath: blockName,
		})
	}
	network := tree.GetContainer(networkinstance.ConfigRoot)
	if network == nil {
		return blocks
	}
	instances := network.GetList(networkinstance.InstanceListKey)
	names := make([]string, 0, len(instances))
	for name := range instances {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		scope := instances[name]
		if scope == nil {
			continue
		}
		block := scope.GetContainer(blockName)
		if block == nil {
			continue
		}
		var tableID uint32
		if text, held := scope.Get(networkinstance.TableLeaf); held {
			if id, err := strconv.ParseUint(text, 10, 32); err == nil {
				tableID = uint32(id)
			}
		}
		members := scope.GetMultiValues(networkinstance.InterfaceLeaf)
		if len(members) == 0 {
			if single, ok := scope.Get(networkinstance.InterfaceLeaf); ok && single != "" {
				members = []string{single}
			}
		}
		blocks = append(blocks, instanceConfigBlock{
			instance:     name,
			tableID:      tableID,
			memberIfaces: members,
			block:        block,
			scope:        scope,
			operatorPath: instanceBlockOperatorPath(name, blockName),
		})
	}
	return blocks
}

// instanceBlockOperatorPath formats the operator-facing config path prefix for
// blockName inside network instance name ("<blockName>" when name is empty, or
// "network instance <quoted-name> <blockName>").
func instanceBlockOperatorPath(instance, blockName string) string {
	if instance == "" {
		return blockName
	}
	var tb textbuf.Buffer
	return tb.Str(networkinstance.ConfigRoot).Byte(' ').
		Str(networkinstance.InstanceListKey).Byte(' ').
		Str(configtext.QuoteCommandWord(instance)).Byte(' ').
		Str(blockName).String()
}

// BGPBlock is one `bgp` configuration block in a parsed tree: either the
// top-level `bgp` container (Instance == "", TableID == DefaultTableID) or a
// named network instance's `network { instance <name> { bgp { ... } } }` block.
type BGPBlock struct {
	// Instance is the network instance name, or empty for the top-level default block.
	Instance string
	// TableID is the kernel routing table for this block (254 for default, or
	// the instance's configured `table` leaf; 0 when absent or unparseable).
	TableID uint32
	// MemberIfaces lists the interfaces assigned to this network instance
	// (empty for the default instance).
	MemberIfaces []string
	// Tree is the `bgp` container tree itself.
	Tree *Tree
	// Scope is the enclosing scope tree (`tree` for top-level `bgp`, or the
	// instance entry tree for a named instance).
	Scope *Tree
	// OperatorPath is the operator-facing config path prefix: "bgp" for default,
	// or "network instance <name> bgp" for a named instance.
	OperatorPath string
}

// PathPrefix returns the path segments for this BGP block: []string{"bgp"} for
// the default instance, or []string{"network", "instance", b.Instance, "bgp"}
// for a named instance.
func (b BGPBlock) PathPrefix() []string {
	return BGPPathPrefix(b.Instance)
}

// BGPOperatorPath returns "bgp" for the default instance (empty name) or
// "network instance <name> bgp" for a named instance.
func BGPOperatorPath(instance string) string {
	return instanceBlockOperatorPath(instance, bgpBlockRoot)
}

// BGPPathPrefix returns []string{"bgp"} for the default instance (empty name)
// or []string{"network", "instance", instance, "bgp"} for a named instance.
func BGPPathPrefix(instance string) []string {
	if instance == "" {
		return []string{bgpBlockRoot}
	}
	return []string{networkinstance.ConfigRoot, networkinstance.InstanceListKey, instance, bgpBlockRoot}
}

// BGPBlocks returns every `bgp` block in tree: the top-level `bgp` block first
// (if present), followed by each named network instance's `bgp` block sorted
// by instance name.
func BGPBlocks(tree *Tree) []BGPBlock {
	raw := instanceConfigBlocks(tree, bgpBlockRoot)
	if len(raw) == 0 {
		return nil
	}
	blocks := make([]BGPBlock, len(raw))
	for i := range raw {
		blocks[i] = BGPBlock{
			Instance:     raw[i].instance,
			TableID:      raw[i].tableID,
			MemberIfaces: raw[i].memberIfaces,
			Tree:         raw[i].block,
			Scope:        raw[i].scope,
			OperatorPath: raw[i].operatorPath,
		}
	}
	return blocks
}

// WalkBGPBlocks visits every `bgp` block in tree in BGPBlocks order, stopping
// at the first non-nil error returned by fn.
func WalkBGPBlocks(tree *Tree, fn func(BGPBlock) error) error {
	for _, block := range BGPBlocks(tree) {
		if err := fn(block); err != nil {
			return err
		}
	}
	return nil
}

// BGPPeerRequired answers the path of each setting a BGP peer cannot do without, after
// its group and the bgp level gave theirs (ze:required on the peer list), below the peer.
// It answers false for a schema that holds no list of BGP peers.
func BGPPeerRequired(schema *Schema) (paths [][]string, found bool) {
	bgp, ok := schema.Get(bgpBlockRoot).(*ContainerNode)
	if !ok {
		return nil, false
	}
	peers, ok := bgp.Get("peer").(*ListNode)
	if !ok {
		return nil, false
	}
	return peers.Required, true
}

// HasAnyBGPBlock reports whether tree contains a top-level `bgp` block or any
// named network instance `bgp` block.
func HasAnyBGPBlock(tree *Tree) bool {
	return len(BGPBlocks(tree)) > 0
}
