// Design: docs/architecture/api/commands.md -- per-command declarations: value kinds of `| limit` keys
// Related: show_rib_pipes.go -- `show rib | limit longer`, the key typed network-prefix

package sysrib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/command"
)

// valueKindNetworkPrefix is the kind of `show rib | limit longer`:
// an IP prefix, answered as the network it names.
//
// It is not the census's `ip-prefix`, for two reasons. `ip-prefix` is
// registered by the BGP subsystem (internal/component/bgp/plugin), which
// `ze_bgp` compiles out, while the system RIB is in every build; and its check
// is net.ParseCIDR, the RPKI handler's parse, while this command parsed with
// netip.ParsePrefix and masked the host bits. A second registration of
// `ip-prefix` here would panic in every build that links BGP.
const valueKindNetworkPrefix = "network-prefix"

func init() {
	command.RegisterValueKind(command.ValueKind{
		Name: valueKindNetworkPrefix, Check: checkNetworkPrefix,
		Noun: "IP prefix", Plural: "IP prefixes", Example: "10.0.0.0/24",
		Form: "A prefix is an IPv4 or IPv6 address and a length, such as 10.0.0.0/24 or 2001:db8::/32; its host bits are cleared",
	})
}

// checkNetworkPrefix accepts what netip.ParsePrefix accepts and answers the
// network it names (`10.0.0.1/24` is answered `10.0.0.0/24`), the prefix
// `show rib | limit longer` lists the prefixes contained in.
func checkNetworkPrefix(value string) (string, command.ValueVerdict, string) {
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return "", command.ValueMalformed, ""
	}
	return prefix.Masked().String(), command.ValueAccepted, ""
}
