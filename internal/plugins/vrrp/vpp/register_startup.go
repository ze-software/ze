// Design: docs/research/vpp-deployment-reference.md -- VPP vrrp_plugin.so startup requirement
// Related: translate.go -- uses the binapi/vrrp messages declared here
// Related: interface_roles.go -- shares activeVRRPUnits and resolveInterfaceBackend

package vrrpvpp

import (
	"go.fd.io/govpp/api"
	vrrpbinapi "go.fd.io/govpp/binapi/vrrp"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/plugins/vrrp"
)

const (
	codeDoctorVPPVRRPPlugin = "doctor-vpp-vrrp-plugin"
	fixDoctorVPPVRRP        = "ze show diagnostic " + codeDoctorVPPVRRPPlugin
	interfaceRoot           = "interface"
	vrrpPluginSO            = "vrrp_plugin.so"
)

// init declares VPP's vrrp_plugin.so startup requirement and diagnostic code.
// The VPP component writes `plugin vrrp_plugin.so { enable }` into startup.conf
// whenever active VRRP groups exist under `interface backend vpp`, verifies
// live message CRCs before readiness, and exposes the doctor check.
//
// Messages lists the exact binapi/vrrp messages Ze sends and receives.
// TestBackendPluginAPIsAreDeclared refuses any used message absent here.
func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorVPPVRRPPlugin,
		Title:       "VPP VRRP plugin not loaded",
		Description: "VRRP groups under `interface backend vpp` are programmed through VPP's vrrp_plugin.so, and the running VPP does not answer for the binary APIs Ze uses from it. The check asks the VPP on the configured API socket, so a plugin file that is installed and not loaded is reported too. Ze loads the plugin from the startup.conf it writes for VPP (under exec or `ze-vpp@<release>.service`): when this code appears, the running VPP does not ship vrrp_plugin.so or has other message layouts, so ensure Ze runs its bundled VPP v26.06 (`ze doctor`). A socket that does not answer is a warning, because it does not show which plugins are loaded.",
		Examples:    []string{"ze doctor", "ze show diagnostic " + codeDoctorVPPVRRPPlugin},
		HostVerdict: true,
	}); err != nil {
		panic("BUG: vrrpvpp: VPP plugin diagnostic registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterStartupFeature("vrrp", vppcomp.StartupFeature{
		Plugin:      vrrpPluginSO,
		ConfigReads: []string{interfaceRoot},
		Enabled:     vrrpPluginRequired,
		Runtime: &vppcomp.StartupRuntime{
			Messages: []api.Message{
				(*vrrpbinapi.VrrpVrAddDel)(nil),
				(*vrrpbinapi.VrrpVrAddDelReply)(nil),
				(*vrrpbinapi.VrrpVrStartStop)(nil),
				(*vrrpbinapi.VrrpVrStartStopReply)(nil),
				(*vrrpbinapi.VrrpVrTrackIfAddDel)(nil),
				(*vrrpbinapi.VrrpVrTrackIfAddDelReply)(nil),
				(*vrrpbinapi.VrrpVrDump)(nil),
				(*vrrpbinapi.VrrpVrDetails)(nil),
				(*vrrpbinapi.WantVrrpVrEvents)(nil),
				(*vrrpbinapi.WantVrrpVrEventsReply)(nil),
				(*vrrpbinapi.VrrpVrEvent)(nil),
			},
			Code: codeDoctorVPPVRRPPlugin,
			Fix:  "ze show diagnostic " + codeDoctorVPPVRRPPlugin,
		},
	}); err != nil {
		panic("BUG: vrrpvpp: startup requirement registration failed: " + err.Error())
	}
}

// vrrpPluginRequired reports whether candidate configures at least one active
// VRRP group under `interface backend vpp`.
//
// Safe for concurrent use; does not modify candidate.
func vrrpPluginRequired(candidate *config.Tree) (bool, error) {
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
	backend, err := resolveInterfaceBackend(ifaceTree)
	if err != nil {
		return false, err
	}
	if backend != vrrp.BackendVPP {
		return false, nil
	}
	units, err := activeVRRPUnits(ifaceTree)
	if err != nil {
		return false, err
	}
	return len(units) > 0, nil
}
