// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP firewall interface role provider
// Related: register.go -- registers interfaceRoleUsages with vpp.RegisterInterfaceRoleProvider

package firewallvpp

import (
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	interfaceRoleProviderName = "firewall-vpp"
	backendVPP                = "vpp"
	backendKernel             = "kernel"
	firewallBackendSchemaPath = "firewall/backend"
)

// interfaceRoleUsages inspects candidate for per-interface VPP firewall
// bindings when firewall/backend resolves to vpp. Today VPP firewall binds
// filter ACLs and NAT44 globally and rejects per-interface matches in Verify,
// so global chains intentionally emit zero interface usages.
//
// Safe for concurrent use; does not modify candidate.
func interfaceRoleUsages(candidate *config.Tree) ([]vppcomp.InterfaceUsage, error) {
	if candidate == nil {
		return nil, nil
	}
	fwTree := candidate.GetContainer("firewall")
	if fwTree == nil {
		return nil, nil
	}
	if fwTree.IsInactive() {
		return nil, nil
	}
	backend, err := resolveFirewallBackend(fwTree)
	if err != nil {
		return nil, err
	}
	if backend == "" {
		return nil, nil
	}
	if backend == backendKernel {
		return nil, nil
	}
	if backend != backendVPP {
		return nil, nil
	}
	// Global VPP filter ACL and NAT44 chains apply across live interfaces and
	// per-interface matches are rejected by Verify; emit no false positives.
	return nil, nil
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
