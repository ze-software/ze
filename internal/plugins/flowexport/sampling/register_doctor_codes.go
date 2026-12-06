// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/flowexport/sampling.

package sampling

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorFlowexportSamplingUnavailable = "doctor-flowexport-sampling-unavailable"
	codeDoctorFlowexportSamplingUnknown     = "doctor-flowexport-sampling-unknown"
	exampleDoctorJSON                       = "ze doctor --json"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorFlowexportSamplingUnavailable,
		Title: "Flow-export tc packet sampling kernel support unavailable",
		Description: "Flow-export packet sampling is configured on the kernel backend, and the kernel lacks tc sample / psample support (CONFIG_NET_ACT_SAMPLE: act_sample, psample, sch_ingress, cls_matchall). " +
			"This is an ERROR: the daemon refuses to start. Remedy: load the required sampling modules or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-flowexport-sampling-unavailable"},
		RelatedCodes: []string{codeDoctorFlowexportSamplingUnknown},
	},
	{
		Code:  codeDoctorFlowexportSamplingUnknown,
		Title: "Flow-export tc packet sampling support could not be determined",
		Description: "Flow-export packet sampling is configured and the probe for CONFIG_NET_ACT_SAMPLE gave no verdict because the kernel module and config sources could not be read. " +
			"This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-flowexport-sampling-unknown"},
		RelatedCodes: []string{codeDoctorFlowexportSamplingUnavailable},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: sampling: doctor code registration refused: " + err.Error())
		}
	}
}
