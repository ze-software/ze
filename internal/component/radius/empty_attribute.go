// Design: docs/architecture/aaa-tacacs.md -- an answer with an empty attribute, or a Vendor-Specific one too short, rejects the login
// Related: authenticator.go -- result, which judges the profile attribute
// Related: authenticator_eap.go -- authenticateEAPWith, which judges State
// Related: register_doctor_codes.go -- doctorCodeAdminAttributeInvalid
// RFC: standards/rfc/short/rfc2865.md -- Sections 5, 5.11, 5.24 and 5.26

package radius

import (
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// doctorCodeAdminAttributeInvalid names the event raised when an operator login
// is refused because an attribute of the server's answer is shorter than its RFC
// allows.
const doctorCodeAdminAttributeInvalid = "doctor-radius-admin-attribute-invalid"

// noUserName is the subject of an event about a login that gave no user name.
const noUserName = "(no user name)"

// stateAttributeName and stateAttributeFix word a State with no value.
const (
	stateAttributeName = "State (RFC 2865 Section 5.24)"
	stateAttributeFix  = "on the RADIUS server, give " + stateAttributeName + " a value, or send the Access-Challenge without it"
)

// vendorAttributeFix is the change to make for a Vendor-Specific attribute that
// is too short.
const vendorAttributeFix = "on the RADIUS server, give Vendor-Specific (RFC 2865 Section 5.26) a vendor number and at least 1 octet after it, or remove it from the user's reply"

// profileAttributeName names the reply attribute that carries the profile, for
// the operator. The schema offers Filter-Id alone, so another number is named by
// its number.
func profileAttributeName(number uint8) string {
	if number == AttrFilterID {
		return "Filter-Id (RFC 2865 Section 5.11)"
	}
	var name textbuf.Buffer
	return name.Str("RADIUS attribute ").Uint(uint64(number)).String()
}

// profileAttributeFix is the change to make for a profile attribute with no value.
func profileAttributeFix(name string) string {
	var fix textbuf.Buffer
	return fix.Str("on the RADIUS server, give ").Str(name).Str(" the name of a Ze profile, or remove it from the user's reply").String()
}

// refusesEmpty reports whether any instance of the attribute number in resp has
// no value. It then logs the refusal of username's login and raises it on the
// report bus, at most once a minute for each user. The caller MUST pass an
// attribute whose RFC section gives Length ">= 3", which Sections 5.11
// (Filter-Id) and 5.24 (State) do, and MUST reject the login on true.
//
// RFC 2865 Section 5: "If an Attribute is received in an Access-Accept,
// Access-Reject or Access-Challenge packet with an invalid length, the packet
// MUST either be treated as an Access-Reject or else silently discarded."
//
// Ze treats the packet as an Access-Reject. A dropped one would look like a
// server that does not answer, and the login would go to the next method.
// Safe for concurrent use.
func (a *radiusAuthenticator) refusesEmpty(resp *Packet, number uint8, name, fix, username string) bool {
	for _, value := range resp.FindAllAttr(number) {
		if len(value) != 0 {
			continue
		}
		var problem textbuf.Buffer
		a.reportAttributeRefusal(resp, problem.Str("the RADIUS server sent ").Str(name).
			Str(" with no value, and its RFC gives it at least 1 octet").String(), fix, username)
		return true
	}
	return false
}

// refusesShortVendorSpecific reports whether resp carries a Vendor-Specific
// attribute shorter than RFC 2865 Section 5.26 allows, and then reports the
// refusal as refusesEmpty does. The caller MUST reject the login on true.
//
// RFC 2865 Section 5: "If an Attribute is received in an Access-Accept,
// Access-Reject or Access-Challenge packet with an invalid length, the packet
// MUST either be treated as an Access-Reject or else silently discarded."
// Safe for concurrent use.
func (a *radiusAuthenticator) refusesShortVendorSpecific(resp *Packet, username string) bool {
	octets, short := resp.ShortVendorSpecific()
	if !short {
		return false
	}
	var problem textbuf.Buffer
	a.reportAttributeRefusal(resp, problem.Str("the RADIUS server sent Vendor-Specific (RFC 2865 Section 5.26) with a value of ").
		Int(int64(octets)).Str(" octets, and its RFC gives it at least 5").String(), vendorAttributeFix, username)
	return true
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
