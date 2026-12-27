// Design: docs/architecture/core-design.md -- BGP policy statement config validation and MED export doctor check
// Related: peers.go -- validateChainNames and Step 3b2 peer chain validation
// Related: doctor_checks.go -- registers bgp-statement-med-export post-config check
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.4 and Section 9.1.2.2 restrict MED deletion to import chains
// RFC: standards/rfc/short/rfc7947.md -- Section 2.2.2.1 prohibits route-server AS_PATH modification

package bgpconfig

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// codeDoctorBGPModifyMEDIgnored fires when a policy statement rule containing
	// `del { med; }` is referenced from a BGP export chain where RFC 4271
	// Section 5.1.4 restricts MED deletion to import chains.
	codeDoctorBGPModifyMEDIgnored = "doctor-bgp-modify-med-ignored"

	statementMEDExportCheckName = "bgp-statement-med-export"
	statementRuleKey            = "rule"
	statementRuleNameKey        = "name"
	statementASPathPrependLeaf  = "as-path-prepend"
	statementMEDLeaf            = "med"
)

// checkImportStatementNextHop refuses a policy { statement } instance attached
// to a BGP import chain when any rule sets next-hop to an egress-only mode
// (self, unchanged, auto). Explicit IPv4 and global IPv6 addresses remain
// permitted on import.
func checkImportStatementNextHop(entry policy.Instance, context string) error {
	if entry.Type != policy.StatementFilterType {
		return nil
	}
	rules, err := configorder.Entries(entry.Config, statementRuleKey, statementRuleNameKey)
	if err != nil {
		return fmt.Errorf("%s: statement %q: %w", context, entry.Name, err)
	}
	for _, rule := range rules {
		setBlock, ok := rule.Map[policy.StatementOpSet].(map[string]any)
		if !ok {
			continue
		}
		val, ok := setBlock[policychain.BuiltinNextHopPrefix].(string)
		if !ok {
			continue
		}
		if _, egressOnly := policychain.BuiltinNextHopMode(policychain.BuiltinNextHopPrefix + ":" + val); egressOnly {
			return fmt.Errorf("%s: statement %q rule %q sets next-hop %q, which is an egress-only mode and cannot run on an import chain; "+
				"remove %q from import, move it to export, or set an explicit IPv4 or global IPv6 next-hop address",
				context, entry.Name, rule.Key, val, entry.Name)
		}
	}
	return nil
}

