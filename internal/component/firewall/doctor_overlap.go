// Design: docs/architecture/doctor-and-health-checks.md -- firewall interval-set overlap doctor check
// Related: model.go -- Set.OverlappingIntervals
// Related: policy_group.go -- GroupName identifies policy address-groups on generated sets
// Related: register_contribution.go -- registers this check beside contributionDoctorCheck

package firewall

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// overlapDoctorCheck reports overlapping prefixes or host addresses inside
// policy address-groups referenced by firewall rules (as well as any
// model-level interval sets). The kernel backend coalesces them into
// non-overlapping ranges, and doctor flags them as warnings with the exact
// delete or replacement statement.
var overlapDoctorCheck = diagnostic.DoctorCheck{
	Name:         "firewall-set-overlap",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        746,
	Component:    reportSourceFirewall,
	Dependencies: []string{"config-tree"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorFirewallSetOverlap},
	Check:        checkOverlappingIntervalSets,
}

func checkOverlappingIntervalSets(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards overlapDoctorCheck -- config-tree dependency already reports a missing or unparsed tree
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	pluginMap := tree.ToPluginMap()
	fwMap, ok := pluginMap[ConfigRoot]
	// refuse-by-default: guards overlapDoctorCheck -- no firewall section means no overlapping interval sets to report
	if !ok {
		return nil
	}
	policyMap := configvalue.Section(configRootPolicy, pluginMap)
	if policyMap == nil {
		policyMap = map[string]any{}
	}
	groups := policygroup.FromSection(policyMap)

	data, err := json.Marshal(map[string]any{ConfigRoot: fwMap})
	// refuse-by-default: guards overlapDoctorCheck -- config-plugin-verify runs on the same tree and reports unmarshalable sections
	if err != nil {
		return nil
	}
	tables, err := ParseFirewallConfig(string(data), groups)
	// refuse-by-default: guards overlapDoctorCheck -- config-plugin-verify already reports invalid firewall configuration
	if err != nil {
		return nil
	}
	extraGroupSets := referencedPolicyGroupSets(fwMap, groups)
	return diagnoseOverlappingIntervalSetsWithExtras(tables, extraGroupSets)
}

type overlapDedupKey struct {
	groupName string
	wider     string
	narrower  string
}

func diagnoseOverlappingIntervalSetsWithExtras(tables []Table, extraSets []Set) []diagnostic.Diagnostic {
	sortedTables := slices.Clone(tables)
	slices.SortFunc(sortedTables, func(a, b Table) int {
		return strings.Compare(a.Name, b.Name)
	})
	seen := make(map[overlapDedupKey]bool)
	var findings []diagnostic.Diagnostic
	var tb textbuf.Buffer
	for i := range sortedTables {
		tbl := &sortedTables[i]
		cfgTable := strings.TrimPrefix(tbl.Name, tableNamePrefix)
		sortedSets := slices.Clone(tbl.Sets)
		slices.SortFunc(sortedSets, func(a, b Set) int {
			return strings.Compare(a.Name, b.Name)
		})
		for _, set := range sortedSets {
			findings = appendSetOverlapFindings(&tb, findings, seen, cfgTable, set)
		}
	}
	sortedExtra := slices.Clone(extraSets)
	slices.SortFunc(sortedExtra, func(a, b Set) int {
		if cmp := strings.Compare(a.GroupName, b.GroupName); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Name, b.Name)
	})
	for _, set := range sortedExtra {
		findings = appendSetOverlapFindings(&tb, findings, seen, "", set)
	}
	return findings
}

