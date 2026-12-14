// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: address_group.go -- reference checks over the same configuration.

package policy

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/policygroup"
)

const emptyGroupKind = "empty-group"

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
	lookup := policygroup.FromSection(section)
	if len(ctx.Values) < ctx.SiblingCount {
		if answers, ok := emptyGroupProjectionAnswers(ctx.Values, lookup); ok {
			return answers, nil
		}
	}
	resolved, err := policygroup.ResolveStatic(leaf, ctx.Values, lookup)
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

// emptyGroupProjectionAnswers handles a mixed-union leaf-list or keyed list
// (such as [ any @standby ]) whose policy:address-member values are all valid
// empty placeholder groups. Because another union branch holds a member, the
// list is valid and must not fail ResolveStatic's sole-empty check.
func emptyGroupProjectionAnswers(values []string, lookup policygroup.Lookup) ([]yang.ProjectionAnswer, bool) {
	if len(values) == 0 {
		return nil, false
	}
	answers := make([]yang.ProjectionAnswer, len(values))
	for i, token := range values {
		name, ref := strings.CutPrefix(token, "@")
		if !ref {
			return nil, false
		}
		if !policygroup.ValidName(name) {
			return nil, false
		}
		group, found := lookup.Group(addressGroupList, name)
		if !found {
			return nil, false
		}
		node, err := policygroup.Source(name, group)
		if err != nil {
			return nil, false
		}
		if node != "" {
			return nil, false
		}
		answers[i] = yang.ProjectionAnswer{Kind: emptyGroupKind}
	}
	return answers, true
}
