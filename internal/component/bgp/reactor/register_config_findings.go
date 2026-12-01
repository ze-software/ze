// Design: docs/architecture/doctor-and-health-checks.md -- BGP problems the configuration alone shows
// Related: doctor_config_findings.go -- configFindingCodes, the metadata registered here

package reactor

import "github.com/ze-software/ze/internal/core/diagnostic"

// init registers the explanation metadata of the codes the config findings
// carry, so `ze show diagnostic <code>` describes each.
func init() {
	for _, meta := range configFindingCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: reactor: config finding code registration refused: " + err.Error())
		}
	}
}
