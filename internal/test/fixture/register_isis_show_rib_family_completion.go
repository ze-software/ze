// Design: docs/architecture/cli/command-completion.md -- value completion of a `| limit` key narrowed to the selected protocol provider's families
// Related: show_rib_provider_family_completion.go -- showRIBProviderFamilyCompletion, the Tab frame read this registration drives

package fixture

import "context"

func init() {
	registerFixture("isis/show-rib-isis-family-completion", showRIBISISFamilyCompletion)
}

// showRIBISISFamilyCompletion answers AC-3 of spec-show-rib-8-isis: Tab after
// `show rib isis | limit family ` offers ipv4/unicast and ipv6/unicast, the
// families the isis provider declares, and no other value.
func showRIBISISFamilyCompletion(ctx context.Context) error {
	return showRIBProviderFamilyCompletion(ctx, "isis", familyIPv4Unicast, familyIPv6Unicast)
}
