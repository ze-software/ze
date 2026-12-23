// Design: docs/architecture/ddos/cp-survival-5-detect-5-characterization.md -- FlowSpec announces on the characterized event only
// Related: doctor.go -- the announcement-record checks of the same plugin
// Related: responder.go -- onCharacterized, onDetected

package flowspec

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// vppDataPlane is the `interface backend` value under which nothing records the
// flows of the forwarded traffic.
const vppDataPlane = "vpp"

// The registration names of the plugins this check offers commands of. The
// responder hears the detector and reads neither flow source: the detector
// does, and declares the edges.
// enumeration: exempt (these are the plugins this check chose to offer commands of, and one a build left out is absent from the registry, so no lookup can supply its name)
const (
	detectorPlugin     = "ddos-detect"
	flowExportPlugin   = "flow-export"
	trafficUsagePlugin = "traffic-usage"
)

// anyPlatform is the platform of a check that reads the configuration or the
// state store, and nothing of the operating system.
const anyPlatform = "any"

// removeResponderFix is the fix when no command can feed the responder.
const removeResponderFix = "delete ddos flowspec"

// The commands that let `flow-export conntrack` feed the detector.
const (
	enableCharacterizeFix = "set ddos detect characterize-enable true"
	enableConntrackFix    = "set flow-export conntrack enabled true"
)

// usageNeed says what makes `traffic usage` name a victim.
const usageNeed = "`traffic usage` with `track-ip` true on a listed interface that is not disabled"

// flowDataCheck reports a FlowSpec responder that can never act, because the
// detector is off or no flow record reaches it. The responder announces on
// AttackCharacterized (onCharacterized), and the detector emits that event only
// from the flows `flow-export conntrack` records. `traffic usage` names the
// victim and yields no flow, so it is not enough here, while it does satisfy
// the detector's own ddos-detect-flow-source check. The blackhole-fallback rule
// is the reverse: it needs `traffic usage`, so a responder fed by conntrack
// alone is reported when its fallback can never act.
var flowDataCheck = diagnostic.DoctorCheck{
	Name:         "ddos-flowspec-flow-data",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        762,
	Component:    Name,
	Dependencies: []string{"config-loaded"},
	Platforms:    []string{anyPlatform},
	Codes: []string{
		codeDoctorDDoSFlowspecNoDetector, codeDoctorDDoSFlowspecNoFlowData, codeDoctorDDoSFlowspecFallbackNoVictim,
	},
	Check: checkFlowData,
}

// checkFlowData answers flowDataCheck from the configuration doctor read. While
// the detector is off, that is the finding, and the flow data is not judged.
// Every fix holds only commands this build has and the operator can paste as
// they are.
func checkFlowData(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards flowDataCheck -- a doctor run that holds no parsed configuration has no flowspec section to judge
	if !ok {
		return nil
	}
	responder := tree.GetContainerPath(configRoot)
	if responder == nil {
		return nil
	}
	detect := tree.GetContainerPath("ddos/detect")
	if !leafIs(detect, "enabled", "true") {
		return detectorOffFinding(tree, responder)
	}
	if config.PrimaryDataPlaneIs(tree, vppDataPlane) {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorDDoSFlowspecNoFlowData,
			Severity: diagnostic.SeverityWarning,
			Message: "ddos flowspec can build no rule for any attack, because Ze has no source of flow records on VPP (`interface backend vpp`). " +
				"`flow-export conntrack` and `traffic usage` read the Linux kernel, which sees none of the traffic VPP forwards. " +
				"Remove the responder on this data plane",
			Fix: removeResponderFix,
		}}
	}
	usage := tree.GetContainerPath("traffic/usage").ToMap()
	victimNamed := ddosevent.TrafficUsageNamesVictim(usage)
	fallbackWanted := leafIs(responder, "response-level", responseEnforce) && leafIs(responder, "blackhole-fallback", "true")
	fallbackStarved := fallbackWanted && !victimNamed
	noFlowExport, absent := registry.BuiltWithoutAll(flowExportPlugin)
	if absent {
		fix, message := remedyWithoutFlowExport(usage, noFlowExport, fallbackStarved, fallbackWanted && victimNamed)
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorDDoSFlowspecNoFlowData,
			Severity: diagnostic.SeverityWarning,
			Message:  message,
			Fix:      fix,
		}}
	}
	hasUsage := registry.Has(trafficUsagePlugin)
	var causes, fixes []string
	// characterize-enable defaults true, so only a written false turns it off.
	if leafIs(detect, "characterize-enable", "false") {
		causes = append(causes, "`ddos detect characterize-enable` is false")
		fixes = append(fixes, enableCharacterizeFix)
	}
	if !leafIs(tree.GetContainerPath("flow-export/conntrack"), "enabled", "true") {
		cause := "`flow-export conntrack enabled` is not true"
		if hasUsage {
			cause += " (`traffic usage` records no flow)"
		}
		causes = append(causes, cause)
		fixes = append(fixes, enableConntrackFix)
	}
	if len(causes) == 0 {
		if !fallbackStarved {
			return nil
		}
		fix, message := fallbackRemedy(usage)
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorDDoSFlowspecFallbackNoVictim,
			Severity: diagnostic.SeverityWarning,
			Message:  message,
			Fix:      fix,
		}}
	}
	message := flowDataMessage(responder, victimNamed, hasUsage, strings.Join(causes, " and "))
	if fallbackStarved && hasUsage {
		usageFix, interfaceListed := ddosevent.TrafficUsageVictimFix(usage)
		if interfaceListed {
			fixes = append(fixes, usageFix)
		} else {
			message += ". To make the fallback act too, " + ddosevent.TrafficUsageInterfaceRequest
		}
	}
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorDDoSFlowspecNoFlowData,
		Severity: diagnostic.SeverityWarning,
		Message:  message,
		Fix:      strings.Join(fixes, "\n"),
	}}
}

