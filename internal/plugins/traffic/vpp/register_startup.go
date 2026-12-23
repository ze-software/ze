// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- VPP plugin the traffic backend loads
// Related: interface_roles.go -- resolveTrafficControlBackend reads the same backend leaf
// Related: ops_linux.go -- sends the policer messages declared here

package trafficvpp

import (
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/policer"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const codeDoctorVPPPolicerPlugin = "doctor-vpp-traffic-policer-plugin"

// init declares the VPP plugin this backend programs. The VPP component writes
// it into the startup.conf of a VPP that Ze starts, checks the live VPP for the
// messages before it announces readiness, and answers the doctor check. A
// refusal is a Ze defect no configuration can reach.
//
// Messages holds what the backend sends and receives, not the whole API.
// TestBackendPluginAPIsAreDeclared refuses a used message that is absent here.
func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeDoctorVPPPolicerPlugin,
		Title:       "VPP policer plugin not loaded for traffic control",
		Description: "`traffic control backend vpp` programs each traffic class as a policer. VPP v26.06 serves policers from its policer_plugin.so, and the running VPP does not answer for the binary APIs Ze uses from it. The check asks the VPP on the configured API socket, so a plugin file that is installed and not loaded is reported too. A VPP that Ze starts loads the plugin from the startup.conf Ze writes: when this code appears there, the installed VPP does not ship policer_plugin.so or is a release with other message layouts, so install VPP v26.06 with its plugins. For a VPP that something else starts (`vpp external true`), add `plugin policer_plugin.so { enable }` to the plugins section of its startup.conf and restart it. A socket that does not answer is a warning, because it does not show which plugins are loaded.",
		Examples:    []string{"ze doctor", "ze show diagnostic " + codeDoctorVPPPolicerPlugin},
		HostVerdict: true,
	}); err != nil {
		panic("BUG: trafficvpp: VPP plugin diagnostic registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterStartupFeature("traffic-policer", vppcomp.StartupFeature{
		Plugin: "policer_plugin.so", ConfigReads: []string{"traffic"}, Enabled: policerPluginRequired,
		Runtime: &vppcomp.StartupRuntime{
			Messages: []api.Message{
				(*policer.PolicerAddDel)(nil), (*policer.PolicerAddDelReply)(nil),
				(*policer.PolicerDel)(nil), (*policer.PolicerDelReply)(nil),
				(*policer.PolicerDump)(nil), (*policer.PolicerDumpV2)(nil), (*policer.PolicerDetails)(nil),
				(*policer.PolicerOutput)(nil), (*policer.PolicerOutputReply)(nil),
				(*policer.PolicerUpdate)(nil), (*policer.PolicerUpdateReply)(nil),
			},
			Code: codeDoctorVPPPolicerPlugin,
			Fix:  "ze show diagnostic " + codeDoctorVPPPolicerPlugin,
		},
	}); err != nil {
		panic("BUG: trafficvpp: policer startup requirement registration failed: " + err.Error())
	}
}

// policerPluginRequired answers whether the candidate programs its traffic
// control on VPP. The first apply lists VPP's policers to remove the ones an
// earlier Ze left, whatever the block configures, so the backend choice alone
// needs the plugin and the configured interfaces do not decide.
//
// Safe for concurrent use; does not modify candidate.
func policerPluginRequired(candidate *config.Tree) (bool, error) {
	// refuse-by-default: guards policerPluginRequired -- no configuration selects no backend
	if candidate == nil {
		return false, nil
	}
	trafficTree := candidate.GetContainer("traffic")
	if !isActiveNode(trafficTree) {
		return false, nil
	}
	controlTree := trafficTree.GetContainer("control")
	if !isActiveNode(controlTree) {
		return false, nil
	}
	backend, err := resolveTrafficControlBackend(controlTree)
	if err != nil {
		return false, err
	}
	return backend == backendVPP, nil
}

func isActiveNode(node *config.Tree) bool {
	if node == nil {
		return false
	}
	return !node.IsInactive()
}
