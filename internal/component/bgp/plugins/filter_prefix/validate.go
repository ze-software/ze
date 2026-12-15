// Design: docs/architecture/config/yang-config-design.md -- original-tree validation for prefix-list bounds and static groups

package filter_prefix

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/policy"
)

const prefixListBoundsValidator = "policy-prefix-list-bounds"

// validatePolicyPrefixLists validates prefix bounds and commit-only address
// group constraints on every active `policy prefix-list`, including unattached
// lists, across commit, `ze config validate`, reload, and startup.
//
// Member, reference, and definition errors owned by the whole-tree reference
// walk are deferred so startup preserves scoped definition exclusions and
// left-out causes.
func validatePolicyPrefixLists(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	policyTree := tree.GetContainer(policy.RootName)
	if policyTree == nil {
		return nil
	}
	if policyTree.IsInactive() {
		return nil
	}
	lists := policyTree.GetListOrdered(filterTypeName)
	if len(lists) == 0 {
		return nil
	}
	lookup := policy.LookupFromPolicyTree(policyTree)

	for _, list := range lists {
		if list.Value == nil {
			continue
		}
		if list.Value.IsInactive() {
			continue
		}
		listName := policyTree.ListEntryKey(filterTypeName, list.Key)
		entries := list.Value.GetListOrdered("entry")
		for _, entry := range entries {
			if entry.Value == nil {
				continue
			}
			if entry.Value.IsInactive() {
				continue
			}
			entryName := list.Value.ListEntryKey("entry", entry.Key)
			entryMap := entry.Value.ToPluginMap()
			rawPrefix, exists := entryMap["prefix"]
			if !exists {
				continue
			}
			if rawPrefix == nil {
				continue
			}
			prefixStr, ok := rawPrefix.(string)
			if !ok {
				continue
			}
			if prefixStr == "" {
				continue
			}
			leaf := formatPrefixListEntryPath(listName, entryName) + " prefix"
			if policy.DeferAddressValidationToReferenceWalk(leaf, []string{prefixStr}, lookup, false) {
				continue
			}
			if _, err := parseOneEntry(listName, entryName, entryMap, lookup); err != nil {
				return err
			}
		}
	}
	return nil
}
