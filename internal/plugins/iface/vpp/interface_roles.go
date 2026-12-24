// Design: docs/research/vpp-deployment-reference.md -- VPP interface role registry
// Related: register.go -- registers interfaceRoleUsages with vpp.RegisterInterfaceRoleProvider
// Related: bond.go -- keeps refuseIfBondMember as runtime defense-in-depth

package ifacevpp

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	interfaceRoleProviderName = "iface-vpp"
	lcpSchemaPath             = "vpp/lcp/"
	lcpEnabledLeaf            = "enabled"
	lcpAutoSubintLeaf         = "auto-subint"
	schemaBoolTrue            = "true"
	schemaBoolFalse           = "false"
)

// interfaceRoleUsages inspects candidate for VPP interface roles owned by the
// interface plugin: bridge/bond members, SPAN mirror destinations across every
// schema-discovered interface kind, and LCP-paired dummy/bond interfaces.
//
// Safe for concurrent use; does not modify candidate.
func interfaceRoleUsages(candidate *config.Tree) ([]vppcomp.InterfaceUsage, error) {
	if candidate == nil {
		return nil, nil
	}
	ifaceTree := candidate.GetContainer("interface")
	if ifaceTree == nil {
		return nil, nil
	}
	if ifaceTree.IsInactive() {
		return nil, nil
	}

	kinds, err := schemaInterfaceKinds()
	if err != nil {
		return nil, err
	}

	var usages []vppcomp.InterfaceUsage
	usages = appendMemberUsages(usages, ifaceTree, "bridge")
	usages = appendMemberUsages(usages, ifaceTree, "bond")
	usages = appendMirrorDestinationUsages(usages, ifaceTree, kinds)

	lcpUsages, err := appendLCPUsages(usages, candidate, ifaceTree)
	if err != nil {
		return nil, err
	}
	return lcpUsages, nil
}

func appendMemberUsages(usages []vppcomp.InterfaceUsage, ifaceTree *config.Tree, kind string) []vppcomp.InterfaceUsage {
	entries := ifaceTree.GetList(kind)
	if len(entries) == 0 {
		return usages
	}
	names := sortedKeys(entries)
	for _, owner := range names {
		entry := entries[owner]
		if isInterfaceEntryDisabled(entry) {
			continue
		}
		for _, port := range activeLeafListMembers(entry, "member") {
			usages = append(usages, vppcomp.InterfaceUsage{
				Interface: port,
				Role:      vppcomp.RoleMember,
				Source:    kind + " " + owner + " member " + port,
			})
		}
	}
	return usages
}

func appendMirrorDestinationUsages(usages []vppcomp.InterfaceUsage, ifaceTree *config.Tree, kinds []string) []vppcomp.InterfaceUsage {
	for _, kind := range kinds {
		entries := ifaceTree.GetList(kind)
		if len(entries) == 0 {
			continue
		}
		for _, ifaceName := range sortedKeys(entries) {
			entry := entries[ifaceName]
			if isInterfaceEntryDisabled(entry) {
				continue
			}
			units := entry.GetList("unit")
			if len(units) == 0 {
				continue
			}
			for _, unitName := range sortedKeys(units) {
				unit := units[unitName]
				if isInterfaceEntryDisabled(unit) {
					continue
				}
				mirror := unit.GetContainer("mirror")
				if mirror == nil {
					continue
				}
				if mirror.IsInactive() {
					continue
				}
				usages = appendMirrorLeafUsage(usages, mirror, "ingress", ifaceName, unitName)
				usages = appendMirrorLeafUsage(usages, mirror, "egress", ifaceName, unitName)
			}
		}
	}
	return usages
}

func appendMirrorLeafUsage(usages []vppcomp.InterfaceUsage, mirror *config.Tree, direction, ifaceName, unitName string) []vppcomp.InterfaceUsage {
	if mirror.IsLeafInactive(direction) {
		return usages
	}
	dst, ok := mirror.Get(direction)
	if !ok {
		return usages
	}
	if dst == "" {
		return usages
	}
	return append(usages, vppcomp.InterfaceUsage{
		Interface: dst,
		Role:      vppcomp.RoleMirrorDestination,
		Source:    "mirror " + direction + " from " + ifaceName + " unit " + unitName,
	})
}

