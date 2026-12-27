// Design: docs/architecture/doctor-and-health-checks.md -- BGP problems the configuration alone shows
// Overview: doctor_checks.go -- bgpDoctorChecks, the table that registers these checks
// Related: internal/component/bgp/reactor/doctor_config_findings.go -- the findings each check reports
// Related: resolve.go -- requiredFieldGaps, the walk bgp-peer-complete shares with the startup log
// Related: bus_requirements.go -- compileBGPBusContext, the graph bgp-route-server-attach walks
//
// Each check reads the saved tree doctor supplies, builds the peers and
// dynamic groups the daemon would build from it, and reports what the reactor
// words for them (reactor.ConfigFinding), so `ze doctor` names the peer, the
// cause and the fix exactly as the daemon's log line does. A tree the engine
// refuses yields nothing here: bgp-peer-config reports that refusal, and
// naming one failure twice tells the operator nothing new.

package bgpconfig

import (
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// configFindingDiagnostic turns a reactor finding into the doctor row that
// carries it, at severity.
func configFindingDiagnostic(finding reactor.ConfigFinding, severity diagnostic.Severity) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Code:     finding.Code,
		Severity: severity,
		Message:  finding.Subject + ": " + finding.Message,
		Fix:      finding.Fix,
	}
}

type doctorBlockPopulation struct {
	block  config.BGPBlock
	peers  []*reactor.PeerSettings
	groups []*reactor.DynamicGroupConfig
}

// doctorPopulationsByBlock builds the peers and dynamic groups of every BGP
// block in the supplied tree on clones, because the build prunes inactive nodes
// in place and the runner shares the tree with every later check.
func doctorPopulationsByBlock(ctx diagnostic.DoctorCheckContext) []doctorBlockPopulation {
	tree := doctorTree(ctx)
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}
	var pops []doctorBlockPopulation
	for _, block := range blocks {
		peers, groups, _, err := buildPeerPopulationsCollectedInInstance(scopedTreeForBlock(tree, block), block.Instance, nil)
		// refuse-by-default: guards doctorCheckBGPPeerConfig -- a tree the engine refuses is that check's finding, not one of these.
		if err != nil {
			continue
		}
		pops = append(pops, doctorBlockPopulation{block: block, peers: peers, groups: groups})
	}
	return pops
}

func instanceConfigFindingDiagnostic(opPath string, finding reactor.ConfigFinding, severity diagnostic.Severity) diagnostic.Diagnostic {
	if opPath != configRootBGP {
		finding.Message = strings.Replace(finding.Message, "bgp ", opPath+" ", 1)
		finding.Fix = strings.Replace(finding.Fix, "set bgp ", "set "+opPath+" ", 1)
		finding.Fix = strings.Replace(finding.Fix, "delete bgp ", "delete "+opPath+" ", 1)
		finding.Fix = strings.Replace(finding.Fix, "update bgp ", "update "+opPath+" ", 1)
	}
	return configFindingDiagnostic(finding, severity)
}

