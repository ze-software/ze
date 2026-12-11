// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/firewall/nft.

package firewallnft

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeFirewallNftables names a firewall config on this backend whose kernel
	// lacks nf_tables support.
	codeFirewallNftables = "doctor-firewall-nftables"
	// codeFirewallNftablesUnknown names an indeterminate nf_tables capability probe.
	codeFirewallNftablesUnknown = "doctor-firewall-nftables-unknown"
	// codeFirewallFlowtableUnavailable names a firewall flowtable config on a
	// kernel lacking nftables flow-offload support.
	codeFirewallFlowtableUnavailable = "doctor-firewall-flowtable-unavailable"
	// codeFirewallFlowtableUnknown names an indeterminate flowtable capability probe.
	codeFirewallFlowtableUnknown = "doctor-firewall-flowtable-unknown"
	exampleDoctorJSON            = "ze doctor '|' json"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:         codeFirewallNftables,
		Title:        "nftables kernel support unavailable",
		Description:  "The firewall is configured with the kernel backend but nf_tables kernel support (CONFIG_NF_TABLES) is neither built in nor loaded. Remedy: load the nf_tables module or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-nftables"},
		RelatedCodes: []string{codeFirewallNftablesUnknown},
	},
	{
		Code:         codeFirewallNftablesUnknown,
		Title:        "nftables kernel support could not be determined",
		Description:  "The firewall is configured with the kernel backend and the probe for CONFIG_NF_TABLES gave no verdict because the kernel module and config sources could not be read. This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-nftables-unknown"},
		RelatedCodes: []string{codeFirewallNftables},
	},
	{
		Code:         codeFirewallFlowtableUnavailable,
		Title:        "Firewall flowtable kernel offload unavailable",
		Description:  "A firewall table declares a flowtable on the kernel backend, and the kernel lacks nftables flow-offload support (CONFIG_NFT_FLOW_OFFLOAD / nf_flow_table, nf_flow_table_inet, nft_flow_offload). This is an ERROR: the daemon refuses to start. Remedy: load the flowtable modules or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-flowtable-unavailable"},
		RelatedCodes: []string{codeFirewallFlowtableUnknown},
	},
	{
		Code:         codeFirewallFlowtableUnknown,
		Title:        "Firewall flowtable kernel offload support could not be determined",
		Description:  "A firewall table declares a flowtable on the kernel backend and the probe for CONFIG_NFT_FLOW_OFFLOAD gave no verdict because the kernel module and config sources could not be read. This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-flowtable-unknown"},
		RelatedCodes: []string{codeFirewallFlowtableUnavailable},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: firewallnft: doctor code registration refused: " + err.Error())
		}
	}
}
