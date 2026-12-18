// Design: docs/architecture/config/yang-config-design.md -- Address pair group membership
// Related: register_reference.go -- reference source and definition registration

package policy

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
)

const pairGroupPath = RootName + "/" + policygroup.KindAddressPair + "[*]"

// validatePairGroup validates a policy address-pair-group entry even when no
// firewall term references it yet: name syntax, pair/external mutual
// exclusivity, invert yes refusals, per-pair address normalization,
// same-family enforcement, and nested or duplicate pair refusal.
func validatePairGroup(entry *config.Tree, name string) error {
	_, err := policygroup.ParsePairGroup(name, entry.ToPluginMap())
	return err
}

func pairGroupReference(root map[string]any, at []string, ctx yang.ReferenceContext) yang.ReferenceAnswer {
	section, ok := root[RootName].(map[string]any)
	if !ok {
		section = map[string]any{}
	}
	lookup := policygroup.FromSection(section)
	if ctx.IsKey {
		at = at[:len(at)-2]
	}
	leaf := typedLeafPath(at)
	answer := yang.ReferenceAnswer{
		EmptyList: policygroup.TypedEmptyListError(policygroup.KindAddressPair, leaf),
	}
	if ctx.Completion {
		for _, entry := range configvalue.ListEntries(section[policygroup.KindAddressPair]) {
			if policygroup.ValidName(entry.Key) {
				answer.Names = append(answer.Names, "@"+entry.Key)
			}
		}
	}
	emptyChecked := false
	answer.Check = func(value string) error {
		name, isRef := strings.CutPrefix(value, "@")
		if !isRef {
			return policygroup.InvalidTypedRefError(policygroup.KindAddressPair, leaf, value)
		}
		if !policygroup.ValidName(name) {
			return policygroup.InvalidTypedRefError(policygroup.KindAddressPair, leaf, value)
		}
		if ctx.LeftOut != nil {
			if cause := ctx.LeftOut([]string{RootName, policygroup.KindAddressPair, name}); cause != nil {
				return cause
			}
		}
		if _, found := lookup.Group(policygroup.KindAddressPair, name); !found {
			return policygroup.UnknownTypedGroupError(
				policygroup.KindAddressPair,
				leaf,
				name,
				policygroup.OtherKinds(lookup, policygroup.KindAddressPair, name),
			)
		}
		if ctx.IsKey && !ctx.FirstKey {
			return nil
		}
		if len(ctx.Values) < ctx.SiblingCount {
			return nil
		}
		if emptyChecked {
			return nil
		}
		if len(ctx.Values) == 0 {
			return nil
		}
		if value != ctx.Values[0] {
			return nil
		}
		emptyChecked = true
		return checkEmptyPairGroups(leaf, ctx.Values, lookup)
	}
	return answer
}

func checkEmptyPairGroups(leaf string, values []string, lookup policygroup.Lookup) error {
	var names []string
	for _, token := range values {
		name, isRef := strings.CutPrefix(token, "@")
		// refuse-by-default: guards pairGroupReference -- non-ref token reports its own error on its turn.
		if !isRef {
			return nil
		}
		// refuse-by-default: guards pairGroupReference -- invalid group name reports its own error on its turn.
		if !policygroup.ValidName(name) {
			return nil
		}
		group, found := lookup.Group(policygroup.KindAddressPair, name)
		// refuse-by-default: guards pairGroupReference -- missing group reports unknown or left-out on its turn.
		if !found {
			return nil
		}
		pg, err := policygroup.ParsePairGroup(name, group)
		// refuse-by-default: guards validatePairGroup -- invalid definition reports its own error before reference checks.
		if err != nil {
			return nil //nolint:nilerr // invalid group definition reports its own error before reference checks
		}
		// refuse-by-default: guards pairGroupReference -- a populated or external group rules out an empty-only list.
		if !pg.Empty() {
			return nil
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return policygroup.OnlyEmptyPairError(leaf, names)
}