// doctorCheckBGPPrefixData reports each family of each peer whose prefix
// limit data is older than 180 days (C8), the verdict the daemon's
// prefix-stale warning carries, before the daemon starts.
func doctorCheckBGPPrefixData(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	pops := doctorPopulationsByBlock(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- no bgp section, or one the engine refuses, which that check reports.
	if len(pops) == 0 {
		return nil
	}
	now := time.Now()
	var diags []diagnostic.Diagnostic
	for _, pop := range pops {
		for _, ps := range pop.peers {
			for _, finding := range reactor.PrefixStaleFindings(ps, now) {
				diags = append(diags, instanceConfigFindingDiagnostic(pop.block.OperatorPath, finding, diagnostic.SeverityWarning))
			}
		}
	}
	return diags
}

// doctorCheckBGPPeerComplete reports each configured peer the engine leaves
// unstarted because its configuration is incomplete (C13): one error per gap
// requiredFieldGaps finds, with the set of its path, then each peer the
// parser skipped for a reason no such gap names (`ip dynamic` on a peer, no
// local AS anywhere), with the command the parser's refusal carries.
func doctorCheckBGPPeerComplete(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}
	var diags []diagnostic.Diagnostic
	for _, block := range blocks {
		parsed, err := peerSettingsFromTree(scopedTreeForBlock(tree, block))
		// refuse-by-default: guards doctorCheckBGPPeerConfig -- a tree the engine refuses is that check's finding, not this one.
		if err != nil {
			continue
		}
		var gapPeers []string
		for _, gap := range requiredFieldGaps(parsed.schema, parsed.resolved) {
			gapPeers = append(gapPeers, gap.peer)
			fix := gap.fix()
			if block.Instance != "" {
				fix = strings.Replace(fix, "set bgp ", "set "+block.OperatorPath+" ", 1)
			}
			diags = append(diags, diagnostic.Diagnostic{
				Code:     reactor.CodeDoctorBGPPeerIncomplete,
				Severity: diagnostic.SeverityError,
				Message: block.OperatorPath + " peer " + gap.peer + " is not started: its configuration has no " +
					textbuf.Join(gap.path, " ") + ", which every session needs",
				Fix: fix,
			})
		}
		for _, skipped := range parsed.skipped {
			if slices.Contains(gapPeers, skipped.Name) {
				continue
			}
			fix := skipped.Fix
			if block.Instance != "" {
				fix = strings.Replace(fix, "set bgp ", "set "+block.OperatorPath+" ", 1)
				fix = strings.Replace(fix, "delete bgp ", "delete "+block.OperatorPath+" ", 1)
			}
			diags = append(diags, diagnostic.Diagnostic{
				Code:     reactor.CodeDoctorBGPPeerIncomplete,
				Severity: diagnostic.SeverityError,
				Message:  block.OperatorPath + " peer " + skipped.Name + " is not started: " + skipped.Reason,
				Fix:      fix,
			})
		}
	}
	return diags
}

