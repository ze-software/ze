// Design: docs/guide/vpp.md -- VPP LACP plugin validation across interface and vpp config roots
// Related: register_lacp_validator.go -- registers verifyLACPPluginTree as an original-tree validator
// Related: doctor.go -- checkVPPLACPPlugin shares checkLACPPluginTree for ze doctor

package ifacevpp

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	lacpTreeValidatorName  = "iface-vpp-lacp-plugin"
	fixEnableVPPLACPPlugin = "set vpp plugins lacp true" //nolint:gosec // operator CLI fix command, not a credential

	bondNodeName = "bond"
	lacpNodeName = "lacp"
	mode8023AD   = "802.3ad"
)

// verifyLACPPluginTree refuses a candidate configuration that defines one or
// more 802.3ad bond interfaces under interface backend vpp while
// vpp.plugins.lacp is not true. Static bond modes do not require lacp_plugin.so.
func verifyLACPPluginTree(tree *config.Tree) error {
	bonds, err := checkLACPPluginTree(tree)
	if err != nil {
		return err
	}
	if len(bonds) == 0 {
		return nil
	}
	return opererr.New(
		lacpPluginMissingProblem(bonds),
		"VPP leaves lacp_plugin.so disabled unless vpp plugins lacp is true, so 802.3ad bonds cannot be programmed under interface backend vpp",
		fixEnableVPPLACPPlugin,
	)
}

// checkLACPPluginTree inspects the whole candidate tree and returns the sorted
// names of active 802.3ad bond interfaces when interface backend resolves to
// vpp and vpp.plugins.lacp is not true.
//
// Safe for concurrent use; does not modify tree.
func checkLACPPluginTree(tree *config.Tree) ([]string, error) {
	// refuse-by-default: guards verifyLACPPluginTree -- a nil tree carries no configuration to check
	if tree == nil {
		return nil, nil
	}
	ifaceTree := tree.GetContainer("interface")
	// refuse-by-default: guards verifyLACPPluginTree -- no interface container means no bond interface
	if ifaceTree == nil {
		return nil, nil
	}
	// refuse-by-default: guards verifyLACPPluginTree -- an inactive interface container configures no bond interface
	if ifaceTree.IsInactive() {
		return nil, nil
	}
	bonds := activeLACPBonds(ifaceTree)
	if len(bonds) == 0 {
		return nil, nil
	}
	backend, err := resolveInterfaceBackend(ifaceTree)
	if err != nil {
		return nil, err
	}
	if backend != backendVPP {
		return nil, nil
	}
	if lacpPluginEnabled(tree) {
		return nil, nil
	}
	return bonds, nil
}

// activeLACPBonds returns the sorted names of active interface bond entries
// whose mode is 802.3ad (either explicit or via YANG default when omitted).
func activeLACPBonds(ifaceTree *config.Tree) []string {
	bondMap := ifaceTree.GetList(bondNodeName)
	if len(bondMap) == 0 {
		return nil
	}
	names := make([]string, 0, len(bondMap))
	for name, entry := range bondMap {
		if entry == nil {
			continue
		}
		if entry.IsInactive() {
			continue
		}
		mode, hasMode := entry.Get("mode")
		if hasMode && !entry.IsLeafInactive("mode") && mode != "" && mode != mode8023AD {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func lacpPluginEnabled(tree *config.Tree) bool {
	vppTree := tree.GetContainer(backendVPP)
	if vppTree == nil {
		return false
	}
	if vppTree.IsInactive() {
		return false
	}
	plugins := vppTree.GetContainer("plugins")
	if plugins == nil {
		return false
	}
	if plugins.IsInactive() {
		return false
	}
	if plugins.IsLeafInactive(lacpNodeName) {
		return false
	}
	v, ok := plugins.Get(lacpNodeName)
	return ok && v == "true"
}

func lacpPluginMissingProblem(bonds []string) string {
	var tb textbuf.Buffer
	if len(bonds) == 1 {
		return tb.Str("interface bond ").Str(bonds[0]).
			Str(" (mode 802.3ad) requires vpp plugins lacp under interface backend vpp").String()
	}
	return tb.Str("interface bond (").Join(bonds, ", ").
		Str(") (mode 802.3ad) require vpp plugins lacp under interface backend vpp").String()
}
