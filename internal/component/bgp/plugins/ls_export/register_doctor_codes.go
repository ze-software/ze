// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/bgp/plugins/ls_export.

package ls_export

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	// codeDoctorBGPLSExportStale fires when a BGP-LS topology snapshot is
	// refused, a snapshot request fails, or a peer advertisement fails.
	codeDoctorBGPLSExportStale = "doctor-bgp-ls-export-stale"

	exampleDoctorJSON     = "ze doctor '|' json"
	exampleShowDiagPrefix = "ze show diagnostic "
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeDoctorBGPLSExportStale,
		Title: "BGP-LS topology export is stale",
		Description: "The BGP-LS exporter refused a topology snapshot (for example due to route limit or encoding error), " +
			"failed to request a snapshot from a topology source, or failed to advertise BGP-LS routes to a peer, so exported " +
			"link-state data may be incomplete or out of date. Remedy: the finding names the failing domain or peer. Read " +
			"`ze show log recent` for a failed request, and verify the BGP-LS session and export limits.",
		Examples: []string{exampleDoctorJSON, exampleShowDiagPrefix + codeDoctorBGPLSExportStale},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: bgp-ls-export: doctor code registration refused: " + err.Error())
		}
	}
}
