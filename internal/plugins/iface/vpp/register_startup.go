// Design: docs/features/interfaces.md -- VPP plugins the tunnel kinds load
// Related: tunnel.go -- sends the GRE messages declared here
// Related: vxlan.go -- sends the VXLAN messages declared here

package ifacevpp

import (
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/gre"
	"go.fd.io/govpp/binapi/vxlan"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	codeDoctorVPPVXLANPlugin = "doctor-vpp-vxlan-plugin"
	codeDoctorVPPGREPlugin   = "doctor-vpp-gre-plugin"

	// interfaceRoot is the config root both predicates read.
	interfaceRoot = "interface"
)

// init declares the VPP plugins the tunnel kinds are programmed through. The
// VPP component writes them into the startup.conf of a VPP that Ze starts,
// checks the live VPP for their messages before it announces readiness, and
// answers the doctor check of each. ipip is in VPP's core and declares nothing.
// A refusal is a Ze defect no configuration can reach.
//
// Each Messages list holds what the backend sends and receives, not the whole
// API: a message Ze never uses must not decide whether a VPP is accepted.
// TestBackendPluginAPIsAreDeclared refuses a used message that is absent here.
func init() {
	for _, meta := range []diagnostic.CodeMeta{
		{
			Code:        codeDoctorVPPVXLANPlugin,
			Title:       "VPP VXLAN plugin not loaded",
			Description: "A vxlan tunnel under `interface backend vpp` is programmed through VPP's vxlan_plugin.so, and the running VPP does not answer for the binary APIs Ze uses from it. The check asks the VPP on the configured API socket, so a plugin file that is installed and not loaded is reported too. A VPP that Ze starts loads the plugin from the startup.conf Ze writes: when this code appears there, the installed VPP does not ship vxlan_plugin.so or is a release with other message layouts, so install VPP v26.06 with its plugins. For a VPP that something else starts (`vpp external true`), add `plugin vxlan_plugin.so { enable }` to the plugins section of its startup.conf and restart it. A socket that does not answer is a warning, because it does not show which plugins are loaded.",
			Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + codeDoctorVPPVXLANPlugin},
			HostVerdict: true,
		},
		{
			Code:        codeDoctorVPPGREPlugin,
			Title:       "VPP GRE plugin not loaded",
			Description: "A gre or gretap tunnel under `interface backend vpp` is programmed through VPP's gre_plugin.so, and the running VPP does not answer for the binary APIs Ze uses from it. The check asks the VPP on the configured API socket, so a plugin file that is installed and not loaded is reported too. A VPP that Ze starts loads the plugin from the startup.conf Ze writes: when this code appears there, the installed VPP does not ship gre_plugin.so or is a release with other message layouts, so install VPP v26.06 with its plugins. For a VPP that something else starts (`vpp external true`), add `plugin gre_plugin.so { enable }` to the plugins section of its startup.conf and restart it. A socket that does not answer is a warning, because it does not show which plugins are loaded.",
			Examples:    []string{exampleDoctorJSON, "ze show diagnostic " + codeDoctorVPPGREPlugin},
			HostVerdict: true,
		},
	} {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: iface-vpp: VPP plugin diagnostic registration failed: " + err.Error())
		}
	}
	if err := vppcomp.RegisterStartupFeature("vxlan-tunnel", vppcomp.StartupFeature{
		Plugin: "vxlan_plugin.so", ConfigReads: []string{interfaceRoot}, Enabled: vxlanPluginRequired,
		Runtime: &vppcomp.StartupRuntime{
			Messages: []api.Message{
				(*vxlan.VxlanAddDelTunnelV3)(nil), (*vxlan.VxlanAddDelTunnelV3Reply)(nil),
				(*vxlan.VxlanTunnelV2Dump)(nil), (*vxlan.VxlanTunnelV2Details)(nil),
			},
			Code: codeDoctorVPPVXLANPlugin,
			Fix:  "ze show diagnostic " + codeDoctorVPPVXLANPlugin,
		},
	}); err != nil {
		panic("BUG: iface-vpp: VXLAN startup requirement registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterStartupFeature("gre-tunnel", vppcomp.StartupFeature{
		Plugin: "gre_plugin.so", ConfigReads: []string{interfaceRoot}, Enabled: grePluginRequired,
		Runtime: &vppcomp.StartupRuntime{
			Messages: []api.Message{
				(*gre.GreTunnelAddDel)(nil), (*gre.GreTunnelAddDelReply)(nil),
				(*gre.GreTunnelDump)(nil), (*gre.GreTunnelDetails)(nil),
			},
			Code: codeDoctorVPPGREPlugin,
			Fix:  "ze show diagnostic " + codeDoctorVPPGREPlugin,
		},
	}); err != nil {
		panic("BUG: iface-vpp: GRE startup requirement registration failed: " + err.Error())
	}
}

// vxlanPluginRequired answers whether the candidate holds an active vxlan
// tunnel that VPP programs.
//
// Safe for concurrent use; does not modify candidate.
func vxlanPluginRequired(candidate *config.Tree) (bool, error) {
	return tunnelKindOnVPP(candidate, iface.TunnelKindVxlan)
}

// grePluginRequired answers whether the candidate holds an active gre or
// gretap tunnel that VPP programs: both are types of VPP's one GRE tunnel.
//
// Safe for concurrent use; does not modify candidate.
func grePluginRequired(candidate *config.Tree) (bool, error) {
	return tunnelKindOnVPP(candidate, iface.TunnelKindGRE, iface.TunnelKindGRETap)
}

// tunnelKindOnVPP answers whether an active tunnel of one of kinds is
// configured under interface backend vpp. A disabled tunnel is never created,
// so it needs no plugin.
func tunnelKindOnVPP(candidate *config.Tree, kinds ...iface.TunnelKind) (bool, error) {
	if candidate == nil {
		return false, nil
	}
	ifaceTree := candidate.GetContainer(interfaceRoot)
	if ifaceTree == nil {
		return false, nil
	}
	if ifaceTree.IsInactive() {
		return false, nil
	}
	if !hasActiveTunnelKind(ifaceTree, kinds) {
		return false, nil
	}
	backend, err := resolveInterfaceBackend(ifaceTree)
	if err != nil {
		return false, err
	}
	return backend == backendVPP, nil
}

func hasActiveTunnelKind(ifaceTree *config.Tree, kinds []iface.TunnelKind) bool {
	tunnels := ifaceTree.GetList("tunnel")
	for _, name := range activeEntryNames(ifaceTree, "tunnel") {
		encapsulation := tunnels[name].GetContainer("encapsulation")
		if encapsulation == nil {
			continue
		}
		if encapsulation.IsInactive() {
			continue
		}
		for _, kind := range kinds {
			selected := encapsulation.GetContainer(kind.String())
			if selected == nil {
				continue
			}
			if !selected.IsInactive() {
				return true
			}
		}
	}
	return false
}
