// Design: docs/architecture/doctor-and-health-checks.md -- firewall interval-set overlap doctor check
// Related: model.go -- Set.OverlappingIntervals
// Related: register_contribution.go -- registers this check beside contributionDoctorCheck

package firewall

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// overlapDoctorCheck reports overlapping prefixes or host addresses inside
// operator-configured flags-interval firewall sets. The kernel backend
// coalesces them into non-overlapping ranges, and doctor flags them as warnings
// with the exact delete statement so the operator can remove redundant entries.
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
	fwMap, ok := tree.ToPluginMap()[ConfigRoot]
	// refuse-by-default: guards overlapDoctorCheck -- no firewall section means no overlapping interval sets to report
	if !ok {
		return nil
	}
	data, err := json.Marshal(map[string]any{ConfigRoot: fwMap})
	// refuse-by-default: guards overlapDoctorCheck -- config-plugin-verify runs on the same tree and reports unmarshalable sections
	if err != nil {
		return nil
	}
	tables, err := ParseFirewallConfig(string(data))
	// refuse-by-default: guards overlapDoctorCheck -- config-plugin-verify already reports invalid firewall configuration
	if err != nil {
		return nil
	}
	return diagnoseOverlappingIntervalSets(tables)
}

func diagnoseOverlappingIntervalSets(tables []Table) []diagnostic.Diagnostic {
	sortedTables := slices.Clone(tables)
	slices.SortFunc(sortedTables, func(a, b Table) int {
		return strings.Compare(a.Name, b.Name)
	})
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
			overlaps := set.OverlappingIntervals()
			for _, ov := range overlaps {
				findings = append(findings, formatIntervalOverlapDiagnostic(&tb, cfgTable, set.Name, ov))
			}
		}
	}
	return findings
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
			Str("delete firewall table ").Str(cfgTable).
			Str(" set ").Str(setName).
			Str(" element ").Str(ov.Narrower).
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
		Str(" in firewall table ").Str(cfgTable).Str(" set ").Str(setName).
		Str(" with non-overlapping CIDR(s): ").Str(strings.Join(ov.ReplacementCIDRs, ", ")).
		String()
	return diagnostic.Diagnostic{
		Code:     codeDoctorFirewallSetOverlap,
		Severity: diagnostic.SeverityWarning,
		Message:  msg,
		Fix:      fix,
	}
}
