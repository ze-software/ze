// Design: docs/architecture/ddos/cp-survival-5-detect-5-characterization.md -- a responder reports the detector it does not have
// Related: register.go -- DoctorChecks registration (ddos-local-detector)
// Related: responder.go -- onDetected, onCharacterized, the only two paths that install a drop

package local

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// vppDataPlane is the `interface backend` value under which nothing names the
// victim of an attack, so a detector turned on there feeds this responder
// nothing.
const vppDataPlane = "vpp"

// The registration names of the plugins this check offers commands of. The
// responder imports none of them.
// enumeration: exempt (these are the plugins this check chose to offer commands of, and one a build left out is absent from the registry, so no lookup can supply its name)
const (
	detectorPlugin     = "ddos-detect"
	flowExportPlugin   = "flow-export"
	trafficUsagePlugin = "traffic-usage"
)

// removeResponderFix is the fix when no command can feed the responder.
const removeResponderFix = "delete ddos local"

// detectorCheck reports a responder told to drop attacks that no detector
// reports to it.
var detectorCheck = registry.DoctorCheckDef{
	Name:         "ddos-local-detector",
	Phase:        rpc.DoctorPhasePostConfig,
	Order:        763,
	Dependencies: []string{"config-loaded"},
	Platforms:    []string{"any"},
	Codes:        []string{codeDoctorDDoSLocalNoDetector},
	Check:        checkDetector,
}

// checkDetector warns when `ddos local response-level` is enforce and `ddos
// detect enabled` is not true. In alert, the default, the responder installs no
// drop in any case, so there is nothing to report.
func checkDetector(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards detectorCheck -- a doctor run that holds no parsed configuration has no local section to judge
	if !ok {
		return nil
	}
	if !leafIs(tree.GetContainerPath(configRoot), "response-level", responseEnforce) {
		return nil
	}
	if leafIs(tree.GetContainerPath("ddos/detect"), "enabled", "true") {
		return nil
	}
	fix, advice := detectorRemedy(tree)
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorDDoSLocalNoDetector,
		Fix:      fix,
		Severity: "warning",
		Message:  "ddos local drops no attack, because " + ddosevent.DetectorOffCause + ". " + advice,
	}}
}

// detectorRemedy answers the fix, and the words that introduce it. The fix holds
// only commands this build has and accepts, and it gives the detector a source
// that names the victim, so the detector's own ddos-detect-flow-source check has
// nothing to add. Where no command gives it one, the fix removes the responder,
// or the words ask for the interface `traffic usage` needs.
func detectorRemedy(tree *config.Tree) (fix, advice string) {
	noDetector, absent := registry.BuiltWithoutAll(detectorPlugin)
	if absent {
		return removeResponderFix, "No command turns the detector on, because " + noDetector + ". Install a build that has it, or remove the responder"
	}
	noSource, absent := registry.BuiltWithoutAll(flowExportPlugin, trafficUsagePlugin)
	if absent {
		return removeResponderFix, "This ze refuses `ddos detect enabled true`. The detector needs `flow-export` or `traffic usage`, and " +
			noSource + ". Install a build that has one of them, or remove the responder"
	}
	if config.PrimaryDataPlaneIs(tree, vppDataPlane) {
		return removeResponderFix, "Turning the detector on does not help here: it cannot name the victim of an attack on VPP " +
			"(`interface backend vpp`), and the responder drops nothing without a victim. Remove the responder on this data plane"
	}

	const turnOn = "The fix turns the detector on"
	usage := tree.GetContainerPath("traffic/usage").ToMap()
	if ddosevent.TrafficUsageNamesVictim(usage) {
		return ddosevent.EnableDetectorCommand, turnOn
	}
	if registry.Has(flowExportPlugin) {
		fixes := []string{ddosevent.EnableDetectorCommand}
		// characterize-enable defaults true, so only a written false turns it off.
		if leafIs(tree.GetContainerPath("ddos/detect"), "characterize-enable", "false") {
			fixes = append(fixes, "set ddos detect characterize-enable true")
		}
		if !leafIs(tree.GetContainerPath("flow-export/conntrack"), "enabled", "true") {
			fixes = append(fixes, "set flow-export conntrack enabled true")
		}
		if len(fixes) == 1 {
			return fixes[0], turnOn
		}
		return strings.Join(fixes, "\n"), turnOn + ", and gives it the flow records it reads the victim from"
	}
	usageFix, interfaceListed := ddosevent.TrafficUsageVictimFix(usage)
	if interfaceListed {
		return ddosevent.EnableDetectorCommand + "\n" + usageFix, turnOn + ", and gives it the address counts it reads the victim from"
	}
	return ddosevent.EnableDetectorCommand, turnOn + ". To name the victim, " + ddosevent.TrafficUsageInterfaceRequest
}

// leafIs reports whether container holds leaf with exactly value. An absent
// container or leaf holds no value.
func leafIs(container *config.Tree, leaf, value string) bool {
	if container == nil {
		return false
	}
	held, ok := container.Get(leaf)
	return ok && held == value
}
