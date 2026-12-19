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

// doctorPopulations builds the peers and dynamic groups of the supplied tree
// on a clone, because the build prunes inactive nodes in place and the runner
// shares the tree with every later check. ok is false when there is no bgp
// section or the engine refuses it.
func doctorPopulations(ctx diagnostic.DoctorCheckContext) (peers []*reactor.PeerSettings, groups []*reactor.DynamicGroupConfig, ok bool) {
	tree := doctorTree(ctx)
	if tree == nil {
		return nil, nil, false
	}
	if tree.GetContainer("bgp") == nil {
		return nil, nil, false
	}
	peers, groups, _, err := buildPeerPopulationsWithResolved(tree.Clone())
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- a tree the engine refuses is that check's finding, not one of these.
	if err != nil {
		return nil, nil, false
	}
	return peers, groups, true
}

// doctorCheckBGPPrefixData reports each family of each peer whose prefix
// limit data is older than 180 days (C8), the verdict the daemon's
// prefix-stale warning carries, before the daemon starts.
func doctorCheckBGPPrefixData(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	peers, _, ok := doctorPopulations(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- no bgp section, or one the engine refuses, which that check reports.
	if !ok {
		return nil
	}
	now := time.Now()
	var diags []diagnostic.Diagnostic
	for _, ps := range peers {
		for _, finding := range reactor.PrefixStaleFindings(ps, now) {
			diags = append(diags, configFindingDiagnostic(finding, diagnostic.SeverityWarning))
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
	if tree == nil {
		return nil
	}
	if tree.GetContainer("bgp") == nil {
		return nil
	}
	parsed, err := peerSettingsFromTree(tree.Clone())
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- a tree the engine refuses is that check's finding, not this one.
	if err != nil {
		return nil
	}
	var diags []diagnostic.Diagnostic
	var gapPeers []string
	for _, gap := range requiredFieldGaps(parsed.schema, parsed.resolved) {
		gapPeers = append(gapPeers, gap.peer)
		diags = append(diags, diagnostic.Diagnostic{
			Code:     reactor.CodeDoctorBGPPeerIncomplete,
			Severity: diagnostic.SeverityError,
			Message: "bgp peer " + gap.peer + " is not started: its configuration has no " +
				textbuf.Join(gap.path, " ") + ", which every session needs",
			Fix: gap.fix(),
		})
	}
	for _, skipped := range parsed.skipped {
		if slices.Contains(gapPeers, skipped.Name) {
			continue
		}
		diags = append(diags, diagnostic.Diagnostic{
			Code:     reactor.CodeDoctorBGPPeerIncomplete,
			Severity: diagnostic.SeverityError,
			Message:  "bgp peer " + skipped.Name + " is not started: " + skipped.Reason,
			Fix:      skipped.Fix,
		})
	}
	return diags
}

// doctorCheckBGPDynamicGroup reports each dynamic group whose members cannot
// be built (C14): the accept path refuses every connection such a group
// takes, and logs each refusal under the same code.
func doctorCheckBGPDynamicGroup(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	_, groups, ok := doctorPopulations(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- no bgp section, or one the engine refuses, which that check reports.
	if !ok {
		return nil
	}
	var diags []diagnostic.Diagnostic
	for _, group := range groups {
		finding, refused := reactor.DynamicGroupRefusalFinding(group)
		if !refused {
			continue
		}
		diags = append(diags, configFindingDiagnostic(finding, diagnostic.SeverityError))
	}
	return diags
}

// doctorCheckBGPBFDAuth reports each EBGP peer BFD advises with no BFD
// authentication (C21). RFC 5882 Section 10.2: "BFD authentication SHOULD
// be used and is strongly encouraged."
func doctorCheckBGPBFDAuth(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	peers, _, ok := doctorPopulations(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- no bgp section, or one the engine refuses, which that check reports.
	if !ok {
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
	for _, ps := range peers {
		finding, unauthenticated := reactor.BFDEBGPNoAuthFinding(ps, authenticated)
		if !unauthenticated {
			continue
		}
		diags = append(diags, configFindingDiagnostic(finding, diagnostic.SeverityWarning))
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
	peers, _, ok := doctorPopulations(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- no bgp section, or one the engine refuses, which that check reports.
	if !ok {
		return nil
	}
	var diags []diagnostic.Diagnostic
	for _, ps := range peers {
		for _, finding := range reactor.DefaultOriginateShapeFindings(ps, registeredFilterReads{}) {
			diags = append(diags, configFindingDiagnostic(finding, diagnostic.SeverityError))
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
	peers, _, ok := doctorPopulations(ctx)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- an absent or unbuildable BGP population has no saved peer rows for runtime to suppress.
	if !ok {
		return nil
	}
	now := time.Now()
	var findings []reactor.ConfigFinding
	for _, ps := range peers {
		findings = append(findings, reactor.PrefixStaleFindings(ps, now)...)
		findings = append(findings, reactor.DefaultOriginateShapeFindings(ps, registeredFilterReads{})...)
	}
	absences, err := policyAbsencesFromTree(doctorTree(ctx).Clone())
	if err == nil {
		for _, absent := range absences {
			findings = append(findings, reactor.ConfigFinding{
				Code: absent.Code, Subject: "bgp " + absent.Owner, Direction: absent.Direction, Fix: absent.Fix,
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
	if tree == nil {
		return nil
	}
	if tree.GetContainer("bgp") == nil {
		return nil
	}
	cloned := tree.Clone()
	peers, groups, resolved, err := buildPeerPopulationsWithResolved(cloned)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- a tree the engine refuses is that check's finding, not this one.
	if err != nil {
		return nil
	}
	busCtx, err := compileBGPBusContext(cloned, peers, groups, resolved, nil)
	// refuse-by-default: guards doctorCheckBGPPeerConfig -- a bus the commit refuses is that check's finding, not this one.
	if err != nil {
		return nil
	}
	registrationName := endpointRegistrationNames(busCtx.endpoints)
	var diags []diagnostic.Diagnostic
	for _, ps := range peers {
		for _, finding := range reactor.RSRelayGrantFindings(busCtx.graph, busCtx.peerToAddr[ps], ps, registrationName) {
			diags = append(diags, configFindingDiagnostic(finding, diagnostic.SeverityWarning))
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
