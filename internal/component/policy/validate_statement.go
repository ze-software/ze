// Design: docs/architecture/config/yang-config-design.md -- original-tree validation for policy statement address matches

package policy

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const statementPrefixBoundsValidator = "policy-statement-prefix-bounds"

// DeferAddressValidationToReferenceWalk reports whether any token in members
// has a member, reference, or definition error owned by the whole-tree
// reference walk (addressGroupReference) or definition validator
// (validateAddressGroup). Original-tree validators call this before static
// expansion so a second unscoped error never preempts the scoped startup
// report or left-out definition cause propagation.
//
// A group whose members come from a registered source other than cidr (url,
// dns, country, dynamic) is deferred too: the reference walk refuses it on
// every leaf that does not declare it reads such a source, and names the fix.
// The caller MUST NOT pass a leaf that declares ze:sourced-address-group-reader
// or ze:packet-set-address-group-reader, because the walk accepts the group there.
func DeferAddressValidationToReferenceWalk(leaf string, members []string, lookup policygroup.Lookup, isKey bool) bool {
	if len(members) == 0 {
		return true
	}
	allEmpty := true
	for _, token := range members {
		if token == nobody {
			allEmpty = false
			if isKey {
				return true
			}
			if len(members) > 1 {
				return true
			}
			continue
		}
		name, isRef := strings.CutPrefix(token, "@")
		if !isRef {
			allEmpty = false
			// refuse-by-default: guards addressGroupReference -- literal and host-bit refusals are reported by the reference walk.
			if err := policygroup.CheckLiteral(leaf, token, members, isKey); err != nil {
				return true
			}
			continue
		}
		if !policygroup.ValidName(name) {
			allEmpty = false
			// refuse-by-default: guards addressGroupReference -- invalid @name tokens get their literal refusal from the reference walk.
			if err := policygroup.CheckLiteral(leaf, token, members, isKey); err != nil {
				return true
			}
			continue
		}
		group, found := lookup.Group(addressGroupList, name)
		// refuse-by-default: guards addressGroupReference -- unknown, wrong-kind, and left-out groups are reported by the reference walk.
		if !found {
			return true
		}
		node, err := policygroup.Source(name, group)
		// refuse-by-default: guards validateAddressGroup -- the definition reports its own source error before startup checks its users again.
		if err != nil {
			return true
		}
		if node == "" {
			continue
		}
		allEmpty = false
		// refuse-by-default: guards addressGroupReference -- a sourced or packet-set group on a leaf that reads neither is refused by the reference walk.
		if node != cidrSourceNode {
			return true
		}
		var tb textbuf.Buffer
		groupLeaf := tb.Str(RootName).Byte(' ').Str(addressGroupList).Byte(' ').
			Str(configtext.QuoteCommandWord(name)).Str(" cidr").String()
		// refuse-by-default: guards addressGroupReference -- malformed group cidr entries are reported at the group definition.
		if _, err := policygroup.ResolveStatic(groupLeaf, []string{token}, lookup); err != nil {
			return true
		}
	}
	return allEmpty
}

// validatePolicyStatements validates inline `when prefix` bounds and static
// address-group constraints (`when prefix` and `when next-hop`) on every active
// `policy statement`, including unattached statements, across commit,
// `ze config validate`, reload, and startup.
func validatePolicyStatements(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	policyTree := tree.GetContainer(RootName)
	if policyTree == nil {
		return nil
	}
	if policyTree.IsInactive() {
		return nil
	}
	statements := policyTree.GetListOrdered(StatementFilterType)
	if len(statements) == 0 {
		return nil
	}
	lookup := LookupFromPolicyTree(policyTree)

	for _, stmt := range statements {
		if stmt.Value == nil {
			continue
		}
		if stmt.Value.IsInactive() {
			continue
		}
		stmtName := policyTree.ListEntryKey(StatementFilterType, stmt.Key)
		if err := validateStatementRules(stmtName, stmt.Value, lookup); err != nil {
			return err
		}
	}
	return nil
}

func validateStatementRules(stmtName string, stmtTree *config.Tree, lookup policygroup.Lookup) error {
	rules := stmtTree.GetListOrdered(statementKeyRule)
	for _, rule := range rules {
		if rule.Value == nil {
			continue
		}
		if rule.Value.IsInactive() {
			continue
		}
		ruleName := stmtTree.ListEntryKey(statementKeyRule, rule.Key)
		whenTree := rule.Value.GetContainer(statementKeyWhen)
		if whenTree == nil {
			continue
		}
		if whenTree.IsInactive() {
			continue
		}
		if err := validateStatementWhenPrefix(stmtName, ruleName, whenTree, lookup); err != nil {
			return err
		}
		if err := validateStatementWhenNextHop(stmtName, ruleName, whenTree, lookup); err != nil {
			return err
		}
	}
	return nil
}

func validateStatementWhenPrefix(stmtName, ruleName string, whenTree *config.Tree, lookup policygroup.Lookup) error {
	entries := whenTree.GetListOrdered(FieldPrefix.name)
	if len(entries) == 0 {
		return nil
	}
	keys := make([]string, 0, len(entries))
	items := make([]any, 0, len(entries))
	for _, entry := range entries {
		if entry.Value == nil {
			continue
		}
		if entry.Value.IsInactive() {
			continue
		}
		key := whenTree.ListEntryKey(FieldPrefix.name, entry.Key)
		keys = append(keys, key)
		body := entry.Value.ToPluginMap()
		body[FieldPrefix.name] = key
		items = append(items, body)
	}
	if len(keys) == 0 {
		return nil
	}
	leaf := formatStatementWhenPath(stmtName, ruleName, FieldPrefix.name)
	if DeferAddressValidationToReferenceWalk(leaf, keys, lookup, true) {
		return nil
	}
	_, err := compilePrefixEntriesAt(leaf, items, lookup)
	return err
}

func validateStatementWhenNextHop(stmtName, ruleName string, whenTree *config.Tree, lookup policygroup.Lookup) error {
	values := whenTree.GetSlice(FieldNextHop.name)
	if len(values) == 0 {
		return nil
	}
	leaf := formatStatementWhenPath(stmtName, ruleName, FieldNextHop.name)
	if DeferAddressValidationToReferenceWalk(leaf, values, lookup, false) {
		return nil
	}
	_, err := CompileNextHopPrefixes(leaf, values, lookup)
	return err
}

func formatStatementWhenPath(stmtName, ruleName, condition string) string {
	var tb textbuf.Buffer
	return tb.Str(RootName).Byte(' ').Str(StatementFilterType).Byte(' ').
		Str(configtext.QuoteCommandWord(stmtName)).Str(" rule ").
		Str(configtext.QuoteCommandWord(ruleName)).Str(" when ").
		Str(condition).String()
}
