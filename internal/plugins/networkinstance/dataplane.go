// Design: docs/architecture/plugin/plugin-system.md -- the data plane a feature declares it needs
// Related: register.go -- registers networkInstanceDataPlane

package networkinstance

import (
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// instanceConfigPath is the config subtree that holds the named instances.
const instanceConfigPath = ni.ConfigRoot + "/" + ni.InstanceListKey

// networkInstanceDataPlane declares that a named instance needs the kernel or
// vpp data plane. The subtree it would disable at a start holds the boot
// (register.go, BootHoldRoots), so a start is refused: without the instance its
// interfaces would forward in the default one.
func networkInstanceDataPlane() registry.DataPlaneFeature {
	return registry.DataPlaneFeature{
		ConfigPath:   instanceConfigPath,
		Why:          "network instances need the kernel or vpp data plane",
		Planes:       []string{"kernel", "vpp"},
		InUseKind:    registry.DataPlaneInUsePredicate,
		InUse:        namedInstanceInUse,
		DisablePaths: []string{instanceConfigPath},
	}
}

// namedInstanceInUse reports whether tree declares a named instance, and names
// the first one. A `network` block with no instance needs no data plane. tree
// is in Tree.ToPluginMap form.
func namedInstanceInUse(tree map[string]any) registry.DataPlaneFeatureUse {
	network, _ := tree[ni.ConfigRoot].(map[string]any) // no network block declares no named instance
	entries := configvalue.ListEntries(network[ni.InstanceListKey])
	// refuse-by-default: guards networkInstanceDataPlane -- no named instance is the one case that runs on every data plane.
	if len(entries) == 0 {
		return registry.DataPlaneFeatureUse{}
	}
	path := ni.ConfigRoot + " " + ni.InstanceListKey + " " + entries[0].Key
	return registry.DataPlaneFeatureUse{
		InUse:      true,
		ConfigPath: path,
		SecondFix:  "delete " + path,
	}
}
