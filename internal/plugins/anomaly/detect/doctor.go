// Design: docs/architecture/anomaly/anomaly-1-detect.md -- feature-source readiness check.
//
// The detector consumes trafficfeature, whose aggregator keeps flow records only
// (source, destination and port of each flow). Their one publisher is the
// conntrack worker of flow-export. traffic-usage publishes on the same feed and
// is no substitute: it counts bytes per address, and the aggregator drops that.
// Without `flow-export conntrack enabled true` the detector scores nothing and
// reports no incident. `ze doctor` warns rather than leaving the gap silent.

package detect

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// conntrackPath is the flow-export container whose enabled leaf starts the
// worker that publishes flow records.
const conntrackPath = "flow-export/conntrack"

// severityWarning is the severity of every finding this plugin reports.
const severityWarning = "warning"

// vppDataPlane is the `interface backend` value under which conntrack sees none
// of the forwarded traffic, so Ze refuses to enable it there.
const vppDataPlane = "vpp"

// featureSourceOffFix is the fix when no command can feed the detector.
const featureSourceOffFix = "set anomaly detect enabled false"

// checkFeatureSource warns when `anomaly detect enabled` is true and
// `flow-export conntrack enabled` is not. It reads the leaf, not the container:
// a flow-export block with conntrack off publishes no flow record. It does not
// read `traffic usage`, whose byte counts never reach the detector. On VPP, and
// in a build without flow-export, no command can feed the detector, so the fix
// turns it off.
func checkFeatureSource(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	if !enabledTrue(tree.GetContainerPath(configRoot)) {
		return nil
	}
	if config.PrimaryDataPlaneIs(tree, vppDataPlane) {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorAnomalyDetectNoFeatureSource,
			Fix:      featureSourceOffFix,
			Severity: severityWarning,
			Message: "anomaly detect is enabled and no incident will be reported, because Ze has no source of flow records on VPP " +
				"(`interface backend vpp`). `flow-export conntrack` reads the Linux kernel, which sees none of the traffic VPP forwards. " +
				"Turn the detector off on this data plane",
		}}
	}
	if enabledTrue(tree.GetContainerPath(conntrackPath)) {
		return nil
	}
	phrase, absent := registry.BuiltWithoutAll(flowExportPlugin)
	if absent {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorAnomalyDetectNoFeatureSource,
			Fix:      featureSourceOffFix,
			Severity: severityWarning,
			Message: "anomaly detect is enabled and no incident will be reported, because " + phrase + ". " +
				"The detector reads flow records, and only `flow-export conntrack` produces them. " +
				"Install a build that has it, or turn the detector off",
		}}
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorAnomalyDetectNoFeatureSource,
		Fix:      "set flow-export conntrack enabled true",
		Severity: severityWarning,
		Message: "anomaly detect is enabled and `flow-export conntrack enabled` is not true, so no incident will be reported. " +
			"The detector reads flow records, and only flow-export conntrack produces them. `traffic usage` is no substitute: " +
			"it counts bytes per address, and the detector needs the source, destination and port of each flow",
	}}
}

// enabledTrue reports whether container holds `enabled true`. An absent
// container or leaf is false, the YANG default of both leaves read here
// (ze-anomaly-detect-conf.yang, ze-flowexport-conf.yang).
func enabledTrue(container *config.Tree) bool {
	if container == nil {
		return false
	}
	value, ok := container.Get(enabledLeaf)
	return ok && value == boolTrue
}
