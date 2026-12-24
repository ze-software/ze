// Design: docs/architecture/doctor-and-health-checks.md -- configured families the RIB cannot store
// Related: rib_unstorable.go -- the running plugin's report of the same fault
// Related: doctor_runtime.go -- unstorableFamilyDiagnostics, the runtime half

package rib

import (
	"errors"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const familyConfigDoctorName = "bgp-rib-family-storage"

// errBGPSectionUnreadable answers a bgp section configjson cannot parse back.
var errBGPSectionUnreadable = errors.New("the bgp section is not a JSON object")

// familyConfigDoctorCheck reports each configured family the RIB has no NLRI
// splitter for, before a daemon runs the configuration. The DoctorChecks field
// of the plugin registration (register.go) declares it.
var familyConfigDoctorCheck = registry.DoctorCheckDef{
	Name:         familyConfigDoctorName,
	Phase:        rpc.DoctorPhasePostConfig,
	Order:        2137,
	Dependencies: []string{"bgp-family-codec"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorBGPFamilyUnstorable},
	Check:        checkConfiguredFamilies,
}

// checkConfiguredFamilies walks every peer of the config, group families
// merged in, and warns once per peer and family without a splitter.
//
// It says nothing when the daemon checks its own configuration: the runtime
// check bgp-rib-runtime-health answers there, and both would draw one fault
// twice. A family this process does not know is skipped, because a plugin can
// register it at Stage 1 and no plugin runs here to ask.
func checkConfiguredFamilies(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.DaemonConfig {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards familyConfigDoctorCheck -- the missing-config phase has no tree, so no family is configured
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	if tree.GetContainer(configRootBGP) == nil {
		return nil
	}
	bgp, err := prunedBGPSubtree(tree)
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPFamilyUnstorable,
			Severity: string(diagnostic.SeverityWarning),
			Message: textbuf.New().Str("The address families of the BGP peers were not checked, because the bgp configuration could not be read: ").
				Err(err).Str(". A family the RIB cannot store would go unreported.").String(),
			Fix: "ze config validate",
		}}
	}
	var findings []rpc.DoctorCheckDiagnostic
	configjson.ForEachPeer(bgp, func(peer string, peerMap, groupMap map[string]any, _ configjson.PeerOrigin) {
		for _, name := range configjson.SessionFamilies(peerMap, groupMap) {
			fam, known := family.LookupFamily(name)
			if !known {
				continue
			}
			if nlrisplit.Supported(fam) {
				continue
			}
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeDoctorBGPFamilyUnstorable,
				Severity: string(diagnostic.SeverityWarning),
				Message: textbuf.New().Str("BGP peer ").Str(peer).Str(" configures address family ").Str(name).
					Str(", which has no registered NLRI splitter, so its routes will not be stored, selected, shown, or re-sent; load the plugin that provides the family's NLRI codec or remove the family from the peer configuration.").String(),
				Fix: fixUnstorableFamily,
			})
		}
	})
	return findings
}

// prunedBGPSubtree lowers the active part of tree's bgp block to the maps
// configjson walks, as the plugin server does for a running plugin.
func prunedBGPSubtree(tree *config.Tree) (map[string]any, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)
	sections, err := config.BuildPluginConfigSections(clone.ToPluginMap(), []string{configRootBGP})
	if err != nil {
		return nil, err
	}
	for _, section := range sections {
		if section.Root != configRootBGP {
			continue
		}
		bgp, ok := configjson.ParseBGPSubtree(section.Data)
		if !ok {
			return nil, errBGPSectionUnreadable
		}
		return bgp, nil
	}
	// An inactive bgp block is pruned away, so no peer runs.
	return map[string]any{}, nil
}