func appendLCPUsages(usages []vppcomp.InterfaceUsage, candidate, ifaceTree *config.Tree) ([]vppcomp.InterfaceUsage, error) {
	dummies := activeEntryNames(ifaceTree, "dummy")
	bonds := activeEntryNames(ifaceTree, "bond")
	if len(dummies) == 0 {
		if len(bonds) == 0 {
			return usages, nil
		}
	}
	enabled, err := resolveLCPEnabled(candidate)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return usages, nil
	}
	for _, name := range dummies {
		usages = append(usages, vppcomp.InterfaceUsage{
			Interface: name,
			Role:      vppcomp.RoleLCPPaired,
			Source:    "LCP pair on dummy " + name,
		})
	}
	for _, name := range bonds {
		usages = append(usages, vppcomp.InterfaceUsage{
			Interface: name,
			Role:      vppcomp.RoleLCPPaired,
			Source:    "LCP pair on bond " + name,
		})
	}
	return usages, nil
}

func activeEntryNames(ifaceTree *config.Tree, kind string) []string {
	entries := ifaceTree.GetList(kind)
	if len(entries) == 0 {
		return nil
	}
	var names []string
	for _, name := range sortedKeys(entries) {
		if isInterfaceEntryDisabled(entries[name]) {
			continue
		}
		names = append(names, name)
	}
	return names
}

func activeLeafListMembers(entry *config.Tree, name string) []string {
	if entry.IsLeafInactive(name) {
		return nil
	}
	members := entry.GetSlice(name)
	if len(members) == 0 {
		raw, ok := entry.Get(name)
		// refuse-by-default: guards appendMemberUsages -- an absent member leaf-list means the bridge or bond declares no members
		if !ok {
			return nil
		}
		if raw == "" {
			return nil
		}
		members = strings.Fields(raw)
	}
	out := make([]string, 0, len(members))
	for _, m := range members {
		if m == "" {
			continue
		}
		out = append(out, m)
	}
	return out
}

func resolveLCPEnabled(tree *config.Tree) (bool, error) {
	return resolveLCPBool(tree, lcpEnabledLeaf)
}

// resolveLCPBool answers the boolean leaf of vpp.lcp called leaf, or its schema
// default when the tree does not hold it.
func resolveLCPBool(tree *config.Tree, leaf string) (bool, error) {
	if vppTree := tree.GetContainer(backendVPP); vppTree != nil {
		if !vppTree.IsInactive() {
			if lcpTree := vppTree.GetContainer("lcp"); lcpTree != nil {
				if !lcpTree.IsInactive() {
					if !lcpTree.IsLeafInactive(leaf) {
						if val, present := lcpTree.Get(leaf); present {
							return parseLCPBool(leaf, val)
						}
					}
				}
			}
		}
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return false, lcpSchemaError(leaf, err)
	}
	node, err := schema.Lookup(lcpSchemaPath + leaf)
	if err != nil {
		return false, lcpSchemaError(leaf, err)
	}
	declared, ok := node.(*config.LeafNode)
	if !ok {
		return false, lcpSchemaError(leaf, fmt.Errorf("%s%s is not a leaf", lcpSchemaPath, leaf))
	}
	return parseLCPBool(leaf, declared.Default)
}

func parseLCPBool(leaf, value string) (bool, error) {
	switch value {
	case schemaBoolTrue:
		return true, nil
	case schemaBoolFalse:
		return false, nil
	default:
		return false, lcpSchemaError(leaf, fmt.Errorf("%s%s has invalid boolean value %q", lcpSchemaPath, leaf, value))
	}
}

func lcpSchemaError(leaf string, cause error) error {
	return opererr.Wrap(cause,
		"VPP LCP "+leaf+" state could not be checked",
		"The candidate tree and compiled VPP schema must declare whether vpp lcp "+leaf+" is true or false.",
		"ze doctor",
	)
}

func schemaInterfaceKinds() ([]string, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, opererr.Wrap(err,
			"interface kinds could not be read: YANG schema unavailable",
			"The compiled interface schema is required to discover mirror sources across all interface kinds.",
			"ze doctor",
		)
	}
	node, err := schema.Lookup("interface")
	if err != nil {
		return nil, opererr.Wrap(err,
			"interface kinds could not be read: interface schema missing",
			"The compiled interface schema is required to discover mirror sources across all interface kinds.",
			"ze doctor",
		)
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		return nil, opererr.New(
			"interface kinds could not be read: interface schema node is not a container",
			"The compiled interface schema is invalid, so mirror sources cannot be discovered.",
			"ze doctor",
		)
	}
	children := container.Children()
	kinds := make([]string, 0, len(children))
	for _, child := range children {
		if container.Get(child).Kind() == config.NodeList {
			kinds = append(kinds, child)
		}
	}
	slices.Sort(kinds)
	return kinds, nil
}

func isInterfaceEntryDisabled(entry *config.Tree) bool {
	if entry == nil {
		return true
	}
	if entry.IsInactive() {
		return true
	}
	if entry.IsLeafInactive("disable") {
		return false
	}
	v, ok := entry.Get("disable")
	return ok && v == schemaBoolTrue
}

func sortedKeys(m map[string]*config.Tree) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