func appendSetOverlapFindings(tb *textbuf.Buffer, findings []diagnostic.Diagnostic, seen map[overlapDedupKey]bool, cfgTable string, set Set) []diagnostic.Diagnostic {
	overlaps := set.OverlappingIntervals()
	for _, ov := range overlaps {
		if set.GroupName != "" {
			key := overlapDedupKey{
				groupName: set.GroupName,
				wider:     ov.Wider,
				narrower:  ov.Narrower,
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			findings = append(findings, formatPolicyGroupOverlapDiagnostic(tb, set.GroupName, ov))
			continue
		}
		findings = append(findings, formatIntervalOverlapDiagnostic(tb, cfgTable, set.Name, ov))
	}
	return findings
}

// referencedPolicyGroupSets builds interval Sets for every policy address-group
// named in any firewall term address leaf (including mixed lists lowered to
// anonymous sets), so overlaps internal to a referenced group are diagnosed
// once against the policy group even when no named table set was emitted.
func referencedPolicyGroupSets(fwRaw any, groups policygroup.Lookup) []Set {
	fwMap, ok := fwRaw.(map[string]any)
	// refuse-by-default: guards checkOverlappingIntervalSets -- non-object firewall section already failed ParseFirewallConfig
	if !ok {
		return nil
	}
	tableMap, ok := fwMap["table"].(map[string]any)
	// refuse-by-default: guards checkOverlappingIntervalSets -- absent table map means no term can reference a policy address-group
	if !ok {
		return nil
	}
	groupNames := make(map[string]bool)
	for _, tv := range tableMap {
		tbl, ok := tv.(map[string]any)
		if !ok {
			continue
		}
		chains, ok := tbl["chain"].(map[string]any)
		if !ok {
			continue
		}
		for _, cv := range chains {
			chain, ok := cv.(map[string]any)
			if !ok {
				continue
			}
			terms, ok := chain["term"].(map[string]any)
			if !ok {
				continue
			}
			for _, trv := range terms {
				term, ok := trv.(map[string]any)
				if !ok {
					continue
				}
				when, ok := term["when"].(map[string]any)
				if !ok {
					continue
				}
				collectGroupRefs(when[leafSourceAddr], groupNames)
				collectGroupRefs(when[leafDestAddr], groupNames)
			}
		}
	}
	if len(groupNames) == 0 {
		return nil
	}
	names := make([]string, 0, len(groupNames))
	for name := range groupNames {
		names = append(names, name)
	}
	slices.Sort(names)

	var out []Set
	for _, name := range names {
		res, err := policygroup.ResolveStatic(policyGroupPath+name, []string{"@" + name}, groups)
		if err != nil {
			continue
		}
		if len(res.IPv4) > 0 {
			if set, err := BuildAddressGroupSet(name, false, res.IPv4); err == nil {
				out = append(out, set)
			}
		}
		if len(res.IPv6) > 0 {
			if set, err := BuildAddressGroupSet(name, true, res.IPv6); err == nil {
				out = append(out, set)
			}
		}
	}
	return out
}

func collectGroupRefs(raw any, dest map[string]bool) {
	if raw == nil {
		return
	}
	for _, member := range configvalue.LeafList(raw) {
		if name, ok := strings.CutPrefix(member, "@"); ok {
			dest[name] = true
		}
	}
}

func formatPolicyGroupOverlapDiagnostic(tb *textbuf.Buffer, groupName string, ov IntervalOverlap) diagnostic.Diagnostic {
	if ov.Contained {
		msg := tb.Reset().
			Str("policy address-group ").Quoted(groupName).
			Str(" element ").Quoted(ov.Wider).
			Str(" fully includes ").Quoted(ov.Narrower).
			Str("; ze coalesces them into non-overlapping kernel ranges").
			String()
		fix := tb.Reset().
			Str("delete policy address-group ").Str(groupName).
			Str(" cidr ").Str(ov.Narrower).
			String()
		return diagnostic.Diagnostic{
			Code:     codeDoctorFirewallSetOverlap,
			Severity: diagnostic.SeverityWarning,
			Message:  msg,
			Fix:      fix,
		}
	}
	msg := tb.Reset().
		Str("policy address-group ").Quoted(groupName).
		Str(" has partially overlapping interval elements ").Quoted(ov.Wider).
		Str(" and ").Quoted(ov.Narrower).
		Str("; ze coalesces them into non-overlapping kernel ranges").
		String()
	fix := tb.Reset().
		Str("replace elements ").Str(ov.Wider).Str(" and ").Str(ov.Narrower).
		Str(" in policy address-group ").Str(groupName).Str(" cidr").
		Str(" with non-overlapping CIDR(s): ").Str(strings.Join(ov.ReplacementCIDRs, ", ")).
		String()
	return diagnostic.Diagnostic{
		Code:     codeDoctorFirewallSetOverlap,
		Severity: diagnostic.SeverityWarning,
		Message:  msg,
		Fix:      fix,
	}
}

func formatIntervalOverlapDiagnostic(tb *textbuf.Buffer, cfgTable, setName string, ov IntervalOverlap) diagnostic.Diagnostic {
	if ov.Contained {
		msg := tb.Reset().
			Str("firewall table ").Quoted(cfgTable).
			Str(" set ").Quoted(setName).
			Str(" element ").Quoted(ov.Wider).
			Str(" fully includes ").Quoted(ov.Narrower).
			Str("; ze coalesces them into non-overlapping kernel ranges").
			String()
		fix := tb.Reset().
			Str("remove redundant element ").Str(ov.Narrower).
			Str(" from the source producing set ").Str(setName).
			Str(" in firewall table ").Str(cfgTable).
			String()
		return diagnostic.Diagnostic{
			Code:     codeDoctorFirewallSetOverlap,
			Severity: diagnostic.SeverityWarning,
			Message:  msg,
			Fix:      fix,
		}
	}
	msg := tb.Reset().
		Str("firewall table ").Quoted(cfgTable).
		Str(" set ").Quoted(setName).
		Str(" has partially overlapping interval elements ").Quoted(ov.Wider).
		Str(" and ").Quoted(ov.Narrower).
		Str("; ze coalesces them into non-overlapping kernel ranges").
		String()
	fix := tb.Reset().
		Str("replace elements ").Str(ov.Wider).Str(" and ").Str(ov.Narrower).
		Str(" in the source producing set ").Str(setName).
		Str(" for firewall table ").Str(cfgTable).
		Str(" with non-overlapping CIDR(s): ").Str(strings.Join(ov.ReplacementCIDRs, ", ")).
		String()
	return diagnostic.Diagnostic{
		Code:     codeDoctorFirewallSetOverlap,
		Severity: diagnostic.SeverityWarning,
		Message:  msg,
		Fix:      fix,
	}
}
