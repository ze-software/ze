// Design: docs/architecture/doctor-and-health-checks.md -- event codes of the FlowSpec bridge
// Related: apply.go -- refuseRule and waitForFirewall, which raise them

package flowspecfirewall

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeRuleRefused  = "doctor-flowspec-rule-refused"
	codeRulesPending = "doctor-flowspec-rules-pending"

	exampleShowDiagPrefix = "ze show diagnostic "
)

var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeRuleRefused,
		Title: "The firewall refused a FlowSpec rule",
		Description: "The kernel refused the firewall rule of a selected FlowSpec route, so Ze does not enforce that route. " +
			"Every other FlowSpec rule stays enforced. Ze tries the route again when a peer changes it. " +
			"`ze show doctor kernel-capabilities` names a kernel feature that is missing.",
		Examples: []string{"ze show errors", exampleShowDiagPrefix + codeRuleRefused},
	},
	{
		Code:  codeRulesPending,
		Title: "A FlowSpec change waits for the firewall",
		Description: "The firewall did not confirm the last FlowSpec change, or it refuses a table of another part of Ze. " +
			"Ze applies the change again every 30 seconds, and with each FlowSpec change. " +
			"The warning clears when the firewall holds every FlowSpec rule.",
		Examples: []string{"ze show warnings", exampleShowDiagPrefix + codeRulesPending},
	},
}

func init() { //nolint:gochecknoinits // registration
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: flowspec-firewall: doctor code registration refused: " + err.Error())
		}
	}
	for _, event := range []diagnostic.EventCode{{Code: codeRuleRefused}, {Code: codeRulesPending}} {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: flowspec-firewall: event code registration refused: " + err.Error())
		}
	}
}
