// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- what a drop rule the firewall did not take leaves behind
// Related: drop.go -- installDrop, removeMitigation and what they record

package local

import (
	"errors"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// dropCheck names the check over the live responder. Only the running plugin holds
// that, so its OnDoctorCheck callback answers.
const dropCheck = "ddos-local-drop"

// dropCheckDecl is the Stage 1 declaration of dropCheck.
var dropCheckDecl = rpc.DoctorCheckDecl{
	Name:  dropCheck,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeDoctorDDoSLocalDropNotApplied},
}

// answerDropCheck reports the change of the drop rule that r could not make, if any.
// r is nil while the plugin has no configuration.
func answerDropCheck(name string, r *responder) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != dropCheck {
		return nil, errors.New("ddos-local has no doctor check named " + strconv.Quote(name) +
			"; it declares only " + dropCheck)
	}
	// refuse-by-default: guards runEngine -- a plugin with no configuration has installed no drop
	if r == nil {
		return nil, nil
	}
	s := r.snapshot()
	if s.failure == nil {
		return nil, nil
	}
	var tb textbuf.Buffer
	tb.Str("ddos local: ")
	switch s.waiting {
	case waitingRemoval:
		tb.Str("the drop rule for ").Str(s.waitTarget.DstPrefix.String()).Str(" can still be in the kernel, and Ze tries to remove it again")
	case waitingInstall:
		tb.Str("the drop rule for ").Str(s.waitTarget.DstPrefix.String()).Str(" is not confirmed active, and Ze tries to install it again")
	case waitingNone:
		tb.Str("the firewall refused a new drop rule, and the one for ").Str(s.target.DstPrefix.String()).Str(" stays active")
	}
	tb.Str(", since ").Str(s.failedAt.UTC().Format(time.RFC3339)).Str(" (").Str(s.failure.Error()).Str(")")
	return []rpc.DoctorCheckDiagnostic{{
		Code: codeDoctorDDoSLocalDropNotApplied, Severity: "error",
		Message: tb.String(), Fix: "ze show firewall ruleset",
	}}, nil
}
