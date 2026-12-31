// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP startup prerequisites
// Related: register.go -- installs these pure candidate readers

package pppoevpp

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/policer"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	vppdataplane "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp"
	pppoeapi "github.com/ze-software/ze/internal/component/l2tp/pppoe/dataplane/vpp/binapi/pppoe"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	pppoeConfigRoot           = "pppoe"
	pppoeVPPPluginCode        = "doctor-vpp-pppoe-plugin"
	pppoeVPPPolicerPluginCode = "doctor-vpp-pppoe-policer-plugin"
)

func registerStartup() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code: pppoeVPPPluginCode, Title: "VPP PPPoE plugin APIs unavailable",
		Description: "PPPoE forwarding requires the running VPP to load pppoe_plugin.so with Ze's retained patches. The check reads the live API message table and compares every generated PPPoE name and CRC. A missing or stock API is incompatible; an unavailable socket remains unknown. Ze bundles its patched VPP; ensure Ze runs its bundled VPP (`ze doctor`), then check again.",
		Examples:    []string{"ze doctor", "ze show diagnostic " + pppoeVPPPluginCode}, HostVerdict: true,
	}); err != nil {
		panic("BUG: cannot register VPP PPPoE diagnostic: " + err.Error())
	}
	if err := config.RegisterTreeValidator("pppoe-vpp-control-plane", validateControlPlane); err != nil {
		panic("BUG: cannot register VPP PPPoE prerequisite validation: " + err.Error())
	}
	if err := vppcomp.RegisterStartupFeature(pppoeConfigRoot, vppcomp.StartupFeature{
		Plugin: "pppoe_plugin.so", Section: pppoeConfigRoot, Flags: []string{"enable-pass-nd-and-dhcpv6"},
		ConfigReads: []string{"interface", pppoeConfigRoot}, Enabled: startupRequired,
		Runtime: &vppcomp.StartupRuntime{Messages: pppoeapi.AllMessages(), Code: pppoeVPPPluginCode,
			Fix: "ze show diagnostic " + pppoeVPPPluginCode},
	}); err != nil {
		panic("BUG: cannot register VPP PPPoE startup requirements: " + err.Error())
	}
	registerPolicerStartup()
	if err := vppcomp.RegisterInterfaceRoleProvider("pppoe-vpp", interfaceRoleUsages); err != nil {
		panic("BUG: cannot register VPP PPPoE interface role provider: " + err.Error())
	}
	if err := vppcomp.RegisterPresenceCheck("pppoe-vpp", vppdataplane.CheckPresence); err != nil {
		panic("BUG: cannot register VPP PPPoE presence check: " + err.Error())
	}
	if err := vppcomp.RegisterRecoveryCondition("pppoe-vpp", vppdataplane.CheckRecoveryPending); err != nil {
		panic("BUG: cannot register VPP PPPoE recovery condition: " + err.Error())
	}
}

// registerPolicerStartup declares the plugin that serves the policers of a
// subscriber's rates. Every VPP access needs it from the start, although no
// configuration names a rate: RADIUS gives the rate when a session comes up, and
// loading a plugin then would restart VPP under the sessions it carries.
//
// Messages holds what the rate owner (policer_api.go of the session data plane)
// sends and receives. VPP answers PolicerInputV2 with PolicerInputReply and
// PolicerOutputV2 with PolicerOutputReply.
func registerPolicerStartup() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code: pppoeVPPPolicerPluginCode, Title: "VPP policer plugin not loaded for PPPoE",
		Description: "PPPoE access on VPP limits a subscriber's rates with policers. VPP v26.06 serves policers from its policer_plugin.so, and the running VPP does not answer for the binary APIs Ze uses from it. The check asks the VPP on the configured API socket, so a plugin file that is installed and not loaded is reported too. Ze loads the plugin from the startup.conf it writes for VPP (under exec or `ze-vpp@<release>.service`): when this code appears, the running VPP does not ship policer_plugin.so or has other message layouts, so check `ze doctor` for bundle integrity. A socket that does not answer is a warning, because it does not show which plugins are loaded.",
		Examples:    []string{"ze doctor", "ze show diagnostic " + pppoeVPPPolicerPluginCode}, HostVerdict: true,
	}); err != nil {
		panic("BUG: cannot register VPP PPPoE policer diagnostic: " + err.Error())
	}
	if err := vppcomp.RegisterStartupFeature("pppoe-policer", vppcomp.StartupFeature{
		Plugin: "policer_plugin.so", ConfigReads: []string{"interface", pppoeConfigRoot}, Enabled: startupRequired,
		Runtime: &vppcomp.StartupRuntime{
			Messages: []api.Message{
				(*policer.PolicerAdd)(nil), (*policer.PolicerAddReply)(nil),
				(*policer.PolicerDel)(nil), (*policer.PolicerDelReply)(nil),
				(*policer.PolicerDumpV2)(nil), (*policer.PolicerDetails)(nil),
				(*policer.PolicerInputV2)(nil), (*policer.PolicerInputReply)(nil),
				(*policer.PolicerOutputV2)(nil), (*policer.PolicerOutputReply)(nil),
				(*policer.PolicerUpdate)(nil), (*policer.PolicerUpdateReply)(nil),
			},
			Code: pppoeVPPPolicerPluginCode, Fix: "ze show diagnostic " + pppoeVPPPolicerPluginCode,
		},
	}); err != nil {
		panic("BUG: cannot register VPP PPPoE policer startup requirement: " + err.Error())
	}
}

