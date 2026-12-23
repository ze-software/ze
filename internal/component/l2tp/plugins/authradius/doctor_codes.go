// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/l2tp/plugins/authradius.

package l2tpauthradius

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorRADIUSUnreachable        = "doctor-radius-unreachable"
	codeDoctorRADIUSCoAApply           = "doctor-radius-coa-apply"
	codeDoctorRADIUSFramedRouteSkipped = "doctor-radius-framed-route-skipped"
	codeDoctorRADIUSInvalid            = "doctor-radius-invalid"
	codeDoctorRADIUSUnsignedResponse   = "doctor-radius-unsigned-response"
	codeDoctorRADIUSEncryptionRequired = "doctor-radius-encryption-required"
	codeDoctorRADIUSAttributeInvalid   = "doctor-radius-attribute-invalid"
	codeDoctorRADIUSUnexpectedAnswer   = "doctor-radius-unexpected-answer"
	exampleDoctorJSON                  = "ze doctor '|' json"
	// exampleShowDoctor is the command that lists every doctor finding.
	exampleShowDoctor = "ze show doctor"
	// findingDetailError is the report detail key that holds a finding's cause.
	findingDetailError = "error"
)

// doctorDiagnosticCodes is the explanation metadata for the doctor codes this package owns.
var doctorDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeDoctorRADIUSUnreachable,
		Title:       "RADIUS servers unreachable",
		Description: "No configured L2TP RADIUS server could be reached by the UDP readiness probe. The daemon log gives the same code to a subscriber login that no RADIUS server decided, with the cause of each server, and to a login Ze refused because it runs with no RADIUS client. 'ze show aaa servers' lists the state of each server.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-radius-unreachable"},
	},
	{
		Code:        codeDoctorRADIUSCoAApply,
		Title:       "Subscriber authorization backend did not confirm a change",
		Description: "A RADIUS CoA owner failed to apply or restore a subscriber's shaping or VLAN maps, or the PPPoE or L2TP transport could not end a session a Disconnect-Request named, so the RADIUS server was answered with a NAK. The runtime finding retains the backend cause until a successful retry for that session, session teardown, or provider shutdown. Inspect shaping, interface and session state, repair the backend, then retry the authenticated authorization request.",
		Examples:    []string{exampleShowDoctor, "ze show l2tp shaper", "ze show subscriber"},
	},
	{
		Code:        codeDoctorRADIUSFramedRouteSkipped,
		Title:       "RADIUS framed route skipped",
		Description: "A subscriber's Access-Accept carried a Framed-Route or Framed-IPv6-Route value Ze cannot parse, so that route was not installed while the rest of the authorization still applied. The event names the subscriber, the attribute and why the text did not parse. Correct the subscriber's RADIUS profile.",
		Examples:    []string{internalDefectFix, "ze show diagnostic doctor-radius-framed-route-skipped"},
	},
	{
		Code:        codeDoctorRADIUSInvalid,
		Title:       "RADIUS server row holds an invalid value",
		Description: "An L2TP RADIUS server row holds a require-message-authenticator value that is neither true nor false, so the readiness probe did not run against it. Set the leaf on that row to true, or to false only for a server that cannot sign its answers.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-radius-invalid"},
	},
	{
		Code:        codeDoctorRADIUSUnsignedResponse,
		Title:       "RADIUS server answers without Message-Authenticator",
		Description: "An L2TP RADIUS server answered the probe Access-Request only without a Message-Authenticator. Ze discards such answers while the server's require-message-authenticator is true (BlastRADIUS, CVE-2024-3596), so subscriber logins via that server fail. Configure the server to sign its answers, or set require-message-authenticator false on that server row.",
		Examples:    []string{exampleDoctorJSON, "ze show diagnostic doctor-radius-unsigned-response"},
	},
	{
		Code:        codeDoctorRADIUSEncryptionRequired,
		Title:       "RADIUS profile requires PPP encryption",
		Description: "A subscriber's Access-Accept required PPP encryption (MS-MPPE-Encryption-Policy 2, Encryption-Required), carried a policy that is not four octets, or carried a Microsoft vendor attribute Ze cannot decode, which can hold that policy. Ze does not encrypt PPP (it has no MPPE), so the login was refused. The event names the subscriber and what to correct on the RADIUS server: remove MS-MPPE-Encryption-Policy from the subscriber's profile or set it to 1 (Encryption-Allowed), or correct the lengths in the Microsoft attributes.",
		Examples:    []string{internalDefectFix, "ze show diagnostic doctor-radius-encryption-required"},
	},
	{
		Code:        codeDoctorRADIUSAttributeInvalid,
		Title:       "RADIUS attribute cannot be used",
		Description: "A subscriber's login was refused over an attribute of its Access-Accept: its value has another length than its RFC gives, it names a Service-Type or a Framed-Protocol Ze does not offer, or an MS-CHAPv2 login got no MS-CHAP2-Success Ze can send to the subscriber. The log line names the subscriber, the attribute, what is wrong with it and what to correct on the RADIUS server.",
		Examples:    []string{internalDefectFix, "ze show diagnostic doctor-radius-attribute-invalid"},
	},
	{
		Code:        codeDoctorRADIUSUnexpectedAnswer,
		Title:       "RADIUS server answered with no decision",
		Description: "The RADIUS server answered a subscriber's login with a packet that is neither an Access-Accept nor an Access-Reject, for example an Access-Challenge. Ze has no way to carry a challenge to a PPP subscriber, so the login was refused. The log line gives the packet code. Configure the subscriber with a login method that ends in one Access-Accept or Access-Reject.",
		Examples:    []string{internalDefectFix, "ze show diagnostic doctor-radius-unexpected-answer"},
	},
}

// registerDoctorCodes registers this package's doctor diagnostic codes.
func registerDoctorCodes() {
	for _, meta := range doctorDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: l2tpauthradius: doctor code registration refused: " + err.Error())
		}
	}
}
