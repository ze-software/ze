// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/tacacs.

package tacacs

import "github.com/ze-software/ze/internal/core/diagnostic"

// codeTACACSReplyInvalidText identifies a TACACS+ reply whose display text
// contains bytes outside printable US-ASCII (RFC 8907 Section 3.7).
const codeTACACSReplyInvalidText = "doctor-tacacs-reply-invalid-text"

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeTACACSUnreachable,
		Title:       "TACACS+ servers unreachable",
		Description: "No configured TACACS+ authentication server accepted a TCP connection within the probe timeout.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-tacacs-unreachable"},
	},
	{
		Code:        codeTACACSWeakSecret,
		Title:       "TACACS+ shared secret is short",
		Description: "A configured TACACS+ shared secret is shorter than the 16 characters recommended by RFC 8907 Section 10.5.1. Use a unique secret of at least 16 characters, preferably 32 or more, and rotate it on both ends.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-tacacs-weak-secret"},
	},
	{
		Code:  codeTACACSReplyInvalidText,
		Title: "TACACS+ server reply contains non-printable ASCII text",
		Description: "A TACACS+ server replied with display text or arguments containing bytes outside " +
			"printable US-ASCII (RFC 8907 Section 3.7). Ze dropped the text, closed the connection, and " +
			"still enforced any refusal or unapplicable authorization grant without falling through to a " +
			"backup server or local fallback. Configure the TACACS+ server to send only printable US-ASCII " +
			"in reply messages, data, and authorization arguments.",
		Examples: []string{"ze show errors", "ze show diagnostic doctor-tacacs-reply-invalid-text"},
	},
}

func init() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: tacacs: doctor code registration refused: " + err.Error())
		}
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeTACACSReplyInvalidText}); err != nil {
		panic("BUG: tacacs: invalid reply text event code registration refused: " + err.Error())
	}
}
