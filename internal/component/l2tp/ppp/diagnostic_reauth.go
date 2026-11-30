// Design: docs/research/l2tpv2-ze-integration.md -- PPP periodic re-authentication refusal
// Related: auth.go -- acceptAuthDecision, the only raiser of this code
// Related: register_doctor_codes.go -- declares codePPPReauthUsername and its event registration

package ppp

import (
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	reauthUsernameFix = "ze show errors"
	reauthUsernameWhy = "a session keeps the User-Name its profile, accounting record and routes belong to, " +
		"so Ze ended the session; the subscriber reconnects to authenticate under the new name"
)

// reportReauthUsernameChanged logs that a re-authentication round was
// accepted for accepted, not the session's admitted User-Name, and raises it
// on the report bus under the admitted name, so `ze show errors` and the
// runtime doctor name the session PPP ends for it.
func (s *pppSession) reportReauthUsernameChanged(accepted string) {
	var problem textbuf.Buffer
	problem.Str("PPP re-authentication of User-Name ").Str(s.authenticatedUsername).
		Str(" was accepted for User-Name ").Str(accepted)
	text := problem.String()
	s.logger.Warn("ppp: "+text+"; "+reauthUsernameWhy,
		"code", codePPPReauthUsername, "username", s.authenticatedUsername, "accepted", accepted,
		"fix", reauthUsernameFix)
	report.RaiseErrorFix("ppp", codePPPReauthUsername, diagnosticSubject(s.authenticatedUsername),
		report.FitMessage(text+": "+reauthUsernameWhy), reauthUsernameFix,
		map[string]any{"username": s.authenticatedUsername, "accepted": accepted})
}
