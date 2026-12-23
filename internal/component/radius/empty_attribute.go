// Design: docs/architecture/aaa-tacacs.md -- an answer with an attribute of a wrong length rejects the login
// Related: attribute_length.go -- InvalidAttributeLength, which finds the attribute
// Related: authenticator.go -- result, which judges an Access-Accept
// Related: authenticator_eap.go -- authenticateEAPWith, which judges an Access-Challenge
// Related: register_doctor_codes.go -- doctorCodeAdminAttributeInvalid
// RFC: standards/rfc/short/rfc2865.md -- Section 5, an attribute of an invalid length

package radius

import (
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// doctorCodeAdminAttributeInvalid names the event raised when an operator login
// is refused because an attribute of the server's answer has a length its RFC
// does not allow.
const doctorCodeAdminAttributeInvalid = "doctor-radius-admin-attribute-invalid"

// noUserName is the subject of an event about a login that gave no user name.
const noUserName = "(no user name)"

// refusesAttributeLength reports whether resp carries an attribute whose length
// its RFC does not allow. It then logs the refusal of username's login and raises
// it on the report bus, at most once a minute for each user. The caller MUST
// reject the login on true.
//
// RFC 2865 Section 5: "If an Attribute is received in an Access-Accept,
// Access-Reject or Access-Challenge packet with an invalid length, the packet
// MUST either be treated as an Access-Reject or else silently discarded."
//
// Ze treats the packet as an Access-Reject. A dropped one would look like a
// server that does not answer, and the login would go to the next method.
// Safe for concurrent use.
func (a *radiusAuthenticator) refusesAttributeLength(resp *Packet, username string) bool {
	attr, length, invalid := resp.InvalidAttributeLength()
	if !invalid {
		return false
	}
	a.reportAttributeRefusal(resp, length.Problem(len(attr.Value)), a.attributeLengthFix(resp.Code, attr.Type, length), username)
	return true
}

// attributeLengthFix is the change to make for the attribute number, whose length
// is wrong in an answer of the given code. The attribute that carries the profile
// and the State of a challenge each say more than their length does.
func (a *radiusAuthenticator) attributeLengthFix(code, number uint8, length ValueLength) string {
	const removal = "remove it from the user's reply"
	if code == CodeAccessAccept && number == a.profileAttr {
		var fix textbuf.Buffer
		return fix.Str("on the RADIUS server, give ").Str(length.Name).
			Str(" the name of a Ze profile, or ").Str(removal).String()
	}
	if code == CodeAccessChallenge && number == AttrState {
		return length.Fix("send the Access-Challenge without it")
	}
	return length.Fix(removal)
}

// reportAttributeRefusal logs that username's login is refused over an attribute
// of resp and raises it on the report bus, at most once a minute for each user.
func (a *radiusAuthenticator) reportAttributeRefusal(resp *Packet, problem, fix, username string) {
	username = slogutil.BoundText(username)
	a.logger.Warn("RADIUS admin auth rejected: "+problem,
		"code", doctorCodeAdminAttributeInvalid, "username", username,
		"radius-code", resp.Code, "fix", fix)
	subject := username
	if subject == "" {
		subject = noUserName
	}
	report.RaiseErrorFixOnce(aaaName, doctorCodeAdminAttributeInvalid, subject,
		report.FitMessage("login refused: "+problem), fix, time.Minute)
}
