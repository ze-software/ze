// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/firewall.

package firewall

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorFirewallContributedTables = "doctor-firewall-contributed-tables"
	codeDoctorFirewallSetOverlap        = "doctor-firewall-set-overlap"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorFirewallContributedTables,
		Title:       "Firewall tables a plugin contributed may not match the kernel",
		Description: "A plugin compiled into ze contributes nft tables it reserved through the firewall engine operation, and a step that keeps the kernel in line with that contribution failed. Either a refused replacement could not put the plugin's previous set back, so the kernel may hold neither set, or the plugin ended and its tables could not be removed. The finding names the plugin and the backend's answer. `ze show firewall ruleset` lists what the kernel holds. Restarting the plugin contributes its set again, and the finding clears at the next firewall reconcile that succeeds, which also removes the tables of a plugin that ended.",
		Examples:    []string{"ze show doctor", "ze show firewall ruleset", "ze show diagnostic doctor-firewall-contributed-tables"},
	},
	{
		Code:        codeDoctorFirewallSetOverlap,
		Title:       "Firewall interval set contains overlapping prefixes or addresses",
		Description: "A policy address-group referenced by a firewall rule (or a firewall interval set) contains elements whose address ranges overlap (for example 192.168.0.0/16 and 192.168.8.0/24). Ze accepts the configuration and coalesces overlapping ranges into non-overlapping half-open intervals when programming nftables, so the kernel matches the union of the configured elements. When one element fully includes the other, doctor suggests removing the redundant contained entry from policy address-group; when two ranges partially overlap, doctor proposes the minimal replacement CIDR prefix(es) covering their union.",
		Examples:    []string{"ze doctor", "ze show diagnostic doctor-firewall-set-overlap"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: firewall: doctor code registration refused: " + err.Error())
		}
	}
}
