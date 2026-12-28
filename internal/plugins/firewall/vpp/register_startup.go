// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- VPP plugins the firewall loads
// Related: interface_roles.go -- resolveFirewallBackend reads the same backend leaf
// Related: backend_linux.go -- sends the ACL and NAT44 messages declared here
// Related: deny_acl_linux.go -- waiting-tunnel deny-ACL callbacks declared on firewall-acl
// Related: deny_acl_other.go -- non-Linux deny-ACL stub callbacks

package firewallvpp

import (
	"go.fd.io/govpp/api"
	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/nat44_ed"
	govpppolicer "go.fd.io/govpp/binapi/policer"

	"github.com/ze-software/ze/internal/component/config"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

const (
	codeDoctorVPPACLPlugin     = "doctor-vpp-acl-plugin"
	codeDoctorVPPNATPlugin     = "doctor-vpp-nat-plugin"
	codeDoctorVPPPolicerPlugin = "doctor-vpp-firewall-policer-plugin"

	// firewallRoot is the config root every predicate here reads.
	firewallRoot = "firewall"
	// chainTypeLeafNAT is the value of the chain `type` leaf that makes a NAT
	// chain (chain-type in ze-firewall-conf.yang).
	chainTypeLeafNAT = "nat"
)

// exampleDoctor is the command that lists every finding, which each code names first.
const exampleDoctor = "ze doctor"

// init declares the VPP plugins this backend programs. The VPP component
// writes them into the startup.conf of a VPP that Ze starts, checks the live
// VPP for their messages before it announces readiness, and answers the doctor
// check of each. A refusal is a Ze defect no configuration can reach.
//
// Each Messages list holds what the backend sends and receives, not the whole
// API: a message Ze never uses must not decide whether a VPP is accepted.
// TestBackendPluginAPIsAreDeclared refuses a used message that is absent here.
func init() {
	for _, meta := range []diagnostic.CodeMeta{
		{
			Code:        codeDoctorVPPACLPlugin,
			Title:       "VPP ACL plugin not loaded",
			Description: "`firewall backend vpp` programs filter chains through VPP's acl_plugin.so, and the running VPP does not answer for the binary APIs Ze uses from it. The check asks the VPP on the configured API socket, so a plugin file that is installed and not loaded is reported too. A VPP that Ze starts loads the plugin from the startup.conf Ze writes: when this code appears there, the installed VPP does not ship acl_plugin.so or is a release with other message layouts, so install VPP v26.06 with its plugins. For a VPP that something else starts (`vpp external true`), add `plugin acl_plugin.so { enable }` to the plugins section of its startup.conf and restart it. A socket that does not answer is a warning, because it does not show which plugins are loaded.",
			Examples:    []string{exampleDoctor, "ze show diagnostic " + codeDoctorVPPACLPlugin},
			HostVerdict: true,
		},
		{
			Code:        codeDoctorVPPNATPlugin,
			Title:       "VPP NAT plugin not loaded",
			Description: "A firewall chain of type nat under `firewall backend vpp` is programmed through the NAT44-ED feature of VPP's nat_plugin.so, and the running VPP does not answer for the binary APIs Ze uses from it. The check asks the VPP on the configured API socket, so a plugin file that is installed and not loaded is reported too. A VPP that Ze starts loads the plugin from the startup.conf Ze writes: when this code appears there, the installed VPP does not ship nat_plugin.so or is a release with other message layouts, so install VPP v26.06 with its plugins. For a VPP that something else starts (`vpp external true`), add `plugin nat_plugin.so { enable }` to the plugins section of its startup.conf and restart it. A socket that does not answer is a warning, because it does not show which plugins are loaded.",
			Examples:    []string{exampleDoctor, "ze show diagnostic " + codeDoctorVPPNATPlugin},
			HostVerdict: true,
		},
		{
			Code:        codeDoctorVPPPolicerPlugin,
			Title:       "VPP policer plugin not loaded for the firewall",
			Description: "A firewall term with `then limit-rate` under `firewall backend vpp` is programmed as a policer. VPP v26.06 serves policers from its policer_plugin.so, and the running VPP does not answer for the binary APIs Ze uses from it. The check asks the VPP on the configured API socket, so a plugin file that is installed and not loaded is reported too. A VPP that Ze starts loads the plugin from the startup.conf Ze writes: when this code appears there, the installed VPP does not ship policer_plugin.so or is a release with other message layouts, so install VPP v26.06 with its plugins. For a VPP that something else starts (`vpp external true`), add `plugin policer_plugin.so { enable }` to the plugins section of its startup.conf and restart it. A socket that does not answer is a warning, because it does not show which plugins are loaded.",
			Examples:    []string{exampleDoctor, "ze show diagnostic " + codeDoctorVPPPolicerPlugin},
			HostVerdict: true,
		},
	} {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: firewallvpp: VPP plugin diagnostic registration failed: " + err.Error())
		}
	}
	if err := vppcomp.RegisterStartupFeature("firewall-limit", vppcomp.StartupFeature{
		Plugin: "policer_plugin.so", ConfigReads: []string{firewallRoot}, Enabled: policerPluginRequired,
		Runtime: &vppcomp.StartupRuntime{
			Messages: []api.Message{(*govpppolicer.PolicerAddDel)(nil), (*govpppolicer.PolicerAddDelReply)(nil)},
			Code:     codeDoctorVPPPolicerPlugin,
			Fix:      "ze show diagnostic " + codeDoctorVPPPolicerPlugin,
		},
	}); err != nil {
		panic("BUG: firewallvpp: policer startup requirement registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterStartupFeature("firewall-acl", vppcomp.StartupFeature{
		Plugin: "acl_plugin.so", ConfigReads: []string{firewallRoot}, Enabled: aclPluginRequired,
		Runtime: &vppcomp.StartupRuntime{
			Messages: []api.Message{
				(*govppacl.ACLAddReplace)(nil), (*govppacl.ACLAddReplaceReply)(nil),
				(*govppacl.ACLDel)(nil), (*govppacl.ACLDelReply)(nil),
				(*govppacl.ACLDump)(nil), (*govppacl.ACLDetails)(nil),
				(*govppacl.ACLInterfaceListDump)(nil), (*govppacl.ACLInterfaceListDetails)(nil),
				(*govppacl.ACLInterfaceSetACLList)(nil), (*govppacl.ACLInterfaceSetACLListReply)(nil),
			},
			Code: codeDoctorVPPACLPlugin,
			Fix:  "ze show diagnostic " + codeDoctorVPPACLPlugin,
		},
		LinkHold: &vppcomp.StartupLinkHold{
			BindDenyACL:   bindWaitingTunnelDenyACL,
			RemoveDenyACL: removeWaitingTunnelDenyACL,
			SweepDenyACLs: sweepWaitingTunnelDenyACLs,
		},
	}); err != nil {
		panic("BUG: firewallvpp: ACL startup requirement registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterStartupFeature("firewall-nat", vppcomp.StartupFeature{
		Plugin: "nat_plugin.so", ConfigReads: []string{firewallRoot}, Enabled: natPluginRequired,
		Runtime: &vppcomp.StartupRuntime{
			Messages: []api.Message{
				(*nat44_ed.Nat44EdPluginEnableDisable)(nil), (*nat44_ed.Nat44EdPluginEnableDisableReply)(nil),
				(*nat44_ed.Nat44ShowRunningConfig)(nil), (*nat44_ed.Nat44ShowRunningConfigReply)(nil),
				(*nat44_ed.Nat44ForwardingEnableDisable)(nil), (*nat44_ed.Nat44ForwardingEnableDisableReply)(nil),
				(*nat44_ed.Nat44AddressDump)(nil), (*nat44_ed.Nat44AddressDetails)(nil),
				(*nat44_ed.Nat44AddDelAddressRange)(nil), (*nat44_ed.Nat44AddDelAddressRangeReply)(nil),
				(*nat44_ed.Nat44InterfaceAddrDump)(nil), (*nat44_ed.Nat44InterfaceAddrDetails)(nil),
				(*nat44_ed.Nat44AddDelInterfaceAddr)(nil), (*nat44_ed.Nat44AddDelInterfaceAddrReply)(nil),
				(*nat44_ed.Nat44AddDelStaticMappingV2)(nil), (*nat44_ed.Nat44AddDelStaticMappingV2Reply)(nil),
				(*nat44_ed.Nat44EdAddDelOutputInterface)(nil), (*nat44_ed.Nat44EdAddDelOutputInterfaceReply)(nil),
				(*nat44_ed.Nat44InterfaceAddDelFeature)(nil), (*nat44_ed.Nat44InterfaceAddDelFeatureReply)(nil),
				(*nat44_ed.Nat44StaticMappingDump)(nil), (*nat44_ed.Nat44StaticMappingDetails)(nil),
				(*nat44_ed.Nat44InterfaceDump)(nil), (*nat44_ed.Nat44InterfaceDetails)(nil),
				(*nat44_ed.Nat44EdOutputInterfaceGet)(nil), (*nat44_ed.Nat44EdOutputInterfaceGetReply)(nil),
				(*nat44_ed.Nat44EdOutputInterfaceDetails)(nil),
				(*nat44_ed.Nat44EdAddDelVrfTable)(nil), (*nat44_ed.Nat44EdAddDelVrfTableReply)(nil),
				(*nat44_ed.Nat44EdAddDelVrfRoute)(nil), (*nat44_ed.Nat44EdAddDelVrfRouteReply)(nil),
				(*nat44_ed.Nat44EdVrfTablesDump)(nil), (*nat44_ed.Nat44EdVrfTablesDetails)(nil),
			},
			Code: codeDoctorVPPNATPlugin,
			Fix:  "ze show diagnostic " + codeDoctorVPPNATPlugin,
		},
	}); err != nil {
		panic("BUG: firewallvpp: NAT startup requirement registration failed: " + err.Error())
	}
}

