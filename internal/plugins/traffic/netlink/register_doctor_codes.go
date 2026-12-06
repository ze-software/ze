// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/traffic/netlink.

package trafficnetlink

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorTrafficIngressPolicerUnavailable = "doctor-traffic-ingress-policer-unavailable"
	codeDoctorTrafficIngressPolicerUnknown     = "doctor-traffic-ingress-policer-unknown"
	codeDoctorTrafficQdiscUnavailable          = "doctor-traffic-qdisc-unavailable"
	codeDoctorTrafficQdiscUnknown              = "doctor-traffic-qdisc-unknown"
	codeDoctorTrafficFilterUnavailable         = "doctor-traffic-filter-unavailable"
	codeDoctorTrafficFilterUnknown             = "doctor-traffic-filter-unknown"
	exampleDoctorJSON                          = "ze doctor --json"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorTrafficIngressPolicerUnavailable,
		Title: "Traffic control ingress policer kernel support unavailable",
		Description: "The configuration uses an ingress policer (subscriber upload policing) on the kernel backend, and the kernel lacks tc police / clsact / matchall support (CONFIG_NET_ACT_POLICE: act_police, sch_ingress, cls_matchall). " +
			"This is an ERROR: the daemon refuses to start. Remedy: load the required tc modules or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-traffic-ingress-policer-unavailable"},
		RelatedCodes: []string{codeDoctorTrafficIngressPolicerUnknown},
	},
	{
		Code:  codeDoctorTrafficIngressPolicerUnknown,
		Title: "Traffic control ingress policer support could not be determined",
		Description: "The configuration uses an ingress policer on the kernel backend and the probe for CONFIG_NET_ACT_POLICE gave no verdict because the kernel module and config sources could not be read. " +
			"This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-traffic-ingress-policer-unknown"},
		RelatedCodes: []string{codeDoctorTrafficIngressPolicerUnavailable},
	},
	{
		Code:  codeDoctorTrafficQdiscUnavailable,
		Title: "Traffic control queueing discipline kernel support unavailable",
		Description: "The configuration selects a tc queueing discipline on the kernel backend whose kernel module (CONFIG_NET_SCH_*) is neither built in nor loaded. " +
			"This is an ERROR: the daemon refuses to start. Remedy: load the named sch_* module or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-traffic-qdisc-unavailable"},
		RelatedCodes: []string{codeDoctorTrafficQdiscUnknown},
	},
	{
		Code:  codeDoctorTrafficQdiscUnknown,
		Title: "Traffic control queueing discipline support could not be determined",
		Description: "The configuration selects a tc queueing discipline on the kernel backend and the kernel capability probe gave no verdict because the kernel module and config sources could not be read. " +
			"This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-traffic-qdisc-unknown"},
		RelatedCodes: []string{codeDoctorTrafficQdiscUnavailable},
	},
	{
		Code:  codeDoctorTrafficFilterUnavailable,
		Title: "Traffic control classifier kernel support unavailable",
		Description: "The configuration uses a tc traffic-control filter on the kernel backend whose kernel classifier module (CONFIG_NET_CLS_FW or CONFIG_NET_CLS_U32) is neither built in nor loaded. " +
			"This is an ERROR: the daemon refuses to start. Remedy: load the named cls_* module or run Ze's runtime kernel.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-traffic-filter-unavailable"},
		RelatedCodes: []string{codeDoctorTrafficFilterUnknown},
	},
	{
		Code:  codeDoctorTrafficFilterUnknown,
		Title: "Traffic control classifier support could not be determined",
		Description: "The configuration uses a tc traffic-control filter on the kernel backend and the kernel capability probe gave no verdict because the kernel module and config sources could not be read. " +
			"This is a WARNING; the message carries the reason.",
		Examples:     []string{exampleDoctorJSON, "ze show diagnostic doctor-traffic-filter-unknown"},
		RelatedCodes: []string{codeDoctorTrafficFilterUnavailable},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: trafficnetlink: doctor code registration refused: " + err.Error())
		}
	}
}
