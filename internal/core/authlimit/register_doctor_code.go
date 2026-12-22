// Design: docs/architecture/doctor-and-health-checks.md -- recent events: a login refused at the refused-login limit
// Related: report.go -- LogRefusal, which logs and raises this code

package authlimit

import "github.com/ze-software/ze/internal/core/diagnostic"

// CodeLoginLimited is the event code of a login refused without a check because
// its client filled its budget of refused logins and attempts in flight.
const CodeLoginLimited = "doctor-login-limited"

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  CodeLoginLimited,
		Title: "Login refused at the refused-login limit",
		Description: "A client had 10 refused logins in a minute, counting the logins still being checked, so Ze refused its next login without checking the credential. " +
			"The client may be guessing passwords, or a script may hold an old one. The log line names the client and the time left, " +
			"and the refused logins that used up the limit are in the audit log, except those of Prometheus, which keeps no audit record. Restrict the service with its allow-from list when the client is not yours.",
		Examples: []string{"ze show errors", "ze show diagnostic " + CodeLoginLimited},
	}); err != nil {
		panic("BUG: authlimit: login-limited diagnostic registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeLoginLimited}); err != nil {
		panic("BUG: authlimit: login-limited event registration refused: " + err.Error())
	}
}
