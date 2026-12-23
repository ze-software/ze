// Design: docs/architecture/anomaly/anomaly-2-shape.md -- what a change the firewall did not take leaves behind
// Related: rules.go -- settle, and what it records

package shape

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// rulesCheck names the check over the live responder. Only the running plugin holds
// that, so its OnDoctorCheck callback answers.
const rulesCheck = "anomaly-shape-rules"

// rulesCheckDecl is the Stage 1 declaration of rulesCheck.
var rulesCheckDecl = rpc.DoctorCheckDecl{
	Name:  rulesCheck,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeDoctorAnomalyShapeRulesNotApplied},
}

// answerRulesCheck reports the change of the source rules that r could not make, if
// any. r is nil while the plugin has no configuration.
func answerRulesCheck(name string, r *responder) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != rulesCheck {
		return nil, errors.New("anomaly-shape has no doctor check named " + strconv.Quote(name) +
			"; it declares only " + rulesCheck)
	}
	// refuse-by-default: guards runEngine -- a plugin with no configuration has installed no rule
	if r == nil {
		return nil, nil
	}
	s := r.statusSnapshot()
	if s.Failure == nil {
		return nil, nil
	}
	var tb textbuf.Buffer
	tb.Str("anomaly shape: the firewall did not take a change of the source rules")
	if len(s.Refused) > 0 {
		tb.Str("; it refused the rule for ").Str(strings.Join(s.Refused, ", ")).Str(", so nothing limits that source, and Ze tries again")
	}
	if len(s.Unconfirmed) > 0 {
		tb.Str("; the rule is not confirmed active for ").Str(strings.Join(s.Unconfirmed, ", ")).Str(", and Ze tries again")
	}
	if len(s.Withdrawing) > 0 {
		tb.Str("; the rule can still be in the kernel for ").Str(strings.Join(s.Withdrawing, ", ")).Str(", and Ze tries to remove it again")
	}
	tb.Str("; since ").Str(s.FailedAt.UTC().Format(time.RFC3339)).Str(" (").Str(s.Failure.Error()).Str(")")
	return []rpc.DoctorCheckDiagnostic{{
		Code: codeDoctorAnomalyShapeRulesNotApplied, Severity: "error",
		Message: tb.String(), Fix: "ze show firewall ruleset",
	}}, nil
}
