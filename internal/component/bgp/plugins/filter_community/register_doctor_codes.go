// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/filter_community.

package filter_community

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPBlackholeWithheld fires when blackhole-tagged routes reach a
	// destination peer that has not opted into RFC 7999 BLACKHOLE propagation.
	codeDoctorBGPBlackholeWithheld = "doctor-bgp-blackhole-withheld"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPBlackholeWithheld,
		Title: "BLACKHOLE-tagged BGP routes are withheld from a peer without agreement",
		Description: "Routes carrying the RFC 7999 BLACKHOLE well-known community reach a destination peer that has not " +
			"declared BLACKHOLE agreement, so Ze withholds them per RFC 7999. Remedy: configure the BLACKHOLE agreement leaf " +
			"on that destination peer if you intend to propagate blackhole routes to it.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPBlackholeWithheld},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-filter-community: doctor code registration refused: " + err.Error())
		}
	}
}