// aclPluginRequired answers whether the candidate programs its firewall on
// VPP. The backend lists VPP's ACLs on every apply, a NAT-only one included,
// and it also receives tables that other components build, so the backend
// choice alone needs the plugin and the operator's own rules do not decide.
//
// Safe for concurrent use; does not modify candidate.
func aclPluginRequired(candidate *config.Tree) (bool, error) {
	fwTree, err := vppFirewallTree(candidate)
	if err != nil {
		return false, err
	}
	return fwTree != nil, nil
}

// natPluginRequired answers whether the candidate holds an active chain of
// type nat that VPP programs.
//
// Safe for concurrent use; does not modify candidate.
func natPluginRequired(candidate *config.Tree) (bool, error) {
	fwTree, err := vppFirewallTree(candidate)
	if err != nil {
		return false, err
	}
	if fwTree == nil {
		return false, nil
	}
	for _, table := range fwTree.GetList("table") {
		if table == nil {
			continue
		}
		if table.IsInactive() {
			continue
		}
		for _, chain := range table.GetList("chain") {
			if isActiveNATChain(chain) {
				return true, nil
			}
		}
	}
	return false, nil
}

func isActiveNATChain(chain *config.Tree) bool {
	if chain == nil {
		return false
	}
	if chain.IsInactive() {
		return false
	}
	if chain.IsLeafInactive("type") {
		return false
	}
	kind, present := chain.Get("type")
	return present && kind == chainTypeLeafNAT
}

