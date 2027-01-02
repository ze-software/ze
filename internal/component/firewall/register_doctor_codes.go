// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/firewall.

package firewall

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// CodeDoctorFirewallPending reports that the committed firewall is waiting
	// for VPP to connect or that VPP refused to set a filtered link admin up.
	CodeDoctorFirewallPending           = "doctor-firewall-pending"
	codeDoctorFirewallClose             = "doctor-firewall-close"
	codeDoctorFirewallContributedTables = "doctor-firewall-contributed-tables"
	codeDoctorFirewallInterfaceDevice   = "doctor-firewall-interface-device"
	codeDoctorFirewallInterfacePattern  = "doctor-firewall-interface-pattern"
	codeDoctorFirewallLateRefusal       = "doctor-firewall-late-refusal"
	codeDoctorFirewallSetOverlap        = "doctor-firewall-set-overlap"
	codeSourcedGroupPending             = "doctor-firewall-sourced-group-pending"
	codeSourcedGroupUnreadable          = "doctor-firewall-sourced-group-unreadable"
	codeSourcedGroupApplyFailed         = "doctor-firewall-sourced-group-apply-failed"

	closeSubject = "engine"
	closeFix     = contributionInspect

	exampleShowDoctor   = "ze show doctor"
	exampleShowWarnings = "ze show warnings"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  CodeDoctorFirewallPending,
		Title: "Committed firewall or filtered VPP link is pending",
		Description: "Either the committed firewall is not in VPP yet because VPP is not connected, " +
			"or VPP holds the firewall rules but refused to set one or more filtered links admin up. " +
			"Waiting links stay admin down until VPP connects and the next firewall apply succeeds. " +
			"Read the VPP findings in `ze show doctor` to see why VPP is not connected. " +
			"If VPP still runs while disconnected, it continues filtering with the previous rules. " +
			"The finding clears at the next firewall apply and link release that succeeds.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic " + CodeDoctorFirewallPending},
	},
	{
		Code:  codeDoctorFirewallReapply,
		Title: "Dataplane did not apply the firewall or left waiting links down",
		Description: "Applying firewall tables to the dataplane failed (or raising waiting VPP links got no answer). " +
			"When the dataplane gave no answer while VPP links wait, those links stay admin down, routing protocols are not told, and Ze tries again every 30 seconds; if the finding stays because VPP never answers the firewall, restart VPP. " +
			"When the dataplane refused the rules while VPP links wait, those links stay admin down and Ze notifies routing protocols; correct what the error names and commit (do not restart the firewall plugin, because restarting flushes rules on links that are already up). " +
			"When no links are held down on a restarted dataplane, traffic is not filtered until the tables apply again. " +
			"When the error names an interface that is not present, clear `doctor-iface-vpp-restore` first. " +
			"When the finding names an interface whose device changed, Ze loaded the rules again to follow it and the dataplane did not take them. After a refusal the rules of before stay, so they act on the device that the interface had, and packets on its new device pass by the other rules. When no answer came, the dataplane can have the old rules or the new ones, and the finding says when it lost both. Ze tries again by itself, and at once when a device changes again. " +
			"The finding clears at the next firewall reconcile and link release that succeeds.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, contributionInspect, "ze show diagnostic doctor-firewall-reapply"},
	},
	{
		Code:        codeDoctorFirewallClose,
		Title:       "Firewall connection did not close",
		Description: "The firewall engine stopped, and closing its connection to the kernel or to VPP failed. The event holds the answer. Ze uses the connection no more. `ze show firewall ruleset` lists the tables that are still there. The next start of the firewall opens a new connection.",
		Examples:    []string{exampleShowDoctor, "ze show errors", closeFix, "ze show diagnostic doctor-firewall-close"},
	},
	{
		Code:        codeDoctorFirewallContributedTables,
		Title:       "Firewall tables a plugin contributed may not match the kernel",
		Description: "A plugin compiled into ze contributes nft tables it reserved through the firewall engine operation, and a step that keeps the kernel in line with that contribution failed. Either a refused replacement could not put the plugin's previous set back, so the kernel may hold neither set, or the plugin ended and its tables could not be removed. The finding names the plugin and the backend's answer. `ze show firewall ruleset` lists what the kernel holds. Restarting the plugin contributes its set again, and the finding clears at the next firewall reconcile that succeeds, which also removes the tables of a plugin that ended.",
		Examples:    []string{exampleShowDoctor, contributionInspect, "ze show diagnostic doctor-firewall-contributed-tables"},
	},
	{
		Code:  codeDoctorFirewallInterfaceDevice,
		Title: "The device of an interface that a firewall rule names cannot be told",
		Description: "A firewall rule follows the card of its interface, and Ze could not tell which device that is. " +
			"Either several cards have the MAC address of its `mac match`, or the interfaces could not be read, or reading the ones before it took the 10 seconds that Ze has for it. " +
			"The finding names the interface, the cause and the fix. " +
			"The rules stay on the device that they had. After a start they have none, so they match no packet. " +
			"`ze show interface scan` lists the cards and their MAC addresses. " +
			"Ze asks again at each load of the rules and every 5 seconds between them, and loads the rules when the device is another one. " +
			"The finding clears when Ze finds the device, or when no rule names the interface.",
		Examples: []string{exampleShowWarnings, "ze show interface scan", contributionInspect, "ze show diagnostic " + codeDoctorFirewallInterfaceDevice},
	},
	{
		Code:  codeDoctorFirewallInterfacePattern,
		Title: "A firewall rule names interfaces by a pattern that matches none of their packets",
		Description: "Ze started with a rule on a pattern such as `up*` that fits the name of an interface with a `mac match` or an `os-name`. " +
			"The kernel compares a pattern with its own names, so the rule takes no packet of that interface. A commit refuses such a rule, and a start loads it with the others. " +
			"The finding names the rule, the interface and the commands that replace the pattern by an interface group. " +
			"It clears when a commit takes the rule away.",
		Examples: []string{exampleShowWarnings, contributionInspect, "ze show diagnostic " + codeDoctorFirewallInterfacePattern},
	},
	{
		Code:  codeDoctorFirewallLateRefusal,
		Title: "Firewall refused tables that it had not confirmed before",
		Description: "The firewall did not answer when a part of Ze changed its tables, a filter restore made that change wait, or a firewall commit was queued while VPP was not connected. " +
			"A later firewall pass applied those tables again, and the dataplane refused them or gave no answer. " +
			"Ze took them out so they do not block the rest of the firewall, and restored the last accepted tables of that owner (or none if none were accepted). " +
			"For a queued configuration commit on VPP, the previous firewall releases the waiting links so operator access is preserved; when no earlier firewall was accepted, the waiting links stay admin down. " +
			"The finding names the refused tables, the dataplane reason, and any links affected, and stays until the next accepted configuration commit clears it. " +
			"Correct the configuration and commit before Ze restarts, because the saved configuration still holds the refused rules and Ze does not start with them.",
		Examples: []string{exampleShowDoctor, exampleShowWarnings, "ze show errors", contributionInspect, "ze show diagnostic doctor-firewall-late-refusal"},
	},
	{
		Code:        codeDoctorFirewallSetOverlap,
		Title:       "Firewall interval set contains overlapping prefixes or addresses",
		Description: "A policy address-group referenced by a firewall rule (or a firewall interval set) contains elements whose address ranges overlap (for example 192.168.0.0/16 and 192.168.8.0/24). Ze accepts the configuration and coalesces overlapping ranges into non-overlapping half-open intervals when programming nftables, so the kernel matches the union of the configured elements. When one element fully includes the other, doctor suggests removing the redundant contained entry from policy address-group; when two ranges partially overlap, doctor proposes the minimal replacement CIDR prefix(es) covering their union.",
		Examples:    []string{"ze doctor", "ze show diagnostic doctor-firewall-set-overlap"},
	},
	{
		Code:        codeSourcedGroupPending,
		Title:       "Firewall table held back waiting for sourced address-group data",
		Description: "A firewall table references a sourced policy address-group (such as a URL or DNS feed) that has no stored members for its current source yet (for example on a cold start, after clearing the group, or after changing its source offline). Every other firewall table is programmed normally; the affected table waits until the address-group owner stores a dataset and emits its notice, then programs automatically with no commit. Baseline management and safety rules should live in a separate table from sourced-group rules.",
		Examples:    []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic doctor-firewall-sourced-group-pending"},
	},
	{
		Code:        codeSourcedGroupUnreadable,
		Title:       "Stored sourced address-group dataset cannot be read by the firewall",
		Description: "The firewall read a stored pointer or dataset for a sourced policy address-group and could not decode or verify it (for example a corrupt value, digest mismatch, or missing pointed dataset). Previously enforced firewall tables stay untouched until a valid dataset is stored; on a cold start the affected table is held back. Clear and re-fetch the group to replace the unreadable record.",
		Examples:    []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic doctor-firewall-sourced-group-unreadable"},
	},
	{
		Code:        codeSourcedGroupApplyFailed,
		Title:       "Firewall failed to lower or apply a sourced address-group update",
		Description: "Lowering, validating, or programming a firewall table after a sourced policy address-group refresh failed (for example the merged interval set exceeded the 500,000 per-family bound, a nonempty group had no family compatible with the table, or the backend refused the apply). Previously applied firewall rules remain enforced and the firewall retries automatically with backoff.",
		Examples:    []string{exampleShowDoctor, exampleShowWarnings, "ze show diagnostic doctor-firewall-sourced-group-apply-failed"},
	},
}

// sourcedGroupEventCodes are the codes the sourced address-group reader raises
// on the report bus. Each is written as its declaration, because the
// doctor-coverage gate reads the code from the EventCode literal.
var sourcedGroupEventCodes = []diagnostic.EventCode{
	{Code: codeSourcedGroupPending},
	{Code: codeSourcedGroupUnreadable},
	{Code: codeSourcedGroupApplyFailed},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: firewall: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorFirewallPending}); err != nil {
		panic("BUG: firewall: pending event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorFirewallReapply}); err != nil {
		panic("BUG: firewall: reapply event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorFirewallClose}); err != nil {
		panic("BUG: firewall: close event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorFirewallLateRefusal}); err != nil {
		panic("BUG: firewall: late-refusal event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorFirewallInterfaceDevice}); err != nil {
		panic("BUG: firewall: interface-device event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorFirewallInterfacePattern}); err != nil {
		panic("BUG: firewall: interface-pattern event code registration refused: " + err.Error())
	}
	for _, event := range sourcedGroupEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: firewall: event code registration refused (" + event.Code + "): " + err.Error())
		}
	}
}
