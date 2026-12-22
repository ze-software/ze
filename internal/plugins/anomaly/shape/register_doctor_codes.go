// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/anomaly/shape.

package shape

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorAnomalyShapeArmedNoFirewall = "doctor-anomaly-shape-armed-no-firewall"
	codeDoctorAnomalyShapeNoDetector      = "doctor-anomaly-shape-no-detector"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorAnomalyShapeArmedNoFirewall,
		Title:       "Anomaly responder armed without a firewall",
		Description: "anomaly-shape is in armed mode but no firewall is configured. The responder installs live per-source rate-limit rules via the firewall component; with no firewall the armed actions cannot be applied to the kernel, so autonomous mitigation silently does nothing. Configure a firewall, or keep the responder in shadow mode.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-anomaly-shape-armed-no-firewall"},
	},
	{
		Code:        codeDoctorAnomalyShapeNoDetector,
		Title:       "Anomaly responder armed without a detector",
		Description: "`anomaly shape mode` is armed and `anomaly detect enabled` is not true. The responder acts only on the anomalies it hears of, and the detector on the same router reports them to it. The detector of another router does not reach it. So no source is limited or dropped. The finding's fix turns the detector on with `set anomaly detect enabled true`, and enables the flow records it reads with `set flow-export conntrack enabled true` when they are not enabled. On VPP (`interface backend vpp`), and in a ze built without `flow-export`, nothing gives the detector flow records, so the fix puts the responder in shadow mode with `set anomaly shape mode shadow`. The warning does not apply if another plugin on this router publishes the anomaly events. Shadow mode, the default, and `kill-switch true` install nothing in any case, and are not reported.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-anomaly-shape-no-detector"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: shape: doctor code registration refused: " + err.Error())
		}
	}
}
