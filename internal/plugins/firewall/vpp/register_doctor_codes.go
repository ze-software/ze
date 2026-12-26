// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/firewall/vpp.
// Related: nat_events_linux.go -- raises and clears the runtime NAT findings registered here.

package firewallvpp

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorFirewallVPPNATPending reports that a configured VPP NAT outside
	// interface does not exist in VPP yet, so NAT stays inactive until it appears.
	codeDoctorFirewallVPPNATPending = "doctor-firewall-vpp-nat-pending"

	// codeDoctorFirewallVPPNATReapply reports that reapplying firewall tables
	// after an interface event failed.
	codeDoctorFirewallVPPNATReapply = "doctor-firewall-vpp-nat-reapply"

	exampleShowDoctor   = "ze show doctor"
	exampleShowWarnings = "ze show warnings"
)

// natDoctorDiagnosticCodes holds the explanation metadata for the runtime NAT
// doctor codes owned by internal/plugins/firewall/vpp.
var natDoctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorFirewallVPPNATPending,
		Title: "VPP NAT outside interface does not exist yet",
		Description: "A VPP NAT term names an outside interface that does not exist in VPP yet, so NAT is inactive until that interface appears. " +
			"No packet can leave through an absent interface. Ze listens for the interface to be created or brought up and applies NAT automatically with no second firewall commit. " +
			"The finding clears as soon as NAT is programmed on the interface, or when the NAT term is removed.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic " + codeDoctorFirewallVPPNATPending},
	},
	{
		Code:  codeDoctorFirewallVPPNATReapply,
		Title: "VPP NAT reapply after an interface event failed",
		Description: "An interface event (the outside interface appearing or being recreated, or another interface appearing while a stale NAT interface-bound pool entry waited for cleanup) triggered a firewall reapply on VPP, and VPP refused or did not answer it. " +
			"The finding names the interface, VPP's answer, and the fix of that error. Ze tries again every 30 seconds until an apply succeeds. " +
			"Correct what VPP's answer names and commit; the finding clears at the next firewall apply that succeeds.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic " + codeDoctorFirewallVPPNATReapply},
	},
}

// natDoctorEventCodes declares the report-bus event codes this package raises.
// Each entry uses a package constant so the doctor-coverage gate resolves it.
var natDoctorEventCodes = []diagnostic.EventCode{
	{Code: codeDoctorFirewallVPPNATPending},
	{Code: codeDoctorFirewallVPPNATReapply},
}

func init() {
	for _, meta := range natDoctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: firewallvpp: NAT doctor code registration refused: " + err.Error())
		}
	}
	for _, event := range natDoctorEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: firewallvpp: NAT event code registration refused (" + event.Code + "): " + err.Error())
		}
	}
}