// policerPluginRequired answers whether the candidate holds an active term with
// a rate limit. It does not ask whether Verify accepts that limit: a candidate
// with a refused one is never committed, so its answer starts no VPP. The
// operator's own terms decide: the tables that other components build carry a
// limit only in a form that Verify refuses, so none of their limits reaches VPP.
//
// Safe for concurrent use; does not modify candidate.
func policerPluginRequired(candidate *config.Tree) (bool, error) {
	fwTree, err := vppFirewallTree(candidate)
	if err != nil {
		return false, err
	}
	if fwTree == nil {
		return false, nil
	}
	for _, table := range fwTree.GetList("table") {
		if !isActiveNode(table) {
			continue
		}
		for _, chain := range table.GetList("chain") {
			if !isActiveNode(chain) {
				continue
			}
			for _, term := range chain.GetList("term") {
				if isActiveLimitTerm(term) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func isActiveLimitTerm(term *config.Tree) bool {
	if !isActiveNode(term) {
		return false
	}
	then := term.GetContainer("then")
	if !isActiveNode(then) {
		return false
	}
	return isActiveNode(then.GetContainer("limit-rate"))
}

func isActiveNode(node *config.Tree) bool {
	if node == nil {
		return false
	}
	return !node.IsInactive()
}

// vppFirewallTree answers the candidate's firewall block when VPP is its
// backend, and nil when there is no active block or another backend has it.
func vppFirewallTree(candidate *config.Tree) (*config.Tree, error) {
	// refuse-by-default: guards aclPluginRequired -- no configuration selects no backend
	if candidate == nil {
		return nil, nil //nolint:nilnil // nil is the answer "VPP programs no firewall here".
	}
	fwTree := candidate.GetContainer(firewallRoot)
	// refuse-by-default: guards aclPluginRequired -- an absent firewall block programs nothing
	if fwTree == nil {
		return nil, nil //nolint:nilnil // nil is the answer "VPP programs no firewall here".
	}
	// refuse-by-default: guards aclPluginRequired -- an inactive firewall block programs nothing
	if fwTree.IsInactive() {
		return nil, nil //nolint:nilnil // nil is the answer "VPP programs no firewall here".
	}
	backend, err := resolveFirewallBackend(fwTree)
	if err != nil {
		return nil, err
	}
	if backend != backendVPP {
		return nil, nil //nolint:nilnil // nil is the answer "VPP programs no firewall here".
	}
	return fwTree, nil
}