// interfaceRoleUsages inspects candidate for active pppoe/interface entries
// when PPPoE is enabled and its configured session backend is vpp.
//
// Safe for concurrent use; does not modify candidate.
func interfaceRoleUsages(candidate *config.Tree) ([]vppcomp.InterfaceUsage, error) {
	if candidate == nil {
		return nil, nil
	}
	access := candidate.GetContainer("pppoe")
	if access == nil {
		return nil, nil
	}
	if access.IsInactive() {
		return nil, nil
	}
	if !access.IsLeafInactive("enabled") {
		if raw, present := access.Get("enabled"); present {
			enabled, err := parsePrerequisiteBool("pppoe/enabled", raw)
			if err != nil {
				return nil, err
			}
			if !enabled {
				return nil, nil
			}
		}
	}
	interfaces := access.GetList("interface")
	if len(interfaces) == 0 {
		return nil, nil
	}
	backend, err := pppoe.ConfiguredSessionBackendName(candidate)
	if err != nil {
		return nil, err
	}
	if backend != vppdataplane.Name {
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
			Source:    "pppoe interface " + name,
		})
	}
	return usages, nil
}

func validateControlPlane(tree *config.Tree) error {
	_, err := startupRequired(tree)
	return err
}

// startupRequired is a pure candidate reader shared by verify and startup.
// Registration does not open a connector, resolve an interface or start VPP.
func startupRequired(tree *config.Tree) (bool, error) {
	if tree == nil {
		return false, nil
	}
	access := tree.GetContainer("pppoe")
	if access == nil {
		return false, nil
	}
	interfaces := access.GetList("interface")
	if len(interfaces) == 0 {
		return false, nil
	}
	backend, err := pppoe.ConfiguredSessionBackendName(tree)
	if err != nil {
		return false, err
	}
	if backend != vppdataplane.Name {
		return false, nil
	}
	paths := make([]string, 0, len(interfaces))
	for name := range interfaces {
		paths = append(paths, "/pppoe/interface/"+name)
	}
	slices.Sort(paths)
	subject := strings.Join(paths, ", ")
	enabled, err := prerequisiteBool(tree, "vpp/enabled")
	if err != nil {
		return false, err
	}
	if !enabled {
		return false, opererr.New("PPPoE access "+subject+" requires VPP to be enabled",
			"The selected VPP provider cannot create subscriber forwarding interfaces while VPP is disabled.", "set vpp enabled true")
	}
	lcp, err := prerequisiteBool(tree, "vpp/lcp/enabled")
	if err != nil {
		return false, err
	}
	if !lcp {
		return false, opererr.New("PPPoE access "+subject+" requires VPP Linux Control Plane pairs",
			"Discovery and PPP control frames need the Linux control device paired with each VPP access interface.", "set vpp lcp enabled true")
	}
	return true, nil
}

func prerequisiteBool(tree *config.Tree, path string) (bool, error) {
	parent, leafName, hasParent := strings.CutLast(path, "/")
	if !hasParent {
		return false, prerequisiteSchemaError(errors.New("prerequisite path has no parent"))
	}
	if container := tree.GetContainerPath(parent); container != nil {
		if value, present := container.Get(leafName); present {
			return parsePrerequisiteBool(path, value)
		}
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return false, prerequisiteSchemaError(err)
	}
	node, err := schema.Lookup(path)
	if err != nil {
		return false, prerequisiteSchemaError(err)
	}
	leaf, ok := node.(*config.LeafNode)
	if !ok {
		return false, prerequisiteSchemaError(fmt.Errorf("%s is not a leaf", path))
	}
	return parsePrerequisiteBool(path, leaf.Default)
}

func parsePrerequisiteBool(path, value string) (bool, error) {
	switch value {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, prerequisiteSchemaError(fmt.Errorf("%s has invalid boolean value %q", path, value))
	}
}

func prerequisiteSchemaError(cause error) error {
	return opererr.Wrap(cause, "VPP PPPoE prerequisites cannot be checked",
		"The candidate and its schema must declare whether VPP and Linux Control Plane pairs are enabled.", "ze doctor")
}
