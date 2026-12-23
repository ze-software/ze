// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/plugins/ddos/local.

package local

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorDDoSLocalNoDetector     = "doctor-ddos-local-no-detector"
	codeDoctorDDoSLocalDropNotApplied = "doctor-ddos-local-drop-not-applied"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorDDoSLocalNoDetector,
		Title:       "The DDoS local responder has no detector to act on",
		Description: "`ddos local response-level` is enforce and `ddos detect enabled` is not true. The responder installs a drop only when it hears of an attack, and the detector on the same router reports attacks to it. The detector of another router does not reach it. So nothing is dropped. The finding's fix turns the detector on with `set ddos detect enabled true`, and adds the commands for a source that names the victim when none is enabled. On VPP (`interface backend vpp`) the detector cannot name a victim, and a ze built without both `flow-export` and `traffic usage` refuses to turn the detector on. The fix there removes the responder with `delete ddos local`. The warning does not apply if another plugin on this router publishes the attack events. With `response-level alert`, the default, the responder drops nothing in any case, and this finding is not reported.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-ddos-local-no-detector"},
	},
	{
		Code:        codeDoctorDDoSLocalDropNotApplied,
		Title:       "The firewall did not take a drop rule change of the DDoS local responder",
		Description: "The DDoS local responder asked the firewall to install, narrow or remove its drop rule. The firewall refused the change, or the kernel did not confirm it. The finding says which rule it is about and why. When a new rule is refused while another drop is active and still wanted, that drop stays. In every other case Ze tries again every 10 seconds, until the kernel confirms the change or the drop is no longer wanted. The cause can be the table of another firewall owner, because the firewall applies all tables together. `ze show ddos local` gives the state of the drop, and `ze show firewall ruleset` the tables that the firewall applied last.",
		Examples:    []string{"ze doctor '|' json", "ze show ddos local", "ze show diagnostic doctor-ddos-local-drop-not-applied"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: local: doctor code registration refused: " + err.Error())
		}
	}
}