// checkExportStatementMEDDelete refuses a policy { statement } instance
// attached to a BGP export chain when any rule configures del { med; }.
//
// RFC 4271 Section 5.1.4: "If a BGP speaker is configured to remove the
// MULTI_EXIT_DISC attribute from a route, then this removal MUST be done prior
// to determining the degree of preference of the route and prior to performing
// route selection (Decision Process phases 1 and 2)."
func checkExportStatementMEDDelete(entry policy.Instance, context string) error {
	if entry.Type != policy.StatementFilterType {
		return nil
	}
	rules, err := configorder.Entries(entry.Config, statementRuleKey, statementRuleNameKey)
	if err != nil {
		return fmt.Errorf("%s: statement %q: %w", context, entry.Name, err)
	}
	for _, rule := range rules {
		delBlock, ok := rule.Map[policy.StatementOpDel].(map[string]any)
		if !ok {
			continue
		}
		if !isPresenceTrue(delBlock[statementMEDLeaf]) {
			continue
		}
		var problem, why, fix textbuf.Buffer
		problem.Str(context).Str(": statement ").Quoted(entry.Name).Str(" rule ").Quoted(rule.Key).
			Str(" configures del { med; } on an export chain")
		why.Str("RFC 4271 Section 5.1.4 and Section 9.1.2.2 require MULTI_EXIT_DISC deletion to run on import before route selection, never on export")
		fix.Str("delete policy statement ").Str(entry.Name).Str(" rule ").Str(rule.Key).Str(" del med")
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	return nil
}

// validateStatementImportASPathPrepend refuses any active import statement
// carrying set { as-path-prepend } on a peer or dynamic group declaring
// session asn local-options no-prepend or session rs-client true
// (RFC 7947 Section 2.2.2.1).
func validateStatementImportASPathPrepend(settings []*reactor.PeerSettings, reg *policy.Registry) error {
	typesMap := registry.FilterTypesMap()
	for _, ps := range settings {
		if !ps.LocalASNoPrepend && !ps.RSClient {
			continue
		}
		for _, ref := range ps.ImportPolicy.Filters() {
			if ref.Inactive {
				continue
			}
			entry, ok := policyChainInstance(reg, ref, typesMap)
			if !ok {
				continue
			}
			if entry.Type != policy.StatementFilterType {
				continue
			}
			ruleName, hasPrepend := firstStatementASPathPrependRule(entry.Config)
			if !hasPrepend {
				continue
			}
			target := peerOrGroupLabel(ps)
			if ps.RSClient {
				return statementRSImportPrependError(target, entry.Name, ruleName)
			}
			return statementNoPrependImportError(target, entry.Name, ruleName)
		}
	}
	return nil
}

func peerOrGroupLabel(ps *reactor.PeerSettings) string {
	var tb textbuf.Buffer
	if ps.IsDynamic {
		return tb.Str("group ").Str(ps.GroupName).String()
	}
	return tb.Str("peer ").Str(ps.Name).String()
}

func firstStatementASPathPrependRule(stmtCfg map[string]any) (string, bool) {
	rules, err := configorder.Entries(stmtCfg, statementRuleKey, statementRuleNameKey)
	if err != nil {
		return "", false
	}
	for _, rule := range rules {
		setBlock, ok := rule.Map[policy.StatementOpSet].(map[string]any)
		if !ok {
			continue
		}
		val, exists := setBlock[statementASPathPrependLeaf]
		if !exists {
			continue
		}
		if val == nil {
			continue
		}
		if text, isStr := val.(string); isStr && text == "" {
			continue
		}
		return rule.Key, true
	}
	return "", false
}

func isPresenceTrue(raw any) bool {
	switch v := raw.(type) {
	case bool:
		return v
	case string:
		return v == configTrue
	default:
		return false
	}
}

func statementRSImportPrependError(target, stmtName, ruleName string) error {
	// RFC 7947 Section 2.2.2.1: "the route server SHOULD NOT prepend its own
	// AS number to the AS_PATH segment nor modify the AS_PATH segment in any
	// other way."
	var problem, fix textbuf.Buffer
	problem.Str(target).Str(" sets session rs-client true and attaches import statement ").
		Quoted(stmtName).Str(" rule ").Quoted(ruleName).Str(" with ").Str(statementASPathPrependLeaf)
	why := "RFC 7947 Section 2.2.2.1 states that a route server should not modify AS_PATH on relayed client routes; " +
		"an import as-path-prepend rewrites the path before forwarding to other route-server clients"
	fix.Str("remove ").Quoted(stmtName).Str(" from the import filter chain of ").Str(target).
		Str(", remove set { ").Str(statementASPathPrependLeaf).Str(" } from policy statement ").
		Quoted(stmtName).Str(" rule ").Quoted(ruleName).Str(", or set session rs-client false")
	return opererr.New(problem.String(), why, fix.String())
}

func statementNoPrependImportError(target, stmtName, ruleName string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(target).Str(" sets session asn local-options no-prepend and attaches import statement ").
		Quoted(stmtName).Str(" rule ").Quoted(ruleName).Str(" with ").Str(statementASPathPrependLeaf)
	why.Str("local-options no-prepend suppresses inbound AS_PATH prepending while import statement ").
		Quoted(stmtName).Str(" rule ").Quoted(ruleName).Str(" prepends the local AS on inbound routes; the two settings contradict each other")
	fix.Str("remove ").Quoted(stmtName).Str(" from the import filter chain of ").Str(target).
		Str(", remove set { ").Str(statementASPathPrependLeaf).Str(" } from policy statement ").
		Quoted(stmtName).Str(" rule ").Quoted(ruleName).Str(", or remove no-prepend from session asn local-options")
	return opererr.New(problem.String(), why.String(), fix.String())
}

type statementMEDExportRef struct {
	statement string
	rule      string
	chain     string
}

// doctorCheckBGPStatementMEDExport reports a warning under
// doctor-bgp-modify-med-ignored when any BGP export filter chain references a
// policy statement carrying del { med; }, because RFC 4271 Section 5.1.4
// restricts MED deletion to import chains.
func doctorCheckBGPStatementMEDExport(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	if !config.HasAnyBGPBlock(tree) {
		return nil
	}
	if tree.GetContainer(policy.RootName) == nil {
		return nil
	}
	clone := tree.Clone()
	if schema, err := config.YANGSchema(); err == nil {
		config.PruneInactive(clone, schema)
	}
	blocks := config.BGPBlocks(clone)
	if len(blocks) == 0 {
		return nil
	}
	policyTree := clone.GetContainer(policy.RootName)
	if policyTree == nil {
		return nil
	}
	medDelStatements := statementMEDDeleteRulesFromTree(policyTree)
	if len(medDelStatements) == 0 {
		return nil
	}

	seen := make(map[statementMEDExportRef]struct{})
	var refs []statementMEDExportRef
	collect := func(chain string, container *config.Tree) {
		for _, ref := range exportFilterRefNames(container) {
			stmtName := statementRefName(ref)
			if stmtName == "" {
				continue
			}
			ruleName, hasDel := medDelStatements[stmtName]
			if !hasDel {
				continue
			}
			key := statementMEDExportRef{statement: stmtName, rule: ruleName, chain: chain}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			refs = append(refs, key)
		}
	}

	for _, block := range blocks {
		prefix := ""
		if block.Instance != "" {
			prefix = block.OperatorPath + " "
		}
		collect(block.OperatorPath+" export", block.Tree)
		for _, p := range block.Tree.GetListOrdered("peer") {
			var tb textbuf.Buffer
			collect(tb.Str(prefix).Str("peer ").Str(p.Key).Str(" export").String(), p.Value)
		}
		for _, g := range block.Tree.GetListOrdered("group") {
			var gtb textbuf.Buffer
			collect(gtb.Str(prefix).Str("group ").Str(g.Key).Str(" export").String(), g.Value)
			for _, p := range g.Value.GetListOrdered("peer") {
				var ptb textbuf.Buffer
				collect(ptb.Str(prefix).Str("peer ").Str(p.Key).Str(" (group ").Str(g.Key).Str(") export").String(), p.Value)
			}
		}
	}

	slices.SortFunc(refs, func(a, b statementMEDExportRef) int {
		if c := strings.Compare(a.chain, b.chain); c != 0 {
			return c
		}
		return strings.Compare(a.statement, b.statement)
	})

	out := make([]diagnostic.Diagnostic, 0, len(refs))
	for _, r := range refs {
		var msg, fix textbuf.Buffer
		msg.Str("bgp: export chain ").Str(r.chain).
			Str(" references policy statement ").Quoted(r.statement).
			Str(" rule ").Quoted(r.rule).
			Str(" with del { med; }; MED deletion is not applied on export (RFC 4271 Section 5.1.4).")
		fix.Str("delete policy statement ").Str(r.statement).Str(" rule ").Str(r.rule).Str(" del med")
		out = append(out, diagnostic.Diagnostic{
			Code:     codeDoctorBGPModifyMEDIgnored,
			Severity: diagnostic.SeverityWarning,
			Message:  msg.String(),
			Fix:      fix.String(),
		})
	}
	return out
}

func statementMEDDeleteRulesFromTree(policyTree *config.Tree) map[string]string {
	out := make(map[string]string)
	for _, stmt := range policyTree.GetListOrdered(policy.StatementFilterType) {
		for _, rule := range stmt.Value.GetListOrdered(statementRuleKey) {
			del := rule.Value.GetContainer(policy.StatementOpDel)
			if del == nil {
				continue
			}
			if val, ok := del.Get(statementMEDLeaf); ok && val == configTrue {
				out[stmt.Key] = rule.Key
				break
			}
		}
	}
	return out
}

func exportFilterRefNames(node *config.Tree) []string {
	if node == nil {
		return nil
	}
	filter := node.GetContainer("filter")
	if filter == nil {
		return nil
	}
	exp := filter.GetContainer("export")
	if exp == nil {
		return nil
	}
	return exp.GetSlice("filters")
}

func statementRefName(ref string) string {
	prefix, name, qualified := strings.Cut(ref, ":")
	if !qualified {
		return ref
	}
	if prefix == policy.StatementFilterType {
		return name
	}
	return ""
}
