// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/firewall.

package firewall

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorFirewallContributedTables = "doctor-firewall-contributed-tables"
	codeDoctorFirewallSetOverlap        = "doctor-firewall-set-overlap"
	codeSourcedGroupPending             = "doctor-firewall-sourced-group-pending"
	codeSourcedGroupUnreadable          = "doctor-firewall-sourced-group-unreadable"
	codeSourcedGroupApplyFailed         = "doctor-firewall-sourced-group-apply-failed"

	exampleShowDoctor   = "ze show doctor"
	exampleShowWarnings = "ze show warnings"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorFirewallContributedTables,
		Title:       "Firewall tables a plugin contributed may not match the kernel",
		Description: "A plugin compiled into ze contributes nft tables it reserved through the firewall engine operation, and a step that keeps the kernel in line with that contribution failed. Either a refused replacement could not put the plugin's previous set back, so the kernel may hold neither set, or the plugin ended and its tables could not be removed. The finding names the plugin and the backend's answer. `ze show firewall ruleset` lists what the kernel holds. Restarting the plugin contributes its set again, and the finding clears at the next firewall reconcile that succeeds, which also removes the tables of a plugin that ended.",
		Examples:    []string{exampleShowDoctor, "ze show firewall ruleset", "ze show diagnostic doctor-firewall-contributed-tables"},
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
	for _, event := range sourcedGroupEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: firewall: event code registration refused (" + event.Code + "): " + err.Error())
		}
	}
}