// doctorCheckBGPDynamicGroup reports each dynamic group whose members cannot
// be built (C14): the accept path refuses every connection such a group
// takes, and logs each refusal under the same code.
func doctorCheckBGPDynamicGroup(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	pops := doctorPopulationsByBlock(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- no bgp section, or one the engine refuses, which that check reports.
	if len(pops) == 0 {
		return nil
	}
	var diags []diagnostic.Diagnostic
	for _, pop := range pops {
		for _, group := range pop.groups {
			finding, refused := reactor.DynamicGroupRefusalFinding(group)
			if !refused {
				continue
			}
			diags = append(diags, instanceConfigFindingDiagnostic(pop.block.OperatorPath, finding, diagnostic.SeverityError))
		}
	}
	return diags
}

// doctorCheckBGPBFDAuth reports each EBGP peer BFD advises with no BFD
// authentication (C21). RFC 5882 Section 10.2: "BFD authentication SHOULD
// be used and is strongly encouraged."
func doctorCheckBGPBFDAuth(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	pops := doctorPopulationsByBlock(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- no bgp section, or one the engine refuses, which that check reports.
	if len(pops) == 0 {
		return nil
	}
	profiles := bfdProfiles(doctorTree(ctx))
	authenticated := func(profile string) bool {
		entry, found := profiles[profile]
		if !found {
			return false
		}
		return entry.GetContainer("auth") != nil
	}
	var diags []diagnostic.Diagnostic
	for _, pop := range pops {
		for _, ps := range pop.peers {
			finding, unauthenticated := reactor.BFDEBGPNoAuthFinding(ps, authenticated)
			if !unauthenticated {
				continue
			}
			diags = append(diags, instanceConfigFindingDiagnostic(pop.block.OperatorPath, finding, diagnostic.SeverityWarning))
		}
	}
	return diags
}

// bfdProfiles answers the top-level `bfd { profile <name> { } }` entries of
// tree by name, none when the tree declares no bfd section.
func bfdProfiles(tree *config.Tree) map[string]*config.Tree {
	bfd := tree.GetContainer("bfd")
	if bfd == nil {
		return nil
	}
	return bfd.GetList("profile")
}

// doctorCheckBGPDefaultOriginate reports each family of each peer whose
// default-originate filter the configuration alone shows cannot gate the
// default route (C25): the daemon fails it closed and never sends the route.
func doctorCheckBGPDefaultOriginate(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	pops := doctorPopulationsByBlock(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- no bgp section, or one the engine refuses, which that check reports.
	if len(pops) == 0 {
		return nil
	}
	var diags []diagnostic.Diagnostic
	for _, pop := range pops {
		for _, ps := range pop.peers {
			for _, finding := range reactor.DefaultOriginateShapeFindings(ps, registeredFilterReads{}) {
				diags = append(diags, instanceConfigFindingDiagnostic(pop.block.OperatorPath, finding, diagnostic.SeverityError))
			}
		}
	}
	return diags
}

// registeredFilterReads answers whether a filter reads the raw UPDATE from
// the filter declarations of the in-tree plugin registrations, the only
// declarations a process with no daemon can read. An undeclared filter
// answers false, as the daemon's FilterReadsRaw does: its route fails at the
// filter call, which is not a shape this check judges.
type registeredFilterReads struct{}

// savedBGPDoctorFindings answers the fields by which the runtime phase knows
// a subject was covered by a post-config check over this same tree.
func savedBGPDoctorFindings(ctx diagnostic.DoctorCheckContext) []reactor.ConfigFinding {
	pops := doctorPopulationsByBlock(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- an absent or unbuildable BGP population has no saved peer rows for runtime to suppress.
	if len(pops) == 0 {
		return nil
	}
	now := time.Now()
	var findings []reactor.ConfigFinding
	for _, pop := range pops {
		for _, ps := range pop.peers {
			findings = append(findings, reactor.PrefixStaleFindings(ps, now)...)
			findings = append(findings, reactor.DefaultOriginateShapeFindings(ps, registeredFilterReads{})...)
		}
	}
	absences, err := policyAbsencesFromTree(doctorTree(ctx).Clone())
	if err == nil {
		for _, absent := range absences {
			subject := "bgp " + absent.Owner
			if strings.HasPrefix(absent.Owner, "network instance ") {
				subject = absent.Owner
			}
			findings = append(findings, reactor.ConfigFinding{
				Code: absent.Code, Subject: subject, Direction: absent.Direction, Fix: absent.Fix,
			})
		}
	}
	return findings
}

// FilterReadsRaw reports whether pluginName's registration declares
// filterName with the raw read.
func (registeredFilterReads) FilterReadsRaw(pluginName, filterName string) bool {
	reg := registry.LookupWithoutYANG(pluginName)
	if reg == nil {
		return false
	}
	for i := range reg.Filters {
		if reg.Filters[i].Name != filterName {
			continue
		}
		return slices.Contains(reg.Filters[i].Reads, rpc.FilterFieldRaw)
	}
	return false
}

// doctorCheckBGPRouteServerAttach reports each grant an rs-fast-path peer
// withholds from the route server (C27), through the reactor's own walks
// (reactor.RSRelayGrantFindings) over the delivery graph config validation
// compiles from the same tree.
func doctorCheckBGPRouteServerAttach(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree := doctorTree(ctx)
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}
	var diags []diagnostic.Diagnostic
	for _, block := range blocks {
		scoped := scopedTreeForBlock(tree, block)
		peers, groups, resolved, err := buildPeerPopulationsCollectedInInstance(scoped, block.Instance, nil)
		// refuse-by-default: guards doctorCheckBGPPeerConfig -- a tree the engine refuses is that check's finding, not this one.
		if err != nil {
			continue
		}
		busCtx, err := compileBGPBusContext(scoped, peers, groups, resolved, nil)
		// refuse-by-default: guards doctorCheckBGPPeerConfig -- a bus the commit refuses is that check's finding, not this one.
		if err != nil {
			continue
		}
		registrationName := endpointRegistrationNames(busCtx.endpoints)
		for _, ps := range peers {
			for _, finding := range reactor.RSRelayGrantFindings(busCtx.graph, busCtx.peerToAddr[ps], ps, registrationName) {
				diags = append(diags, instanceConfigFindingDiagnostic(block.OperatorPath, finding, diagnostic.SeverityWarning))
			}
		}
	}
	return diags
}

// endpointRegistrationNames answers, for a configured process name, the
// registry name it runs as, from the configuration's own endpoint block: an
// internal endpoint runs the first of its registry names that is registered
// (`internal rs { use bgp-rs }` runs bgp-rs), an external one runs a name only
// its Stage 1 declaration tells, so it answers "". A name no endpoint
// declares is answered as itself, as the reactor's process lookup does.
func endpointRegistrationNames(endpoints []plugin.PluginConfig) func(process string) string {
	return func(process string) string {
		for i := range endpoints {
			if endpoints[i].Name != process {
				continue
			}
			if !endpoints[i].Internal {
				return ""
			}
			for _, name := range plugin.RegistryNames(endpoints[i]) {
				if registry.Has(name) {
					return name
				}
			}
			return ""
		}
		return process
	}
}