// detectorOffFinding answers the finding of a responder that announces rules for
// attacks while `ddos detect enabled` is not true. In alert, the default, the
// responder announces nothing in any case, so there is nothing to report.
func detectorOffFinding(tree, responder *config.Tree) []diagnostic.Diagnostic {
	if !leafIs(responder, "response-level", responseEnforce) {
		return nil
	}
	fix, advice := detectorOffRemedy(tree, responder)
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorDDoSFlowspecNoDetector,
		Severity: diagnostic.SeverityWarning,
		Message:  "ddos flowspec announces no rule for any attack, because " + ddosevent.DetectorOffCause + ". " + advice,
		Fix:      fix,
	}}
}

// detectorOffRemedy answers the fix, and the words that introduce it. The fix
// turns the detector on and enables the sources the configured rules need, so
// the flow data findings of checkFlowData do not follow it. Where the build or
// the data plane lets no rule be announced even then, the fix removes the
// responder.
func detectorOffRemedy(tree, responder *config.Tree) (fix, advice string) {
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
		return removeResponderFix, "Turning the detector on does not help here: Ze has no source of flow records on VPP " +
			"(`interface backend vpp`), and the responder can build no rule without them. Remove the responder on this data plane"
	}
	fallbackWanted := leafIs(responder, "blackhole-fallback", "true")
	noFlowExport, absent := registry.BuiltWithoutAll(flowExportPlugin)
	if absent && !fallbackWanted {
		return removeResponderFix, "Turning the detector on does not help here: only `flow-export conntrack` records the flow data a rule is built " +
			"from, and " + noFlowExport + ". Install a build that has it, or remove the responder"
	}

	fixes := []string{ddosevent.EnableDetectorCommand}
	if !absent {
		if leafIs(tree.GetContainerPath("ddos/detect"), "characterize-enable", "false") {
			fixes = append(fixes, enableCharacterizeFix)
		}
		if !leafIs(tree.GetContainerPath("flow-export/conntrack"), "enabled", "true") {
			fixes = append(fixes, enableConntrackFix)
		}
	}
	ask := ""
	usage := tree.GetContainerPath("traffic/usage").ToMap()
	if fallbackWanted && registry.Has(trafficUsagePlugin) && !ddosevent.TrafficUsageNamesVictim(usage) {
		usageFix, interfaceListed := ddosevent.TrafficUsageVictimFix(usage)
		if interfaceListed {
			fixes = append(fixes, usageFix)
		} else {
			ask = ". To make the `blackhole-fallback` rule act, " + ddosevent.TrafficUsageInterfaceRequest
		}
	}
	advice = "The fix turns the detector on"
	if len(fixes) > 1 {
		advice += ", and enables the sources the rules are built from"
	}
	return strings.Join(fixes, "\n"), advice + ask
}

