// Design: docs/architecture/doctor-and-health-checks.md -- post-config doctor check for modify del { med; } on export
// Related: register.go -- registers bgp-filter-modify-med-export
// Related: register_doctor_codes.go -- declares codeDoctorBGPModifyMEDIgnored
// Related: filter_modify.go -- medRemoveFor runtime export warning
// RFC: standards/rfc/short/rfc4271.md -- Section 5.1.4 requires MED removal before decision process phases 1 and 2

package filter_modify

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// modifyMEDExportCheckName names the post-config doctor check in register.go.
	modifyMEDExportCheckName = "bgp-filter-modify-med-export"
	fixModifyConfigValidate  = "ze config validate"
)

// fixDeleteModifyMED returns the exact config command that removes del med from
// modify filter name.
func fixDeleteModifyMED(name string) string {
	var tb textbuf.Buffer
	return tb.Str("delete policy modify ").Str(name).Str(" del med").String()
}

// checkModifyMEDOnExport reports a warning when any BGP export filter chain
// references a policy modify definition carrying del { med; }, because RFC 4271
// Section 5.1.4 forbids applying MED deletion on export (AC-44).
func checkModifyMEDOnExport(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPModifyMEDIgnored,
			Severity: string(diagnostic.SeverityWarning),
			Message:  "bgp-filter-modify: could not inspect export chains for del { med; } because the doctor runner passed an unexpected config tree type.",
			Fix:      fixModifyConfigValidate,
		}}
	}
	if tree == nil {
		return nil
	}
	if tree.GetContainer(configRootBGP) == nil {
		return nil
	}
	if tree.GetContainer(policy.RootName) == nil {
		return nil
	}
	policyTree, bgpTree, err := modifySectionsFromTree(tree)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("bgp-filter-modify: could not inspect export chains for del { med; } because the configuration could not be read: ").Err(err).Byte('.')
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPModifyMEDIgnored,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixModifyConfigValidate,
		}}
	}
	return modifyMEDExportFindings(policyTree, bgpTree)
}

func modifySectionsFromTree(tree *config.Tree) (policyTree, bgpTree map[string]any, err error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)

	sections, err := config.BuildPluginConfigSections(clone.ToPluginMap(), []string{policy.RootName, configRootBGP})
	if err != nil {
		return nil, nil, err
	}
	for _, section := range sections {
		switch section.Root {
		case policy.RootName:
			policyTree, err = parseModifySectionObject(section.Data, policy.RootName)
			if err != nil {
				return nil, nil, err
			}
		case configRootBGP:
			bgpTree, err = parseModifySectionObject(section.Data, configRootBGP)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	return policyTree, bgpTree, nil
}

type medExportRef struct {
	filter string
	chain  string
}

// modifyMEDExportFindings inspects decoded policy and bgp subtrees and emits
// one warning per (chain, modify filter) pair where an export chain references
// a modify definition with del { med; }.
func modifyMEDExportFindings(policyTree, bgpTree map[string]any) []rpc.DoctorCheckDiagnostic {
	medDelete := medDeleteModifyNames(policyTree)
	if len(medDelete) == 0 {
		return nil
	}
	if bgpTree == nil {
		return nil
	}

	seen := make(map[medExportRef]struct{})
	var refs []medExportRef
	collect := func(chain string, filterRefs []string) {
		for _, ref := range filterRefs {
			modName := modifyRefName(ref)
			if modName == "" {
				continue
			}
			if !medDelete[modName] {
				continue
			}
			key := medExportRef{filter: modName, chain: chain}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			refs = append(refs, key)
		}
	}

	collect("bgp export", exportFilterRefs(bgpTree))

	if peersMap, ok := bgpTree["peer"].(map[string]any); ok {
		for peerName, rawPeer := range peersMap {
			peerMap, _ := rawPeer.(map[string]any)
			var lb textbuf.Buffer
			collect(lb.Str("peer ").Str(peerName).Str(" export").String(), exportFilterRefs(peerMap))
		}
	}
	if groupsMap, ok := bgpTree["group"].(map[string]any); ok {
		for groupName, rawGroup := range groupsMap {
			groupMap, ok := rawGroup.(map[string]any)
			if !ok {
				continue
			}
			var glb textbuf.Buffer
			collect(glb.Str("group ").Str(groupName).Str(" export").String(), exportFilterRefs(groupMap))
			peersMap, ok := groupMap["peer"].(map[string]any)
			if !ok {
				continue
			}
			for peerName, rawPeer := range peersMap {
				peerMap, _ := rawPeer.(map[string]any)
				var plb textbuf.Buffer
				collect(plb.Str("peer ").Str(peerName).Str(" (group ").Str(groupName).Str(") export").String(), exportFilterRefs(peerMap))
			}
		}
	}

	slices.SortFunc(refs, func(a, b medExportRef) int {
		if c := strings.Compare(a.chain, b.chain); c != 0 {
			return c
		}
		return strings.Compare(a.filter, b.filter)
	})

	out := make([]rpc.DoctorCheckDiagnostic, 0, len(refs))
	for _, r := range refs {
		var tb textbuf.Buffer
		tb.Str("bgp-filter-modify: export chain ").Str(r.chain).
			Str(" references modify filter ").Quoted(r.filter).
			Str(" with del { med; }; MED deletion is not applied on export (RFC 4271 Section 5.1.4), so the rule has no effect there.")
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPModifyMEDIgnored,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixDeleteModifyMED(r.filter),
		})
	}
	return out
}

// medDeleteModifyNames returns the set of policy modify filter names that
// declare del { med; }.
func medDeleteModifyNames(policyTree map[string]any) map[string]bool {
	names := make(map[string]bool)
	if policyTree == nil {
		return names
	}
	if modBlock, ok := policyTree["modify"].(map[string]any); ok {
		for name, raw := range modBlock {
			defMap, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			delBlock, ok := defMap["del"].(map[string]any)
			if !ok {
				continue
			}
			if readBool(delBlock[medAttr]) {
				names[name] = true
			}
		}
	}
	return names
}

// exportFilterRefs returns the active export filter references from one config
// level (global bgp, group, or peer), or nil when absent.
func exportFilterRefs(m map[string]any) []string {
	if m == nil {
		return nil
	}
	if filterBlock, ok := m["filter"].(map[string]any); ok {
		if exp, ok := filterBlock["export"].(map[string]any); ok {
			return configvalue.LeafList(exp["filters"])
		}
	}
	return nil
}
