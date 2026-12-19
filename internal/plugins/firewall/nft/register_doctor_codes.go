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
	// codeFirewallTProxyUnavailable names a firewall tproxy config on a kernel
	// lacking nftables tproxy support.
	codeFirewallTProxyUnavailable = "doctor-firewall-tproxy-unavailable"
	// codeFirewallTProxyUnknown names an indeterminate tproxy capability probe.
	codeFirewallTProxyUnknown = "doctor-firewall-tproxy-unknown"
	// codeFirewallSocketUnavailable names a firewall socket-transparent config
	// on a kernel lacking nftables socket match support.
	codeFirewallSocketUnavailable = "doctor-firewall-socket-unavailable"
	// codeFirewallSocketUnknown names an indeterminate socket-match capability probe.
	codeFirewallSocketUnknown = "doctor-firewall-socket-unknown"
	// codeFirewallConcatIntervalUnavailable names a firewall config using
	// concatenated interval sets on a kernel lacking PIPAPO set support.
	codeFirewallConcatIntervalUnavailable = "doctor-firewall-concat-interval-unavailable"
	// codeFirewallConcatIntervalUnknown names an indeterminate concatenated
	// interval set capability probe.
	codeFirewallConcatIntervalUnknown = "doctor-firewall-concat-interval-unknown"
	// codeFirewallFIBInetUnavailable names a family inet firewall config using
	// destination-local or fib on a kernel lacking nft_fib_inet support.
	codeFirewallFIBInetUnavailable = "doctor-firewall-fib-inet-unavailable"
	// codeFirewallFIBInetUnknown names an indeterminate nft_fib_inet capability probe.
	codeFirewallFIBInetUnknown = "doctor-firewall-fib-inet-unknown"
	exampleDoctorJSON          = "ze doctor '|' json"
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
	{
		Code:         codeFirewallTProxyUnavailable,
		Title:        "Firewall tproxy kernel support unavailable",
		Description:  "A firewall term uses the tproxy action on the kernel backend, and the kernel lacks nftables tproxy support (CONFIG_NFT_TPROXY / nf_tproxy_ipv4, nf_tproxy_ipv6, nft_tproxy). This is an ERROR: the daemon refuses to start. Remedy: load the tproxy modules or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-tproxy-unavailable"},
		RelatedCodes: []string{codeFirewallTProxyUnknown},
	},
	{
		Code:         codeFirewallTProxyUnknown,
		Title:        "Firewall tproxy kernel support could not be determined",
		Description:  "A firewall term uses the tproxy action on the kernel backend and the probe for CONFIG_NFT_TPROXY gave no verdict because the kernel module and config sources could not be read. This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-tproxy-unknown"},
		RelatedCodes: []string{codeFirewallTProxyUnavailable},
	},
	{
		Code:         codeFirewallSocketUnavailable,
		Title:        "Firewall socket match kernel support unavailable",
		Description:  "A firewall term uses the socket-transparent match on the kernel backend, and the kernel lacks nftables socket match support (CONFIG_NFT_SOCKET / nf_socket_ipv4, nf_socket_ipv6, nft_socket). This is an ERROR: the daemon refuses to start. Remedy: load the socket match modules or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-socket-unavailable"},
		RelatedCodes: []string{codeFirewallSocketUnknown},
	},
	{
		Code:         codeFirewallSocketUnknown,
		Title:        "Firewall socket match kernel support could not be determined",
		Description:  "A firewall term uses the socket-transparent match on the kernel backend and the probe for CONFIG_NFT_SOCKET gave no verdict because the kernel module and config sources could not be read. This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-socket-unknown"},
		RelatedCodes: []string{codeFirewallSocketUnavailable},
	},
	{
		Code:         codeFirewallConcatIntervalUnavailable,
		Title:        "Firewall concatenated interval set kernel support unavailable",
		Description:  "A firewall term uses source-destination-address (policy address-pair-group) on the kernel backend, and the kernel lacks nftables concatenated interval set (PIPAPO) support (CONFIG_NF_TABLES / nf_tables). This is an ERROR: the daemon refuses to start. Remedy: load the nf_tables module or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-concat-interval-unavailable"},
		RelatedCodes: []string{codeFirewallConcatIntervalUnknown},
	},
	{
		Code:         codeFirewallConcatIntervalUnknown,
		Title:        "Firewall concatenated interval set kernel support could not be determined",
		Description:  "A firewall term uses source-destination-address (policy address-pair-group) on the kernel backend and the behavioral probe for concatenated interval sets (CONFIG_NF_TABLES) gave no verdict. This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-concat-interval-unknown"},
		RelatedCodes: []string{codeFirewallConcatIntervalUnavailable},
	},
	{
		Code:         codeFirewallFIBInetUnavailable,
		Title:        "Firewall inet FIB match kernel support unavailable",
		Description:  "A family inet firewall term uses destination-local or fib on the kernel backend, and the kernel lacks nftables inet FIB support (CONFIG_NFT_FIB_INET / nft_fib_ipv4, nft_fib_ipv6, nft_fib_inet). This is an ERROR: the daemon refuses to start. Remedy: load the nft_fib_inet modules or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-fib-inet-unavailable"},
		RelatedCodes: []string{codeFirewallFIBInetUnknown},
	},
	{
		Code:         codeFirewallFIBInetUnknown,
		Title:        "Firewall inet FIB match kernel support could not be determined",
		Description:  "A family inet firewall term uses destination-local or fib on the kernel backend and the probe for CONFIG_NFT_FIB_INET gave no verdict because the kernel module and config sources could not be read. This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-firewall-fib-inet-unknown"},
		RelatedCodes: []string{codeFirewallFIBInetUnavailable},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: firewallnft: doctor code registration refused: " + err.Error())
		}
	}
}