// fallbackRemedy answers the fix and the message of a responder whose rules are
// fed and whose blackhole-fallback has no victim. Only `traffic usage` names
// one early enough, so a build without it can only turn the fallback off.
func fallbackRemedy(usage map[string]any) (fix, message string) {
	const (
		never = "ddos flowspec never announces the `blackhole-fallback` rule. The fallback answers a critical attack before the flow data " +
			"of the attack is read, and "
		others = "The rules built from flow data are still announced"
	)
	phrase, absent := registry.BuiltWithoutAll(trafficUsagePlugin)
	if absent {
		return "set ddos flowspec blackhole-fallback false", never + "only `traffic usage` names the victim that early, but " + phrase + ". " +
			others + ". Install a build that has it, or turn the fallback off"
	}
	message = never + "nothing names the victim that early: only " + usageNeed + " does. " + others
	usageFix, interfaceListed := ddosevent.TrafficUsageVictimFix(usage)
	if interfaceListed {
		return usageFix, message
	}
	return ddosevent.ShowInterfacesCommand, message + ". To make the fallback act, " + ddosevent.TrafficUsageInterfaceRequest +
		". The command shows the interface names"
}

// remedyWithoutFlowExport answers the fix and the message in a build that has
// no flow-export plugin, where no command can feed the rules built from flow
// data. noFlowExport is the words that name the missing build tag. `traffic
// usage` can still feed the blackhole-fallback rule, so its commands are the fix
// while the fallback is starved. The build has them: one with neither source
// refuses `ddos detect enabled true` (ConfigNeeds, detect/register.go), so
// doctor reports the refused configuration and never runs this check. Otherwise
// the message names the build tag and the fix removes the responder. fallbackActs
// says that the fallback rule is announced today.
func remedyWithoutFlowExport(usage map[string]any, noFlowExport string, fallbackStarved, fallbackActs bool) (fix, message string) {
	if fallbackStarved {
		message = "ddos flowspec announces no rule for any attack. This ze has no `flow-export conntrack`, which records the flow data of an " +
			"attack, so only the `blackhole-fallback` rule can be announced, for a critical attack. That rule needs a victim, and only " +
			usageNeed + " names one"
		usageFix, interfaceListed := ddosevent.TrafficUsageVictimFix(usage)
		if interfaceListed {
			return usageFix, message
		}
		return ddosevent.ShowInterfacesCommand, message + ". To make the fallback act, " + ddosevent.TrafficUsageInterfaceRequest +
			". The command shows the interface names"
	}
	message = "ddos flowspec can build no rule from the flow data of an attack, because only `flow-export conntrack` records that data and " +
		noFlowExport + ". "
	if fallbackActs {
		return removeResponderFix, message + "It still announces the blackhole-fallback rule for a critical attack. Leave the responder on if " +
			"that rule is enough. The command removes it, and is for an operator who needs the other rules and uses another tool for them"
	}
	return removeResponderFix, message + "Install a build that has flow-export, or remove the responder"
}

// flowDataMessage says what the responder does without flow data. cause names
// the settings that starve it. victimNamed says whether `traffic usage` gives
// the detector the victim address, and hasUsage whether this build has
// `traffic usage` at all: a build without it is not told to use it.
//
// The answer follows the responder: only `enforce` announces (onDetected,
// onCharacterized), and announce refuses a rule with no victim. The
// blackhole-fallback rule is built from the fast AttackDetected event, whose
// victim comes from `traffic usage` alone (detect characterizeTarget).
func flowDataMessage(responder *config.Tree, victimNamed, hasUsage bool, cause string) string {
	if !leafIs(responder, "response-level", responseEnforce) {
		return "ddos flowspec announces no rule for any attack, because `ddos flowspec response-level` is alert, which only logs the rule " +
			"it would announce. It logs none either, because it builds that rule from the flow data of the attack and " + cause +
			". To announce rules, also run `set ddos flowspec response-level enforce`"
	}
	const needsFlowData = "it builds a rule from the flow data of the attack and "
	if !leafIs(responder, "blackhole-fallback", "true") {
		return "ddos flowspec announces no rule for any attack, because " + needsFlowData + cause
	}
	if !victimNamed {
		message := "ddos flowspec announces no rule for any attack, because " + needsFlowData + cause +
			". `blackhole-fallback` announces none either, because nothing names the victim of a critical attack before its flow data is read"
		if hasUsage {
			message += ": only " + usageNeed + " does"
		}
		return message
	}
	return "ddos flowspec announces only the blackhole-fallback rule for a critical attack, and no rule for any other, because " +
		needsFlowData + cause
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
