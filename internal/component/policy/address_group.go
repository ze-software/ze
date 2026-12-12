// Design: docs/architecture/config/yang-config-design.md -- references on shared types
// Related: register_reference.go -- reference source and definition registration

package policy

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	addressGroupList   = "address-group"
	addressGroupPath   = RootName + "/" + addressGroupList + "[*]"
	addressGroupSource = "policy-address-group"
	nobody             = "none"
)

// validateAddressGroup runs even on an unused definition with no cidr.
// The reference walk checks each actual cidr value separately.
func validateAddressGroup(entry *config.Tree, name string) error {
	if !policygroup.ValidName(name) {
		return policygroup.NameError(name)
	}
	_, err := policygroup.Source(name, entry.ToPluginMap())
	return err
}

// addressGroupReference checks one leaf in the candidate snapshot. It never
// reads a live dataset. A registered source supplies membership by its presence.
func addressGroupReference(root map[string]any, at []string, ctx yang.ReferenceContext) yang.ReferenceAnswer {
	definition := len(at) == 4 && at[0] == RootName && at[1] == addressGroupList && at[3] == "cidr"
	section, ok := root[RootName].(map[string]any)
	if !ok {
		// This is the whole candidate, so an omitted section means
		// there are no groups. A missing plugin delivery is different.
		section = map[string]any{}
	}
	lookup := policygroup.FromSection(section)
	if ctx.IsKey {
		// rename and delete both address a list entry by its key.
		at = at[:len(at)-2]
	}
	var path textbuf.Buffer
	for i, word := range at {
		if i > 0 {
			path.Byte(' ')
		}
		path.Str(configtext.QuoteCommandWord(word))
	}
	leaf := path.String()
	var answer yang.ReferenceAnswer
	if !definition {
		answer.EmptyList = policygroup.EmptyListError(leaf)
	}
	if ctx.Completion && !definition {
		for _, entry := range configvalue.ListEntries(section[addressGroupList]) {
			if policygroup.ValidName(entry.Key) {
				answer.Names = append(answer.Names, "@"+entry.Key)
			}
		}
	}
	if ctx.Completion && !ctx.IsKey && ctx.LeafListSize == 0 {
		answer.Names = append(answer.Names, nobody)
	}
	answer.Check = func(value string) error {
		if value == nobody {
			if ctx.IsKey {
				return policygroup.NoneKeyError(leaf)
			}
			if ctx.LeafListSize > 1 {
				return policygroup.NoneBesideMembersError(leaf)
			}
			return nil
		}
		name, ref := strings.CutPrefix(value, "@")
		if !ref {
			return policygroup.CheckLiteral(leaf, value, ctx.Values, ctx.IsKey)
		}
		if !policygroup.ValidName(name) {
			return policygroup.CheckLiteral(leaf, value, ctx.Values, ctx.IsKey)
		}
		if definition {
			return policygroup.NestedGroupError(leaf, name)
		}
		if ctx.LeftOut != nil {
			if cause := ctx.LeftOut([]string{RootName, addressGroupList, name}); cause != nil {
				return cause
			}
		}
		if _, found := lookup.Group(addressGroupList, name); !found {
			return policygroup.UnknownGroupError(leaf, name)
		}
		// Judge the whole list only once, at its first value. Other
		// values can still report their own individual errors.
		if ctx.IsKey && !ctx.FirstKey {
			return nil
		}
		if len(ctx.Values) > 0 && value == ctx.Values[0] {
			return checkEmptyGroups(leaf, ctx.Values, lookup)
		}
		return nil
	}
	return answer
}

// checkEmptyGroups leaves a missing group to its own reference check and
// an invalid definition to its own validator. At start the next pass will
// then have the definition's original refusal for every reference to it.
func checkEmptyGroups(leaf string, values []string, lookup policygroup.Lookup) error {
	var names []string
	for _, token := range values {
		name, ref := strings.CutPrefix(token, "@")
		// refuse-by-default: guards addressGroupReference -- a literal rules out an all-group list and is checked on its own turn.
		if !ref {
			return nil
		}
		group, found := lookup.Group(addressGroupList, name)
		// refuse-by-default: guards addressGroupReference -- the missing token gets its own unknown or left-out refusal.
		if !found {
			return nil
		}
		node, err := policygroup.Source(name, group)
		// refuse-by-default: guards validateAddressGroup -- the definition reports its own source error before startup checks its users again.
		if err != nil {
			return nil
		}
		if node != "" {
			return nil
		}
		names = append(names, name)
	}
	return policygroup.OnlyEmptyError(leaf, names)
}
