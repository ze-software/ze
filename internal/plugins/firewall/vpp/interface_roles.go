// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP firewall interface role provider
// Related: register.go -- registers interfaceRoleUsages with vpp.RegisterInterfaceRoleProvider
// Related: nat_plan.go -- shared NAT planner used by verifier, tree check, role provider, and apply
// Related: tree_check.go -- shares planNATFromTree

package firewallvpp

import (
	"encoding/json"
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
)

const (
	interfaceRoleProviderName = "firewall-vpp"
	backendVPP                = "vpp"
	firewallBackendSchemaPath = "firewall/backend"
)

// interfaceRoleUsages inspects candidate for per-interface VPP firewall
// bindings when firewall/backend resolves to vpp. Filter ACLs bind globally
// across live interfaces and emit no usages. When NAT44-ED is active on one
// outside interface, interfaceRoleUsages emits one RoleFeature usage naming
// the source NAT term so VPP interface role validation refuses bond/bridge
// conflicts and deletions while NAT references that interface.
//
// Safe for concurrent use; does not modify candidate.
func interfaceRoleUsages(candidate *config.Tree) ([]vppcomp.InterfaceUsage, error) {
	plan, err := planNATFromTree(candidate)
	if err != nil {
		return nil, err
	}
	if !plan.Active {
		return nil, nil
	}
	if plan.OutsideInterface == "" {
		return nil, nil
	}
	return []vppcomp.InterfaceUsage{{
		Interface: plan.OutsideInterface,
		Role:      vppcomp.RoleFeature,
		Source:    "firewall NAT " + plan.OutsideTermLocation,
	}}, nil
}

// planNATFromTree parses the firewall tables from candidate when
// firewall/backend resolves to vpp and runs the shared NAT planner.
//
// Safe for concurrent use; does not modify candidate.
func planNATFromTree(candidate *config.Tree) (natPlan, error) {
	if candidate == nil {
		return natPlan{}, nil
	}
	fwTree := candidate.GetContainer("firewall")
	if fwTree == nil {
		return natPlan{}, nil
	}
	if fwTree.IsInactive() {
		return natPlan{}, nil
	}
	backend, err := resolveFirewallBackend(fwTree)
	if err != nil {
		return natPlan{}, err
	}
	if backend != backendVPP {
		return natPlan{}, nil
	}
	if len(fwTree.GetList("table")) == 0 {
		return natPlan{}, nil
	}
	raw, err := json.Marshal(map[string]any{"firewall": fwTree.ToPluginMap()})
	if err != nil {
		return natPlan{}, opererr.Wrap(err,
			"VPP firewall configuration could not be inspected",
			"The candidate firewall configuration tree could not be serialized for NAT planning.",
			"ze doctor",
		)
	}
	var policyMap map[string]any
	if policyTree := candidate.GetContainer("policy"); policyTree != nil && !policyTree.IsInactive() {
		policyMap = policyTree.ToPluginMap()
	}
	tables, err := firewall.ParseFirewallConfig(string(raw), policygroup.FromSection(policyMap))
	// refuse-by-default: guards interfaceRoleUsages -- firewall.VerifyConfig reports firewall syntax errors directly
	if err != nil {
		return natPlan{}, nil //nolint:nilerr // firewall.VerifyConfig reports firewall syntax errors directly
	}
	plan, _ := planNAT(tables)
	return plan, nil
}

func resolveFirewallBackend(fwTree *config.Tree) (string, error) {
	if !fwTree.IsLeafInactive("backend") {
		if val, ok := fwTree.Get("backend"); ok {
			if val != "" {
				return val, nil
			}
		}
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return "", firewallBackendSchemaError(err)
	}
	node, err := schema.Lookup(firewallBackendSchemaPath)
	if err != nil {
		return "", firewallBackendSchemaError(err)
	}
	leaf, ok := node.(*config.LeafNode)
	if !ok {
		return "", firewallBackendSchemaError(fmt.Errorf("%s is not a leaf", firewallBackendSchemaPath))
	}
	return leaf.Default, nil
}

func firewallBackendSchemaError(cause error) error {
	return opererr.Wrap(cause,
		"firewall backend could not be checked",
		"The candidate tree and compiled firewall schema must declare firewall/backend.",
		"ze doctor",
	)
}
