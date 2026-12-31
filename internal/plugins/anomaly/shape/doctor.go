// Design: docs/architecture/anomaly/anomaly-2-shape.md -- armed-mode readiness checks.
// Related: register.go -- DoctorChecks registration
//
// In armed mode the responder installs live nft rules via the firewall component.
// If no firewall is configured there is no backend to apply them to, so `ze doctor`
// warns rather than letting arm attempts silently fail to reach the kernel. An
// armed responder also needs the detector that reports anomalies to it, so a
// second check warns while `anomaly detect` is not enabled.

package shape

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func checkFirewall(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards init -- a doctor run that holds no parsed configuration has no shape section to judge
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	as := tree.GetContainerPath(configRoot)
	// Only armed mode enforces; shadow logs and installs nothing.
	if !leafIs(as, fieldMode, ModeArmed) {
		return nil
	}
	if tree.GetContainer("firewall") != nil {
		return nil
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorAnomalyShapeArmedNoFirewall,
		Fix:      "set firewall backend kernel",
		Severity: "warning",
		Message:  "anomaly-shape is in armed mode but no firewall is configured; armed per-source rate-limits cannot be applied to the kernel",
	}}
}

// The registration names of the plugins checkDetector offers commands of. The
// responder imports neither.
// enumeration: exempt (these are the plugins this check chose to offer commands of, and one a build left out is absent from the registry, so no lookup can supply its name)
const (
	detectorPlugin   = "anomaly-detect"
	flowExportPlugin = "flow-export"
)

// vppDataPlane is the `interface backend` value under which no flow record
// reaches the detector.
const vppDataPlane = "vpp"

// shadowFix is the fix when no command can feed the responder.
const shadowFix = "set anomaly shape mode shadow"

// checkDetector warns when the responder is armed and `anomaly detect enabled`
// is not true: it acts only on the anomalies reported to it. Shadow mode and
// the kill switch install nothing in any case, so they are not reported.
func checkDetector(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards init -- a doctor run that holds no parsed configuration has no shape section to judge
	if !ok {
		return nil
	}
	responder := tree.GetContainerPath(configRoot)
	if !leafIs(responder, fieldMode, ModeArmed) {
		return nil
	}
	if leafIs(responder, fieldKillSwitch, "true") {
		return nil
	}
	if leafIs(tree.GetContainerPath("anomaly/detect"), "enabled", "true") {
		return nil
	}
	fix, advice := detectorRemedy(tree)
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorAnomalyShapeNoDetector,
		Fix:      fix,
		Severity: "warning",
		Message: "anomaly shape is armed and acts on no source, because `anomaly detect enabled` is not true. The detector reports each anomaly " +
			"to the responder of the same router, and the detector of another router does not reach it. This warning does not apply if " +
			"another plugin on this router publishes the anomaly events. " + advice,
	}}
}

// detectorRemedy answers the fix, and the words that introduce it. The fix holds
// only commands this build has and accepts. The detector scores flow records
// alone, and only `flow-export conntrack` produces them, so where that source
// is missing the fix puts the responder in shadow mode.
func detectorRemedy(tree *config.Tree) (fix, advice string) {
	noDetector, absent := registry.BuiltWithoutAll(detectorPlugin)
	if absent {
		return shadowFix, "No command turns the detector on, because " + noDetector + ". Install a build that has it, or put the responder in shadow mode"
	}
	noSource, absent := registry.BuiltWithoutAll(flowExportPlugin)
	if absent {
		return shadowFix, "Turning the detector on does not help here: it reads flow records, only `flow-export conntrack` produces them, and " +
			noSource + ". Install a build that has it, or put the responder in shadow mode"
	}
	if config.PrimaryDataPlaneIs(tree, vppDataPlane) {
		return shadowFix, "Turning the detector on does not help here: it reads flow records, and Ze has no source of them on VPP " +
			"(`interface backend vpp`). Put the responder in shadow mode on this data plane"
	}
	const enableDetector = "set anomaly detect enabled true"
	if leafIs(tree.GetContainerPath("flow-export/conntrack"), "enabled", "true") {
		return enableDetector, "The fix turns the detector on"
	}
	return enableDetector + "\nset flow-export conntrack enabled true", "The fix turns the detector on, and enables the flow records it reads"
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
