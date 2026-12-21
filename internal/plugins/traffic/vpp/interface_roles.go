// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- VPP traffic-control interface role provider
// Related: register.go -- registers interfaceRoleUsages with vpp.RegisterInterfaceRoleProvider

package trafficvpp

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	interfaceRoleProviderName = "traffic-vpp"
	backendVPP                = "vpp"
	backendKernel             = "kernel"
	trafficBackendSchemaPath  = "traffic/control/backend"
)

// interfaceRoleUsages inspects candidate for active traffic/control/interface
// entries when traffic/control/backend resolves to vpp.
//
// Safe for concurrent use; does not modify candidate.
func interfaceRoleUsages(candidate *config.Tree) ([]vppcomp.InterfaceUsage, error) {
	if candidate == nil {
		return nil, nil
	}
	trafficTree := candidate.GetContainer("traffic")
	if trafficTree == nil {
		return nil, nil
	}
	if trafficTree.IsInactive() {
		return nil, nil
	}
	controlTree := trafficTree.GetContainer("control")
	if controlTree == nil {
		return nil, nil
	}
	if controlTree.IsInactive() {
		return nil, nil
	}
	interfaces := controlTree.GetList("interface")
	if len(interfaces) == 0 {
		return nil, nil
	}
	backend, err := resolveTrafficControlBackend(controlTree)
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

	names := make([]string, 0, len(interfaces))
	for name := range interfaces {
		names = append(names, name)
	}
	slices.Sort(names)

	usages := make([]vppcomp.InterfaceUsage, 0, len(names))
	for _, name := range names {
		entry := interfaces[name]
		if entry == nil {
			continue
		}
		if entry.IsInactive() {
			continue
		}
		usages = append(usages, vppcomp.InterfaceUsage{
			Interface: name,
			Role:      vppcomp.RoleFeature,
			Source:    "traffic control interface " + name,
		})
	}
	return usages, nil
}

func resolveTrafficControlBackend(controlTree *config.Tree) (string, error) {
	if !controlTree.IsLeafInactive("backend") {
		if val, ok := controlTree.Get("backend"); ok {
			if val != "" {
				return val, nil
			}
		}
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return "", trafficBackendSchemaError(err)
	}
	node, err := schema.Lookup(trafficBackendSchemaPath)
	if err != nil {
		return "", trafficBackendSchemaError(err)
	}
	leaf, ok := node.(*config.LeafNode)
	if !ok {
		return "", trafficBackendSchemaError(fmt.Errorf("%s is not a leaf", trafficBackendSchemaPath))
	}
	return leaf.Default, nil
}

func trafficBackendSchemaError(cause error) error {
	return opererr.Wrap(cause,
		"traffic control backend could not be checked",
		"The candidate tree and compiled traffic-control schema must declare traffic/control/backend.",
		"ze doctor",
	)
}
