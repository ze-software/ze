// Design: docs/research/vpp-deployment-reference.md -- VPP VRRP interface role provider
// Related: register.go -- registers interfaceRoleUsages with vpp.RegisterInterfaceRoleProvider
// Related: register_startup.go -- shares activeVRRPUnits and resolveInterfaceBackend

package vrrpvpp

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/vrrp"
)

const (
	interfaceRoleProviderName = "vrrp-vpp"
	interfaceBackendPath      = "interface/backend"
	schemaBoolTrue            = "true"
	doctorFixCmd              = "ze doctor"
)

// interfaceRoleUsages inspects candidate for active VRRP groups under
// `interface backend vpp` and reports vpp.RoleFeature for every hosting unit
// interface (`<iface>` when untagged, `<iface>.<vlan-id>` when tagged),
// deduplicated and sorted.
//
// Safe for concurrent use; does not modify candidate.
func interfaceRoleUsages(candidate *config.Tree) ([]vppcomp.InterfaceUsage, error) {
	if candidate == nil {
		return nil, nil
	}
	ifaceTree := candidate.GetContainer(interfaceRoot)
	if ifaceTree == nil {
		return nil, nil
	}
	if ifaceTree.IsInactive() {
		return nil, nil
	}
	backend, err := resolveInterfaceBackend(ifaceTree)
	if err != nil {
		return nil, err
	}
	if backend != vrrp.BackendVPP {
		return nil, nil
	}
	units, err := activeVRRPUnits(ifaceTree)
	if err != nil {
		return nil, err
	}
	if len(units) == 0 {
		return nil, nil
	}
	usages := make([]vppcomp.InterfaceUsage, 0, len(units))
	for _, target := range units {
		usages = append(usages, vppcomp.InterfaceUsage{
			Interface: target,
			Role:      vppcomp.RoleFeature,
			Source:    "vrrp on " + target,
		})
	}
	return usages, nil
}

// activeVRRPUnits returns the sorted, deduplicated interface targets
// (`<iface>` or `<iface>.<vlan-id>`) hosting at least one active VRRP group
// under ifaceTree. Interface kinds are discovered from the compiled YANG
// schema rather than hardcoded.
func activeVRRPUnits(ifaceTree *config.Tree) ([]string, error) {
	kinds, err := schemaInterfaceKinds()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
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
				if !unitHasActiveVRRPGroup(unit) {
					continue
				}
				seen[unitTargetName(ifaceName, unit)] = struct{}{}
			}
		}
	}
	if len(seen) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(seen))
	for target := range seen {
		out = append(out, target)
	}
	slices.Sort(out)
	return out, nil
}

func unitHasActiveVRRPGroup(unit *config.Tree) bool {
	for _, family := range []string{vrrp.FamilyIPv4, vrrp.FamilyIPv6} {
		famTree := unit.GetContainer(family)
		if famTree == nil {
			continue
		}
		if famTree.IsInactive() {
			continue
		}
		vrrpTree := famTree.GetContainer("vrrp")
		if vrrpTree == nil {
			continue
		}
		if vrrpTree.IsInactive() {
			continue
		}
		for _, group := range vrrpTree.GetList("group") {
			if group == nil {
				continue
			}
			if !group.IsInactive() {
				return true
			}
		}
	}
	return false
}

func unitTargetName(ifaceName string, unit *config.Tree) string {
	if unit.IsLeafInactive("vlan-id") {
		return ifaceName
	}
	vlanID, ok := unit.Get("vlan-id")
	if !ok {
		return ifaceName
	}
	if vlanID == "" {
		return ifaceName
	}
	return ifaceName + "." + vlanID
}

func resolveInterfaceBackend(ifaceTree *config.Tree) (string, error) {
	if !ifaceTree.IsLeafInactive("backend") {
		if val, ok := ifaceTree.Get("backend"); ok {
			if val != "" {
				return val, nil
			}
		}
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return "", interfaceBackendSchemaError(err)
	}
	node, err := schema.Lookup(interfaceBackendPath)
	if err != nil {
		return "", interfaceBackendSchemaError(err)
	}
	leaf, ok := node.(*config.LeafNode)
	if !ok {
		return "", interfaceBackendSchemaError(fmt.Errorf("%s is not a leaf", interfaceBackendPath))
	}
	if leaf.Default == "" {
		return "", interfaceBackendSchemaError(fmt.Errorf("%s declares no default", interfaceBackendPath))
	}
	return leaf.Default, nil
}

func interfaceBackendSchemaError(cause error) error {
	return opererr.Wrap(cause,
		"interface backend could not be checked for VRRP",
		"The candidate tree and compiled interface schema must declare interface/backend.",
		doctorFixCmd,
	)
}

func schemaInterfaceKinds() ([]string, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, opererr.Wrap(err,
			"VPP VRRP interface kinds could not be read: YANG schema unavailable",
			"The compiled interface schema is required to discover VRRP-hosting interface kinds.",
			doctorFixCmd,
		)
	}
	node, err := schema.Lookup(interfaceRoot)
	if err != nil {
		return nil, opererr.Wrap(err,
			"VPP VRRP interface kinds could not be read: interface schema missing",
			"The compiled interface schema is required to discover VRRP-hosting interface kinds.",
			doctorFixCmd,
		)
	}
	container, ok := node.(*config.ContainerNode)
	if !ok {
		return nil, opererr.New(
			"VPP VRRP interface kinds could not be read: interface schema node is not a container",
			"The compiled interface schema is invalid, so VRRP-hosting interface kinds cannot be discovered.",
			doctorFixCmd,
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
	val, ok := entry.Get("disable")
	if !ok {
		return false
	}
	return val == schemaBoolTrue
}

func sortedKeys(m map[string]*config.Tree) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
