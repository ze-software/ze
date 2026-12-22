// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/anomaly/detect.

package detect

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorAnomalyDetectNoFeatureSource = "doctor-anomaly-detect-no-feature-source"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorAnomalyDetectNoFeatureSource,
		Title:       "Anomaly detector has no feature source",
		Description: "`anomaly detect enabled` is true and `flow-export conntrack enabled` is not, so no incident will be reported. The detector reads flow records, and only flow-export conntrack produces them. `traffic usage` is no substitute: it counts bytes per address, and the detector needs the source, destination and port of each flow. Fix: set flow-export conntrack enabled true. Two cases have no such fix, and there the detector is turned off with set anomaly detect enabled false. On VPP (`interface backend vpp`) Ze has no source of flow records, because conntrack reads the Linux kernel. A ze built without flow-export has no conntrack export to enable, and the finding names the missing build tag.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-anomaly-detect-no-feature-source"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: detect: doctor code registration refused: " + err.Error())
		}
	}
}
