// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: address_group.go -- reference checks over the same configuration.

package policy

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func init() {
	yang.RegisterProjectionSource(addressGroupSource, RootName, projectAddressGroup)
}

func projectAddressGroup(section map[string]any, leaf string, ctx yang.ReferenceContext) ([]yang.ProjectionAnswer, error) {
	// The snapshot is complete. An absent section defines no names.
	if section == nil {
		section = map[string]any{}
	}
	if slices.Contains(ctx.Values, nobody) {
		if ctx.IsKey {
			return nil, policygroup.NoneKeyError(leaf)
		}
		if ctx.LeafListSize > 1 {
			return nil, policygroup.NoneBesideMembersError(leaf)
		}
	}
	resolved, err := policygroup.ResolveStatic(leaf, ctx.Values, policygroup.FromSection(section))
	if err != nil {
		return nil, err
	}
	answers := make([]yang.ProjectionAnswer, len(resolved.Values))
	for i, member := range resolved.Values {
		answers[i] = yang.ProjectionAnswer{
			Kind: member.Kind, IPv4: member.IPv4, IPv6: member.IPv6,
			Inverted: member.Inverted, HasIPv4: member.HasIPv4, HasIPv6: member.HasIPv6,
		}
	}
	return answers, nil
}
