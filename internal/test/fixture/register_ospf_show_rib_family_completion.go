// Design: docs/architecture/cli/command-completion.md -- value completion of a `| limit` key narrowed to the selected protocol provider's families
// Related: show_rib_provider_family_completion.go -- showRIBProviderFamilyCompletion, the Tab frame read this registration drives

package fixture

import "context"

func init() {
	registerFixture("ospf/show-rib-ospf-family-completion", showRIBOSPFFamilyCompletion)
}

// showRIBOSPFFamilyCompletion answers AC-3 of spec-show-rib-7-ospf: Tab after
// `show rib ospf | limit family ` offers ipv4/multicast, ipv4/unicast,
// ipv6/multicast and ipv6/unicast, the families the ospf provider declares
// (OSPFv2's, and the one each RFC 5838 address family of OSPFv3 installs
// into), and no other value.
func showRIBOSPFFamilyCompletion(ctx context.Context) error {
	return showRIBProviderFamilyCompletion(ctx, "ospf",
		familyIPv4Multicast, familyIPv4Unicast, familyIPv6Multicast, familyIPv6Unicast)
}
